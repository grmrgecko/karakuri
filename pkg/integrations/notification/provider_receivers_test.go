package notification

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	larkim "github.com/larksuite/oapi-sdk-go/v3/service/im/v1"
	"github.com/plivo/plivo-go/v7"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	chat "google.golang.org/api/chat/v1"
	"google.golang.org/api/idtoken"
	"google.golang.org/api/option"
)

// receiverFixture creates an armed subscription for a provider transport test.
func receiverFixture(t *testing.T, d *Driver, endpoint Endpoint, now time.Time) *[]BotMessage {
	t.Helper()
	receiptTestDB(t)
	d.cfg.Endpoints = []Endpoint{endpoint}
	require.NoError(t, d.cfg.Validate())
	var messages []BotMessage
	d.subscribers = map[*subscription]struct{}{&subscription{
		ctx: d.ctx, endpoint: endpoint.ID, armedAt: now.Add(-time.Second),
		deliver: func(msg BotMessage, _ *Origin) { messages = append(messages, msg) },
	}: {}}
	return &messages
}

// TestViberReceive authenticates signed text and replies to the source user.
func TestViberReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "viber", Credentials: map[string]string{"app_key": "fixture-key", "sender_name": "Bot"},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "contact", Label: "Contact", Target: "abc+123=", Receive: true}, now)
	callback := func(user, kind, key string) int {
		body := fmt.Sprintf(`{"event":"message","timestamp":%d,"message_token":4912661846655238145,"sender":{"id":%q},"message":{"type":%q,"text":"status"}}`, now.UnixMilli(), user, kind)
		req := httptest.NewRequest(http.MethodPost, CallbackPath+d.ID().String(), strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Viber-Content-Signature", hex.EncodeToString(chatCallbackMAC(key, []byte(body))))
		w := httptest.NewRecorder()
		d.ServeCallback(w, req)
		return w.Code
	}
	assert.Equal(t, http.StatusForbidden, callback("abc+123=", "text", "wrong"))
	assert.Equal(t, http.StatusOK, callback("stranger", "text", "fixture-key"))
	assert.Equal(t, http.StatusOK, callback("abc+123=", "picture", "fixture-key"))
	require.Empty(t, *got)
	assert.Equal(t, http.StatusOK, callback("abc+123=", "text", "fixture-key"))
	assert.Equal(t, http.StatusOK, callback("abc+123=", "text", "fixture-key"))
	require.Len(t, *got, 1)
	assert.Equal(t, "4912661846655238145", (*got)[0].MessageID)
	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "chatapi.viber.com", r.URL.Host)
		assert.Equal(t, "/pa/send_message", r.URL.Path)
		assert.Equal(t, "fixture-key", r.Header.Get("X-Viber-Auth-Token"))
		var payload map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		assert.Equal(t, "abc+123=", payload["receiver"])
		assert.Equal(t, "Ready", payload["text"])
		return telegramFixture(`{"status":0}`), nil
	})}
	require.NoError(t, newViberHTTPNotifier(hc, d.cfg.Credentials, "abc+123=")(ctx, "", "Ready"))
}

// TestHTTPBridgeReceive binds signed text and its reply to a fixed destination.
func TestHTTPBridgeReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	secret := strings.Repeat("s", 32)
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "http", Credentials: map[string]string{"receive_secret": secret, "headers_json": `{"Authorization":"Bearer fixture"}`},
	}}
	endpoint := Endpoint{ID: "peer", Label: "Peer", Target: "https://peer.example.test/reply", Receive: true, AllowedSenders: []string{"user"}}
	got := receiverFixture(t, d, endpoint, now)
	event := bridgeDelivery{ConnectionID: d.ID().String(), EndpointID: "peer", SenderID: "user", MessageID: "post_1", SentAt: now, Text: "status"}
	deliver := func(event bridgeDelivery, key string) error {
		body, err := json.Marshal(event)
		require.NoError(t, err)
		return d.receiveBridgeCallback(ctx, body, hex.EncodeToString(chatCallbackMAC(key, body)))
	}
	require.ErrorIs(t, deliver(event, "wrong"), errCallbackSignature)
	wrong := event
	wrong.ConnectionID = uuid.New().String()
	require.ErrorIs(t, deliver(wrong, secret), errCallbackSignature)
	wrong = event
	wrong.SenderID = "stranger"
	require.NoError(t, deliver(wrong, secret))
	wrong = event
	wrong.SentAt = now.Add(-time.Minute)
	require.NoError(t, deliver(wrong, secret))
	require.Empty(t, *got)
	require.NoError(t, deliver(event, secret))
	require.NoError(t, deliver(event, secret))
	require.Len(t, *got, 1)
	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, endpoint.Target, r.URL.String())
		assert.Equal(t, "Bearer fixture", r.Header.Get("Authorization"))
		var payload map[string]string
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		assert.Equal(t, map[string]string{"subject": "", "message": "Ready", "sender_id": "user", "reply_to": "post_1"}, payload)
		return telegramFixture(`{}`), nil
	})}
	require.NoError(t, sendHTTPReply(ctx, hc, d.cfg.Credentials, endpoint.Target, event, "", "Ready"))
}

