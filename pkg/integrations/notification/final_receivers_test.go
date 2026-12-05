package notification

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	textmagic "github.com/textmagic/textmagic-rest-go-v2/v3"
)

// TestTextMagicReceive accepts replies on the dedicated number and rejects sender substitution.
func TestTextMagicReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	const source, target = "+15551234567", "+15557654321"
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "textmagic", Credentials: map[string]string{
			"user_name": "fixture", "api_key": "key", "source": source, "dedicated_number_id": "123",
		},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "contact", Label: "Contact", Target: target, Receive: true}, now)
	message := textmagic.MessageIn{Id: 123, Sender: target, MessageTime: now, Text: "status"}
	message.SetReceiver("+15550001111")
	require.NoError(t, d.dispatchTextMagic(ctx, message))
	assert.Empty(t, *got)
	message.SetReceiver(source)
	require.NoError(t, d.dispatchTextMagic(ctx, message))
	require.NoError(t, d.dispatchTextMagic(ctx, message))
	require.Len(t, *got, 1)
	assert.Equal(t, "123", (*got)[0].MessageID)

	previewNumber, sent := source, 0
	hc := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		user, password, ok := req.BasicAuth()
		require.True(t, ok)
		assert.Equal(t, "fixture", user)
		assert.Equal(t, "key", password)
		switch req.URL.Path {
		case "/api/v2/messages/preview":
			assert.Equal(t, target, req.URL.Query().Get("phones"))
			assert.Equal(t, source, req.URL.Query().Get("from"))
			body := fmt.Sprintf(`{"messages":[{"id":0,"fromNumber":%q,"phone":%q,"text":"Ready","status":"resolved","contactId":null,"sessionId":null,"messageTime":%q,"avatar":null,"charset":null,"charsetLabel":null,"firstName":null,"lastName":null,"country":null,"partsCount":null}]}`, previewNumber, target, now.Format(time.RFC3339))
			response := telegramFixture(body)
			response.Header = http.Header{"Content-Type": {"application/json"}}
			return response, nil
		case "/api/v2/messages":
			sent++
			assert.Equal(t, http.MethodPost, req.Method)
			var body map[string]string
			require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
			assert.Equal(t, map[string]string{"phones": target, "from": source, "text": "Ready"}, body)
			response := telegramFixture(`{"id":5,"href":"/api/v2/messages/5","type":"message","sessionId":null,"bulkId":null,"messageId":5,"scheduleId":null,"chatId":null}`)
			response.Header = http.Header{"Content-Type": {"application/json"}}
			return response, nil
		default:
			t.Fatalf("unexpected Textmagic path %s", req.URL.Path)
			return nil, nil
		}
	})}
	previewNumber = "+15550001111"
	require.ErrorContains(t, sendTextMagic(ctx, hc, d.cfg.Credentials, target, "Ready"), "substitute")
	assert.Zero(t, sent)
	previewNumber = source
	require.NoError(t, sendTextMagic(ctx, hc, d.cfg.Credentials, target, "Ready"))
	assert.Equal(t, 1, sent)
}

// TestXDMReceive validates direct and group routing and the v2 conversation reply.
func TestXDMReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "twitter", Credentials: map[string]string{
			"consumer_key": "fixture", "consumer_secret": "secret", "access_token": "user", "access_token_secret": "token-secret",
		},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "contact", Label: "Contact", Target: "000456", Receive: true}, now)
	d.cfg.Endpoints = append(d.cfg.Endpoints, Endpoint{ID: "group", Label: "Group", Target: "group:987", Receive: true, AllowedSenders: []string{"456"}})
	require.NoError(t, d.cfg.Validate())
	for original := range d.subscribers {
		group := *original
		group.endpoint = "group"
		d.subscribers[&group] = struct{}{}
		break
	}
	paths := []string{}
	transport := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "api.x.com", req.URL.Host)
		assert.True(t, strings.HasPrefix(req.Header.Get("Authorization"), "OAuth "))
		paths = append(paths, req.URL.Path)
		if req.Method == http.MethodGet {
			assert.Equal(t, "MessageCreate", req.URL.Query().Get("event_types"))
			body := fmt.Sprintf(`{"data":[
				{"event_type":"MessageCreate","id":"19","sender_id":"123","dm_conversation_id":"123-456","text":"self","created_at":%[1]q},
				{"event_type":"MessageCreate","id":"18","sender_id":"999","dm_conversation_id":"987","text":"stranger","created_at":%[1]q},
				{"event_type":"MessageCreate","id":"17","sender_id":"456","dm_conversation_id":"987","text":"group","created_at":%[1]q},
				{"event_type":"MessageCreate","id":"16","sender_id":"456","dm_conversation_id":"123-456","text":"direct","created_at":%[1]q}
			],"meta":{"result_count":4}}`, now.Format(time.RFC3339Nano))
			return telegramFixture(body), nil
		}
		var body map[string]string
		require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
		assert.Equal(t, "Ready", body["text"])
		return telegramFixture(`{"data":{"dm_event_id":"20","dm_conversation_id":"123-456"}}`), nil
	})}
	client := xDMClient(ctx, transport, d.cfg.Credentials)
	mark, overflow, err := d.pollXDM(ctx, client, "123", now.Add(-time.Second))
	require.NoError(t, err)
	assert.Equal(t, now, mark)
	assert.False(t, overflow)
	_, _, err = d.pollXDM(ctx, client, "123", mark)
	require.NoError(t, err)
	require.Len(t, *got, 2)
	assert.Equal(t, "group", (*got)[0].EndpointID)
	assert.Equal(t, "contact", (*got)[1].EndpointID)

	send, err := newProviderSend(ctx, transport, "twitter", d.cfg.Credentials, "000456")
	require.NoError(t, err)
	require.NoError(t, send(ctx, "", "Ready"))
	require.NoError(t, sendXDM(ctx, client, "123-456", false, "Ready"))
	assert.Equal(t, []string{"/2/dm_events", "/2/dm_events", "/2/dm_conversations/with/456/messages", "/2/dm_conversations/123-456/messages"}, paths)
}

