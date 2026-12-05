package notification

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"time"
)

// bridgeDelivery is the signed event submitted by an HTTP notification peer.
type bridgeDelivery struct {
	ConnectionID string    `json:"connection_id"`
	EndpointID   string    `json:"endpoint_id"`
	SenderID     string    `json:"sender_id"`
	MessageID    string    `json:"message_id"`
	SentAt       time.Time `json:"sent_at"`
	Text         string    `json:"text"`
}

// receiveBridgeCallback binds the signed delivery to an approved endpoint and peer.
func (d *Driver) receiveBridgeCallback(ctx context.Context, body []byte, signature string) error {
	if !verifyHexCallbackMAC(d.cfg.Credentials["receive_secret"], body, signature) {
		return errCallbackSignature
	}
	var event bridgeDelivery
	if json.Unmarshal(body, &event) != nil || event.EndpointID == "" || event.Text == "" ||
		event.SentAt.IsZero() || !chatServiceID.MatchString(event.MessageID) || !chatServiceID.MatchString(event.SenderID) {
		return errCallbackPayload
	}
	if event.ConnectionID != d.ID().String() {
		return errCallbackSignature
	}
	if now := time.Now(); event.SentAt.Before(now.Add(-24*time.Hour)) || event.SentAt.After(now.Add(time.Minute)) {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.ID != event.EndpointID || !slices.Contains(endpoint.AllowedSenders, event.SenderID) {
			continue
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return sendHTTPReply(ctx, privateClient(ctx), d.cfg.Credentials, endpoint.Target, event, subject, text)
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: event.Text, Provider: "http",
			ConnectionID: d.ID().String(), EndpointID: endpoint.ID, MessageID: event.MessageID,
			SentAt: event.SentAt.UTC(), ConversationType: "direct"}, origin, endpoint.ID+":"+event.SenderID+":"+event.MessageID)
	}
	return nil
}

// sendHTTPReply attaches private correlation data to the configured HTTP reply destination.
func sendHTTPReply(ctx context.Context, hc *http.Client, credentials map[string]string, target string, event bridgeDelivery, subject, text string) error {
	return sendHTTPNotification(ctx, hc, credentials, target, map[string]string{
		"subject": subject, "message": text, "sender_id": event.SenderID, "reply_to": event.MessageID,
	})
}

// sendHTTPNotification delivers a notification to the saved HTTP endpoint.
func sendHTTPNotification(ctx context.Context, hc *http.Client, credentials map[string]string, target string, body map[string]string) error {
	var headers map[string]string
	if raw := credentials["headers_json"]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &headers); err != nil {
			return err
		}
	}
	method := credentials["method"]
	if method == "" {
		method = http.MethodPost
	}
	req, err := jsonRequest(ctx, method, target, body)
	if err != nil {
		return err
	}
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	return responseJSON(hc, req, nil)
}
