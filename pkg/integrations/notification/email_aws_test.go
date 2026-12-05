package notification

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-msgauth/dkim"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const fixtureEmail = "From: Person <person@example.test>\r\nTo: bot@example.test\r\nSubject: Status\r\nMessage-ID: <source@example.test>\r\nContent-Type: text/plain\r\n\r\nCheck status.\r\n"

// TestEmailRelay checks signed delivery, sender policy and threaded native replies.
func TestEmailRelay(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	secret := strings.Repeat("q", 32)
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "sendgrid", Credentials: map[string]string{"sender_address": "bot@example.test", "api_key": "fixture", "receive_secret": secret},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "person", Label: "Person", Target: "person@example.test", Receive: true}, now)
	message, _, err := readEmailMIME([]byte(fixtureEmail))
	require.NoError(t, err)
	message.ConnectionID, message.Recipient, message.ReceivedAt = d.ID().String(), "bot@example.test", now

	post := func(message inboundEmail, key string) int {
		body, err := json.Marshal(message)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, CallbackPath+d.ID().String(), bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Karakuri-Signature", hex.EncodeToString(chatCallbackMAC(key, body)))
		response := httptest.NewRecorder()
		d.ServeCallback(response, req)
		return response.Code
	}
	assert.Equal(t, http.StatusForbidden, post(message, "wrong"))
	wrong := message
	wrong.ReplyTo = "different@example.test"
	assert.Equal(t, http.StatusOK, post(wrong, secret))
	wrong = message
	wrong.Recipient = "other@example.test"
	assert.Equal(t, http.StatusOK, post(wrong, secret))
	wrong = message
	wrong.Automated = true
	assert.Equal(t, http.StatusOK, post(wrong, secret))
	require.Empty(t, *got)
	assert.Equal(t, http.StatusOK, post(message, secret))
	assert.Equal(t, http.StatusOK, post(message, secret))
	require.Len(t, *got, 1)
	assert.Equal(t, "Status", (*got)[0].Subject)
	assert.Equal(t, "Check status.", strings.TrimSpace((*got)[0].Text))

	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://api.sendgrid.com/v3/mail/send", r.URL.String())
		var body struct {
			Headers          map[string]string `json:"headers"`
			Personalizations []struct {
				To []struct{ Email string }
			}
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "<source@example.test>", body.Headers["In-Reply-To"])
		assert.Equal(t, "<source@example.test>", body.Headers["References"])
		assert.Equal(t, "auto-replied", body.Headers["Auto-Submitted"])
		require.Len(t, body.Personalizations, 1)
		require.Len(t, body.Personalizations[0].To, 1)
		assert.Equal(t, "person@example.test", body.Personalizations[0].To[0].Email)
		response := telegramFixture(`{}`)
		response.StatusCode = http.StatusAccepted
		return response, nil
	})}
	send, err := newProviderSendWithHeaders(ctx, hc, "sendgrid", d.cfg.Credentials, "person@example.test",
		map[string]string{"In-Reply-To": message.MessageID, "References": message.MessageID, "Auto-Submitted": "auto-replied"})
	require.NoError(t, err)
	require.NoError(t, send(ctx, "Re: Status", "Ready"))
}

// TestSendGridParseAuthentication verifies raw webhook and aligned DKIM signatures.
func TestSendGridParseAuthentication(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC().Truncate(time.Second)
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	public, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{Service: "sendgrid", Credentials: map[string]string{
		"sender_address": "bot@example.test", "api_key": "fixture", "receive_public_key": base64.StdEncoding.EncodeToString(public),
	}}}
	got := receiverFixture(t, d, Endpoint{ID: "person", Label: "Person", Target: "person@example.test", Receive: true}, now)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	require.NoError(t, writer.WriteField("envelope", `{"from":"person@example.test","to":["bot@example.test"]}`))
	require.NoError(t, writer.WriteField("email", fixtureEmail))
	require.NoError(t, writer.Close())
	timestamp := strconv.FormatInt(now.Unix(), 10)
	digest := sha256.Sum256(append([]byte(timestamp), body.Bytes()...))
	signature, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, CallbackPath+d.ID().String(), bytes.NewReader(body.Bytes()))
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("X-Twilio-Email-Event-Webhook-Timestamp", timestamp)
	req.Header.Set("X-Twilio-Email-Event-Webhook-Signature", base64.StdEncoding.EncodeToString(signature))
	recorder := httptest.NewRecorder()
	d.ServeCallback(recorder, req)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Empty(t, *got, "an unsigned email is not an authenticated sender")
	raw, envelope, err := parseSendGridMultipart(body.Bytes(), writer.Boundary())
	require.NoError(t, err)
	assert.Equal(t, "person@example.test", envelope.From)
	assert.Equal(t, fixtureEmail, string(raw))

	verifyKey, signKey, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	var signed bytes.Buffer
	require.NoError(t, dkim.Sign(&signed, bytes.NewReader(raw), &dkim.SignOptions{
		Domain: "example.test", Selector: "s1", Signer: signKey,
		HeaderKeys: []string{"From", "To", "Message-ID", "Subject", "Content-Type"},
	}))
	lookup := func(query string) ([]string, error) {
		assert.Equal(t, "s1._domainkey.example.test", query)
		return []string{"v=DKIM1; k=ed25519; p=" + base64.StdEncoding.EncodeToString(verifyKey)}, nil
	}
	assert.True(t, verifiedMailDomain(signed.Bytes(), "person@example.test", lookup))
	assert.False(t, verifiedMailDomain(signed.Bytes(), "person@stranger.test", lookup))
	assert.False(t, verifiedMailDomain(bytes.ReplaceAll(signed.Bytes(), []byte("Check status."), []byte("Other command.")), "person@example.test", lookup))
}