// TestTeamsReceive requires a connector JWT and replies to the original Teams activity.
func TestTeamsReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	const app = "010081b0-3c4a-4297-96bb-76f180318ef4"
	const tenant = "08eeac20-ab8f-4fdd-a56c-763a9a6da6a2"
	const sender = "af4bb7dd-3ad3-4761-91aa-33fa17911012"
	const connector = "https://smba.trafficmanager.net/amer/"
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "msteams", Credentials: map[string]string{
			"app_id": app, "app_secret": "secret", "tenant_id": tenant, "service_url": connector,
		},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "channel", Label: "Channel", Target: "19:abc@thread.tacv2", Receive: true, AllowedSenders: []string{sender}}, now)
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, teamsClaims{
		RegisteredClaims: jwt.RegisteredClaims{Issuer: teamsIssuer, Audience: jwt.ClaimStrings{app},
			NotBefore: jwt.NewNumericDate(now.Add(-time.Minute)), ExpiresAt: jwt.NewNumericDate(now.Add(time.Hour))},
		ServiceURL: connector,
	}).SignedString(key)
	require.NoError(t, err)
	getKey := func(*jwt.Token) (any, error) { return &key.PublicKey, nil }
	require.NoError(t, verifyTeamsJWT(token, app, connector, getKey))
	require.ErrorIs(t, verifyTeamsJWT(token, sender, connector, getKey), errCallbackSignature)
	require.ErrorIs(t, verifyTeamsJWT(token, app, "https://smba.trafficmanager.net/emea/", getKey), errCallbackSignature)

	body := fmt.Sprintf(`{"id":"1729","type":"message","serviceUrl":%q,"timestamp":%q,"channelId":"msteams","text":"status",
		"from":{"id":"29:account","aadObjectId":%q},"recipient":{"id":%q},
		"conversation":{"id":"19:abc@thread.tacv2;messageid=2718","conversationType":"channel","tenantId":%q}}`,
		connector, now.Format(time.RFC3339Nano), sender, "28:"+app, tenant)
	req := httptest.NewRequest(http.MethodPost, CallbackPath+d.ID().String(), strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res := httptest.NewRecorder()
	d.ServeCallback(res, req)
	assert.Equal(t, http.StatusUnauthorized, res.Code)

	var activity teamsActivity
	require.NoError(t, json.Unmarshal([]byte(body), &activity))
	require.NoError(t, d.dispatchTeams(ctx, activity))
	assert.Empty(t, *got)
	require.NoError(t, json.Unmarshal([]byte(fmt.Sprintf(`[{"type":"mention","mentioned":{"id":%q}}]`, "28:"+app)), &activity.Entities))
	activity.ChannelData.Tenant.ID = sender
	require.NoError(t, d.dispatchTeams(ctx, activity))
	assert.Empty(t, *got)
	activity.ChannelData.Tenant.ID = tenant
	require.NoError(t, d.dispatchTeams(ctx, activity))
	require.NoError(t, d.dispatchTeams(ctx, activity))
	require.Len(t, *got, 1)
	assert.Equal(t, "1729", (*got)[0].MessageID)

	hc := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host == "login.microsoftonline.com" {
			assert.Equal(t, "/"+tenant+"/oauth2/v2.0/token", req.URL.Path)
			require.NoError(t, req.ParseForm())
			assert.Equal(t, teamsIssuer+"/.default", req.Form.Get("scope"))
			response := telegramFixture(`{"access_token":"fixture","token_type":"Bearer","expires_in":3600}`)
			response.Header = http.Header{"Content-Type": {"application/json"}}
			return response, nil
		}
		assert.Equal(t, "smba.trafficmanager.net", req.URL.Host)
		assert.Equal(t, "/amer/v3/conversations/19:abc@thread.tacv2;messageid=2718/activities/1729", req.URL.Path)
		assert.Equal(t, "Bearer fixture", req.Header.Get("Authorization"))
		var payload map[string]string
		require.NoError(t, json.NewDecoder(req.Body).Decode(&payload))
		assert.Equal(t, map[string]string{"type": "message", "textFormat": "plain", "text": "Ready", "replyToId": "1729"}, payload)
		return telegramFixture(`{"id":"reply"}`), nil
	})}
	require.NoError(t, sendTeamsActivity(ctx, hc, d.cfg.Credentials, activity.Conversation.ID, activity.ID, "Ready"))
}

