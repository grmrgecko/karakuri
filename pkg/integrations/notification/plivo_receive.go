package notification

import (
	"context"
	"crypto/subtle"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/grmrgecko/karakuri/pkg/integrations"
	"github.com/plivo/plivo-go/v7"
)

// servePlivoCallback verifies the signed URL and private delivery token.
func (d *Driver) servePlivoCallback(driverCtx context.Context, w http.ResponseWriter, r *http.Request, hc *http.Client) {
	callback := d.cfg.Credentials["receive_url"]
	if !strings.HasSuffix(callback, CallbackPath+d.ID().String()) {
		http.NotFound(w, r)
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	nonce := r.Header.Get("X-Plivo-Signature-V2-Nonce")
	signature := r.Header.Get("X-Plivo-Signature-V2")
	if err != nil || len(query) != 1 || len(query["token"]) != 1 ||
		subtle.ConstantTimeCompare([]byte(query.Get("token")), []byte(d.cfg.Credentials["receive_secret"])) != 1 ||
		!chatServiceID.MatchString(nonce) ||
		subtle.ConstantTimeCompare([]byte(signature), []byte(plivo.ComputeSignatureV2(d.cfg.Credentials["auth_token"], callback, nonce))) != 1 {
		http.Error(w, "invalid message signature", http.StatusForbidden)
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/x-www-form-urlencoded" {
		http.Error(w, "unsupported content type", http.StatusUnsupportedMediaType)
		return
	}
	select {
	case activeChatCallbacks <- struct{}{}:
		defer func() { <-activeChatCallbacks }()
	default:
		http.Error(w, "receiver busy", http.StatusServiceUnavailable)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid message callback", http.StatusBadRequest)
		return
	}
	for _, values := range r.PostForm {
		if len(values) != 1 {
			http.Error(w, "invalid message callback", http.StatusBadRequest)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	stop := context.AfterFunc(driverCtx, cancel)
	defer stop()
	if hc == nil {
		hc = privateClient(ctx)
	}
	if err := d.dispatchPlivo(ctx, hc, r.PostForm); err != nil {
		d.receiveStatus(driverCtx, integrations.StateError, "Could not verify or record the Plivo SMS")
		http.Error(w, "could not process message", http.StatusServiceUnavailable)
		return
	}
	d.receiveStatus(driverCtx, integrations.StateConnected, "")
	w.WriteHeader(http.StatusOK)
}

// dispatchPlivo admits text only after checking the account's inbound message record.
func (d *Driver) dispatchPlivo(ctx context.Context, hc *http.Client, form url.Values) error {
	from, to := internationalSMSNumber(form.Get("From")), internationalSMSNumber(form.Get("To"))
	id, err := uuid.Parse(form.Get("MessageUUID"))
	text, kind := form.Get("Text"), form.Get("Type")
	if err != nil || id == uuid.Nil || to != d.cfg.Credentials["source"] || from == "" ||
		text == "" || (kind != "" && kind != "sms") || form.Get("MessageIntent") != "" {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != from {
			continue
		}
		client, err := plivo.NewClient(d.cfg.Credentials["auth_id"], d.cfg.Credentials["auth_token"], &plivo.ClientOptions{HttpClient: hc})
		if err != nil {
			return err
		}
		record, err := client.Messages.Get(id.String())
		if err != nil {
			return err
		}
		if record == nil || record.MessageUUID != id.String() || record.MessageDirection != "inbound" ||
			record.MessageType != "sms" || internationalSMSNumber(record.FromNumber) != from ||
			internationalSMSNumber(record.ToNumber) != to {
			return nil
		}
		sentAt, err := time.Parse(time.DateTime, record.MessageTime)
		if err != nil {
			sentAt, err = time.Parse(time.RFC3339, record.MessageTime)
		}
		if err != nil {
			return err
		}
		origin := &Origin{driver: d, reply: func(ctx context.Context, subject, text string) error {
			return replyPlivo(privateClient(ctx), d.cfg.Credentials, to, from, oneBody(subject, text))
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: text, Provider: "plivo", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: id.String(), SentAt: sentAt.UTC(), ConversationType: "sms"}, origin, id.String())
	}
	return nil
}

// internationalSMSNumber accepts a provider's digits-only or E.164 representation.
func internationalSMSNumber(raw string) string {
	number := "+" + strings.TrimPrefix(raw, "+")
	if !e164.MatchString(number) {
		return ""
	}
	return number
}

// replyPlivo uses the exact account, originating sender, and receiving number.
func replyPlivo(hc *http.Client, credentials map[string]string, source, target, text string) error {
	client, err := plivo.NewClient(credentials["auth_id"], credentials["auth_token"], &plivo.ClientOptions{HttpClient: hc})
	if err != nil {
		return err
	}
	_, err = client.Messages.Create(plivo.MessageCreateParams{Src: source, Dst: target, Text: text, Type: "sms"})
	return err
}