// TestPlivoReceive checks the callback, its account record, and the sending number.
func TestPlivoReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	const account, token = "MATESTACCOUNT", "fixture-token"
	const from, to = "+15551234567", "+15551234568"
	const id = "b48d95dc-e3ac-11eb-a9c2-0242ac110005"
	secret := strings.Repeat("s", 32)
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "plivo", Credentials: map[string]string{"auth_id": account, "auth_token": token, "source": to, "receive_secret": secret},
	}}
	path := CallbackPath + d.ID().String()
	callback := "https://plivo.example.test" + path
	d.cfg.Credentials["receive_url"] = callback
	got := receiverFixture(t, d, Endpoint{ID: "contact", Label: "Contact", Target: from, Receive: true}, now)
	recordDirection := "outbound"
	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		user, password, ok := r.BasicAuth()
		assert.True(t, ok)
		assert.Equal(t, account, user)
		assert.Equal(t, token, password)
		switch r.Method {
		case http.MethodGet:
			assert.Equal(t, "/v1/Account/"+account+"/Message/"+id+"/", r.URL.Path)
			return telegramFixture(fmt.Sprintf(`{"message_uuid":%q,"message_time":%q,"message_direction":%q,"message_type":"sms","from_number":%q,"to_number":%q}`,
				id, now.Format(time.DateTime), recordDirection, from, to)), nil
		case http.MethodPost:
			assert.Equal(t, "/v1/Account/"+account+"/Message/", r.URL.Path)
			var payload map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			assert.Equal(t, to, payload["src"])
			assert.Equal(t, from, payload["dst"])
			assert.Equal(t, "Ready", payload["text"])
			return telegramFixture(`{"message_uuid":["response"]}`), nil
		default:
			t.Fatalf("unexpected request: %s", r.Method)
			return nil, nil
		}
	})}
	form := url.Values{"MessageUUID": {id}, "From": {strings.TrimPrefix(from, "+")}, "To": {to}, "Text": {"status"}, "Type": {"sms"}}
	post := func(secret, signature string) int {
		req := httptest.NewRequest(http.MethodPost, path+"?token="+secret, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Plivo-Signature-V2-Nonce", "1234")
		req.Header.Set("X-Plivo-Signature-V2", signature)
		w := httptest.NewRecorder()
		d.servePlivoCallback(ctx, w, req, hc)
		return w.Code
	}
	signature := plivo.ComputeSignatureV2(token, callback, "1234")
	assert.Equal(t, http.StatusForbidden, post("wrong", signature))
	assert.Equal(t, http.StatusForbidden, post(secret, "wrong"))
	assert.Equal(t, http.StatusOK, post(secret, signature))
	require.Empty(t, *got)
	recordDirection = "inbound"
	assert.Equal(t, http.StatusOK, post(secret, signature))
	assert.Equal(t, http.StatusOK, post(secret, signature))
	require.Len(t, *got, 1)
	require.NoError(t, replyPlivo(hc, d.cfg.Credentials, to, from, "Ready"))
}

