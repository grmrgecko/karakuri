package notification

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	ding "github.com/open-dingtalk/dingtalk-stream-sdk-go/payload"
	wx "github.com/silenceper/wechat/v2/util"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWeChatEncryptedCallback verifies the Official Account challenge and encrypted delivery.
func TestWeChatEncryptedCallback(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	const token, appID, account = "fixture-token", "wxFixture", "gh_fixture"
	key := base64.RawStdEncoding.EncodeToString([]byte(strings.Repeat("a", 32)))
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "wechat", Credentials: map[string]string{"app_id": appID, "app_secret": "secret",
			"official_account_id": account, "token": token, "encoding_aes_key": key},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "contact", Label: "Contact", Target: "openid", Receive: true}, now)
	path := CallbackPath + d.ID().String()
	timestamp, nonce := strconv.FormatInt(now.Unix(), 10), "1234"
	challenge := url.Values{"timestamp": {timestamp}, "nonce": {nonce}, "echostr": {"12345"},
		"signature": {wx.Signature(token, timestamp, nonce)}}
	w := httptest.NewRecorder()
	d.ServeCallback(w, httptest.NewRequest(http.MethodGet, path+"?"+challenge.Encode(), nil))
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "12345", w.Body.String())
	post := func(app, recipient, sender, signatureKey string) (int, string) {
		raw := fmt.Sprintf(`<xml><ToUserName>%s</ToUserName><FromUserName>%s</FromUserName><CreateTime>%d</CreateTime><MsgType>text</MsgType><MsgId>9999</MsgId><Content>status</Content></xml>`,
			recipient, sender, now.Unix())
		encrypted, err := wx.EncryptMsg([]byte(strings.Repeat("b", 16)), []byte(raw), app, key)
		require.NoError(t, err)
		query := url.Values{"timestamp": {timestamp}, "nonce": {nonce},
			"msg_signature": {wx.Signature(signatureKey, timestamp, nonce, string(encrypted))}}
		req := httptest.NewRequest(http.MethodPost, path+"?"+query.Encode(), strings.NewReader("<xml><Encrypt>"+string(encrypted)+"</Encrypt></xml>"))
		req.Header.Set("Content-Type", "text/xml")
		w := httptest.NewRecorder()
		d.ServeCallback(w, req)
		return w.Code, w.Body.String()
	}
	code, _ := post(appID, account, "openid", "wrong")
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = post("wrong-app", account, "openid", token)
	assert.Equal(t, http.StatusForbidden, code)
	code, _ = post(appID, "gh_other", "openid", token)
	assert.Equal(t, http.StatusOK, code)
	code, _ = post(appID, account, "stranger", token)
	assert.Equal(t, http.StatusOK, code)
	require.Empty(t, *got)
	code, result := post(appID, account, "openid", token)
	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "success", result)
	code, _ = post(appID, account, "openid", token)
	assert.Equal(t, http.StatusOK, code)
	require.Len(t, *got, 1)
	assert.Equal(t, "9999", (*got)[0].MessageID)
	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "api.weixin.qq.com", r.URL.Host)
		switch r.URL.Path {
		case "/cgi-bin/token":
			assert.Equal(t, appID, r.URL.Query().Get("appid"))
			return telegramFixture(`{"access_token":"fixture"}`), nil
		case "/cgi-bin/message/custom/send":
			assert.Equal(t, "fixture", r.URL.Query().Get("access_token"))
			var body map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			assert.Equal(t, "openid", body["touser"])
			assert.Equal(t, map[string]any{"content": "Ready"}, body["text"])
			return telegramFixture(`{"errcode":0}`), nil
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
			return nil, nil
		}
	})}
	send, err := newWeChatHTTPNotifier(ctx, hc, d.cfg.Credentials, "openid")
	require.NoError(t, err)
	require.NoError(t, send(ctx, "", "Ready"))
}

