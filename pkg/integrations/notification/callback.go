package notification

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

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
	if r.Method == http.MethodGet && d.cfg.Service == "whatsapp" {
		d.verifyWhatsAppCallback(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return
	}
	switch d.cfg.Service {
	case "twilio":
		d.serveTwilioCallback(w, r, nil)
	case "line", "whatsapp":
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

// serveChatCallback bounds signed JSON intake and acknowledges dispatch decisions.
func (d *Driver) serveChatCallback(driverCtx context.Context, w http.ResponseWriter, r *http.Request) {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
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
	}
	switch {
	case errors.Is(err, errCallbackSignature):
		http.Error(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, errCallbackPayload):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case err != nil:
		d.receiveStatus(driverCtx, integrations.StateError, "Could not verify or record the messaging delivery")
		http.Error(w, "could not process message", http.StatusServiceUnavailable)
	default:
		d.receiveStatus(driverCtx, integrations.StateConnected, "")
		w.WriteHeader(http.StatusOK)
	}
}

// chatCallbackMAC computes the SHA-256 HMAC over the provider's original request body.
func chatCallbackMAC(secret string, body []byte) []byte {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return mac.Sum(nil)
}
