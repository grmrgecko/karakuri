package notification

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/grmrgecko/karakuri/pkg/integrations"
	"github.com/open-dingtalk/dingtalk-stream-sdk-go/chatbot"
	ding "github.com/open-dingtalk/dingtalk-stream-sdk-go/payload"
)

var (
	dingTalkID        = regexp.MustCompile(`^[A-Za-z0-9_+/=-]{1,200}$`)
	dingTalkConsumers sync.Map
)

// dingTalkTarget validates the app recipient without changing existing robot tokens.
func dingTalkTarget(target string) (kind, id string, valid bool) {
	kind, id, found := strings.Cut(target, ":")
	return kind, id, found && ((kind == "user" && chatServiceID.MatchString(id)) ||
		(kind == "group" && dingTalkID.MatchString(id)))
}

// receiveDingTalk opens and maintains a single authenticated stream per app.
func (d *Driver) receiveDingTalk(ctx context.Context) {
	app := d.cfg.Credentials["app_id"]
	for {
		if _, taken := dingTalkConsumers.LoadOrStore(app, d); !taken {
			break
		}
		d.receiveStatus(ctx, integrations.StateError, "Another notification connection is receiving for this DingTalk app")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
	defer dingTalkConsumers.CompareAndDelete(app, d)
	hc := privateClient(ctx)
	for ctx.Err() == nil {
		connectCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		address, err := dingTalkStreamURL(connectCtx, hc, d.cfg.Credentials)
		if err == nil {
			var socket *websocket.Conn
			socket, _, err = websocket.DefaultDialer.DialContext(connectCtx, address, nil)
			cancel()
			if err == nil {
				d.receiveStatus(ctx, integrations.StateConnected, "")
				_ = d.listenDingTalk(ctx, socket)
			}
		} else {
			cancel()
		}
		d.receiveStatus(ctx, integrations.StateError, "Could not maintain the DingTalk event connection")
		if !waitNotification(ctx, 5*time.Second) {
			return
		}
	}
}

// dingTalkStreamURL opens the app's gateway and accepts only a TLS DingTalk endpoint.
func dingTalkStreamURL(ctx context.Context, hc *http.Client, credentials map[string]string) (string, error) {
	entry := &ding.SubscriptionModel{Type: "CALLBACK", Topic: ding.BotMessageCallbackTopic}
	req, err := jsonRequest(ctx, http.MethodPost, "https://api.dingtalk.com/v1.0/gateway/connections/open",
		ding.ConnectionEndpointRequest{ClientId: credentials["app_id"], ClientSecret: credentials["app_secret"],
			Subscriptions: []*ding.SubscriptionModel{entry}, UserAgent: "Karakuri"})
	if err != nil {
		return "", err
	}
	var response ding.ConnectionEndpointResponse
	if err := chatJSON(hc, req, &response); err != nil {
		return "", err
	}
	endpoint, err := url.Parse(response.Endpoint)
	if err != nil || endpoint.Scheme != "wss" || !strings.HasSuffix(endpoint.Hostname(), ".dingtalk.com") ||
		endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" ||
		(endpoint.Port() != "" && endpoint.Port() != "443") || !dingTalkID.MatchString(response.Ticket) {
		return "", fmt.Errorf("DingTalk returned an invalid stream endpoint")
	}
	endpoint.RawQuery = url.Values{"ticket": {response.Ticket}}.Encode()
	return endpoint.String(), nil
}

// listenDingTalk reads bounded stream frames and acknowledges each delivery.
func (d *Driver) listenDingTalk(ctx context.Context, socket *websocket.Conn) error {
	defer socket.Close()
	stop := context.AfterFunc(ctx, func() { _ = socket.Close() })
	defer stop()
	socket.SetReadLimit(1 << 20)
	for ctx.Err() == nil {
		_ = socket.SetReadDeadline(time.Now().Add(2 * time.Minute))
		kind, raw, err := socket.ReadMessage()
		if err != nil {
			return err
		}
		if kind != websocket.TextMessage {
			continue
		}
		frame, err := ding.DecodeDataFrame(raw)
		if err != nil || frame == nil {
			continue
		}
		reply := ding.NewDataFrameAckPong(frame.GetMessageId())
		switch {
		case frame.Type == "SYSTEM" && frame.GetTopic() == "disconnect":
			return nil
		case frame.Type == "SYSTEM" && frame.GetTopic() == "ping":
			reply.Data = frame.Data
		case frame.Type == "CALLBACK" && frame.GetTopic() == ding.BotMessageCallbackTopic:
			if err := d.dispatchDingTalk(ctx, []byte(frame.Data)); err != nil {
				d.receiveStatus(ctx, integrations.StateError, "Could not record the DingTalk message")
				reply.Code, reply.Message = http.StatusInternalServerError, "could not process message"
			} else {
				d.receiveStatus(ctx, integrations.StateConnected, "")
			}
		default:
			continue
		}
		_ = socket.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := socket.WriteJSON(reply); err != nil {
			return err
		}
	}
	return ctx.Err()
}

// dispatchDingTalk binds text and the session reply capability to the approved app conversation.
func (d *Driver) dispatchDingTalk(ctx context.Context, body []byte) error {
	var delivery struct {
		chatbot.BotCallbackDataModel
		RobotCode string `json:"robotCode"`
	}
	if json.Unmarshal(body, &delivery) != nil {
		return errCallbackPayload
	}
	event := delivery.BotCallbackDataModel
	if delivery.RobotCode != d.cfg.Credentials["app_id"] || event.ChatbotCorpId != d.cfg.Credentials["corp_id"] ||
		event.SenderCorpId != event.ChatbotCorpId || event.SenderId == "" || event.SenderId == event.ChatbotUserId ||
		!chatServiceID.MatchString(event.SenderStaffId) || !dingTalkID.MatchString(event.MsgId) ||
		event.CreateAt <= 0 || event.Msgtype != "text" || strings.TrimSpace(event.Text.Content) == "" {
		return nil
	}
	kind, target := "direct", "user:"+event.SenderStaffId
	switch event.ConversationType {
	case "1":
	case "2":
		if !event.IsInAtList || !dingTalkID.MatchString(event.ConversationId) {
			return nil
		}
		kind, target = "group", "group:"+event.ConversationId
	default:
		return nil
	}
	replyURL, err := url.Parse(event.SessionWebhook)
	if err != nil || replyURL.Scheme != "https" || replyURL.Host != "oapi.dingtalk.com" ||
		replyURL.EscapedPath() != "/robot/sendBySession" || replyURL.User != nil || replyURL.Fragment != "" {
		return nil
	}
	query, err := url.ParseQuery(replyURL.RawQuery)
	if err != nil || len(query) != 1 || len(query["session"]) != 1 || !dingTalkID.MatchString(query.Get("session")) ||
		event.SessionWebhookExpiredTime <= event.CreateAt {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != target ||
			(kind == "group" && !slices.Contains(endpoint.AllowedSenders, event.SenderStaffId)) {
			continue
		}
		origin := &Origin{driver: d, expiresAt: time.UnixMilli(event.SessionWebhookExpiredTime),
			reply: func(ctx context.Context, subject, text string) error {
				return replyDingTalk(ctx, privateClient(ctx), replyURL.String(), oneBody(subject, text))
			}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: event.Text.Content, Provider: "dingding", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: event.MsgId, SentAt: time.UnixMilli(event.CreateAt).UTC(),
			ConversationType: kind}, origin, event.ChatbotCorpId+":"+event.MsgId)
	}
	return nil
}

