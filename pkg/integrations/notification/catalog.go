// Package notification sends to endpoints approved in encrypted settings.
package notification

import "github.com/grmrgecko/karakuri/pkg/flow"

// Service describes one upstream provider and its settings fields.
type Service struct {
	ID              string           `json:"id"`
	Label           string           `json:"label"`
	ConfigSpec      []flow.FieldSpec `json:"config_spec"`
	TargetFormat    string           `json:"target_format"`
	TargetExample   string           `json:"target_example"`
	ReceiveSetup    string           `json:"receive_setup,omitempty"`
	ReceiveSenders  string           `json:"receive_senders,omitempty"`
	ReceiveWebhook  bool             `json:"receive_webhook,omitempty"`
	SupportsReceive bool             `json:"supports_receive,omitempty"`
	Unavailable     string           `json:"unavailable,omitempty"`
}

var emailReceiveSecretField = flow.FieldSpec{
	ID: "receive_secret", Label: "Receive secret", Type: flow.FieldString, Control: "password",
	Help: "Use a private secret shared with the relay that verifies incoming mail.",
}

// services preserves the original 36 notification service IDs, plus
// Karakuri's own dashboard alerts.
var services = []Service{
	{ID: "dashboard", ReceiveSetup: "Dashboard alerts are send-only. Use dashboard actions to trigger flows.", Label: "Karakuri dashboard", TargetFormat: "dashboard ID or slug", TargetExample: "hallway-panel", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "style", Label: "Style", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "level", Label: "Level", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "duration", Label: "Duration (seconds)", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "speak", Label: "Read aloud", Type: flow.FieldString, Required: false, Control: ""},
	}},
	{ID: "amazonses", SupportsReceive: true, ReceiveWebhook: true, ReceiveSetup: "Use an SES receipt rule with SNS and a dedicated SQS queue, or a signed mail relay. Use the receiving mailbox as the outbound From address.", Label: "Amazon SES", TargetFormat: "email", TargetExample: "alerts@example.com", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "access_key_id", Label: "Access key ID", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "secret_key", Label: "Secret key", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "region", Label: "Region", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "sender_address", Label: "Sender address", Type: flow.FieldString, Required: true, Control: ""},
		emailReceiveSecretField,
		{ID: "receive_topic_arn", Label: "Inbound SNS topic ARN", Type: flow.FieldString, Help: "Use the SNS topic that publishes incoming messages to the dedicated queue."},
		{ID: "receive_queue_url", Label: "Inbound SQS queue URL", Type: flow.FieldString, Help: "Use the dedicated queue subscribed to inbound messages."},
	}},
	{ID: "amazonsns", Label: "Amazon SNS / AWS SMS", SupportsReceive: true, ReceiveSetup: "Select SMS recipient mode and configure an inbound SNS topic and its dedicated SQS subscription.", TargetFormat: "topic ARN or E.164 SMS destination", TargetExample: "arn:aws:sns:us-east-1:123456789012:alerts", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "access_key_id", Label: "Access key ID", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "secret_key", Label: "Secret key", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "region", Label: "Region", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "receive_topic_arn", Label: "Inbound SNS topic ARN", Type: flow.FieldString, Help: "Use the SNS topic that publishes incoming messages to the dedicated queue."},
		{ID: "receive_queue_url", Label: "Inbound SQS queue URL", Type: flow.FieldString, Help: "Use the dedicated queue subscribed to inbound messages."},
		{ID: "recipient_mode", Label: "Recipient mode", Type: flow.FieldString, Help: "Enter sms for AWS End User Messaging. Leave blank for SNS topic publishing."},
		{ID: "source", Label: "SMS origination number", Type: flow.FieldString, Help: "Use your AWS messaging number in E.164 format."},
	}},
	{ID: "bark", ReceiveSetup: "Bark delivers push notifications. Use an HTTP bridge for custom app replies.", Label: "Bark", TargetFormat: "http(s) server URL", TargetExample: "https://api.day.app/", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "device_key", Label: "Device key", Type: flow.FieldString, Required: true, Control: "password"},
	}},
	{ID: "dingding", Label: "DingTalk", SupportsReceive: true, ReceiveSetup: "Configure an enterprise app robot in Stream Mode. Group messages must mention the robot.", ReceiveSenders: "Comma-separated employee IDs. Required in groups. A direct endpoint uses its target employee ID.", TargetFormat: "robot access token, user:employee-id, or group:conversation-id", TargetExample: "robot-token", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "secret", Label: "Secret", Type: flow.FieldString, Required: false, Control: "password"},
		{ID: "app_id", Label: "App Client ID", Type: flow.FieldString, Help: "Set for a Stream Mode app robot."},
		{ID: "app_secret", Label: "App secret", Type: flow.FieldString, Control: "password"},
		{ID: "corp_id", Label: "Organization ID", Type: flow.FieldString, Help: "Required when receiving. Use the enterprise CorpID."},
	}},
	{ID: "discord", SupportsReceive: true, ReceiveSenders: "Comma-separated Discord user IDs. Required for every receiving endpoint.", Label: "Discord", TargetFormat: "channel ID", TargetExample: "123456789012345678", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "token", Label: "Token", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "auth_type", Label: "Auth type", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "receive_message_content", Label: "Receive ordinary server messages", Type: flow.FieldString, Control: "", Help: "Set true only if Message Content is enabled for the Discord bot. Otherwise receiving is limited to DMs and messages Discord exposes without it."},
	}},
	{ID: "fcm", ReceiveSetup: "Firebase Cloud Messaging delivers downstream push. Use an HTTP bridge to receive messages from your app.", Label: "Firebase Cloud Messaging", TargetFormat: "device registration token", TargetExample: "fcm-registration-token", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "credentials_json", Label: "Credentials JSON", Type: flow.FieldText, Required: true, Control: "password"},
		{ID: "project_id", Label: "Project ID", Type: flow.FieldString, Required: false, Control: ""},
	}},
	{ID: "googlechat", SupportsReceive: true, ReceiveWebhook: true, ReceiveSetup: "Configure a Google Chat app HTTP endpoint with URL authentication audience. Group messages must be addressed to the app.", ReceiveSenders: "Comma-separated Google Chat user resource names, such as users/123456789.", Label: "Google Chat", TargetFormat: "bare space ID", TargetExample: "AAAA12345", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "credentials_json", Label: "Credentials JSON", Type: flow.FieldText, Required: true, Control: "password"},
		{ID: "receive_url", Label: "Public receive URL", Type: flow.FieldString, Help: "Set this exact HTTPS URL as the Chat app HTTP endpoint. Use the same Cloud project as the credentials."},
	}},
	{ID: "http", ReceiveWebhook: true, SupportsReceive: true, ReceiveSenders: "Comma-separated peer IDs accepted from signed bridge requests.", ReceiveSetup: "Sign the JSON event with the receive secret. The target URL receives replies.", Label: "HTTP webhook", TargetFormat: "http(s) webhook URL", TargetExample: "https://example.com/notify", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "headers_json", Label: "Headers JSON", Type: flow.FieldText, Required: false, Control: "password"},
		{ID: "method", Label: "Method", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "receive_secret", Label: "Receive secret", Type: flow.FieldString, Control: "password", Help: "Required for receiving signed JSON events."},
	}},
	{ID: "lark", SupportsReceive: true, ReceiveSetup: "Enable long connection delivery for message events in your custom app. Lark delivers group text according to the app’s scopes.", ReceiveSenders: "Comma-separated Lark open user IDs. Required in direct and group chats.", Label: "Lark custom app", TargetFormat: "JSON receiver descriptor", TargetExample: "{\"type\":\"chat_id\",\"id\":\"oc_xxx\"}", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "app_id", Label: "App ID", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "app_secret", Label: "App secret", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "tenant_key", Label: "Tenant key", Type: flow.FieldString, Control: "password", Help: "Required when receiving events. Copy the tenant key for this app’s workspace."},
	}},
	{ID: "lark-webhook", ReceiveSetup: "Webhook robots send only. Select Lark to configure an interactive app.", Label: "Lark webhook", TargetFormat: "http(s) webhook URL", TargetExample: "https://open.larksuite.com/open-apis/bot/v2/hook/token", Unavailable: "", ConfigSpec: []flow.FieldSpec{}},
	{ID: "line", ReceiveWebhook: true, SupportsReceive: true, ReceiveSenders: "Comma-separated LINE user IDs. Required for group and room endpoints.", ReceiveSetup: "Set this connection’s callback URL as the Messaging API channel webhook.", Label: "LINE Messaging API", TargetFormat: "user, group or room ID", TargetExample: "U0123456789abcdef0123456789abcdef", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "channel_secret", Label: "Channel secret", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "channel_access_token", Label: "Channel access token", Type: flow.FieldString, Required: true, Control: "password"},
	}},
	{ID: "line-notify", Label: "LINE Notify", TargetFormat: "access token", TargetExample: "line-notify-token", Unavailable: "LINE Notify was retired on March 31, 2025. Use the LINE bot service.", ConfigSpec: []flow.FieldSpec{}},
	{ID: "mail", SupportsReceive: true, ReceiveWebhook: true, ReceiveSetup: "Use a signed delivery relay that verifies incoming mail. Set the outbound From address to the receiving mailbox.", Label: "SMTP mail", TargetFormat: "email", TargetExample: "alerts@example.com", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "sender_address", Label: "Sender address", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "smtp_host", Label: "SMTP host", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "identity", Label: "Identity", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "user_name", Label: "User name", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "password", Label: "Password", Type: flow.FieldString, Required: false, Control: "password"},
		{ID: "auth_host", Label: "Auth host", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "body_format", Label: "Body format", Type: flow.FieldString, Required: false, Control: ""},
		emailReceiveSecretField,
	}},
	{ID: "mailgun", SupportsReceive: true, ReceiveWebhook: true, ReceiveSetup: "Use a Mailgun store route with a signing key and private callback token, or a signed mail relay. Set the outbound From address to the receiving mailbox.", Label: "Mailgun", TargetFormat: "email", TargetExample: "alerts@example.com", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "domain", Label: "Domain", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "api_key", Label: "API key", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "sender_address", Label: "Sender address", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "region", Label: "Region", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "receive_secret", Label: "Receive secret", Type: flow.FieldString, Control: "password", Help: "Use this as the token query parameter for a Mailgun store route, or as the shared secret for a verified mail relay."},
		{ID: "receive_signing_key", Label: "Mailgun webhook signing key", Type: flow.FieldString, Control: "password", Help: "Set for a Mailgun store route. Leave blank for a signed mail relay."},
	}},
	{ID: "mailtrap", SupportsReceive: true, ReceiveWebhook: true, ReceiveSetup: "Use a signed delivery relay that verifies incoming mail. Set the outbound From address to the receiving mailbox.", Label: "Mailtrap", TargetFormat: "email", TargetExample: "alerts@example.com", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "api_key", Label: "API key", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "sender_address", Label: "Sender address", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "sender_name", Label: "Sender name", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "mode", Label: "Mode", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "inbox_id", Label: "Inbox ID", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "body_format", Label: "Body format", Type: flow.FieldString, Required: false, Control: ""},
		emailReceiveSecretField,
	}},
	{ID: "matrix", SupportsReceive: true, ReceiveSenders: "Comma-separated Matrix user IDs, such as @person:example.com.", ReceiveSetup: "Join the room with a dedicated bot account. Bot receiving supports unencrypted rooms.", Label: "Matrix", TargetFormat: "room ID", TargetExample: "!room:example.com", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "user_id", Label: "User ID", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "homeserver", Label: "Homeserver", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "access_token", Label: "Access token", Type: flow.FieldString, Required: true, Control: "password"},
	}},
	{ID: "mattermost", SupportsReceive: true, ReceiveSenders: "Comma-separated Mattermost user IDs. Required for receiving.", ReceiveSetup: "Use an access token for a bot that can read and reply in this channel.", Label: "Mattermost", TargetFormat: "channel ID", TargetExample: "channel-id", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "server_url", Label: "Server URL", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "token", Label: "Token", Type: flow.FieldString, Required: false, Control: "password"},
		{ID: "user_name", Label: "User name", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "password", Label: "Password", Type: flow.FieldString, Required: false, Control: "password"},
	}},
	{ID: "msteams", Label: "Microsoft Teams", SupportsReceive: true, ReceiveWebhook: true, ReceiveSetup: "Register a single-tenant bot with the Teams channel and use its installed conversation ID. Group and channel messages must mention the bot.", ReceiveSenders: "Comma-separated Microsoft Entra object IDs for approved users.", TargetFormat: "http(s) channel webhook URL or installed bot conversation ID", TargetExample: "https://example.webhook.office.com/xxx", ConfigSpec: []flow.FieldSpec{
		{ID: "wrap_text", Label: "Wrap text", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "app_id", Label: "Bot application ID", Type: flow.FieldString, Help: "Set for a Teams bot. Leave blank for an outgoing channel webhook."},
		{ID: "app_secret", Label: "Bot application secret", Type: flow.FieldString, Control: "password"},
		{ID: "tenant_id", Label: "Microsoft Entra tenant ID", Type: flow.FieldString},
		{ID: "service_url", Label: "Bot Connector service URL", Type: flow.FieldString, Help: "Use the serviceUrl from your app’s Teams activities."},
	}},
	{ID: "pagerduty", ReceiveSetup: "PagerDuty sends incidents. Incident webhooks carry lifecycle events.", Label: "PagerDuty", TargetFormat: "PagerDuty service ID", TargetExample: "P12345", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "token", Label: "Token", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "from_address", Label: "From address", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "urgency", Label: "Urgency", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "priority_id", Label: "Priority ID", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "notification_type", Label: "Notification type", Type: flow.FieldString, Required: false, Control: ""},
	}},
	{ID: "plivo", SupportsReceive: true, ReceiveWebhook: true, ReceiveSetup: "Use the E.164 number as Source. Set a public receive URL and a secret token for your Plivo application’s POST callback.", Label: "Plivo SMS", TargetFormat: "phone number", TargetExample: "+15551234567", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "auth_id", Label: "Auth ID", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "auth_token", Label: "Auth token", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "source", Label: "Source", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "receive_url", Label: "Public receive URL", Type: flow.FieldString, Help: "Use the public HTTPS URL for this connection, without a query string."},
		{ID: "receive_secret", Label: "Receive secret", Type: flow.FieldString, Control: "password", Help: "Append this secret as the token query parameter in the Plivo application URL."},
	}},
	{ID: "pushbullet", Label: "Pushbullet", SupportsReceive: true, ReceiveSetup: "Select chat recipient mode and use an existing Pushbullet contact’s email address as the endpoint target.", TargetFormat: "device nickname or contact email", TargetExample: "Phone", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "api_token", Label: "Api token", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "recipient_mode", Label: "Recipient mode", Type: flow.FieldString, Help: "Use chat for registered contacts. Leave blank or enter device for device nicknames."},
	}},
	{ID: "pushbullet-sms", ReceiveSetup: "Pushbullet SMS sends through a paired phone. For two-way SMS, choose an SMS provider with bot receiving.", Label: "Pushbullet SMS", TargetFormat: "phone number", TargetExample: "+15551234567", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "api_token", Label: "Api token", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "device_nickname", Label: "Device nickname", Type: flow.FieldString, Required: true, Control: ""},
	}},
	{ID: "pushover", ReceiveSetup: "Pushover sends push notifications and supports receipt acknowledgements.", Label: "Pushover", TargetFormat: "user/group key", TargetExample: "recipient-key", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "app_token", Label: "App token", Type: flow.FieldString, Required: true, Control: "password"},
	}},
	{ID: "reddit", Label: "Reddit", SupportsReceive: true, ReceiveSetup: "Use an approved moderator OAuth grant and a modmail:community/username endpoint for community Modmail.", TargetFormat: "username or modmail:community/username", TargetExample: "recipient_name", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "client_id", Label: "Client ID", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "client_secret", Label: "Client secret", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "user_name", Label: "User name", Type: flow.FieldString, Help: "Used for legacy private messages."},
		{ID: "password", Label: "Password", Type: flow.FieldString, Control: "password", Help: "Used for legacy private messages."},
		{ID: "modmail_refresh_token", Label: "Moderator refresh token", Type: flow.FieldString, Control: "password", Help: "Use an approved OAuth grant with identity and modmail scopes."},
	}},
	{ID: "rocketchat", SupportsReceive: true, ReceiveSenders: "Comma-separated Rocket.Chat user IDs. Required for receiving.", ReceiveSetup: "Use the room ID and an unencrypted room on Rocket.Chat 8.9 or later.", Label: "Rocket.Chat", TargetFormat: "channel name or room ID", TargetExample: "general", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "server_host", Label: "Server host", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "scheme", Label: "Scheme", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "user_id", Label: "User ID", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "token", Label: "Token", Type: flow.FieldString, Required: true, Control: "password"},
	}},
	{ID: "sendgrid", SupportsReceive: true, ReceiveWebhook: true, ReceiveSetup: "Use a signed Inbound Parse webhook in raw MIME mode or a signed mail relay. Use the receiving mailbox as the outbound From address.", Label: "SendGrid", TargetFormat: "email", TargetExample: "alerts@example.com", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "api_key", Label: "API key", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "sender_address", Label: "Sender address", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "sender_name", Label: "Sender name", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "body_format", Label: "Body format", Type: flow.FieldString, Required: false, Control: ""},
		emailReceiveSecretField,
		{ID: "receive_public_key", Label: "Parse signature public key", Type: flow.FieldString, Help: "Use the Base64 public key from the Inbound Parse security policy."},
	}},
	{ID: "slack", SupportsReceive: true, ReceiveSenders: "Comma-separated Slack member IDs for this conversation.", ReceiveSetup: "Enable Socket Mode and bot message events for the Slack app.", Label: "Slack", TargetFormat: "channel ID", TargetExample: "C12345", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "api_token", Label: "Api token", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "app_id", Label: "Slack app ID", Type: flow.FieldString, Help: "Required for receiving."},
		{ID: "app_token", Label: "Socket Mode app token", Type: flow.FieldString, Control: "password", Help: "Required for receiving. Use an xapp token with connections:write."},
	}},
	{ID: "syslog", ReceiveSetup: "Syslog sends log records.", Label: "Syslog", TargetFormat: "JSON dial endpoint", TargetExample: "{\"network\":\"udp\",\"address\":\"localhost:514\"}", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "priority", Label: "Priority", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "tag", Label: "Tag", Type: flow.FieldString, Required: false, Control: ""},
	}},
	{ID: "telegram", SupportsReceive: true, ReceiveSenders: "Comma-separated Telegram user IDs. Required for groups. Leave blank to accept the owner of a private chat.", Label: "Telegram", TargetFormat: "signed integer chat ID", TargetExample: "-1001234567890", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "api_token", Label: "Api token", Type: flow.FieldString, Required: true, Control: "password"},
	}},
	{ID: "textmagic", SupportsReceive: true, ReceiveSetup: "Use a dedicated Textmagic number and its resource ID. The endpoint phone number is the approved sender.", Label: "TextMagic", TargetFormat: "phone number", TargetExample: "+15551234567", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "user_name", Label: "User name", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "api_key", Label: "API key", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "source", Label: "Dedicated sending number", Type: flow.FieldString, Help: "Use the dedicated number in E.164 format for two-way messaging."},
		{ID: "dedicated_number_id", Label: "Dedicated number ID", Type: flow.FieldString, Help: "Required for receiving. Find the numeric resource ID in the Textmagic API."},
	}},
	{ID: "twilio", ReceiveWebhook: true, SupportsReceive: true, ReceiveSetup: "Enter a public HTTPS callback URL for this connection. The endpoint phone number is the approved sender.", Label: "Twilio SMS", TargetFormat: "phone number", TargetExample: "+15551234567", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "account_sid", Label: "Account SID", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "auth_token", Label: "Auth token", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "from_phone_number", Label: "From phone number", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "receive_url", Label: "Public receive URL", Type: flow.FieldString, Control: "", Help: "Use your externally reachable HTTPS origin followed by /api/notification_ingress/<connection ID>. Save the service first to obtain its ID."},
	}},
	{ID: "twitter", Label: "Twitter / X", SupportsReceive: true, ReceiveSetup: "Use an X app with approved read, write and Direct Message access. Karakuri polls unencrypted DM events.", ReceiveSenders: "Comma-separated X user IDs. Required for groups. Direct endpoints use their target user ID.", TargetFormat: "numeric user ID or group:conversation-id", TargetExample: "12345678", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "consumer_key", Label: "Consumer key", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "consumer_secret", Label: "Consumer secret", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "access_token", Label: "Access token", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "access_token_secret", Label: "Access token secret", Type: flow.FieldString, Required: true, Control: "password"},
	}},
	{ID: "viber", ReceiveWebhook: true, SupportsReceive: true, ReceiveSetup: "Register this connection’s public HTTPS callback URL with your Viber bot. The endpoint target is the approved user ID.", Label: "Viber", TargetFormat: "subscribed user ID", TargetExample: "viber-user-id", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "app_key", Label: "App key", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "sender_name", Label: "Sender name", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "sender_avatar", Label: "Sender avatar", Type: flow.FieldString, Required: false, Control: ""},
	}},
	{ID: "webpush", ReceiveSetup: "Web Push delivers browser notifications. Use an HTTP bridge to receive messages from your web app.", Label: "Web Push", TargetFormat: "JSON subscription", TargetExample: "{\"endpoint\":\"https://push.example.com/subscription\",\"keys\":{\"p256dh\":\"base64url\",\"auth\":\"base64url\"}}", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "vapid_public_key", Label: "VAPID public key", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "vapid_private_key", Label: "VAPID private key", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "subscriber", Label: "Subscriber", Type: flow.FieldString, Required: false, Control: ""},
		{ID: "ttl", Label: "TTL", Type: flow.FieldString, Required: false, Control: ""},
	}},
	{ID: "wechat", SupportsReceive: true, ReceiveWebhook: true, ReceiveSetup: "Configure Safe Mode (encrypted XML) in your Official Account. The account needs the customer service messaging permission.", Label: "WeChat", TargetFormat: "OpenID", TargetExample: "wechat-openid", Unavailable: "", ConfigSpec: []flow.FieldSpec{
		{ID: "app_id", Label: "App ID", Type: flow.FieldString, Required: true, Control: ""},
		{ID: "app_secret", Label: "App secret", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "token", Label: "Token", Type: flow.FieldString, Required: false, Control: "password"},
		{ID: "encoding_aes_key", Label: "Encoding AES key", Type: flow.FieldString, Required: false, Control: "password"},
		{ID: "official_account_id", Label: "Official Account original ID", Type: flow.FieldString, Help: "Required for receiving. Use the account original ID starting with gh_."},
	}},
	{ID: "whatsapp", ReceiveWebhook: true, Label: "WhatsApp Business Cloud", SupportsReceive: true, ReceiveSetup: "Subscribe your Meta app to WhatsApp messages and configure its webhook with this callback URL and verify token.", TargetFormat: "international phone number or business-scoped user ID", TargetExample: "+15551234567", ConfigSpec: []flow.FieldSpec{
		{ID: "access_token", Label: "Access token", Type: flow.FieldString, Required: true, Control: "password"},
		{ID: "phone_number_id", Label: "Business phone number ID", Type: flow.FieldString, Required: true},
		{ID: "business_account_id", Label: "WhatsApp business account ID", Type: flow.FieldString, Help: "Required to receive messages."},
		{ID: "app_secret", Label: "Meta app secret", Type: flow.FieldString, Control: "password", Help: "Required to receive messages."},
		{ID: "verify_token", Label: "Webhook verify token", Type: flow.FieldString, Control: "password", Help: "Set the same secret in Karakuri and the Meta webhook configuration."},
	}},
}

