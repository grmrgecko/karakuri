package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	db "github.com/grmrgecko/karakuri/pkg/database"
	"github.com/grmrgecko/karakuri/pkg/models"
	twilio "github.com/kevinburke/twilio-go"
	"github.com/ncruces/go-sqlite3/vfs/memdb"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// receiptTestDB isolates provider receipt claims in an in-memory database.
func receiptTestDB(t *testing.T) {
	t.Helper()
	storage, err := db.Open(db.Options{Type: "sqlite", DSN: memdb.TestDB(t), MaxOpenConns: 1, MaxIdleConns: 1})
	require.NoError(t, err)
	previous := db.DB
	db.DB = storage
	t.Cleanup(func() { db.DB = previous })
	require.NoError(t, storage.AutoMigrate(&models.NotificationReceipt{}))
}

// TestDiscordGatewayAndReply checks socket receipt, exact approval, deduplication and threaded reply.
func TestDiscordGatewayAndReply(t *testing.T) {
	receiptTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	driver := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "discord", Credentials: map[string]string{"token": "test-token"},
		Endpoints: []Endpoint{{ID: "thread", Receive: true, Target: "42", AllowedSenders: []string{"15"}}},
	}}
	incoming := make(chan BotMessage, 4)
	driver.subscribers = map[*subscription]struct{}{&subscription{
		ctx: ctx, endpoint: "thread", armedAt: time.Now(),
		deliver: func(msg BotMessage, _ *Origin) { incoming <- msg },
	}: {}}
	sent := time.Now().Add(time.Second).UTC()
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		upgrader := websocket.Upgrader{}
		ws, err := upgrader.Upgrade(w, r, nil)
		if !assert.NoError(t, err) {
			return
		}
		defer ws.Close()
		_ = ws.SetReadDeadline(time.Now().Add(5 * time.Second))
		assert.NoError(t, ws.WriteJSON(map[string]any{"op": 10, "d": map[string]any{"heartbeat_interval": 60000}}))
		var identify struct {
			Op int `json:"op"`
		}
		if !assert.NoError(t, ws.ReadJSON(&identify)) {
			return
		}
		assert.Equal(t, 2, identify.Op)
		assert.NoError(t, ws.WriteJSON(map[string]any{"op": 0, "t": "READY", "s": 1, "d": map[string]any{
			"session_id": "abc", "user": map[string]any{"id": "7", "bot": true},
		}}))
		for i, author := range []string{"16", "15", "15"} {
			assert.NoError(t, ws.WriteJSON(map[string]any{"op": 0, "t": "MESSAGE_CREATE", "s": i + 2, "d": map[string]any{
				"id": "99", "channel_id": "42", "guild_id": "1", "timestamp": sent, "content": "status", "author": map[string]any{"id": author},
			}}))
		}
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer peer.Close()
	session, err := discordgo.New("Bot test-token")
	require.NoError(t, err)
	session.LogLevel = -1
	session.SyncEvents = true
	session.ShouldReconnectOnError = false
	session.Client = &http.Client{Transport: sendTestTransport(func(_ *http.Request) (*http.Response, error) {
		return telegramFixture(fmt.Sprintf(`{"url":%q}`, strings.Replace(peer.URL, "http:", "ws:", 1))), nil
	})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		driver.runDiscordGateway(ctx, session, "7")
	}()
	defer func() { cancel(); <-done }()
	select {
	case msg := <-incoming:
		assert.Equal(t, "status", msg.Text)
		assert.Equal(t, "thread", msg.EndpointID)
	case <-time.After(3 * time.Second):
		t.Fatal("Discord did not dispatch an approved update")
	}
	select {
	case <-incoming:
		t.Fatal("Discord dispatched an unauthorized update or duplicate")
	case <-time.After(100 * time.Millisecond):
	}

	reply := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		assert.True(t, strings.HasSuffix(req.URL.Path, "/channels/42/messages"))
		var body discordgo.MessageSend
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		assert.Equal(t, "99", body.Reference.MessageID)
		assert.Equal(t, "42", body.Reference.ChannelID)
		assert.Equal(t, "Ready", body.Content)
		assert.Empty(t, body.AllowedMentions.Parse)
		return telegramFixture(`{"id":"100"}`), nil
	})}
	require.NoError(t, driver.replyDiscord(ctx, reply, "42", "99", "Ready"))
}

// TestTwilioCallbackAndReply verifies signing, account binding and exact SMS reply numbers.
func TestTwilioCallbackAndReply(t *testing.T) {
	receiptTestDB(t)
	id := uuid.New()
	external := "https://notify.example.test" + CallbackPath + id.String()
	account, sid := "AC"+strings.Repeat("1", 32), "SM"+strings.Repeat("2", 32)
	const from, to = "+15551230001", "+15551230002"
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	driver := &Driver{id: id, ctx: ctx, cfg: Config{
		Service: "twilio", Credentials: map[string]string{
			"account_sid": account, "auth_token": "secret", "receive_url": external, "from_phone_number": to,
		},
		Endpoints: []Endpoint{{ID: "owner", Receive: true, Target: from}},
	}}
	var deliveries int
	driver.subscribers = map[*subscription]struct{}{&subscription{
		ctx: ctx, endpoint: "owner", armedAt: time.Now().Add(-time.Minute),
		deliver: func(msg BotMessage, _ *Origin) {
			deliveries++
			assert.Equal(t, "status", msg.Text)
			assert.Equal(t, "sms", msg.ConversationType)
		},
	}: {}}
	lookups := 0
	peer := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.Method == http.MethodGet {
			lookups++
			assert.True(t, strings.HasSuffix(req.URL.Path, "/Messages/"+sid+".json"))
			return telegramFixture(fmt.Sprintf(`{"sid":%q,"account_sid":%q,"from":%q,"to":%q,"direction":"inbound","date_created":%q}`,
				sid, account, from, to, time.Now().UTC().Format(time.RFC1123Z))), nil
		}
		require.NoError(t, req.ParseForm())
		assert.Equal(t, to, req.PostForm.Get("From"))
		assert.Equal(t, from, req.PostForm.Get("To"))
		assert.Equal(t, "Ready", req.PostForm.Get("Body"))
		return telegramFixture(fmt.Sprintf(`{"sid":%q}`, sid)), nil
	})}
	form := url.Values{"From": {from}, "To": {to}, "MessageSid": {sid}, "AccountSid": {account}, "Body": {"status"}}
	invoke := func(values url.Values, signature string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "http://internal-proxy"+CallbackPath+id.String(), strings.NewReader(values.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Twilio-Signature", signature)
		out := httptest.NewRecorder()
		driver.serveTwilioCallback(out, req, peer)
		return out
	}
	assert.Equal(t, http.StatusForbidden, invoke(form, "invalid").Code)
	signature := twilio.GetExpectedTwilioSignature(external, "secret", "", form)
	for i := 0; i < 2; i++ {
		out := invoke(form, signature)
		assert.Equal(t, http.StatusOK, out.Code)
		assert.Equal(t, "<Response/>", out.Body.String())
	}
	assert.Equal(t, 1, deliveries)
	assert.Equal(t, 2, lookups)
	require.NoError(t, driver.replyTwilio(ctx, peer, from, to, "Ready"))
}