// replyDingTalk sends a response using the original message's validated session token.
func replyDingTalk(ctx context.Context, hc *http.Client, address, text string) error {
	req, err := jsonRequest(ctx, http.MethodPost, address, map[string]any{
		"msgtype": "text", "text": map[string]string{"content": text},
	})
	if err != nil {
		return err
	}
	var response struct {
		Code *int `json:"errcode"`
	}
	if err := chatJSON(hc, req, &response); err != nil {
		return err
	}
	if response.Code == nil || *response.Code != 0 {
		return fmt.Errorf("DingTalk did not accept the session reply")
	}
	return nil
}

// sendDingTalkApp sends proactive text using the saved app and destination.
func sendDingTalkApp(ctx context.Context, hc *http.Client, credentials map[string]string, target, text string) error {
	kind, id, ok := dingTalkTarget(target)
	if !ok {
		return fmt.Errorf("invalid DingTalk app recipient")
	}
	req, err := jsonRequest(ctx, http.MethodPost, "https://api.dingtalk.com/v1.0/oauth2/accessToken",
		map[string]string{"appKey": credentials["app_id"], "appSecret": credentials["app_secret"]})
	if err != nil {
		return err
	}
	var token struct {
		AccessToken string `json:"accessToken"`
	}
	if err := chatJSON(hc, req, &token); err != nil {
		return err
	}
	if token.AccessToken == "" {
		return fmt.Errorf("DingTalk did not issue an app token")
	}
	content, err := json.Marshal(map[string]string{"content": text})
	if err != nil {
		return err
	}
	body := map[string]any{"robotCode": credentials["app_id"], "msgKey": "sampleText", "msgParam": string(content)}
	address := "https://api.dingtalk.com/v1.0/robot/groupMessages/send"
	if kind == "user" {
		body["userIds"] = []string{id}
		address = "https://api.dingtalk.com/v1.0/robot/oToMessages/batchSend"
	} else {
		body["openConversationId"] = id
	}
	req, err = jsonRequest(ctx, http.MethodPost, address, body)
	if err != nil {
		return err
	}
	req.Header.Set("x-acs-dingtalk-access-token", token.AccessToken)
	var response struct {
		QueryKey string   `json:"processQueryKey"`
		Invalid  []string `json:"invalidStaffIdList"`
		Limited  []string `json:"flowControlledStaffIdList"`
	}
	if err := chatJSON(hc, req, &response); err != nil {
		return err
	}
	if response.QueryKey == "" || len(response.Invalid) != 0 || len(response.Limited) != 0 {
		return fmt.Errorf("DingTalk did not accept the app message")
	}
	return nil
}