// Services returns the stable settings catalog without credentials.
func Services() []Service {
	out := append([]Service(nil), services...)
	for i := range out {
		out[i].ConfigSpec = append([]flow.FieldSpec(nil), out[i].ConfigSpec...)
		for j := range out[i].ConfigSpec {
			f := &out[i].ConfigSpec[j]
			if f.Help != "" {
				continue
			}
			f.Help = credentialHelp[out[i].ID+"."+f.ID]
			if f.Help == "" {
				f.Help = credentialHelp[f.ID]
			}
		}
	}
	return out
}

// serviceFor resolves a provider before any sender is constructed.
func serviceFor(id string) (Service, bool) {
	for _, s := range services {
		if s.ID == id {
			return s, true
		}
	}
	return Service{}, false
}

var credentialHelp = map[string]string{
	"method": "POST (default) or PUT.", "auth_type": "bot (default) or oauth2.", "body_format": "text or html. SMTP defaults to text; Mailtrap and SendGrid default to html.",
	"mode": "transactional (default), bulk or sandbox.", "mailgun.region": "us (default) or eu.", "wrap_text": "true (default) or false.", "urgency": "high (default) or low.", "notification_type": "incident (default).", "scheme": "http or https.",
	"dashboard.style": "toast (default) or fullscreen.", "dashboard.level": "info (default), success, warning or error.", "dashboard.duration": "Seconds from 0 to 86400; 0 keeps the alert until cleared; defaults to 10.", "dashboard.speak": "true to have open viewers read the alert aloud; defaults to false.",
	"smtp_host": "Host and port, for example smtp.example.com:587. STARTTLS is used when offered.", "auth_host": "Authentication host; defaults to the SMTP host.", "headers_json": "JSON object mapping header names to values. Values are masked after saving.", "credentials_json": "Inline Google service account JSON; credential files and ambient credentials are not used.", "ttl": "Seconds from 0 to 2419200; defaults to 3600.", "priority": "Syslog facility plus severity, from 0 to 191; defaults to 13.", "tag": "Syslog tag without spaces; defaults to karakuri.",
}
