package notification

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/mail"
	"regexp"
	"strings"
	"time"
)

var emailMessageID = regexp.MustCompile(`^<[^<>()\s@]{1,240}@[^<>()\s@]{1,240}>$`)

// inboundEmail is the trusted delivery envelope and selected plain-text content.
type inboundEmail struct {
	ConnectionID string    `json:"connection_id"`
	Sender       string    `json:"sender"`
	Recipient    string    `json:"recipient"`
	ReplyTo      string    `json:"reply_to,omitempty"`
	MessageID    string    `json:"message_id"`
	ReceivedAt   time.Time `json:"received_at"`
	Subject      string    `json:"subject,omitempty"`
	Text         string    `json:"text"`
	Automated    bool      `json:"automated,omitempty"`
}

// canonicalMailbox parses a mailbox without folding its potentially case-sensitive local part.
func canonicalMailbox(value string) string {
	if len(value) > 512 || strings.ContainsAny(value, "\r\n\x00") {
		return ""
	}
	address, err := mail.ParseAddress(value)
	if err != nil {
		return ""
	}
	at := strings.LastIndexByte(address.Address, '@')
	if at < 1 {
		return ""
	}
	return address.Address[:at+1] + strings.ToLower(address.Address[at+1:])
}

// receiveEmailRelay verifies the trusted relay before decoding its verified envelope.
func (d *Driver) receiveEmailRelay(ctx context.Context, body []byte, signature string) error {
	secret := d.cfg.Credentials["receive_secret"]
	if secret == "" || !verifyHexCallbackMAC(secret, body, signature) {
		return errCallbackSignature
	}
	var event inboundEmail
	if json.Unmarshal(body, &event) != nil || event.ReceivedAt.IsZero() {
		return errCallbackPayload
	}
	if event.ConnectionID != d.ID().String() {
		return errCallbackSignature
	}
	return d.dispatchEmail(ctx, event)
}

// dispatchEmail accepts only verified mail addressed to the configured sending mailbox.
func (d *Driver) dispatchEmail(ctx context.Context, event inboundEmail) error {
	sender, inbox := canonicalMailbox(event.Sender), canonicalMailbox(d.cfg.Credentials["sender_address"])
	if event.Automated || sender == "" || inbox == "" || sender == inbox || canonicalMailbox(event.Recipient) != inbox ||
		(event.ReplyTo != "" && canonicalMailbox(event.ReplyTo) != sender) || !emailMessageID.MatchString(event.MessageID) ||
		strings.ContainsAny(event.MessageID, "\x00\r\n") || strings.TrimSpace(event.Text) == "" || len(event.Text) > 64<<10 ||
		len(event.Subject) > 4<<10 || strings.ContainsAny(event.Subject, "\x00\r\n") || event.ReceivedAt.IsZero() {
		return nil
	}
	if now := time.Now(); event.ReceivedAt.Before(now.Add(-24*time.Hour)) || event.ReceivedAt.After(now.Add(time.Minute)) {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || canonicalMailbox(endpoint.Target) != sender {
			continue
		}
		headers := map[string]string{
			"In-Reply-To": event.MessageID, "References": event.MessageID, "Auto-Submitted": "auto-replied",
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			send, err := newProviderSendWithHeaders(ctx, privateClient(ctx), d.cfg.Service, d.cfg.Credentials, sender, headers)
			if err != nil {
				return err
			}
			return send(ctx, subject, text)
		}}
		id := sha256.Sum256([]byte(sender + "\x00" + event.MessageID))
		return d.dispatchBotMessage(ctx, BotMessage{Text: event.Text, Subject: event.Subject, Provider: d.cfg.Service,
			ConnectionID: d.ID().String(), EndpointID: endpoint.ID, MessageID: hex.EncodeToString(id[:]),
			SentAt: event.ReceivedAt.UTC(), ConversationType: "email"}, origin, sender+":"+event.MessageID)
	}
	return nil
}
