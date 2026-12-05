package notification

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/grmrgecko/karakuri/pkg/integrations"
)

// CallbackPath prefixes the connection-scoped notification webhook.
const CallbackPath = "/api/notification_ingress/"

var activeChatCallbacks = make(chan struct{}, 8)

var (
	errCallbackSignature = errors.New("invalid message signature")
	errCallbackPayload   = errors.New("invalid message callback")
)

// ServeCallback accepts only supported webhook requests for the running driver.
func (d *Driver) ServeCallback(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != CallbackPath+d.ID().String() || !d.hasReceivingEndpoint() {
		http.NotFound(w, r)
		return
	}
	driverCtx, err := d.activeContext()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if r.Method == http.MethodGet {
		switch d.cfg.Service {
		case "whatsapp":
			d.verifyWhatsAppCallback(w, r)
		case "wechat":
			d.verifyWeChatCallback(w, r)
		default:
			http.NotFound(w, r)
		}
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	switch d.cfg.Service {
	case "twilio":
		d.serveTwilioCallback(w, r, nil)
	case "plivo":
		d.servePlivoCallback(driverCtx, w, r, nil)
	case "line", "whatsapp", "viber", "http", "googlechat", "wechat", "mail", "amazonses", "mailgun", "mailtrap", "sendgrid", "msteams":
		d.serveChatCallback(driverCtx, w, r)
	default:
		http.NotFound(w, r)
	}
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

// serveChatCallback bounds signed JSON or XML intake and acknowledges dispatch decisions.
func (d *Driver) serveChatCallback(driverCtx context.Context, w http.ResponseWriter, r *http.Request) {
	contentType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	valid := contentType == "application/json"
	if d.cfg.Service == "wechat" {
		valid = contentType == "text/xml" || contentType == "application/xml"
	}
	if d.cfg.Service == "sendgrid" && d.cfg.Credentials["receive_public_key"] != "" {
		valid = contentType == "multipart/form-data" && params["boundary"] != ""
	}
	if d.cfg.Service == "mailgun" && d.cfg.Credentials["receive_signing_key"] != "" {
		valid = contentType == "application/x-www-form-urlencoded" || (contentType == "multipart/form-data" && params["boundary"] != "")
	}
	if err != nil || !valid {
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
	received := time.Now()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "invalid message callback", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	stop := context.AfterFunc(driverCtx, cancel)
	defer stop()

	switch d.cfg.Service {
	case "line":
		err = d.receiveLINECallback(ctx, privateClient(ctx), body, r.Header.Get("X-Line-Signature"), received)
	case "whatsapp":
		err = d.receiveWhatsAppCallback(ctx, body, r.Header.Get("X-Hub-Signature-256"))
	case "viber":
		err = d.receiveViberCallback(ctx, body, r.Header.Get("X-Viber-Content-Signature"))
	case "http":
		err = d.receiveBridgeCallback(ctx, body, r.Header.Get("X-Karakuri-Signature"))
	case "googlechat":
		err = d.receiveGoogleChatCallback(ctx, body, r.Header.Get("Authorization"))
	case "msteams":
		err = d.receiveTeamsCallback(ctx, body, r.Header.Get("Authorization"))
	case "wechat":
		err = d.receiveWeChatCallback(ctx, r.URL.Query(), body)
	case "sendgrid":
		if d.cfg.Credentials["receive_public_key"] != "" {
			err = d.receiveSendGrid(ctx, r.Header, params["boundary"], body)
		} else {
			err = d.receiveEmailRelay(ctx, body, r.Header.Get("X-Karakuri-Signature"))
		}
	case "mailgun":
		if d.cfg.Credentials["receive_signing_key"] != "" {
			lookup := func(domain string) ([]string, error) { return net.DefaultResolver.LookupTXT(ctx, domain) }
			err = d.receiveMailgun(ctx, privateClient(ctx), r.URL.Query(), params["boundary"], body, lookup)
		} else {
			err = d.receiveEmailRelay(ctx, body, r.Header.Get("X-Karakuri-Signature"))
		}
	case "mail", "amazonses", "mailtrap":
		err = d.receiveEmailRelay(ctx, body, r.Header.Get("X-Karakuri-Signature"))
	}
	switch {
	case errors.Is(err, errCallbackSignature) && (d.cfg.Service == "googlechat" || d.cfg.Service == "msteams"):
		http.Error(w, err.Error(), http.StatusUnauthorized)
	case errors.Is(err, errCallbackSignature):
		http.Error(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, errCallbackPayload):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case err != nil:
		d.receiveStatus(driverCtx, integrations.StateError, "Could not verify or record the messaging delivery")
		http.Error(w, "could not process message", http.StatusServiceUnavailable)
	default:
		d.receiveStatus(driverCtx, integrations.StateConnected, "")
		if d.cfg.Service == "wechat" {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte("success"))
			return
		}
		w.WriteHeader(http.StatusOK)
	}
}

// chatCallbackMAC computes the SHA-256 HMAC over the provider's original request body.
func chatCallbackMAC(secret string, body []byte) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return mac.Sum(nil)
}

// verifyHexCallbackMAC compares a hex-encoded signature to the raw body's HMAC.
func verifyHexCallbackMAC(secret string, body []byte, signature string) bool {
	if len(signature) != sha256.Size*2 {
		return false
	}
	actual, err := hex.DecodeString(signature)
	return err == nil && hmac.Equal(actual, chatCallbackMAC(secret, body))
}

// fullCallbackURLValid checks the exact URL shape used for webhook signing.
func fullCallbackURLValid(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.EscapedPath() != u.Path {
		return false
	}
	id, err := uuid.Parse(strings.TrimPrefix(u.Path, CallbackPath))
	return err == nil && u.Path == CallbackPath+id.String()
}
