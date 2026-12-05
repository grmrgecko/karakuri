package notification

import (
	"encoding/json"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/grmrgecko/karakuri/pkg/flow"
	"github.com/grmrgecko/karakuri/pkg/integrations"
)

// Kind identifies notification settings in the shared connection store.
const Kind = "notification"

// Mask is the existing connection unchanged-secret sentinel.
const Mask = "••••••"

// Endpoint binds a stable author-facing ID to one private provider target.
type Endpoint struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Target         string   `json:"target,omitempty"`
	Receive        bool     `json:"receive,omitempty"`
	AllowedSenders []string `json:"allowed_senders,omitempty"`
}

// Config is encrypted with the application's existing connection key.
type Config struct {
	Service     string            `json:"service"`
	Credentials map[string]string `json:"credentials"`
	Endpoints   []Endpoint        `json:"endpoints"`
}

// decode accepts objects and the generic connection form's JSON text fields.
func decode(raw []byte) (Config, error) {
	var value struct {
		Service     string          `json:"service"`
		Credentials json.RawMessage `json:"credentials"`
		Endpoints   json.RawMessage `json:"endpoints"`
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		return Config{}, fmt.Errorf("invalid notification configuration")
	}
	c := Config{Service: value.Service, Credentials: map[string]string{}}
	for _, field := range []struct {
		raw  json.RawMessage
		dest any
	}{{value.Credentials, &c.Credentials}, {value.Endpoints, &c.Endpoints}} {
		data := field.raw
		if len(data) == 0 {
			continue
		}
		if data[0] == '"' {
			var text string
			if json.Unmarshal(data, &text) != nil {
				return Config{}, fmt.Errorf("invalid notification settings JSON")
			}
			data = []byte(text)
		}
		if json.Unmarshal(data, field.dest) != nil {
			return Config{}, fmt.Errorf("invalid notification settings JSON")
		}
	}
	return c, nil
}

var endpointID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
var dashboardRef = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$|^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
var phone = regexp.MustCompile(`^\+?[0-9][0-9 ()-]{2,30}$`)

