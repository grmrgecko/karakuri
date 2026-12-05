package notification

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLINECallbackAndReply checks signed intake and native one-time replies.
func TestLINECallbackAndReply(t *testing.T) {
	receiptTestDB(t)
	ctx := context.Background()
	const bot = "U11111111111111111111111111111111"
	const sender = "U22222222222222222222222222222222"
	const stranger = "U33333333333333333333333333333333"
	const group = "C44444444444444444444444444444444"
	const secret = "fixture-channel-secret"
	now := time.Now()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "line", Credentials: map[string]string{"channel_secret": secret, "channel_access_token": "fixture-token"},
		Endpoints: []Endpoint{{ID: "group", Label: "Group", Target: group, Receive: true, AllowedSenders: []string{sender}}},
	}}
	require.NoError(t, d.cfg.Validate())
	var got []BotMessage
	d.subscribers = map[*subscription]struct{}{&subscription{
		ctx: ctx, endpoint: "group", armedAt: now.Add(-time.Second),
		deliver: func(msg BotMessage, origin *Origin) {
			got = append(got, msg)
			assert.Equal(t, now.Add(time.Minute), origin.expiresAt)
		},
	}: {}}
	var lookups int
	peer := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "Bearer fixture-token", req.Header.Get("Authorization"))
		switch req.URL.Path {
		case "/v2/bot/info":
			lookups++
			return telegramFixture(fmt.Sprintf(`{"userId":%q}`, bot)), nil
		case "/v2/bot/message/reply":
			assert.Equal(t, http.MethodPost, req.Method)
			var body struct {
				Token string              `json:"replyToken"`
				Texts []map[string]string `json:"messages"`
			}
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			assert.Equal(t, "reply-token", body.Token)
			assert.Equal(t, []map[string]string{{"type": "text", "text": "Ready"}}, body.Texts)
			return telegramFixture("{}"), nil
		default:
			t.Fatalf("unexpected request: %s", req.URL.Path)
			return nil, nil
		}
	})}
	body := func(destination, user, mode string) []byte {
		return []byte(fmt.Sprintf(`{"destination":%q,"events":[{"type":"message","mode":%q,"timestamp":%d,"webhookEventId":"event","replyToken":"reply-token","source":{"type":"group","groupId":%q,"userId":%q},"message":{"type":"text","id":"message","text":"status"}}]}`,
			destination, mode, now.UnixMilli(), group, user))
	}
	deliver := func(payload []byte) error {
		return d.receiveLINECallback(ctx, peer, payload, base64.StdEncoding.EncodeToString(chatCallbackMAC(secret, payload)), now)
	}
	require.ErrorIs(t, d.receiveLINECallback(ctx, peer, body(bot, sender, "active"), "invalid", now), errCallbackSignature)
	assert.Zero(t, lookups)
	require.ErrorIs(t, deliver(body(stranger, sender, "active")), errCallbackSignature)
	require.NoError(t, deliver(body(bot, stranger, "active")))
	require.NoError(t, deliver(body(bot, sender, "standby")))
	require.Empty(t, got)
	require.NoError(t, deliver(body(bot, sender, "active")))
	require.NoError(t, deliver(body(bot, sender, "active")))
	require.Len(t, got, 1)
	assert.Equal(t, "status", got[0].Text)
	assert.Equal(t, "group", got[0].ConversationType)
	assert.Equal(t, "message", got[0].MessageID)
	assert.Equal(t, 1, lookups)
	require.NoError(t, d.replyLINE(ctx, peer, "reply-token", "Ready"))
}

