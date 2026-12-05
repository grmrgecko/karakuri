package notification

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	eml "github.com/emersion/go-message/mail"
)

const maxInboundMIME = 512 << 10

// readEmailMIME extracts one plain-text message without fetching attachments.
func readEmailMIME(raw []byte) (inboundEmail, []string, error) {
	var event inboundEmail
	if len(raw) == 0 || len(raw) > maxInboundMIME {
		return event, nil, errCallbackPayload
	}
	reader, err := eml.CreateReader(bytes.NewReader(raw))
	if err != nil {
		return event, nil, errCallbackPayload
	}
	defer reader.Close()
	for _, key := range []string{"From", "To", "Reply-To", "Message-ID", "Subject", "Content-Type", "Content-Transfer-Encoding"} {
		headers := reader.Header.FieldsByKey(key)
		if headers.Next() && headers.Next() {
			return event, nil, errCallbackPayload
		}
	}
	from, err := reader.Header.AddressList("From")
	if err != nil || len(from) != 1 {
		return event, nil, errCallbackPayload
	}
	event.Sender = from[0].Address
	if reader.Header.Has("Reply-To") {
		reply, err := reader.Header.AddressList("Reply-To")
		if err != nil || len(reply) != 1 {
			return event, nil, errCallbackPayload
		}
		event.ReplyTo = reply[0].Address
	}
	id, err := reader.Header.MessageID()
	if err != nil || id == "" {
		return event, nil, errCallbackPayload
	}
	event.MessageID = "<" + id + ">"
	event.Subject, _ = reader.Header.Subject()
	for _, key := range []string{"Auto-Submitted", "Precedence", "List-ID"} {
		fields := reader.Header.FieldsByKey(key)
		for fields.Next() {
			value := strings.ToLower(strings.TrimSpace(fields.Value()))
			if value != "" && (key != "Auto-Submitted" || value != "no") {
				event.Automated = true
			}
		}
	}
	to, _ := reader.Header.AddressList("To")
	recipients := make([]string, 0, len(to))
	for _, address := range to {
		recipients = append(recipients, canonicalMailbox(address.Address))
	}
	for i := 0; i < 32; i++ {
		part, err := reader.NextPart()
		if err != nil {
			return event, recipients, errCallbackPayload
		}
		header, ok := part.Header.(*eml.InlineHeader)
		if !ok {
			continue
		}
		kind, _, err := header.ContentType()
		if err != nil || kind != "text/plain" {
			continue
		}
		text, err := io.ReadAll(io.LimitReader(part.Body, (64<<10)+1))
		if err != nil || len(text) > 64<<10 {
			return event, recipients, errCallbackPayload
		}
		if strings.TrimSpace(string(text)) != "" {
			event.Text = string(text)
			return event, recipients, nil
		}
	}
	return event, recipients, errCallbackPayload
}

// dispatchSESEmail accepts messages authenticated by the receipt rule and exact envelope recipient.
func (d *Driver) dispatchSESEmail(ctx context.Context, content string) error {
	type verdict struct{ Status string }
	var notification struct {
		Type    string `json:"notificationType"`
		Content string `json:"content"`
		Mail    struct {
			Timestamp time.Time `json:"timestamp"`
		} `json:"mail"`
		Receipt struct {
			Recipients   []string
			DMARCVerdict verdict
			SpamVerdict  verdict
			VirusVerdict verdict
		} `json:"receipt"`
	}
	if json.Unmarshal([]byte(content), &notification) != nil || notification.Type != "Received" {
		return errCallbackPayload
	}
	if notification.Receipt.DMARCVerdict.Status != "PASS" || notification.Receipt.SpamVerdict.Status != "PASS" ||
		notification.Receipt.VirusVerdict.Status != "PASS" {
		return nil
	}
	inbox := canonicalMailbox(d.cfg.Credentials["sender_address"])
	receives := false
	for _, address := range notification.Receipt.Recipients {
		if canonicalMailbox(address) == inbox {
			receives = true
			break
		}
	}
	if !receives {
		return nil
	}
	raw, err := base64.StdEncoding.DecodeString(notification.Content)
	if err != nil {
		return fmt.Errorf("%w: SES receipt rule must use Base64 message encoding", errCallbackPayload)
	}
	event, _, err := readEmailMIME(raw)
	if err != nil {
		return err
	}
	event.Recipient, event.ReceivedAt = inbox, notification.Mail.Timestamp
	return d.dispatchEmail(ctx, event)
}