// Validate checks every allowed target without constructing network clients.
func (c Config) Validate() error {
	s, ok := serviceFor(c.Service)
	if !ok {
		return fmt.Errorf("unknown notification service")
	}
	if s.Unavailable != "" {
		return fmt.Errorf("%s", s.Unavailable)
	}
	fields := map[string]flow.FieldSpec{}
	for _, f := range s.ConfigSpec {
		fields[f.ID] = f
		if f.Required && strings.TrimSpace(c.Credentials[f.ID]) == "" {
			return fmt.Errorf("notification settings require %s", f.ID)
		}
	}
	for k, v := range c.Credentials {
		if _, ok := fields[k]; !ok {
			return fmt.Errorf("unknown notification credential field %q", k)
		}
		if v == Mask {
			return fmt.Errorf("re-enter notification credential %q", k)
		}
		if len(v) > 1<<20 {
			return fmt.Errorf("notification credential %q exceeds 1 MiB", k)
		}
		if strings.HasSuffix(k, "_json") && v != "" {
			var data map[string]any
			if json.Unmarshal([]byte(v), &data) != nil || data == nil {
				return fmt.Errorf("notification credential %q must be a JSON object", k)
			}
		}
	}
	if len(c.Endpoints) < 1 || len(c.Endpoints) > 100 {
		return fmt.Errorf("notification settings require 1–100 allowed endpoints")
	}
	seen := map[string]bool{}
	receivers := map[string]bool{}
	for _, e := range c.Endpoints {
		if !endpointID.MatchString(e.ID) || seen[e.ID] {
			return fmt.Errorf("notification endpoint IDs must be unique and use 1–64 letters, digits, underscores or hyphens")
		}
		seen[e.ID] = true
		if strings.TrimSpace(e.Label) == "" || len(e.Label) > 120 {
			return fmt.Errorf("notification endpoint labels require 1–120 bytes")
		}
		if strings.TrimSpace(e.Target) == "" || len(e.Target) > 32768 || e.Target == Mask || strings.ContainsAny(e.Target, "\r\n\x00") {
			return fmt.Errorf("notification endpoint %q requires a target of 1–32768 bytes", e.ID)
		}
		if c.Service == "reddit" && c.Credentials["modmail_refresh_token"] != "" {
			if _, _, ok := redditModmailTarget(e.Target); !ok {
				return fmt.Errorf("Reddit Modmail endpoints require modmail:community/username")
			}
		}
		if c.Service == "textmagic" && c.Credentials["source"] != "" && (!e164.MatchString(c.Credentials["source"]) || !e164.MatchString(e.Target)) {
			return fmt.Errorf("Textmagic dedicated-number sends require E.164 numbers")
		}
		if c.Service == "pushbullet" && c.Credentials["recipient_mode"] == "chat" && pushbulletEmail(e.Target) == "" {
			return fmt.Errorf("Pushbullet chat endpoints require a bare contact email")
		}
		if c.Service == "dingding" && c.Credentials["app_id"] != "" {
			if _, _, ok := dingTalkTarget(e.Target); !ok {
				return fmt.Errorf("DingTalk app endpoints require user:employee-id or group:conversation-id")
			}
		}
		if c.Service == "amazonsns" && c.Credentials["recipient_mode"] == "sms" {
			if !e164.MatchString(e.Target) {
				return fmt.Errorf("AWS SMS endpoints require E.164 phone numbers")
			}
		} else if c.Service == "msteams" && c.Credentials["app_id"] != "" {
			if !teamsConversationID.MatchString(e.Target) {
				return fmt.Errorf("Teams bot endpoints require installed conversation IDs")
			}
		} else if err := validateTarget(c.Service, s.TargetFormat, e.Target); err != nil {
			return fmt.Errorf("notification endpoint %q: %s", e.ID, err)
		}
		if len(e.AllowedSenders) != 0 && !e.Receive {
			return fmt.Errorf("enable receiving before adding allowed senders for endpoint %q", e.ID)
		}
		if e.Receive {
			if !s.SupportsReceive {
				return fmt.Errorf("this notification service does not support receiving")
			}
			target, err := receivingTarget(c, e)
			if err != nil {
				return fmt.Errorf("notification endpoint %q: %w", e.ID, err)
			}
			if receivers[target] {
				return fmt.Errorf("receiving endpoints must use distinct targets")
			}
			receivers[target] = true
		}
	}
	return validateCredentials(c)
}