// TestWhatsAppCallbackAndReply checks webhook verification, identity matching and reply routing.
func TestWhatsAppCallbackAndReply(t *testing.T) {
	receiptTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	const user = "US.exampleScopedID"
	const number = "15551234567"
	const verify = "fixture-verify-token"
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "whatsapp",
		Credentials: map[string]string{"access_token": "test-token", "phone_number_id": "12345",
			"business_account_id": "23456", "app_secret": "fixture-secret", "verify_token": verify},
		Endpoints: []Endpoint{
			{ID: "contact", Label: "Contact", Target: user, Receive: true},
			{ID: "number", Label: "Number", Target: "+" + number, Receive: true},
		},
	}}
	require.NoError(t, d.cfg.Validate())
	var got []BotMessage
	d.subscribers = make(map[*subscription]struct{})
	for _, endpoint := range d.cfg.Endpoints {
		d.subscribers[&subscription{
			ctx: ctx, endpoint: endpoint.ID, armedAt: now.Add(-time.Second),
			deliver: func(msg BotMessage, origin *Origin) {
				got = append(got, msg)
				assert.Equal(t, now.Add(24*time.Hour), origin.expiresAt)
			},
		}] = struct{}{}
	}
	path := CallbackPath + d.ID().String()
	for _, token := range []string{"wrong", verify} {
		req := httptest.NewRequest(http.MethodGet, path+"?hub.mode=subscribe&hub.challenge=9812&hub.verify_token="+token, nil)
		w := httptest.NewRecorder()
		d.ServeCallback(w, req)
		if token == verify {
			assert.Equal(t, http.StatusOK, w.Code)
			assert.Equal(t, "9812", w.Body.String())
		} else {
			assert.Equal(t, http.StatusForbidden, w.Code)
		}
	}
	post := func(account, phoneID, id, sender, scoped, group, secret string) int {
		payload := []byte(fmt.Sprintf(`{"object":"whatsapp_business_account","entry":[{"id":%q,"changes":[{"field":"messages","value":{"messaging_product":"whatsapp","metadata":{"phone_number_id":%q},"messages":[{"id":%q,"from":%q,"from_user_id":%q,"group_id":%q,"timestamp":"%d","type":"text","text":{"body":"status"}}]}}]}]}`,
			account, phoneID, id, sender, scoped, group, now.Unix()))
		req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(chatCallbackMAC(secret, payload)))
		w := httptest.NewRecorder()
		d.ServeCallback(w, req)
		return w.Code
	}
	const secret = "fixture-secret"
	assert.Equal(t, http.StatusForbidden, post("23456", "12345", "wamid.A", "", user, "", "wrong"))
	assert.Equal(t, http.StatusOK, post("23452", "12345", "wamid.A", "", user, "", secret))
	assert.Equal(t, http.StatusOK, post("23456", "12344", "wamid.A", "", user, "", secret))
	assert.Equal(t, http.StatusOK, post("23456", "12345", "wamid.A", "", "US.stranger", "", secret))
	assert.Equal(t, http.StatusOK, post("23456", "12345", "wamid.A", "", user, "group", secret))
	require.Empty(t, got)
	assert.Equal(t, http.StatusOK, post("23456", "12345", "wamid.A", number, user, "", secret))
	assert.Equal(t, http.StatusOK, post("23456", "12345", "wamid.A", number, user, "", secret))
	assert.Equal(t, http.StatusOK, post("23456", "12345", "wamid.B", number, "", "", secret))
	require.Len(t, got, 2)
	assert.Equal(t, "contact", got[0].EndpointID)
	assert.Equal(t, "direct", got[0].ConversationType)
	assert.Equal(t, "number", got[1].EndpointID)

	for _, recipient := range []string{user, number} {
		peer := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
			assert.Equal(t, "graph.facebook.com", req.URL.Host)
			assert.True(t, strings.HasSuffix(req.URL.Path, "/12345/messages"))
			assert.Equal(t, http.MethodPost, req.Method)
			assert.Equal(t, "Bearer test-token", req.Header.Get("Authorization"))
			var body map[string]any
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			destination := "to"
			if recipient == user {
				destination = "recipient"
			}
			assert.Equal(t, map[string]any{
				"messaging_product": "whatsapp", "recipient_type": "individual", "type": "text",
				destination: recipient, "context": map[string]any{"message_id": "wamid.A"},
				"text": map[string]any{"body": "Ready"},
			}, body)
			return telegramFixture(`{"messages":[{"id":"wamid.reply"}]}`), nil
		})}
		require.NoError(t, sendWhatsApp(peer, d.cfg.Credentials, recipient, "wamid.A", "Ready"))
	}
	origin := &Origin{driver: d, expiresAt: now.Add(-time.Second)}
	require.ErrorContains(t, origin.Reply(ctx, d, "", "Ready"), "reply window expired")
}
