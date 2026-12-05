package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/slack-go/slack"
	"github.com/slack-go/slack/socketmode"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"maunium.net/go/mautrix/event"
)

// TestSlackSocketAndReply checks installation binding, deduplication and exact thread replies.
func TestSlackSocketAndReply(t *testing.T) {
	receiptTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "slack", Credentials: map[string]string{"app_id": "A12", "api_token": "xoxb-test"},
		Endpoints: []Endpoint{{ID: "room", Receive: true, Target: "C12", AllowedSenders: []string{"U12"}}},
	}}
	deliveries := make(chan BotMessage, 4)
	d.subscribers = map[*subscription]struct{}{&subscription{ctx: ctx, endpoint: "room", armedAt: time.Now().Add(-time.Minute),
		deliver: func(msg BotMessage, _ *Origin) { deliveries <- msg }}: {}}
	acks := make(chan string, 3)
	ts := fmt.Sprintf("%d.123456", time.Now().Unix())
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/apps.connections.open" {
			_, _ = fmt.Fprintf(w, `{"ok":true,"url":"ws://%s/socket"}`, r.Host)
			return
		}
		upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool {
			return r.Header.Get("Origin") == "https://api.slack.com"
		}}
		ws, err := upgrader.Upgrade(w, r, nil)
		if !assert.NoError(t, err) {
			return
		}
		defer ws.Close()
		_ = ws.SetReadDeadline(time.Now().Add(4 * time.Second))
		assert.NoError(t, ws.WriteJSON(map[string]any{
			"type": "hello", "connection_info": map[string]string{"app_id": "A12"},
		}))
		for i, app := range []string{"A99", "A12", "A12"} {
			id := fmt.Sprint(i)
			topic := "message"
			if i == 2 {
				topic = "app_mention"
			}
			assert.NoError(t, ws.WriteJSON(map[string]any{"type": "events_api", "envelope_id": id, "payload": map[string]any{
				"type": "event_callback", "api_app_id": app, "team_id": "T12", "event_id": "Ev" + id,
				"authorizations": []map[string]any{{"team_id": "T12", "user_id": "U99", "is_bot": true}},
				"event": map[string]string{"type": topic, "user": "U12", "channel": "C12",
					"text": "status", "ts": ts, "thread_ts": "1712592000.000100"},
			}}))
			var ack socketmode.Response
			if !assert.NoError(t, ws.ReadJSON(&ack)) {
				return
			}
			acks <- ack.EnvelopeID
		}
	}))
	defer peer.Close()
	bot := slack.New("xoxb-test", slack.OptionAppLevelToken("xapp-test"), slack.OptionAPIURL(peer.URL+"/"))
	done := make(chan error, 1)
	go func() {
		done <- d.runSlackSocket(ctx, socketmode.New(bot), &slack.AuthTestResponse{TeamID: "T12", UserID: "U99", BotID: "B99"})
	}()
	defer func() { cancel(); <-done }()
	for _, want := range []string{"0", "1", "2"} {
		select {
		case got := <-acks:
			assert.Equal(t, want, got)
		case <-ctx.Done():
			t.Fatal("Slack delivery was not acknowledged")
		}
	}
	require.Len(t, deliveries, 1)
	assert.Equal(t, "status", (<-deliveries).Text)
	reply := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "/api/chat.postMessage", req.URL.Path)
		require.NoError(t, req.ParseForm())
		assert.Equal(t, "C12", req.PostForm.Get("channel"))
		assert.Equal(t, "1712592000.000100", req.PostForm.Get("thread_ts"))
		assert.Equal(t, "Ready", req.PostForm.Get("text"))
		return telegramFixture(`{"ok":true,"channel":"C12","ts":"1712592000.000200"}`), nil
	})}
	require.NoError(t, d.replySlack(ctx, reply, "C12", "1712592000.000100", "Ready"))
}

// TestMatrixSyncAndReply covers fresh sync events, encryption refusal and exact relations.
func TestMatrixSyncAndReply(t *testing.T) {
	receiptTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "matrix", Credentials: map[string]string{"homeserver": "https://example.test", "access_token": "token", "user_id": "@bot:example.test"},
		Endpoints: []Endpoint{
			{ID: "room", Receive: true, Target: "!open:example.test", AllowedSenders: []string{"@person:example.test"}},
			{ID: "locked", Receive: true, Target: "!locked:example.test", AllowedSenders: []string{"@person:example.test"}},
		},
	}}
	deliveries := 0
	d.subscribers = make(map[*subscription]struct{})
	for _, endpoint := range d.cfg.Endpoints {
		d.subscribers[&subscription{ctx: ctx, endpoint: endpoint.ID, armedAt: time.Now().Add(-time.Minute),
			deliver: func(msg BotMessage, _ *Origin) {
				deliveries++
				assert.Equal(t, "room", msg.EndpointID)
				assert.Equal(t, "status", msg.Text)
			}}] = struct{}{}
	}
	ts := time.Now().UnixMilli()
	round := 0
	peer := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		switch {
		case strings.HasSuffix(req.URL.Path, "/sync"):
			round++
			if round == 3 {
				cancel()
				return nil, ctx.Err()
			}
			assert.Contains(t, req.URL.Query().Get("filter"), "!open:example.test")
			assert.Equal(t, map[int]string{1: "", 2: "batch1"}[round], req.URL.Query().Get("since"))
			room := func(eventID, sender string) string {
				return fmt.Sprintf(`{"type":"m.room.message","event_id":%q,"sender":%q,"origin_server_ts":%d,"content":{"msgtype":"m.text","body":"status"}}`, eventID, sender, ts)
			}
			return telegramFixture(fmt.Sprintf(`{"next_batch":"batch%d","rooms":{"join":{
				"!open:example.test":{"timeline":{"events":[%s,%s,%s]}},
				"!locked:example.test":{"state":{"events":[{"type":"m.room.encryption","state_key":"","content":{"algorithm":"m.megolm.v1.aes-sha2"}}]},"timeline":{"events":[%s]}}
			}}}`, round, room(fmt.Sprintf("$message%d", round), "@person:example.test"),
				room(fmt.Sprintf("$message%d", round), "@person:example.test"), room("$other", "@stranger:example.test"),
				room("$encrypted", "@person:example.test"))), nil
		case strings.Contains(req.URL.Path, "/state/m.room.encryption"):
			if strings.Contains(req.URL.Path, "!locked:example.test") {
				return telegramFixture(`{"algorithm":"m.megolm.v1.aes-sha2"}`), nil
			}
			res := telegramFixture(`{"errcode":"M_NOT_FOUND","error":"Not found"}`)
			res.StatusCode = http.StatusNotFound
			return res, nil
		default:
			assert.Contains(t, req.URL.Path, "/rooms/!open:example.test/send/m.room.message/")
			var body event.MessageEventContent
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			require.NotNil(t, body.RelatesTo)
			assert.EqualValues(t, "$root", body.RelatesTo.EventID)
			assert.EqualValues(t, "$message2", body.RelatesTo.InReplyTo.EventID)
			assert.Equal(t, "Ready", body.Body)
			return telegramFixture(`{"event_id":"$reply"}`), nil
		}
	})}
	client, err := d.matrixClient(peer)
	require.NoError(t, err)
	d.syncMatrix(ctx, client)
	require.Equal(t, 1, deliveries)
	require.NoError(t, d.replyMatrix(context.Background(), peer, "!open:example.test", "$message2", "$root", "Ready"))
	require.ErrorContains(t, d.replyMatrix(context.Background(), peer, "!locked:example.test", "$encrypted", "$root", "Ready"), "encrypted")
}
