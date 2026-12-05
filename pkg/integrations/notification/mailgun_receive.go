package notification

import (
	"bytes"
	"context"
	"crypto/subtle"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mailgun/mailgun-go/v5"
	"github.com/mailgun/mailgun-go/v5/mtypes"
)

var (
	mailgunStorageHost = regexp.MustCompile(`^storage-[a-z0-9-]{1,40}\.api\.mailgun\.net$`)
	mailgunStorageKey  = regexp.MustCompile(`^[A-Za-z0-9_=-]{1,256}$`)
)

// mailgunMessageURL binds the supplied retrieval URL to a provider host and configured domain.
func mailgunMessageURL(raw, domain string) bool {
	address, err := url.Parse(raw)
	if err != nil || address.Scheme != "https" || address.User != nil || address.RawQuery != "" ||
		address.ForceQuery || address.Fragment != "" || address.EscapedPath() != address.Path {
		return false
	}
	if address.Host != "api.mailgun.net" && address.Host != "api.eu.mailgun.net" && !mailgunStorageHost.MatchString(address.Host) {
		return false
	}
	parts := strings.Split(address.Path, "/")
	return len(parts) == 6 && parts[1] == "v3" && parts[2] == "domains" &&
		strings.EqualFold(parts[3], domain) && parts[4] == "messages" && mailgunStorageKey.MatchString(parts[5])
}

// mailgunNotice extracts one value per field from the provider's store callback.
func mailgunNotice(boundary string, body []byte) (url.Values, error) {
	if boundary == "" {
		return url.ParseQuery(string(body))
	}
	fields := url.Values{}
	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	for i := 0; i < 64; i++ {
		part, err := reader.NextPart()
		if err == io.EOF {
			return fields, nil
		}
		if err != nil {
			return nil, errCallbackPayload
		}
		switch name := part.FormName(); name {
		case "timestamp", "token", "signature", "domain", "recipient", "message-url":
			raw, err := io.ReadAll(io.LimitReader(part, 2049))
			if err != nil || len(raw) > 2048 || part.FileName() != "" {
				return nil, errCallbackPayload
			}
			fields.Add(name, string(raw))
		}
	}
	return nil, errCallbackPayload
}

// receiveMailgun verifies the callback, retrieves provider-stored MIME and admits verified text.
func (d *Driver) receiveMailgun(ctx context.Context, hc *http.Client, query url.Values, boundary string, body []byte, lookup func(string) ([]string, error)) error {
	secret := d.cfg.Credentials["receive_secret"]
	if len(query["token"]) != 1 || subtle.ConstantTimeCompare([]byte(secret), []byte(query.Get("token"))) != 1 {
		return errCallbackSignature
	}
	fields, err := mailgunNotice(boundary, body)
	if err != nil {
		return errCallbackPayload
	}
	for _, key := range []string{"timestamp", "token", "signature", "domain", "recipient", "message-url"} {
		if len(fields[key]) != 1 {
			return errCallbackPayload
		}
	}
	seconds, err := strconv.ParseInt(fields.Get("timestamp"), 10, 64)
	received := time.Unix(seconds, 0).UTC()
	if err != nil || seconds <= 0 || time.Since(received) > 24*time.Hour || time.Until(received) > time.Minute ||
		len(fields.Get("token")) != 50 || len(fields.Get("signature")) != 64 {
		return errCallbackSignature
	}
	signature := mailgun.NewMailgun(d.cfg.Credentials["api_key"])
	signature.SetWebhookSigningKey(d.cfg.Credentials["receive_signing_key"])
	valid, err := signature.VerifyWebhookSignature(mtypes.Signature{
		TimeStamp: fields.Get("timestamp"), Token: fields.Get("token"), Signature: fields.Get("signature"),
	})
	if err != nil || !valid {
		return errCallbackSignature
	}
	domain := d.cfg.Credentials["domain"]
	inbox := canonicalMailbox(d.cfg.Credentials["sender_address"])
	address := fields.Get("message-url")
	if !strings.EqualFold(fields.Get("domain"), domain) || canonicalMailbox(fields.Get("recipient")) != inbox {
		return nil
	}
	if !mailgunMessageURL(address, domain) {
		return errCallbackPayload
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return errCallbackPayload
	}
	req.SetBasicAuth("api", d.cfg.Credentials["api_key"])
	req.Header.Set("Accept", "message/rfc2822")
	var stored struct {
		mtypes.StoredMessageRaw
		Recipient string `json:"recipient"`
	}
	if err := chatJSON(hc, req, &stored); err != nil {
		return err
	}
	if stored.Recipient == "" {
		stored.Recipient = stored.Recipients
	}
	raw := []byte(stored.BodyMime)
	event, recipients, err := readEmailMIME(raw)
	if err != nil {
		return err
	}
	if canonicalMailbox(stored.Recipient) != inbox || !slices.Contains(recipients, inbox) ||
		canonicalMailbox(stored.Sender) != canonicalMailbox(event.Sender) || !verifiedMailDomain(raw, event.Sender, lookup) {
		return nil
	}
	event.Recipient, event.ReceivedAt = inbox, received
	return d.dispatchEmail(ctx, event)
}