// TestMailgunReceive uses storage credentials and rejects an altered message or route.
func TestMailgunReceive(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	secret := strings.Repeat("q", 32)
	const signingKey = "fixture-signing-key"
	const storedURL = "https://storage-us-west1.api.mailgun.net/v3/domains/example.test/messages/BAABA"
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{
		Service: "mailgun", Credentials: map[string]string{"domain": "example.test", "api_key": "fixture",
			"sender_address": "bot@example.test", "receive_secret": secret, "receive_signing_key": signingKey},
	}}
	got := receiverFixture(t, d, Endpoint{ID: "person", Label: "Person", Target: "person@example.test", Receive: true}, now)
	timestamp, token := strconv.FormatInt(now.Unix(), 10), strings.Repeat("t", 50)
	form := url.Values{"timestamp": {timestamp}, "token": {token}, "domain": {"example.test"}, "recipient": {"bot@example.test"},
		"message-url": {storedURL}, "signature": {hex.EncodeToString(chatCallbackMAC(signingKey, []byte(timestamp+token)))}}
	query := url.Values{"token": {secret}}
	public, private, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	var signed bytes.Buffer
	require.NoError(t, dkim.Sign(&signed, strings.NewReader(fixtureEmail), &dkim.SignOptions{
		Domain: "example.test", Selector: "s1", Signer: private,
		HeaderKeys: []string{"From", "To", "Message-ID", "Subject", "Content-Type"},
	}))
	lookup := func(domain string) ([]string, error) {
		assert.Equal(t, "s1._domainkey.example.test", domain)
		return []string{"v=DKIM1; k=ed25519; p=" + base64.StdEncoding.EncodeToString(public)}, nil
	}
	mime, recipient, fetches := signed.String(), "bot@example.test", 0
	client := &http.Client{Transport: sendTestTransport(func(req *http.Request) (*http.Response, error) {
		fetches++
		assert.Equal(t, storedURL, req.URL.String())
		assert.Equal(t, "message/rfc2822", req.Header.Get("Accept"))
		user, password, ok := req.BasicAuth()
		assert.True(t, ok)
		assert.Equal(t, "api", user)
		assert.Equal(t, "fixture", password)
		return telegramFixture(fmt.Sprintf(`{"recipient":%q,"sender":"person@example.test","body-mime":%q}`, recipient, mime)), nil
	})}
	deliver := func() error { return d.receiveMailgun(ctx, client, query, "", []byte(form.Encode()), lookup) }
	query.Set("token", "wrong")
	require.ErrorIs(t, deliver(), errCallbackSignature)
	query.Set("token", secret)
	form.Set("message-url", "https://attacker.example.test/v3/domains/example.test/messages/BAABA")
	require.ErrorIs(t, deliver(), errCallbackPayload)
	assert.Zero(t, fetches)
	form.Set("message-url", storedURL)
	recipient = "other@example.test"
	require.NoError(t, deliver())
	recipient = "bot@example.test"
	mime = strings.Replace(mime, "Check status.", "Other command.", 1)
	require.NoError(t, deliver())
	require.Empty(t, *got)
	mime = signed.String()
	require.NoError(t, deliver())
	require.NoError(t, deliver())
	require.Len(t, *got, 1)
	assert.Equal(t, "Check status.\r\n", (*got)[0].Text)
}

