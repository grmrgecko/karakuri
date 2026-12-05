package notification

import (
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/line/line-bot-sdk-go/linebot"
)

var (
	lineConversationID = regexp.MustCompile(`^[UCR][0-9a-fA-F]{32}$`)
	lineUserID         = regexp.MustCompile(`^U[0-9a-fA-F]{32}$`)
)

// lineMessageEvent contains the callback fields needed to admit text and reply.
type lineMessageEvent struct {
	Type       string `json:"type"`
	Mode       string `json:"mode"`
	EventID    string `json:"webhookEventId"`
	ReplyToken string `json:"replyToken"`
	Timestamp  int64  `json:"timestamp"`
	Source     struct {
		Type    string `json:"type"`
		UserID  string `json:"userId"`
		GroupID string `json:"groupId"`
		RoomID  string `json:"roomId"`
	} `json:"source"`
	Message struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"message"`
}

// receiveLINECallback authenticates raw JSON and binds it to the token's bot.
func (d *Driver) receiveLINECallback(ctx context.Context, hc *http.Client, body []byte, signature string, received time.Time) error {
	mac, err := base64.StdEncoding.DecodeString(signature)
	if err != nil || !hmac.Equal(mac, chatCallbackMAC(d.cfg.Credentials["channel_secret"], body)) {
		return errCallbackSignature
	}
	var delivery struct {
		Destination string             `json:"destination"`
		Events      []lineMessageEvent `json:"events"`
	}
	if json.Unmarshal(body, &delivery) != nil || !lineUserID.MatchString(delivery.Destination) {
		return errCallbackPayload
	}
	bot, err := d.lineBotIdentity(ctx, hc)
	if err != nil {
		return err
	}
	if delivery.Destination != bot {
		return errCallbackSignature
	}
	for _, evt := range delivery.Events {
		if err := d.dispatchLINE(ctx, bot, evt, received); err != nil {
			return err
		}
	}
	return nil
}

// lineBotIdentity caches the bot user ID for the immutable channel token.
func (d *Driver) lineBotIdentity(ctx context.Context, hc *http.Client) (string, error) {
	d.mu.Lock()
	account := d.lineAccount
	d.mu.Unlock()
	if account != "" {
		return account, nil
	}
	client, err := d.lineClient(hc)
	if err != nil {
		return "", err
	}
	info, err := client.GetBotInfo().WithContext(ctx).Do()
	if err != nil {
		return "", err
	}
	if info == nil || !lineUserID.MatchString(info.UserID) {
		return "", fmt.Errorf("LINE did not identify the configured bot")
	}
	d.mu.Lock()
	d.lineAccount = info.UserID
	d.mu.Unlock()
	return info.UserID, nil
}

// lineClient uses the provider SDK with the configured channel credentials.
func (d *Driver) lineClient(hc *http.Client) (*linebot.Client, error) {
	return linebot.New(d.cfg.Credentials["channel_secret"], d.cfg.Credentials["channel_access_token"], linebot.WithHTTPClient(hc))
}

// dispatchLINE matches the approved conversation and sender before dispatch.
func (d *Driver) dispatchLINE(ctx context.Context, bot string, evt lineMessageEvent, received time.Time) error {
	user := evt.Source.UserID
	if evt.Type != "message" || evt.Mode != "active" || evt.Message.Type != "text" || evt.Message.Text == "" ||
		evt.EventID == "" || len(evt.EventID) > 128 || evt.Message.ID == "" || evt.Timestamp <= 0 ||
		evt.ReplyToken == "" || len(evt.ReplyToken) > 256 || !lineUserID.MatchString(user) || user == bot {
		return nil
	}
	kind, conversation := "group", ""
	switch evt.Source.Type {
	case "user":
		kind, conversation = "direct", user
	case "group":
		conversation = evt.Source.GroupID
	case "room":
		conversation = evt.Source.RoomID
	}
	for _, e := range d.cfg.Endpoints {
		if !e.Receive || e.Target != conversation {
			continue
		}
		if (kind != "direct" || len(e.AllowedSenders) != 0) && !slices.Contains(e.AllowedSenders, user) {
			continue
		}
		origin := &Origin{driver: d, expiresAt: received.Add(time.Minute), reply: func(ctx context.Context, subject, text string) error {
			return d.replyLINE(ctx, privateClient(ctx), evt.ReplyToken, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: evt.Message.Text, Provider: "line", ConnectionID: d.ID().String(),
			EndpointID: e.ID, MessageID: evt.Message.ID, SentAt: time.UnixMilli(evt.Timestamp).UTC(),
			ConversationType: kind}, origin, bot+":"+evt.EventID)
	}
	return nil
}

// replyLINE uses the provider-issued one-time token for the originating message.
func (d *Driver) replyLINE(ctx context.Context, hc *http.Client, token, text string) error {
	client, err := d.lineClient(hc)
	if err != nil {
		return err
	}
	_, err = client.ReplyMessage(token, linebot.NewTextMessage(text)).WithContext(ctx).Do()
	return err
}
