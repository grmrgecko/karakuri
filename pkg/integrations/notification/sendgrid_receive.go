package notification

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/mail"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-msgauth/dkim"
	"github.com/sendgrid/sendgrid-go/helpers/eventwebhook"
)

// sendGridReceiveKey parses only a SendGrid ECDSA public key.
func sendGridReceiveKey(value string) *ecdsa.PublicKey {
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return nil
	}
	key, err := x509.ParsePKIXPublicKey(raw)
	if err != nil {
		return nil
	}
	pub, _ := key.(*ecdsa.PublicKey)
	return pub
}

// receiveSendGrid verifies the signed Parse body before parsing any delivered MIME.
func (d *Driver) receiveSendGrid(ctx context.Context, header http.Header, boundary string, body []byte) error {
	key := sendGridReceiveKey(d.cfg.Credentials["receive_public_key"])
	signature, err := base64.StdEncoding.DecodeString(header.Get(eventwebhook.VerificationHTTPHeader))
	timestamp := header.Get("X-Twilio-Email-Event-Webhook-Timestamp")
	seconds, timeErr := strconv.ParseInt(timestamp, 10, 64)
	if key == nil || err != nil || timeErr != nil || seconds <= 0 || len(signature) > 512 {
		return errCallbackSignature
	}
	received := time.Unix(seconds, 0).UTC()
	if elapsed := time.Since(received); elapsed < -time.Minute || elapsed > 24*time.Hour {
		return errCallbackSignature
	}
	digest := sha256.New()
	_, _ = digest.Write([]byte(timestamp))
	_, _ = digest.Write(body)
	if !ecdsa.VerifyASN1(key, digest.Sum(nil), signature) {
		return errCallbackSignature
	}
	raw, envelope, err := parseSendGridMultipart(body, boundary)
	if err != nil {
		return err
	}
	inbox := canonicalMailbox(d.cfg.Credentials["sender_address"])
	event, recipients, err := readEmailMIME(raw)
	if err != nil {
		return err
	}
	if !slices.Contains(recipients, inbox) || !slices.ContainsFunc(envelope.To, func(address string) bool { return canonicalMailbox(address) == inbox }) ||
		canonicalMailbox(envelope.From) != canonicalMailbox(event.Sender) {
		return nil
	}
	lookup := func(domain string) ([]string, error) { return net.DefaultResolver.LookupTXT(ctx, domain) }
	if !verifiedMailDomain(raw, event.Sender, lookup) {
		return nil
	}
	event.Recipient, event.ReceivedAt = inbox, received
	return d.dispatchEmail(ctx, event)
}

// sendGridEnvelope contains the SMTP envelope attested by Inbound Parse.
type sendGridEnvelope struct {
	To   []string `json:"to"`
	From string   `json:"from"`
}

// parseSendGridMultipart extracts exactly one raw MIME body and SMTP envelope.
func parseSendGridMultipart(body []byte, boundary string) ([]byte, sendGridEnvelope, error) {
	reader := multipart.NewReader(bytes.NewReader(body), boundary)
	var raw, envelopeBytes []byte
	var envelope sendGridEnvelope
	for i := 0; i < 32; i++ {
		part, err := reader.NextPart()
		if err == io.EOF {
			if len(raw) == 0 || json.Unmarshal(envelopeBytes, &envelope) != nil {
				return nil, envelope, errCallbackPayload
			}
			return raw, envelope, nil
		}
		if err != nil {
			return nil, envelope, errCallbackPayload
		}
		switch part.FormName() {
		case "email":
			if raw != nil {
				return nil, envelope, errCallbackPayload
			}
			raw, err = io.ReadAll(io.LimitReader(part, maxInboundMIME+1))
			if err != nil || len(raw) > maxInboundMIME {
				return nil, envelope, errCallbackPayload
			}
		case "envelope":
			if envelopeBytes != nil {
				return nil, envelope, errCallbackPayload
			}
			envelopeBytes, err = io.ReadAll(io.LimitReader(part, 16385))
			if err != nil || len(envelopeBytes) > 16384 {
				return nil, envelope, errCallbackPayload
			}
		}
	}
	return nil, envelope, errCallbackPayload
}

// verifiedMailDomain requires an aligned DKIM signature covering the source message and recipient.
func verifiedMailDomain(raw []byte, sender string, lookup func(string) ([]string, error)) bool {
	address := canonicalMailbox(sender)
	at := strings.LastIndexByte(address, '@')
	if at < 1 {
		return false
	}
	message, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		return false
	}
	required := []string{"from", "to", "message-id"}
	for _, header := range []string{"subject", "content-type", "content-transfer-encoding"} {
		if message.Header.Get(header) != "" {
			required = append(required, header)
		}
	}
	results, err := dkim.VerifyWithOptions(bytes.NewReader(raw), &dkim.VerifyOptions{LookupTXT: lookup, MaxVerifications: 4})
	if err != nil {
		return false
	}
	for _, result := range results {
		if result.Err != nil || !strings.EqualFold(result.Domain, address[at+1:]) {
			continue
		}
		signed := map[string]bool{}
		for _, header := range result.HeaderKeys {
			signed[strings.ToLower(header)] = true
		}
		unsigned := slices.ContainsFunc(required, func(header string) bool { return !signed[header] })
		if !unsigned {
			return true
		}
	}
	return false
}
