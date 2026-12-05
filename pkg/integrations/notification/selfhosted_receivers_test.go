package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestMattermostSocketAndReply exercises authenticated events and scoped thread replies.
func TestMattermostSocketAndReply(t *testing.T) {
	receiptTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "mattermost", Credentials: map[string]string{"token": "fixture-token"},
		Endpoints: []Endpoint{{ID: "room", Target: "channel", Receive: true, AllowedSenders: []string{"person"}}},
	}}
	got := make(chan BotMessage, 5)
	d.subscribers = map[*subscription]struct{}{&subscription{
		ctx: ctx, endpoint: "room", armedAt: time.Now().Add(-time.Minute),
		deliver: func(msg BotMessage, _ *Origin) { got <- msg },
	}: {}}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
		switch r.URL.Path {
		case "/api/v4/users/me":
			_, _ = fmt.Fprint(w, `{"id":"bot"}`)
		case "/api/v4/websocket":
			u := websocket.Upgrader{}
			socket, err := u.Upgrade(w, r, nil)
			if !assert.NoError(t, err) {
				return
			}
			defer socket.Close()
			assert.NoError(t, socket.WriteJSON(map[string]string{"event": "hello"}))
			for _, user := range []string{"bot", "stranger", "person", "person"} {
				post, _ := json.Marshal(mattermostPost{
					ID: "post", RootID: "root", ChannelID: "channel", UserID: user,
					Message: "status", CreatedAt: time.Now().UnixMilli(),
				})
				assert.NoError(t, socket.WriteJSON(map[string]any{
					"event": "posted", "data": map[string]string{"post": string(post), "channel_type": "O"},
				}))
			}
		case "/api/v4/posts":
			var payload map[string]string
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			assert.Equal(t, map[string]string{"message": "Ready", "root_id": "root", "channel_id": "channel"}, payload)
			_, _ = fmt.Fprint(w, `{"id":"reply"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer peer.Close()
	d.cfg.Credentials["server_url"] = peer.URL
	account, err := mattermostAccount(ctx, peer.Client(), peer.URL, "fixture-token")
	require.NoError(t, err)
	assert.Equal(t, "bot", account)
	require.Error(t, d.listenMattermost(ctx, peer.URL, "fixture-token", account))
	require.Len(t, got, 1)
	assert.Equal(t, "status", (<-got).Text)
	require.NoError(t, d.replyMattermost(ctx, peer.Client(), "channel", "root", "Ready"))
}

// TestRocketChatHistoryAndReply verifies paginated intake and exact room/thread replies.
func TestRocketChatHistoryAndReply(t *testing.T) {
	receiptTestDB(t)
	ctx := context.Background()
	endpoint := Endpoint{ID: "room", Target: "roomID", Receive: true, AllowedSenders: []string{"person"}}
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "rocketchat", Credentials: map[string]string{"token": "fixture-token", "user_id": "bot"},
		Endpoints: []Endpoint{endpoint},
	}}
	var delivered []string
	now := time.Now().UTC()
	d.subscribers = map[*subscription]struct{}{&subscription{
		ctx: ctx, endpoint: "room", armedAt: now.Add(-time.Minute),
		deliver: func(msg BotMessage, _ *Origin) { delivered = append(delivered, msg.MessageID) },
	}: {}}
	encrypted := false
	peer := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "fixture-token", req.Header.Get("X-Auth-Token"))
		assert.Equal(t, "bot", req.Header.Get("X-User-Id"))
		switch req.URL.Path {
		case "/api/v1/rooms.info":
			assert.Equal(t, endpoint.Target, req.URL.Query().Get("roomId"))
			return telegramFixture(fmt.Sprintf(`{"success":true,"room":{"_id":"roomID","t":"p","encrypted":%t}}`, encrypted)), nil
		case "/api/v1/rooms.history":
			assert.Equal(t, endpoint.Target, req.URL.Query().Get("roomId"))
			assert.Equal(t, "true", req.URL.Query().Get("showThreadMessages"))
			msg := func(id, user string, at time.Time) map[string]any {
				return map[string]any{"_id": id, "rid": "roomID", "msg": "status", "ts": at, "u": map[string]string{"_id": user}}
			}
			previous := req.URL.Query().Get("previous")
			cursor := map[string]any{"previous": "cursor1"}
			messages := []any{msg("newer", "person", now), msg("blocked", "stranger", now)}
			if previous != "" {
				assert.Equal(t, "cursor1", previous)
				cursor["previous"] = nil
				messages = []any{msg("older", "person", now.Add(-time.Second)), msg("stale", "person", now.Add(-2*time.Minute))}
			}
			data, _ := json.Marshal(map[string]any{"success": true, "cursor": cursor, "messages": messages})
			return telegramFixture(string(data)), nil
		case "/api/v1/chat.sendMessage":
			var body struct {
				Message map[string]string `json:"message"`
			}
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			assert.Equal(t, map[string]string{"rid": "roomID", "tmid": "root", "msg": "Ready"}, body.Message)
			return telegramFixture(`{"success":true,"message":{"_id":"reply"}}`), nil
		default:
			t.Fatalf("unexpected request: %s", req.URL.Path)
			return nil, nil
		}
	})}
	u, err := url.Parse("https://chat.example.test")
	require.NoError(t, err)
	d.cfg.Credentials["scheme"], d.cfg.Credentials["server_host"] = u.Scheme, u.Host
	cursor, gap, err := d.pollRocketChatRoom(ctx, peer, endpoint, rocketChatCursor{time: now.Add(-time.Minute)})
	require.NoError(t, err)
	assert.False(t, gap)
	assert.Equal(t, []string{"older", "newer"}, delivered)
	_, _, err = d.pollRocketChatRoom(ctx, peer, endpoint, cursor)
	require.NoError(t, err)
	assert.Len(t, delivered, 2)
	require.NoError(t, d.replyRocketChat(ctx, peer, "roomID", "root", "Ready"))
	encrypted = true
	require.ErrorContains(t, d.replyRocketChat(ctx, peer, "roomID", "root", "Ready"), "encrypted")
}
