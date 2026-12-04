package notification

import (
	"context"
	"crypto/subtle"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/grmrgecko/karakuri/pkg/integrations"
	twilio "github.com/kevinburke/twilio-go"
)

// CallbackPath prefixes the connection-scoped notification webhook.
const CallbackPath = "/api/notification_ingress/"

var (
	twilioAccountID       = regexp.MustCompile(`^AC[0-9a-fA-F]{32}$`)
	activeTwilioCallbacks = make(chan struct{}, 8)
	twilioMessageID       = regexp.MustCompile(`^SM[0-9a-fA-F]{32}$`)
)

// twilioCallbackValid checks the exact URL shape used for webhook signing.
func twilioCallbackValid(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.EscapedPath() != u.Path {
		return false
	}
	id, err := uuid.Parse(strings.TrimPrefix(u.Path, CallbackPath))
	return err == nil && u.Path == CallbackPath+id.String()
}

// ServeCallback accepts a provider-authenticated callback for the running connection.
func (d *Driver) ServeCallback(w http.ResponseWriter, r *http.Request) {
	if d.cfg.Service != "twilio" {
		http.NotFound(w, r)
		return
	}
	d.serveTwilioCallback(w, r, nil)
}

// serveTwilioCallback authenticates the configured URL and acknowledges receipt.
func (d *Driver) serveTwilioCallback(w http.ResponseWriter, r *http.Request, hc *http.Client) {
	driverCtx, err := d.activeContext()
	callback := d.cfg.Credentials["receive_url"]
	path := CallbackPath + d.ID().String()
	if err != nil || r.URL.Path != path || r.URL.RawQuery != "" ||
		!strings.HasSuffix(callback, path) || !d.hasReceivingEndpoint() {
		http.NotFound(w, r)
		return
	}
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/x-www-form-urlencoded" {
		http.Error(w, "unsupported content type", http.StatusUnsupportedMediaType)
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
	want := twilio.GetExpectedTwilioSignature(callback, d.cfg.Credentials["auth_token"], "", r.PostForm)
	if subtle.ConstantTimeCompare([]byte(want), []byte(r.Header.Get("X-Twilio-Signature"))) != 1 ||
		r.PostForm.Get("AccountSid") != d.cfg.Credentials["account_sid"] {
		http.Error(w, "invalid message signature", http.StatusForbidden)
		return
	}
	select {
	case activeTwilioCallbacks <- struct{}{}:
		defer func() { <-activeTwilioCallbacks }()
	default:
		http.Error(w, "receiver busy", http.StatusServiceUnavailable)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	stop := context.AfterFunc(driverCtx, cancel)
	defer stop()
	if hc == nil {
		hc = privateClient(ctx)
	}
	if err := d.dispatchTwilio(ctx, hc, r.PostForm); err != nil {
		d.receiveStatus(driverCtx, integrations.StateError, "Could not verify or record the Twilio SMS")
		http.Error(w, "could not process message", http.StatusServiceUnavailable)
		return
	}
	d.receiveStatus(driverCtx, integrations.StateConnected, "")
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write([]byte("<Response/>"))
}

// hasReceivingEndpoint reports whether the immutable config opts into receiving.
func (d *Driver) hasReceivingEndpoint() bool {
	for _, endpoint := range d.cfg.Endpoints {
		if endpoint.Receive {
			return true
		}
	}
	return false
}

// dispatchTwilio uses the signed routing fields and obtains the provider timestamp.
func (d *Driver) dispatchTwilio(ctx context.Context, hc *http.Client, form url.Values) error {
	from, to := form.Get("From"), form.Get("To")
	sid, body := form.Get("MessageSid"), form.Get("Body")
	if to != d.cfg.Credentials["from_phone_number"] || !twilioMessageID.MatchString(sid) ||
		body == "" || (form.Get("NumMedia") != "" && form.Get("NumMedia") != "0") {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != from {
			continue
		}
		client := twilio.NewClient(d.cfg.Credentials["account_sid"], d.cfg.Credentials["auth_token"], hc)
		record, err := client.Messages.Get(ctx, sid)
		if err != nil {
			return err
		}
		if record == nil || record.Sid != sid || record.AccountSid != d.cfg.Credentials["account_sid"] ||
			record.Direction != twilio.DirectionInbound || string(record.From) != from || string(record.To) != to ||
			!record.DateCreated.Valid || record.DateCreated.Time.IsZero() {
			return nil
		}
		origin := &Origin{driver: d}
		origin.reply = func(ctx context.Context, subject, text string) error {
			return d.replyTwilio(ctx, privateClient(ctx), from, to, oneBody(subject, text))
		}
		return d.dispatchBotMessage(ctx, BotMessage{Text: body, Provider: "twilio", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: sid, SentAt: record.DateCreated.Time.UTC(), ConversationType: "sms"},
			origin, record.AccountSid+":"+sid)
	}
	return nil
}

// replyTwilio responds from the exact number that received the inbound SMS.
func (d *Driver) replyTwilio(ctx context.Context, hc *http.Client, recipient, sender, text string) error {
	client := twilio.NewClient(d.cfg.Credentials["account_sid"], d.cfg.Credentials["auth_token"], hc)
	_, err := client.Messages.Create(ctx, url.Values{"From": {sender}, "To": {recipient}, "Body": {text}})
	return err
}
