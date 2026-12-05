package notification

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"time"

	viber "github.com/go-microbot/viber/models"
)

var viberUserID = regexp.MustCompile(`^[A-Za-z0-9+/_=-]{1,128}$`)

// receiveViberCallback verifies the bot token signature and dispatches direct text.
func (d *Driver) receiveViberCallback(ctx context.Context, body []byte, signature string) error {
	if !verifyHexCallbackMAC(d.cfg.Credentials["app_key"], body, signature) {
		return errCallbackSignature
	}
	var event viber.CallbackEvent
	if err := json.Unmarshal(body, &event); err != nil || event.Event == "" {
		return errCallbackPayload
	}
	if event.Event != viber.EventTypeMessage || event.Sender == nil || event.Message == nil ||
		event.Message.Type != viber.MessageTypeText || event.Message.Text == "" ||
		event.Timestamp <= 0 || event.MessageToken <= 0 {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != event.Sender.ID {
			continue
		}
		id := strconv.FormatInt(event.MessageToken, 10)
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return newViberHTTPNotifier(privateClient(ctx), d.cfg.Credentials, endpoint.Target)(ctx, subject, text)
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: event.Message.Text, Provider: "viber",
			ConnectionID: d.ID().String(), EndpointID: endpoint.ID, MessageID: id,
			SentAt: time.UnixMilli(event.Timestamp).UTC(), ConversationType: "direct"}, origin, id)
	}
	return nil
}
