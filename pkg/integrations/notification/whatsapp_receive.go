package notification

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/wapikit/wapi.go/manager"
	wapi "github.com/wapikit/wapi.go/pkg/client"
	"github.com/wapikit/wapi.go/pkg/components"
)

const whatsAppGraphVersion = "v26.0"

var (
	metaNumericID     = regexp.MustCompile(`^[1-9][0-9]{0,31}$`)
	whatsAppScopedID  = regexp.MustCompile(`^[A-Z]{2}\.(ENT\.)?[A-Za-z0-9]{1,128}$`)
	whatsAppMessageID = regexp.MustCompile(`^wamid\.[A-Za-z0-9_+/=-]{1,512}$`)
	metaChallenge     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
)

// whatsAppMessage is the text message data bound to a business phone number.
type whatsAppMessage struct {
	From         string `json:"from"`
	UserID       string `json:"from_user_id"`
	ParentUserID string `json:"from_parent_user_id"`
	GroupID      string `json:"group_id"`
	ID           string `json:"id"`
	Timestamp    string `json:"timestamp"`
	Type         string `json:"type"`
	Text         struct {
		Body string `json:"body"`
	} `json:"text"`
}

// whatsappRecipient normalizes the international number or retains an exact scoped ID.
func whatsappRecipient(raw string) string {
	if whatsAppScopedID.MatchString(raw) {
		return raw
	}
	digits := strings.TrimPrefix(raw, "+")
	if e164.MatchString("+" + digits) {
		return digits
	}
	return ""
}

// verifyWhatsAppCallback answers Meta's challenge only with the saved verify token.
func (d *Driver) verifyWhatsAppCallback(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	token, challenge := values.Get("hub.verify_token"), values.Get("hub.challenge")
	if len(values["hub.mode"]) != 1 || len(values["hub.verify_token"]) != 1 || len(values["hub.challenge"]) != 1 ||
		values.Get("hub.mode") != "subscribe" || !metaChallenge.MatchString(challenge) ||
		subtle.ConstantTimeCompare([]byte(token), []byte(d.cfg.Credentials["verify_token"])) != 1 {
		http.Error(w, "invalid webhook verification", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(challenge))
}

// receiveWhatsAppCallback authenticates the body and matches both business account and phone number.
func (d *Driver) receiveWhatsAppCallback(ctx context.Context, body []byte, signature string) error {
	if manager.VerifyWebhookSignature(d.cfg.Credentials["app_secret"], body, signature) != nil {
		return errCallbackSignature
	}
	var delivery struct {
		Object  string `json:"object"`
		Entries []struct {
			ID      string `json:"id"`
			Changes []struct {
				Field string `json:"field"`
				Value struct {
					Product  string `json:"messaging_product"`
					Metadata struct {
						PhoneNumberID string `json:"phone_number_id"`
					} `json:"metadata"`
					Messages []whatsAppMessage `json:"messages"`
				} `json:"value"`
			} `json:"changes"`
		} `json:"entry"`
	}
	if json.Unmarshal(body, &delivery) != nil || delivery.Object != "whatsapp_business_account" {
		return errCallbackPayload
	}
	for _, entry := range delivery.Entries {
		if entry.ID != d.cfg.Credentials["business_account_id"] {
			continue
		}
		for _, change := range entry.Changes {
			if change.Field != "messages" || change.Value.Product != "whatsapp" ||
				change.Value.Metadata.PhoneNumberID != d.cfg.Credentials["phone_number_id"] {
				continue
			}
			for _, message := range change.Value.Messages {
				if err := d.dispatchWhatsApp(ctx, message); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// dispatchWhatsApp admits one direct text event using an exact approved sender identity.
func (d *Driver) dispatchWhatsApp(ctx context.Context, m whatsAppMessage) error {
	sec, err := strconv.ParseInt(m.Timestamp, 10, 64)
	if err != nil || sec <= 0 || m.Type != "text" || m.GroupID != "" ||
		m.Text.Body == "" || !whatsAppMessageID.MatchString(m.ID) {
		return nil
	}
	sentAt := time.Unix(sec, 0).UTC()
	for _, raw := range []string{m.UserID, m.ParentUserID, m.From} {
		sender := whatsappRecipient(raw)
		if sender == "" {
			continue
		}
		for _, e := range d.cfg.Endpoints {
			if !e.Receive || whatsappRecipient(e.Target) != sender {
				continue
			}
			origin := &Origin{driver: d, expiresAt: sentAt.Add(24 * time.Hour), reply: func(ctx context.Context, subject, text string) error {
				return sendWhatsApp(privateClient(ctx), d.cfg.Credentials, sender, m.ID, oneBody(subject, text))
			}}
			return d.dispatchBotMessage(ctx, BotMessage{Text: m.Text.Body, Provider: "whatsapp", ConnectionID: d.ID().String(),
				EndpointID: e.ID, MessageID: m.ID, SentAt: sentAt, ConversationType: "direct"}, origin,
				d.cfg.Credentials["phone_number_id"]+":"+m.ID)
		}
	}
	return nil
}

// sendWhatsApp sends a text message via the saved Cloud API business phone number.
func sendWhatsApp(hc *http.Client, credentials map[string]string, recipient, replyID, text string) error {
	if recipient == "" || !metaNumericID.MatchString(credentials["phone_number_id"]) {
		return fmt.Errorf("invalid WhatsApp business number or recipient")
	}
	message, err := components.NewTextMessage(components.TextMessageConfigs{Text: text})
	if err != nil {
		return err
	}
	target := manager.NewPhoneTarget(recipient)
	if whatsAppScopedID.MatchString(recipient) {
		target = manager.NewBSUIDTarget(recipient)
	}
	client := wapi.New(&wapi.ClientConfig{
		ApiAccessToken: credentials["access_token"], ApiVersion: whatsAppGraphVersion, HTTPClient: hc,
	})
	messages := client.NewMessagingClient(credentials["phone_number_id"]).Message
	var reply *manager.MessageSendResponse
	if replyID != "" {
		reply, err = messages.ReplyToTarget(message, target, replyID)
	} else {
		reply, err = messages.SendToTarget(message, target)
	}
	if err != nil {
		return err
	}
	if reply == nil || len(reply.Messages) != 1 || reply.Messages[0].ID == "" {
		return fmt.Errorf("WhatsApp did not accept the message")
	}
	return nil
}