var chatServiceID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{1,14}$`)

// receivingTarget validates the provider-specific allowlist and canonical key.
func receivingTarget(c Config, e Endpoint) (string, error) {
	target := e.Target
	var needsSenders bool
	switch c.Service {
	case "telegram":
		chat, _ := strconv.ParseInt(target, 10, 64)
		target = strconv.FormatInt(chat, 10)
		needsSenders = chat < 0
	case "dingding":
		kind, _, ok := dingTalkTarget(target)
		if !ok || c.Credentials["app_id"] == "" || !chatServiceID.MatchString(c.Credentials["corp_id"]) ||
			(kind == "user" && len(e.AllowedSenders) != 0) {
			return "", fmt.Errorf("DingTalk receiving requires a Stream Mode app, organization ID and approved employee or group target")
		}
		needsSenders = kind == "group"
	case "discord":
		if c.Credentials["auth_type"] == "oauth2" {
			return "", fmt.Errorf("receiving requires a Discord bot token")
		}
		if !discordID(target) {
			return "", fmt.Errorf("receiving requires a numeric Discord channel or thread ID")
		}
		needsSenders = true
	case "slack":
		if !slackChannelID.MatchString(target) || !slackAppID.MatchString(c.Credentials["app_id"]) ||
			!strings.HasPrefix(c.Credentials["api_token"], "xoxb-") || !strings.HasPrefix(c.Credentials["app_token"], "xapp-") {
			return "", fmt.Errorf("receiving requires a Slack channel ID, app ID, bot token and Socket Mode app token")
		}
		needsSenders = true
	case "matrix":
		if !matrixRoomID(target) || !matrixUserID(c.Credentials["user_id"]) {
			return "", fmt.Errorf("receiving requires a Matrix room ID and bot user ID")
		}
		needsSenders = true
	case "mattermost":
		if !chatServiceID.MatchString(target) || c.Credentials["token"] == "" {
			return "", fmt.Errorf("receiving requires a Mattermost channel ID and access token")
		}
		server, err := url.Parse(c.Credentials["server_url"])
		if err != nil || server.RawQuery != "" || server.ForceQuery || server.Fragment != "" {
			return "", fmt.Errorf("Mattermost receiving requires a server URL without query or fragment")
		}
		needsSenders = true
	case "rocketchat":
		if !chatServiceID.MatchString(target) || !chatServiceID.MatchString(c.Credentials["user_id"]) {
			return "", fmt.Errorf("receiving requires a Rocket.Chat room ID and account user ID")
		}
		needsSenders = true
	case "mail", "amazonses", "mailgun", "mailtrap", "sendgrid":
		target = canonicalMailbox(target)
		from := canonicalMailbox(c.Credentials["sender_address"])
		secret := c.Credentials["receive_secret"]
		authenticated := len(secret) >= 32 && len(secret) <= 256
		if c.Service == "sendgrid" && c.Credentials["receive_public_key"] != "" {
			authenticated = sendGridReceiveKey(c.Credentials["receive_public_key"]) != nil
		}
		if c.Service == "mailgun" && c.Credentials["receive_signing_key"] != "" {
			authenticated = len(secret) >= 32 && chatServiceID.MatchString(secret) && len(c.Credentials["receive_signing_key"]) <= 256
		}
		if c.Service == "amazonses" && (c.Credentials["receive_queue_url"] != "" || c.Credentials["receive_topic_arn"] != "") {
			authenticated = awsReceiveRoute(c.Credentials)
		}
		if target == "" || from == "" || target == from || !authenticated ||
			len(e.AllowedSenders) != 0 || (c.Service == "mailtrap" && c.Credentials["mode"] != "" && c.Credentials["mode"] != "transactional") {
			return "", fmt.Errorf("email receiving requires separate approved sender and mailbox addresses, authenticated intake, and a live sending service")
		}
	case "googlechat":
		if !chatServiceID.MatchString(target) || !fullCallbackURLValid(c.Credentials["receive_url"]) {
			return "", fmt.Errorf("Google Chat receiving requires a bare space ID and public HTTPS callback URL")
		}
		needsSenders = true
	case "http":
		if len(c.Credentials["receive_secret"]) < 32 || len(c.Credentials["receive_secret"]) > 256 {
			return "", fmt.Errorf("HTTP bridge receiving requires a secret of 32–256 bytes")
		}
		needsSenders = true
		target = e.ID
	case "pushbullet":
		target = pushbulletEmail(target)
		if target == "" || c.Credentials["recipient_mode"] != "chat" || len(e.AllowedSenders) != 0 {
			return "", fmt.Errorf("Pushbullet receiving requires chat mode and the approved contact email")
		}
	case "wechat":
		if !wechatOpenID.MatchString(target) || !wechatAccountID.MatchString(c.Credentials["official_account_id"]) ||
			!chatServiceID.MatchString(c.Credentials["token"]) || !wechatAESKey(c.Credentials["encoding_aes_key"]) ||
			len(e.AllowedSenders) != 0 {
			return "", fmt.Errorf("WeChat receiving requires the approved OpenID, account original ID, verification token and EncodingAESKey")
		}
	case "viber":
		if !viberUserID.MatchString(target) || len(e.AllowedSenders) != 0 {
			return "", fmt.Errorf("the endpoint must be the approved Viber user ID")
		}
	case "lark":
		target = larkReceivingChat(target)
		if target == "" || !chatServiceID.MatchString(c.Credentials["tenant_key"]) {
			return "", fmt.Errorf("Lark receiving requires a chat_id receiver and the tenant key")
		}
		needsSenders = true
	case "line":
		if !lineConversationID.MatchString(target) {
			return "", fmt.Errorf("receiving requires a LINE user, group or room ID")
		}
		needsSenders = !strings.HasPrefix(target, "U")
	case "whatsapp":
		if !metaNumericID.MatchString(c.Credentials["business_account_id"]) ||
			c.Credentials["app_secret"] == "" || len(c.Credentials["verify_token"]) < 16 ||
			len(c.Credentials["verify_token"]) > 256 || strings.ContainsAny(c.Credentials["verify_token"], "\r\n\x00") {
			return "", fmt.Errorf("receiving requires a WhatsApp business account ID, app secret and verify token of 16–256 bytes")
		}
		if len(e.AllowedSenders) != 0 {
			return "", fmt.Errorf("the endpoint is the approved WhatsApp sender")
		}
		target = whatsappRecipient(target)
	case "amazonsns":
		if c.Credentials["recipient_mode"] != "sms" || !awsReceiveRoute(c.Credentials) ||
			target == c.Credentials["source"] || len(e.AllowedSenders) != 0 {
			return "", fmt.Errorf("AWS SMS receiving requires SMS mode and a dedicated SNS topic and queue")
		}
	case "reddit":
		community, user, ok := redditModmailTarget(target)
		if !ok || c.Credentials["modmail_refresh_token"] == "" || len(e.AllowedSenders) != 0 {
			return "", fmt.Errorf("Reddit receiving requires the moderator OAuth grant and an approved Modmail participant")
		}
		target = community + "/" + user
	case "msteams":
		if c.Credentials["app_id"] == "" {
			return "", fmt.Errorf("Teams receiving requires a registered bot app")
		}
		needsSenders = true
	case "twitter":
		id, group, ok := xDMTarget(target)
		if !ok || (!group && len(e.AllowedSenders) != 0) {
			return "", fmt.Errorf("X receiving requires an approved user or group conversation ID")
		}
		needsSenders = group
		target = id
		if group {
			target = "group:" + id
		}
	case "textmagic":
		if !e164.MatchString(target) || target == c.Credentials["source"] ||
			!e164.MatchString(c.Credentials["source"]) || textMagicNumberID(c.Credentials["dedicated_number_id"]) == 0 ||
			len(e.AllowedSenders) != 0 {
			return "", fmt.Errorf("Textmagic receiving requires a dedicated number ID and distinct E.164 numbers")
		}
	case "plivo":
		if !e164.MatchString(target) || !e164.MatchString(c.Credentials["source"]) ||
			target == c.Credentials["source"] || !chatServiceID.MatchString(c.Credentials["auth_id"]) ||
			!fullCallbackURLValid(c.Credentials["receive_url"]) || !chatServiceID.MatchString(c.Credentials["receive_secret"]) ||
			len(c.Credentials["receive_secret"]) < 32 || len(e.AllowedSenders) != 0 {
			return "", fmt.Errorf("Plivo receiving requires distinct E.164 numbers, a public callback URL and a URL-safe secret of 32–128 characters")
		}
	case "twilio":
		if !e164.MatchString(target) || !e164.MatchString(c.Credentials["from_phone_number"]) ||
			target == c.Credentials["from_phone_number"] || !twilioAccountID.MatchString(c.Credentials["account_sid"]) {
			return "", fmt.Errorf("receiving requires distinct E.164 numbers and a Twilio Account SID")
		}
		if !fullCallbackURLValid(c.Credentials["receive_url"]) {
			return "", fmt.Errorf("receiving requires a public HTTPS callback URL")
		}
		if len(e.AllowedSenders) != 0 {
			return "", fmt.Errorf("the endpoint phone number is the approved SMS sender")
		}
	default:
		return "", fmt.Errorf("this notification service does not support receiving")
	}
	if len(e.AllowedSenders) > 100 || (needsSenders && len(e.AllowedSenders) == 0) {
		return "", fmt.Errorf("receiving requires 1–100 approved sender IDs for this endpoint")
	}
	senders := make(map[string]bool)
	for _, raw := range e.AllowedSenders {
		id := raw
		var valid bool
		switch c.Service {
		case "discord":
			valid = discordID(raw)
		case "telegram":
			number, err := strconv.ParseInt(raw, 10, 64)
			valid = err == nil && number > 0
			id = strconv.FormatInt(number, 10)
		case "slack":
			valid = slackUserID.MatchString(raw)
		case "matrix":
			valid = matrixUserID(raw)
		case "msteams":
			valid = teamsGUID(raw)
		case "twitter":
			valid = xUserID.MatchString(raw)
		case "googlechat":
			valid = googleChatUserID.MatchString(raw)
		case "lark":
			valid = larkOpenID.MatchString(raw)
		case "line":
			valid = lineUserID.MatchString(raw)
		case "mattermost", "rocketchat", "http", "dingding":
			valid = chatServiceID.MatchString(raw)
		}
		if !valid || senders[id] {
			return "", fmt.Errorf("approved sender IDs must be distinct, valid provider IDs")
		}
		senders[id] = true
	}
	return target, nil
}

// discordID checks the canonical decimal encoding used by the Discord API.
func discordID(raw string) bool {
	id, err := strconv.ParseUint(raw, 10, 64)
	return err == nil && id != 0 && strconv.FormatUint(id, 10) == raw
}

// validateTarget rejects malformed recipients without echoing private targets.
func validateTarget(service, format, target string) error {
	switch {
	case strings.Contains(format, "http(s)"):
		u, err := url.Parse(target)
		if err != nil || u.Host == "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return fmt.Errorf("target must be an http(s) URL without user information")
		}
	case format == "email":
		if _, err := mail.ParseAddress(target); err != nil || strings.ContainsAny(target, ",;") {
			return fmt.Errorf("target must be one email address")
		}
	case format == "phone number":
		if !phone.MatchString(target) {
			return fmt.Errorf("target must be one phone number")
		}
	case service == "dashboard":
		if !dashboardRef.MatchString(target) {
			return fmt.Errorf("target must be a dashboard ID or slug")
		}
	case service == "whatsapp":
		if whatsappRecipient(target) == "" {
			return fmt.Errorf("target must be an international phone number or WhatsApp business-scoped user ID")
		}
	case service == "telegram":
		n, err := strconv.ParseInt(target, 10, 64)
		if err != nil || n == 0 {
			return fmt.Errorf("target must be a nonzero signed chat ID")
		}
	case service == "twitter":
		if _, _, ok := xDMTarget(target); !ok {
			return fmt.Errorf("target must be a numeric user ID or group:conversation-id")
		}
	case service == "amazonsns":
		if !strings.HasPrefix(target, "arn:") || !strings.Contains(target, ":sns:") {
			return fmt.Errorf("target must be an SNS topic ARN")
		}
	case service == "googlechat":
		if strings.ContainsAny(target, "/ ") {
			return fmt.Errorf("target must be a bare space ID")
		}
	case service == "webpush":
		var sub struct {
			Endpoint string `json:"endpoint"`
			Keys     struct {
				P256dh string `json:"p256dh"`
				Auth   string `json:"auth"`
			} `json:"keys"`
		}
		if json.Unmarshal([]byte(target), &sub) != nil || sub.Keys.P256dh == "" || sub.Keys.Auth == "" || validateTarget("http", "http(s)", sub.Endpoint) != nil {
			return fmt.Errorf("target must be a web push subscription with endpoint and keys")
		}
	case service == "lark":
		var r struct {
			ID   string `json:"id"`
			Type string `json:"type"`
		}
		if json.Unmarshal([]byte(target), &r) != nil || r.ID == "" || (r.Type != "chat_id" && r.Type != "open_id" && r.Type != "user_id" && r.Type != "union_id" && r.Type != "email") {
			return fmt.Errorf("target must contain id and type (chat_id, open_id, user_id, union_id or email)")
		}
	case service == "syslog":
		var r struct {
			Network string `json:"network"`
			Address string `json:"address"`
		}
		if json.Unmarshal([]byte(target), &r) != nil || r.Address == "" || (r.Network != "udp" && r.Network != "tcp" && r.Network != "unix" && r.Network != "unixgram") {
			return fmt.Errorf("target must contain a syslog network and address")
		}
	}
	return nil
}

// validateCredentials checks settings used as protocol addresses or options.
func validateCredentials(c Config) error {
	if c.Service == "reddit" && c.Credentials["modmail_refresh_token"] == "" &&
		(strings.TrimSpace(c.Credentials["user_name"]) == "" || strings.TrimSpace(c.Credentials["password"]) == "") {
		return fmt.Errorf("Reddit requires a moderator refresh token or the legacy username and password")
	}
	if c.Service == "dingding" && ((c.Credentials["app_id"] == "") != (c.Credentials["app_secret"] == "")) {
		return fmt.Errorf("DingTalk requires both the app Client ID and app secret")
	}
	if mode := c.Credentials["recipient_mode"]; c.Service == "pushbullet" && mode != "" && mode != "device" && mode != "chat" {
		return fmt.Errorf("Pushbullet recipient mode must be device or chat")
	}
	if mode := c.Credentials["recipient_mode"]; c.Service == "amazonsns" && mode != "" &&
		(mode != "sms" || !e164.MatchString(c.Credentials["source"]) || c.Credentials["region"] == "") {
		return fmt.Errorf("AWS SMS mode requires an E.164 origination number and region")
	}
	if c.Service == "msteams" && c.Credentials["app_id"] != "" &&
		(!teamsGUID(c.Credentials["app_id"]) || !teamsGUID(c.Credentials["tenant_id"]) ||
			c.Credentials["app_secret"] == "" || !teamsServiceURL(c.Credentials["service_url"])) {
		return fmt.Errorf("Teams bot mode requires application and tenant IDs, a client secret and Bot Connector service URL")
	}
	if c.Service == "whatsapp" && !metaNumericID.MatchString(c.Credentials["phone_number_id"]) {
		return fmt.Errorf("WhatsApp requires a numeric business phone number ID")
	}
	for _, k := range []string{"server_url", "homeserver"} {
		if v := c.Credentials[k]; v != "" && validateTarget("http", "http(s)", v) != nil {
			return fmt.Errorf("notification %s must be an http(s) URL", k)
		}
	}
	for _, k := range []string{"sender_address", "from_address"} {
		if v := c.Credentials[k]; v != "" && (strings.ContainsAny(v, "\r\n\x00") || validateTarget("mail", "email", v) != nil) {
			return fmt.Errorf("notification %s must be one email address", k)
		}
	}
	if c.Service == "mail" {
		host, port, err := net.SplitHostPort(c.Credentials["smtp_host"])
		n, numberErr := strconv.Atoi(port)
		if err != nil || numberErr != nil || host == "" || n < 1 || n > 65535 {
			return fmt.Errorf("notification smtp_host requires host:port")
		}
	}
	for key, allowed := range map[string][]string{"auth_type": {"bot", "oauth2"}, "body_format": {"text", "html"}, "mode": {"transactional", "bulk", "sandbox"}, "wrap_text": {"true", "false"}, "urgency": {"high", "low"}, "notification_type": {"incident"}, "scheme": {"http", "https"}} {
		if value := c.Credentials[key]; value != "" {
			valid := false
			for _, option := range allowed {
				if option == value {
					valid = true
				}
			}
			if !valid {
				return fmt.Errorf("notification %s must be %s", key, strings.Join(allowed, " or "))
			}
		}
	}
	if c.Service == "dashboard" {
		if v := c.Credentials["style"]; v != "" && v != "toast" && v != "fullscreen" {
			return fmt.Errorf("notification dashboard style must be toast or fullscreen")
		}
		if v := c.Credentials["level"]; v != "" && v != "info" && v != "success" && v != "warning" && v != "error" {
			return fmt.Errorf("notification dashboard level must be info, success, warning or error")
		}
		if v := c.Credentials["speak"]; v != "" && v != "true" && v != "false" {
			return fmt.Errorf("notification dashboard speak must be true or false")
		}
		if v := c.Credentials["duration"]; v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 86400 {
				return fmt.Errorf("notification dashboard duration must be an integer from 0 to 86400")
			}
		}
	}
	if c.Service == "mailgun" && c.Credentials["region"] != "" && c.Credentials["region"] != "us" && c.Credentials["region"] != "eu" {
		return fmt.Errorf("notification Mailgun region must be us or eu")
	}
	if c.Service == "mailtrap" && c.Credentials["mode"] == "sandbox" && c.Credentials["inbox_id"] == "" {
		return fmt.Errorf("notification Mailtrap sandbox requires inbox_id")
	}
	if c.Service == "mattermost" && c.Credentials["token"] == "" && (c.Credentials["user_name"] == "" || c.Credentials["password"] == "") {
		return fmt.Errorf("notification Mattermost requires a token or user name and password")
	}
	for key, max := range map[string]int{"priority": 191, "ttl": 2419200} {
		if value := c.Credentials[key]; value != "" {
			n, err := strconv.Atoi(value)
			if err != nil || n < 0 || n > max {
				return fmt.Errorf("notification %s must be an integer from 0 to %d", key, max)
			}
		}
	}
	if strings.ContainsAny(c.Credentials["tag"], " \r\n\x00") {
		return fmt.Errorf("notification syslog tag must not contain spaces, line breaks or NUL")
	}
	if c.Service == "fcm" || c.Service == "googlechat" {
		var account struct {
			Type    string `json:"type"`
			Email   string `json:"client_email"`
			Key     string `json:"private_key"`
			Project string `json:"project_id"`
		}
		if json.Unmarshal([]byte(c.Credentials["credentials_json"]), &account) != nil || account.Type != "service_account" || account.Email == "" || account.Key == "" {
			return fmt.Errorf("notification Google credentials require inline service_account JSON with client_email and private_key")
		}
		if c.Service == "fcm" && account.Project == "" && c.Credentials["project_id"] == "" {
			return fmt.Errorf("notification Firebase credentials require project_id")
		}
	}
	if c.Service == "rocketchat" {
		u, err := url.Parse(c.Credentials["scheme"] + "://" + c.Credentials["server_host"])
		if err != nil || u.Host == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("notification Rocket.Chat server_host requires a host with optional port")
		}
	}

	if c.Service == "http" {
		method := c.Credentials["method"]
		if method != "" && method != "POST" && method != "PUT" {
			return fmt.Errorf("notification HTTP method must be POST or PUT")
		}
		var headers map[string]string
		if v := c.Credentials["headers_json"]; v != "" && json.Unmarshal([]byte(v), &headers) != nil {
			return fmt.Errorf("notification HTTP headers must map names to string values")
		}
		for key, value := range headers {
			if key == "" || strings.ContainsAny(key, " ()<>@,;:\"/[]?={}\t\r\n\x00") || strings.ContainsAny(value, "\r\n\x00") {
				return fmt.Errorf("notification HTTP headers contain an invalid name or value")
			}
		}
	}
	return nil
}

// configMap normalizes structured values before returning or restoring secrets.
func configMap(c Config, cfg map[string]any) {
	raw, _ := json.Marshal(c)
	var normalized map[string]any
	_ = json.Unmarshal(raw, &normalized)
	for k := range cfg {
		delete(cfg, k)
	}
	for k, v := range normalized {
		cfg[k] = v
	}
}

// MaskConfig redacts credentials and every provider target while retaining IDs.
func MaskConfig(cfg map[string]any) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	c, err := decode(raw)
	if err != nil {
		return err
	}
	s, ok := serviceFor(c.Service)
	if !ok {
		return fmt.Errorf("unknown notification service")
	}
	for _, f := range s.ConfigSpec {
		if f.Control == "password" && c.Credentials[f.ID] != "" {
			c.Credentials[f.ID] = Mask
		}
	}
	// HTTP headers can contain authentication, even when entered as ordinary JSON.
	if c.Credentials["headers_json"] != "" {
		c.Credentials["headers_json"] = Mask
	}
	for i := range c.Endpoints {
		if c.Endpoints[i].Target != "" {
			c.Endpoints[i].Target = Mask
		}
		if len(c.Endpoints[i].AllowedSenders) > 0 {
			c.Endpoints[i].AllowedSenders = []string{Mask}
		}
	}
	configMap(c, cfg)
	return nil
}

// RestoreConfig binds unchanged target masks to IDs, never row positions.
func RestoreConfig(cfg, stored map[string]any) error {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	c, err := decode(raw)
	if err != nil {
		return err
	}
	var old Config
	if stored != nil {
		raw, err = json.Marshal(stored)
		if err != nil {
			return err
		}
		old, err = decode(raw)
		if err != nil {
			return err
		}
		if old.Service != c.Service {
			return fmt.Errorf("notification service type is fixed; create a new service")
		}
	}
	for k, v := range c.Credentials {
		if v == Mask {
			value := old.Credentials[k]
			if value == "" {
				return fmt.Errorf("re-enter notification credential %q", k)
			}
			c.Credentials[k] = value
		}
	}
	endpoints := map[string]Endpoint{}
	for _, e := range old.Endpoints {
		endpoints[e.ID] = e
	}
	for i, e := range c.Endpoints {
		if e.Target == Mask {
			value := endpoints[e.ID].Target
			if value == "" {
				return fmt.Errorf("re-enter target for notification endpoint %q", e.ID)
			}
			c.Endpoints[i].Target = value
		}
		if len(e.AllowedSenders) == 1 && e.AllowedSenders[0] == Mask {
			saved := endpoints[e.ID]
			if len(saved.AllowedSenders) == 0 || saved.Target != c.Endpoints[i].Target {
				return fmt.Errorf("re-enter approved senders for endpoint %q", e.ID)
			}
			c.Endpoints[i].AllowedSenders = saved.AllowedSenders
		}
	}
	configMap(c, cfg)
	return nil
}

// KindDef reuses encrypted connection settings and their permission checks.
func KindDef() integrations.ConnectionKind {
	options := []flow.Option{}
	for _, s := range Services() {
		options = append(options, flow.Option{Value: s.ID, Label: s.Label})
	}
	return integrations.ConnectionKind{Kind: Kind, Label: "Notification service", Factory: New, MaskConfig: MaskConfig, RestoreConfig: RestoreConfig,
		ConfigSpec: []flow.FieldSpec{{ID: "service", Label: "Service", Type: flow.FieldSelect, Required: true, Options: options}, {ID: "credentials", Label: "Credentials", Type: flow.FieldJSON, Help: "Service-specific settings. Settings → Notifications provides named fields."}, {ID: "endpoints", Label: "Allowed endpoints", Type: flow.FieldJSON, Required: true, Help: "Array of {id, label, target}. Settings → Notifications provides endpoint rows."}},
		Validate: func(raw []byte) error {
			c, err := decode(raw)
			if err != nil {
				return err
			}
			return c.Validate()
		}}
}

// EndpointList reads only the public allowlist identities from stored settings.
func EndpointList(raw []byte) ([]Endpoint, error) {
	c, err := decode(raw)
	if err != nil {
		return nil, err
	}
	out := make([]Endpoint, 0, len(c.Endpoints))
	for _, e := range c.Endpoints {
		out = append(out, Endpoint{ID: e.ID, Label: e.Label, Receive: e.Receive})
	}
	return out, nil
}
