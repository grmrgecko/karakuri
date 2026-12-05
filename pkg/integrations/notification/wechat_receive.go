package notification

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"encoding/xml"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"time"

	wcmessage "github.com/silenceper/wechat/v2/officialaccount/message"
	wcutil "github.com/silenceper/wechat/v2/util"
)

var (
	wechatAccountID = regexp.MustCompile(`^gh_[A-Za-z0-9_-]{1,64}$`)
	wechatOpenID    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

// wechatAESKey checks the exact EncodingAESKey representation from the console.
func wechatAESKey(raw string) bool {
	key, err := base64.RawStdEncoding.DecodeString(raw)
	return len(raw) == 43 && err == nil && len(key) == 32
}

// wechatCallbackTime checks the signed timestamp and nonce before signature validation.
func wechatCallbackTime(query url.Values) (string, string, bool) {
	timestamp, nonce := query.Get("timestamp"), query.Get("nonce")
	seconds, err := strconv.ParseInt(timestamp, 10, 64)
	if err != nil || seconds <= 0 || len(query["timestamp"]) != 1 || len(query["nonce"]) != 1 || !chatServiceID.MatchString(nonce) {
		return "", "", false
	}
	offset := time.Since(time.Unix(seconds, 0))
	return timestamp, nonce, offset >= -time.Minute && offset <= 5*time.Minute
}

// verifyWeChatCallback returns the console's challenge after checking its signature.
func (d *Driver) verifyWeChatCallback(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	timestamp, nonce, valid := wechatCallbackTime(query)
	echo := query.Get("echostr")
	if !valid || len(query["signature"]) != 1 || len(query["echostr"]) != 1 || !chatServiceID.MatchString(echo) ||
		subtle.ConstantTimeCompare([]byte(query.Get("signature")), []byte(wcutil.Signature(d.cfg.Credentials["token"], timestamp, nonce))) != 1 {
		http.Error(w, "invalid webhook verification", http.StatusForbidden)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(echo))
}

// receiveWeChatCallback accepts only authenticated, encrypted Official Account events.
func (d *Driver) receiveWeChatCallback(ctx context.Context, query url.Values, body []byte) error {
	var wrapper struct {
		XMLName xml.Name `xml:"xml"`
		Encrypt string   `xml:"Encrypt"`
	}
	if xml.Unmarshal(body, &wrapper) != nil || wrapper.Encrypt == "" {
		return errCallbackPayload
	}
	timestamp, nonce, valid := wechatCallbackTime(query)
	if !valid || len(query["msg_signature"]) != 1 ||
		subtle.ConstantTimeCompare([]byte(query.Get("msg_signature")), []byte(wcutil.Signature(d.cfg.Credentials["token"], timestamp, nonce, wrapper.Encrypt))) != 1 {
		return errCallbackSignature
	}
	_, decrypted, err := wcutil.DecryptMsg(d.cfg.Credentials["app_id"], wrapper.Encrypt, d.cfg.Credentials["encoding_aes_key"])
	if err != nil {
		return errCallbackSignature
	}
	var event wcmessage.MixMessage
	if xml.Unmarshal(decrypted, &event) != nil {
		return errCallbackPayload
	}
	if string(event.ToUserName) != d.cfg.Credentials["official_account_id"] ||
		event.MsgType != wcmessage.MsgTypeText || event.Content == "" || event.MsgID <= 0 || event.CreateTime <= 0 {
		return nil
	}
	for _, endpoint := range d.cfg.Endpoints {
		if !endpoint.Receive || endpoint.Target != string(event.FromUserName) {
			continue
		}
		now := time.Unix(event.CreateTime, 0).UTC()
		id := strconv.FormatInt(event.MsgID, 10)
		origin := &Origin{driver: d, expiresAt: now.Add(48 * time.Hour), reply: func(ctx context.Context, subject, text string) error {
			send, err := newWeChatHTTPNotifier(ctx, privateClient(ctx), d.cfg.Credentials, endpoint.Target)
			if err != nil {
				return err
			}
			return send(ctx, subject, text)
		}}
		return d.dispatchBotMessage(ctx, BotMessage{Text: event.Content, Provider: "wechat", ConnectionID: d.ID().String(),
			EndpointID: endpoint.ID, MessageID: id, SentAt: now, ConversationType: "direct"}, origin, id)
	}
	return nil
}