// TestAWSSignedQueueDelivery checks the topic signature, receiving number and exact SMS reply.
func TestAWSSignedQueueDelivery(t *testing.T) {
	ctx, now := context.Background(), time.Now().UTC()
	const account = "123456789012"
	const topic = "arn:aws:sns:us-east-1:" + account + ":inbound"
	const certURL = "https://sns.us-east-1.amazonaws.com/SimpleNotificationService-abcd.pem"
	d := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{Service: "amazonsns", Credentials: map[string]string{
		"access_key_id": "fixture", "secret_key": "fixture", "region": "us-east-1", "recipient_mode": "sms", "source": "+15551234568",
		"receive_queue_url": "https://sqs.us-east-1.amazonaws.com/" + account + "/sms", "receive_topic_arn": topic,
	}}}
	got := receiverFixture(t, d, Endpoint{ID: "peer", Label: "Peer", Target: "+15551234567", Receive: true}, now)
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	cert := &x509.Certificate{PublicKey: &private.PublicKey, NotBefore: now.Add(-time.Hour), NotAfter: now.Add(time.Hour), SerialNumber: big.NewInt(1)}
	certs := map[string]*x509.Certificate{certURL: cert}
	hc := &http.Client{Transport: sendTestTransport(func(r *http.Request) (*http.Response, error) {
		assert.Equal(t, "sms-voice.us-east-1.amazonaws.com", r.URL.Host)
		var payload map[string]string
		require.NoError(t, json.NewDecoder(r.Body).Decode(&payload))
		assert.Equal(t, "+15551234568", payload["OriginationIdentity"])
		assert.Equal(t, "+15551234567", payload["DestinationPhoneNumber"])
		assert.Equal(t, "Ready", payload["MessageBody"])
		return telegramFixture(`{"MessageId":"sms-reply"}`), nil
	})}
	delivery := snsDelivery{Type: "Notification", TopicARN: topic, ID: "sns-event", SignatureVersion: "2",
		Timestamp: now.Format(time.RFC3339Nano), CertificateURL: certURL}
	sign := func(d snsDelivery) string {
		hash := sha256.Sum256([]byte(d.signedSNSContent()))
		signature, err := rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA256, hash[:])
		require.NoError(t, err)
		return base64.StdEncoding.EncodeToString(signature)
	}
	call := func(dlv snsDelivery) error {
		raw, err := json.Marshal(dlv)
		require.NoError(t, err)
		return d.processSNSDelivery(ctx, hc, certs, string(raw))
	}
	delivery.Message = `{"originationNumber":"+15551234567","destinationNumber":"+15551234568","messageBody":"status","inboundMessageId":"message"}`
	delivery.Signature = sign(delivery)
	bad := delivery
	bad.Message = strings.ReplaceAll(delivery.Message, "status", "changed")
	require.ErrorIs(t, call(bad), errCallbackSignature)
	bad = delivery
	bad.TopicARN += "-wrong"
	bad.Signature = sign(bad)
	require.ErrorIs(t, call(bad), errCallbackSignature)
	bad = delivery
	bad.CertificateURL = "https://example.test/SimpleNotificationService-abcd.pem"
	require.ErrorIs(t, call(bad), errCallbackSignature)
	require.Empty(t, *got)
	require.NoError(t, call(delivery))
	require.NoError(t, call(delivery))
	require.Len(t, *got, 1)
	assert.Equal(t, "status", (*got)[0].Text)
	require.NoError(t, sendAWSSMS(ctx, hc, d.cfg.Credentials, "+15551234567", "Ready"))

	sesDriver := &Driver{id: uuid.New(), ctx: ctx, cfg: Config{Service: "amazonses", Credentials: map[string]string{
		"sender_address": "bot@example.test", "access_key_id": "fixture", "secret_key": "fixture", "region": "us-east-1",
		"receive_queue_url": "https://sqs.us-east-1.amazonaws.com/" + account + "/mail", "receive_topic_arn": topic,
	}}}
	mail := receiverFixture(t, sesDriver, Endpoint{ID: "person", Label: "Person", Target: "person@example.test", Receive: true}, now)
	sesPayload := func(verdict string) string {
		return fmt.Sprintf(`{"notificationType":"Received","mail":{"timestamp":%q},"receipt":{"recipients":["bot@example.test"],"dmarcVerdict":{"status":%q},"virusVerdict":{"status":"PASS"},"spamVerdict":{"status":"PASS"}},"content":%q}`,
			now.Format(time.RFC3339Nano), verdict, base64.StdEncoding.EncodeToString([]byte(fixtureEmail)))
	}
	require.NoError(t, sesDriver.dispatchSESEmail(ctx, sesPayload("FAIL")))
	require.Empty(t, *mail)
	require.NoError(t, sesDriver.dispatchSESEmail(ctx, sesPayload("PASS")))
	require.Len(t, *mail, 1)
	assert.Equal(t, "Status", (*mail)[0].Subject)
}