// TestDingTalkBotMessage checks the app stream endpoint and same-session replies.
func TestDingTalkBotMessage(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "dingding", Credentials: map[string]string{"app_id": "app", "app_secret": "fixture", "corp_id": "corp"},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "room", Label: "Room", Target: "group:cid==", Receive: true, AllowedSenders: []string{"person"}}, now)
	const session = "https://oapi.dingtalk.com/robot/sendBySession?session=fixture"
	deliver := func(corp, person, address string, mentioned bool) {
		payload := fmt.Sprintf(`{"conversationId":"cid==","msgId":"msg==","robotCode":"app","senderStaffId":%q,"senderId":"human","chatbotUserId":"bot","chatbotCorpId":"corp","senderCorpId":%q,"conversationType":"2","createAt":%d,"msgtype":"text","text":{"content":"status"},"isInAtList":%t,"sessionWebhook":%q,"sessionWebhookExpiredTime":%d}`,
			person, corp, now.UnixMilli(), mentioned, address, now.Add(time.Hour).UnixMilli())
		require.NoError(t, d.dispatchDingTalk(ctx, []byte(payload)))
	}
	deliver("wrong", "person", session, true)
	deliver("corp", "stranger", session, true)
	deliver("corp", "person", session, false)
	deliver("corp", "person", "https://example.test/robot/sendBySession?session=fixture", true)
	require.Empty(t, *got)
	deliver("corp", "person", session, true)
	deliver("corp", "person", session, true)
	require.Len(t, *got, 1)
	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v1.0/gateway/connections/open":
			var payload ding.ConnectionEndpointRequest
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			assert.Equal(t, "app", payload.ClientId)
			assert.Equal(t, "fixture", payload.ClientSecret)
			require.Len(t, payload.Subscriptions, 1)
			assert.Equal(t, ding.BotMessageCallbackTopic, payload.Subscriptions[0].Topic)
			return telegramFixture(`{"endpoint":"wss://wss-open-connection.dingtalk.com:443/connect","ticket":"sample-ticket"}`), nil
		case "/robot/sendBySession":
			assert.Equal(t, session, r.URL.String())
			var payload map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			assert.Equal(t, map[string]any{"msgtype": "text", "text": map[string]any{"content": "Ready"}}, payload)
			return telegramFixture(`{"errcode":0}`), nil
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
			return nil, nil
		}
	})}
	address, err := dingTalkStreamURL(ctx, hc, d.cfg.Credentials)
	require.NoError(t, err)
	assert.Equal(t, "wss://wss-open-connection.dingtalk.com:443/connect?ticket=sample-ticket", address)
	require.NoError(t, replyDingTalk(ctx, hc, session, "Ready"))
}

// TestPushbulletContactMessage checks inbox filtering, poll cursor, and verified chat replies.
func TestPushbulletContactMessage(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Millisecond)
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "pushbullet", Credentials: map[string]string{"api_token": "fixture", "recipient_mode": "chat"},
	}}
	const email = "friend@example.test"
	got := receiverFixture(t, d, Endpoint{ID: "peer", Label: "Peer", Target: email, Receive: true}, now)
	pushes := []pushbulletNote{{ID: "note", Active: true, Type: "note", Direction: "incoming", Receiver: "owner", Sender: "friend",
		SenderEmail: email, Created: float64(now.UnixMilli()) / 1000, Modified: float64(now.UnixMilli())/1000 + .001, Body: "status"}}
	other := pushes[0]
	other.ID, other.Channel = "channel", "channel"
	pushes = append(pushes, other, pushes[0])
	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "fixture", r.Header.Get("Access-Token"))
		switch r.Method + r.URL.Path {
		case "GET/v2/pushes":
			assert.Equal(t, "true", r.URL.Query().Get("active"))
			jsonData, err := json.Marshal(map[string]any{"pushes": pushes})
			require.NoError(t, err)
			return telegramFixture(string(jsonData)), nil
		case "GET/v2/chats":
			return telegramFixture(`{"chats":[{"active":true,"with":{"type":"user","email_normalized":"friend@example.test","iden":"friend"}}]}`), nil
		case "POST/v2/pushes":
			var payload map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
			assert.Equal(t, map[string]string{"type": "note", "email": email, "title": "Reply", "body": "Ready"}, payload)
			return telegramFixture(`{"iden":"reply","receiver_iden":"friend"}`), nil
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			return nil, nil
		}
	})}
	next, overflow, err := d.pollPushbullet(ctx, hc, "owner", 0)
	require.NoError(t, err)
	assert.False(t, overflow)
	assert.Equal(t, pushes[0].Modified, next)
	require.Len(t, *got, 1)
	require.Error(t, sendPushbulletContact(ctx, hc, "fixture", email, "changed", "Reply", "Ready"))
	require.NoError(t, sendPushbulletContact(ctx, hc, "fixture", email, "friend", "Reply", "Ready"))
}