// TestLarkReceive checks app, tenant, chat and sender scope and reply threading.
func TestLarkReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "lark", Credentials: map[string]string{"app_id": "cli_app", "app_secret": "fixture", "tenant_key": "tenant"},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "room", Label: "Room", Target: `{"type":"chat_id","id":"oc_room"}`, Receive: true, AllowedSenders: []string{"ou_person"}}, now)
	deliver := func(tenant, user, kind string) {
		payload := fmt.Sprintf(`{"schema":"2.0","header":{"app_id":"cli_app","tenant_key":%q,"event_type":"im.message.receive_v1"},"event":{"sender":{"sender_type":%q,"sender_id":{"open_id":%q}},"message":{"chat_type":"group","chat_id":"oc_room","create_time":"%d","message_id":"om_source","thread_id":"omt_thread","message_type":"text","content":"{\"text\":\"status\"}"}}}`,
			tenant, kind, user, now.UnixMilli())
		var event larkim.P2MessageReceiveV1
		require.NoError(t, json.Unmarshal([]byte(payload), &event))
		require.NoError(t, d.dispatchLark(ctx, &event))
	}
	deliver("other", "ou_person", "user")
	deliver("tenant", "ou_person", "bot")
	deliver("tenant", "ou_stranger", "user")
	require.Empty(t, *got)
	deliver("tenant", "ou_person", "user")
	deliver("tenant", "ou_person", "user")
	require.Len(t, *got, 1)
	assert.Equal(t, "status", (*got)[0].Text)
	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/open-apis/auth/v3/tenant_access_token/internal":
			return telegramFixture(`{"code":0,"tenant_access_token":"fixture-token","expire":3600}`), nil
		case "/open-apis/im/v1/messages/om_source/reply":
			var payload map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			assert.Equal(t, "Bearer fixture-token", r.Header.Get("Authorization"))
			assert.Equal(t, map[string]any{"content": `{"text":"Ready"}`, "msg_type": "text", "reply_in_thread": true}, payload)
			return telegramFixture(`{"code":0,"data":{"message_id":"om_reply"}}`), nil
		default:
			t.Fatalf("unexpected request: %s", r.URL.Path)
			return nil, nil
		}
	})}
	require.NoError(t, d.replyLark(ctx, hc, "om_source", true, "Ready"))
}

// TestGoogleChatReceive checks verified identity, space matching and exact thread replies.
func TestGoogleChatReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "googlechat", Credentials: map[string]string{
			"credentials_json": `{"type":"service_account","client_email":"fixture@example.test","private_key":"fixture"}`,
		},
	}}
	d.cfg.Credentials["receive_url"] = "https://googlechat.example.test" + CallbackPath + d.ID().String()
	got := receiverFixture(t, d, Endpoint{ID: "room", Label: "Room", Target: "AAroom", Receive: true, AllowedSenders: []string{"users/123"}}, now)
	payload := &idtoken.Payload{Issuer: "https://accounts.google.com",
		Claims: map[string]any{"email": "chat@system.gserviceaccount.com", "email_verified": true},
	}
	assert.True(t, googleChatClaimsMatch(payload))
	payload.Claims["email_verified"] = false
	assert.False(t, googleChatClaimsMatch(payload))
	body := func(user, chatType, thread string) []byte {
		return []byte(fmt.Sprintf(`{"type":"MESSAGE","space":{"name":"spaces/AAroom","spaceType":"SPACE"},"user":{"name":%q},"message":{"name":"spaces/AAroom/messages/source.source","createTime":%q,"sender":{"name":%q,"type":%q},"thread":{"name":%q},"text":"status"}}`,
			user, now.Format(time.RFC3339Nano), user, chatType, thread))
	}
	require.ErrorIs(t, d.receiveGoogleChatCallback(ctx, body("users/123", "HUMAN", "spaces/AAroom/threads/xyz"), "Bearer invalid"), errCallbackSignature)
	require.NoError(t, d.dispatchGoogleChat(ctx, body("users/234", "HUMAN", "spaces/AAroom/threads/xyz")))
	require.NoError(t, d.dispatchGoogleChat(ctx, body("users/123", "BOT", "spaces/AAroom/threads/xyz")))
	require.NoError(t, d.dispatchGoogleChat(ctx, body("users/123", "HUMAN", "spaces/stranger/threads/xyz")))
	require.Empty(t, *got)
	require.NoError(t, d.dispatchGoogleChat(ctx, body("users/123", "HUMAN", "spaces/AAroom/threads/xyz")))
	require.NoError(t, d.dispatchGoogleChat(ctx, body("users/123", "HUMAN", "spaces/AAroom/threads/xyz")))
	require.Len(t, *got, 1)
	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "/v1/spaces/AAroom/messages", r.URL.Path)
		assert.Equal(t, "REPLY_MESSAGE_OR_FAIL", r.URL.Query().Get("messageReplyOption"))
		var msg chat.Message
		require.NoError(t, json.NewDecoder(r.Body).Decode(&msg))
		assert.Equal(t, "Ready", msg.Text)
		require.NotNil(t, msg.Thread)
		assert.Equal(t, "spaces/AAroom/threads/xyz", msg.Thread.Name)
		return telegramFixture(`{"name":"spaces/AAroom/messages/reply"}`), nil
	})}
	svc, err := chat.NewService(ctx, option.WithHTTPClient(hc))
	require.NoError(t, err)
	require.NoError(t, replyGoogleChat(ctx, svc, "spaces/AAroom", "spaces/AAroom/threads/xyz", "Ready"))
}