// TestRedditModmailReceive matches the community and participant and uses a public thread reply.
func TestRedditModmailReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "reddit", Credentials: map[string]string{
			"client_id": "fixture", "client_secret": "secret", "modmail_refresh_token": "token",
		},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "user", Label: "User", Target: "modmail:Community/User", Receive: true}, now)
	conversation := fmt.Sprintf(`{"id":"a1","owner":{"displayName":"Community","id":"t5_a","type":"subreddit"},
		"participant":{},"isRepliable":true,"lastUserUpdate":%q,"lastUnread":null,"subject":"Status",
		"objIds":[{"id":"m1","key":"messages"},{"id":"m2","key":"messages"}]}`, now.Format(time.RFC3339Nano))
	peer := "t2_zz"
	replies := 0
	hc := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		assert.Equal(t, "oauth.reddit.com", req.URL.Host)
		assert.Equal(t, "Karakuri:notifications:1.0", req.Header.Get("User-Agent"))
		switch {
		case req.Method == http.MethodPost:
			replies++
			assert.Equal(t, "/api/mod/conversations/a1", req.URL.Path)
			require.NoError(t, req.ParseForm())
			assert.Equal(t, "false", req.Form.Get("isInternal"))
			assert.Equal(t, "true", req.Form.Get("isAuthorHidden"))
			assert.Equal(t, "Ready", req.Form.Get("body"))
			return telegramFixture(`{"conversation":` + conversation + `}`), nil
		case req.URL.Path == "/api/mod/conversations":
			assert.Equal(t, "community", req.URL.Query().Get("entity"))
			assert.Equal(t, "user", req.URL.Query().Get("sort"))
			return telegramFixture(`{"conversations":{"a1":` + conversation + `}}`), nil
		default:
			assert.Equal(t, "/api/mod/conversations/a1", req.URL.Path)
			assert.Equal(t, "false", req.URL.Query().Get("markRead"))
			body := fmt.Sprintf(`{"conversation":%s,"user":{"name":"User","id":%q},"messages":{
				"m1":{"id":"m1","author":{"name":"User","id":1295},"date":%[3]q,"bodyMarkdown":"status"},
				"m2":{"id":"m2","author":{"name":"User","id":1295},"date":%[3]q,"isInternal":true,"bodyMarkdown":"private"}
			}}`, conversation, peer, now.Format(time.RFC3339Nano))
			return telegramFixture(body), nil
		}
	})}
	mark, overflow, err := d.pollRedditModmail(ctx, hc, "moderator", now.Add(-time.Second))
	require.NoError(t, err)
	assert.Equal(t, now, mark)
	assert.False(t, overflow)
	_, _, err = d.pollRedditModmail(ctx, hc, "moderator", mark)
	require.NoError(t, err)
	require.Len(t, *got, 1)
	assert.Equal(t, "Status", (*got)[0].Subject)
	thread, err := getRedditModmail(ctx, hc, "a1")
	require.NoError(t, err)
	origin := thread.Conversation
	origin.Participant = thread.participant()
	require.NoError(t, replyRedditModmail(ctx, hc, origin, "Ready"))
	assert.Equal(t, 1, replies)
	peer = "t2_other"
	require.ErrorContains(t, replyRedditModmail(ctx, hc, origin, "Ready"), "conversation changed")
	assert.Equal(t, 1, replies)
}
