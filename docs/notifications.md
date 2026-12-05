# Notification services

**Settings, Notifications** holds provider credentials and the destinations
flows may send to. Add a service, fill in its credential fields, and add at
least one endpoint. An endpoint has a stable ID, a label, and a provider
target, and the form describes the target's format. A flow picks the service
and one endpoint ID.

These services can deliver: Amazon SES, Amazon SNS, Bark, DingTalk, Discord,
Firebase Cloud Messaging, Google Chat, HTTP webhook, Lark custom app, Lark
webhook, LINE Messaging API, SMTP mail, Mailgun, Mailtrap, Matrix, Mattermost,
Microsoft Teams, PagerDuty, Plivo SMS, Pushbullet, Pushbullet SMS, Pushover,
Reddit, Rocket.Chat, SendGrid, Slack, Syslog, Telegram, TextMagic, Twilio SMS,
Twitter / X, Viber, Web Push, WeChat, and WhatsApp Business Cloud.

LINE Notify is listed as unavailable because LINE ended the service on March
31, 2025. Use LINE Messaging API instead.

## Karakuri dashboard

The catalog also lists **Karakuri dashboard**. Its endpoint target is a
dashboard ID or slug. A send raises an alert on every open viewer of that
dashboard, the same alert a Dashboard Command node shows, with the subject as
the alert title and the message as its body. Its settings are:

- `style`, `toast` by default, or `fullscreen`.
- `level`, `info` by default, `success`, `warning`, or `error`.
- `duration` in seconds, 0 to 86400, default 10. 0 keeps the alert until a
  command clears it.
- `speak`, `true` to have open viewers read the alert aloud.

A send to a deleted dashboard fails with an error naming it. Anyone who may
configure notification services can address any dashboard this way, the same
reach a flow has, and everyone who may view the dashboard sees the alert text.
See [dashboard security](dashboard-security.md).

## Settings and secrets

Existing services keep their saved credentials and endpoint IDs after an upgrade.

A service is a connection of kind `notification`. The server's encryption key
encrypts its credentials. The connection read, write, and invoke permissions
govern discovery, configuration, and direct sends.

Reads mask secret credential fields and every endpoint target. Saving the mask
keeps the stored value. Target masks follow endpoint IDs when rows are
reordered. Changing an ID means entering its target again and updating the
flows that reference it. Removing an endpoint revokes its old ID. The service
type is fixed after creation, so create another service to use a different
provider.

The connection APIs accept configuration of this shape:

```json
{
  "service": "http",
  "credentials": {
    "method": "POST",
    "headers_json": "{\"Authorization\":\"Bearer token\"}"
  },
  "endpoints": [
    {"id": "alerts", "label": "Home alerts", "target": "https://example.com/notify"}
  ]
}
```

| Limit | Value |
| --- | --- |
| Endpoints | 1 to 100 per service |
| Endpoint ID | 1 to 64 letters, digits, underscores, or hyphens, unique within the service |
| Label | 120 bytes |
| Target | 32 KiB |

Google services take inline service account JSON, not credential filenames or
ambient credentials. SMTP uses `host:port`, uses STARTTLS when the server
offers it, and takes one configured email recipient per endpoint. A Syslog
endpoint gives an explicit network and address in JSON.

## Send notification node

The `notification` node is in the **Network** folder. Pick a service and an
allowed endpoint, and give an optional subject and a required message. Subject
and message take `{{ }}` expressions and the editor's ordinary parameter-port
bindings. An endpoint binding must still resolve to a configured ID. A raw URL
or recipient cannot stand in for one.

For example, use subject `Room {{ payload.room }}` and message
`Temperature {{ payload.temperature }}`. A successful send passes the input
message to `out`. A failure goes to the ordinary `error` port. A provider
accepting a message does not prove that a person received it.

| Limit | Value |
| --- | --- |
| Subject | 4 KiB, no line breaks or NUL |
| Message | 64 KiB |
| Timeout | 1 to 120 whole seconds, default 30 |
| Concurrent sends | 4 |

Notification failures never retry automatically, even when a graph asks for
retries. Karakuri replaces provider errors with public errors that contain no
targets, credentials, response bodies, or message content.

A send reaches only the selected endpoint. Providers that send over HTTP do
not follow redirects. Some providers cannot be interrupted once a send starts,
so a timeout or failure can leave delivery uncertain. Do not treat a timeout as
proof that no message was sent. A timed-out send keeps its place among the four
until the provider call ends.

## API and MCP

- `GET /api/notification_services` returns the catalog and field metadata.
- `GET /api/connections/{id}/notifications/endpoints` returns endpoint IDs and
  labels.
- `POST /api/connections/{id}/notifications/send` takes `endpoint`, `subject`,
  `message`, and an optional integer `timeout`.

The MCP tools are `list_notification_services`, `list_notification_endpoints`,
and `send_notification`. Create and edit services with the connection tools
`list_connections`, `save_connection`, and `delete_connection`. Discovery needs
`api:connections:read`, and direct sends need `api:connections:invoke`. A
flow's Send notification node needs neither. Whoever may edit and deploy the
flow decides what it sends, as with any node that uses a connection.

## Telegram bot messages

Create or edit a Telegram service with your bot token. For each chat the bot
should listen to, add its numeric chat ID as an endpoint and enable
**Receive bot messages**. In a private chat, the chat owner is approved by
default. For a group or supergroup, enter the numeric IDs of the people
allowed to trigger flows. Telegram may only deliver addressed commands or
replies in groups where the bot has privacy mode enabled.

Use a bot that is free to poll for updates. A webhook or another polling
client for the same bot can block receiving. Settings shows the receive
status, including authentication and polling errors.

In the **Network** folder, add **Bot message** and select the service and
receiving endpoint. Connect your processing steps and **Reply to bot message**.
For an echo, wire the two nodes together and set the reply to
`You said: {{ payload.text }}`. Deploy and enable the flow before sending
the message. Replies go back to the originating Telegram message or topic.
A draft test can use a sample such as `{"text":"status"}`. Reply requires a
live incoming message. A settings change or process restart invalidates a
pending reply. Use Send notification for an explicit send to a saved endpoint.

Receiving is best effort, and messages sent before the trigger was armed
are skipped. Accepted text is visible to users with access to the flow's
run history.

## Discord bot messages

Configure a Discord notification service with a bot token. Add a channel,
thread, or direct-message channel ID as an endpoint, enable **Receive bot
messages**, and list the numeric Discord user IDs allowed to trigger the
flow. Each receiving endpoint needs at least one approved user. To receive
ordinary server messages, enable **Message Content** in the Discord
developer portal and set **Receive ordinary server messages** to `true` in
Karakuri. If the app requires Discord approval for the intent, obtain it
before enabling the setting. With the setting off, the bot can still receive
messages Discord exposes without the intent, such as direct messages and
messages that mention it.

The bot needs permission to read and send in each configured channel or
thread. Configure a thread's own ID to listen inside it. Reply to bot
message sends a reply to the source message in the same channel or thread.
Discord OAuth2 notification connections can still send. Receiving uses a
bot token.

## Twilio SMS bot messages

Use a Twilio number that can receive and send SMS. Save a Twilio SMS service
with its Account SID, Auth Token and **From phone number**. Enter phone
numbers in international E.164 format, such as `+15551234567`. Add an
endpoint for each sender you want to approve.

Edit the service after saving it. Copy its callback path from Settings and
append it to the public HTTPS origin that reaches your Karakuri server.
Enter the complete URL under **Public receive URL**, enable **Receive bot
messages** on the approved endpoints, and save. Configure the same URL as
the Twilio number's incoming-message webhook, using HTTP POST and the
account-token signature. The URL must match exactly and have no query
string. Settings shows **Waiting for webhook** until the first authenticated
request is handled.

Use Bot message with the endpoint for the approved sender. The flow gets
the SMS text in `payload.text`. Reply to bot message sends back to that
sender from the number that received the SMS. This mode handles text SMS.

## Slack bot messages

Install a Slack app as a bot in one workspace. Enable **Socket Mode** and
create an app-level token with `connections:write`. In Settings enter the
bot token, Slack app ID, and Socket Mode app token. Use a dedicated app for
each receiving connection.

Subscribe the app to the bot events it should receive, such as
`app_mention`, `message.im`, `message.channels`, `message.groups` or
`message.mpim`. Grant the matching read scopes and `chat:write` for replies.
Add the bot to the channels where it should receive and reply. Add each
conversation ID as an endpoint, enable **Receive bot messages**, and enter
the Slack member IDs allowed to start flows. The app receives events over an
outbound connection, so it does not need a public callback URL.

Reply to bot message posts in the same thread, or starts a thread under an
incoming top-level message. When Slack reports the same message as both a
message and an app mention, the trigger handles it once.

## Matrix bot messages

Configure a Matrix notification service with the homeserver URL, a dedicated
bot user ID, and its access token. Join the bot to each unencrypted room it
should watch and grant it permission to post. Enter the room ID as the
endpoint, enable **Receive bot messages**, and list the Matrix user IDs
allowed to trigger the flow.

Bot message listens for new text from those users. Reply to bot message
responds in the originating room or thread. Receiving and replying support
unencrypted rooms. Encrypted rooms are skipped, and a pending reply fails
if the room becomes encrypted.

## Mattermost bot messages

Create or edit a Mattermost service with your server URL and bot access
token. The bot needs permission to read and post in the channel. Add its
channel ID as the endpoint, enable **Receive bot messages**, and enter the
Mattermost user IDs approved to trigger flows. Direct-message channels and
shared channels use the same endpoint setup.

Karakuri listens on the server's WebSocket. Replies use the original
channel and thread. An incoming top-level post becomes the start of a new
thread. Username and password credentials can still send notifications.
Receiving uses the access token.

## Rocket.Chat bot messages

Configure the Rocket.Chat server host, scheme, bot user ID, and personal
access token. Use an unencrypted channel or direct-message room the bot
can read and post in. Enter the room ID as the endpoint, enable **Receive
bot messages**, and list the user IDs allowed to start flows. Channel names
can still be used for sending. Receiving uses the stable room ID.

Receiving requires Rocket.Chat 8.9 or later. Karakuri checks room history
about every five seconds and includes messages in threads. Replies use the
original room and thread. A burst that exceeds the history batch limit
may skip older messages and appears as a receiving error in Settings.


## LINE bot messages

Create or edit a LINE Messaging API service with the channel secret and
channel access token. Set the endpoint target to the LINE user, group, or
room ID and enable **Receive bot messages**. For groups and rooms, enter
the LINE user IDs permitted to start flows. A direct endpoint approves
the user ID in its target. The LINE Developers Console shows your own ID
under Basic settings. LINE includes other user and conversation IDs in
webhook events. See [LINE user IDs](https://developers.line.biz/en/docs/messaging-api/getting-user-ids/)
and [LINE group chats](https://developers.line.biz/en/docs/messaging-api/group-chats).

Save the enabled service, reopen its settings, and copy the callback path.
Append it to Karakuri's public HTTPS origin. In the LINE Developers Console,
set that URL as the channel webhook, verify it, and turn on webhook delivery.
Enable group chats for the channel if the bot will join a group or room.

Deploy the flow and send a text message in the approved conversation.
Use **Reply to bot message** once, within a minute of the callback. LINE
provides a single reply token for that message, so avoid fanning it out to
several reply nodes. **Send notification** uses LINE's push API.

## WhatsApp Business Cloud bot messages

Create a WhatsApp Business Cloud service with your access token and
business phone number ID from Meta. An endpoint target is an approved
contact's international phone number or WhatsApp business-scoped user ID.
Enable **Receive bot messages** on each contact that may start flows.
When an incoming message includes multiple approved identities, the scoped
user ID takes precedence over its parent scoped ID and phone number.

For receiving, add the WhatsApp business account ID, Meta app secret,
and a secret webhook verify token of 16 to 256 bytes. Save the enabled
service and reopen it to find its callback path. Append that path to
Karakuri's public HTTPS origin. Configure that URL and the same verify
token in the Meta app's WhatsApp webhook settings. Subscribe the app to
the business account's `messages` webhook field.

Deploy the flow and send a direct text message to the configured business
number. **Reply to bot message** answers the original text through that
number. Send the reply within the 24-hour customer service window. **Send
notification** also sends free-form text and requires an open customer
service window. Template messages and group chats require other capabilities
from WhatsApp.


## Viber bot messages

Create a Viber service with your commercial bot's app key and sender
name. Use the Viber user ID as the endpoint target and enable **Receive
bot messages**. Viber user IDs are specific to the bot. Use an ID from
that bot's events or existing subscriber records.

Save and enable the service. Reopen its settings and append the callback
path to Karakuri's public HTTPS origin. Register this URL using Viber's
[Set webhook API](https://developers.viber.com/docs/api/rest-bot-api/#setting-a-webhook).
The bot receives direct text from the saved user and replies in the
same conversation. Viber applies its usual subscriber and account rules.

## Plivo SMS bot messages

Create a Plivo service with an account or subaccount that owns an
SMS-capable number. Enter that number in E.164 format in **Source**.
Add the remote sender's E.164 number as the endpoint. Save the service
to obtain its callback path, then reopen it and enter the public HTTPS
URL without query parameters in **Public receive URL**. Set a random
32–128 character URL-safe **Receive secret**, using letters, digits,
underscores or hyphens. Enable **Receive bot messages** and save.

Set the Plivo application's **Message URL** to the public URL followed
by `?token=` and the secret. Select HTTP POST and assign the application
to the receiving number. Keep the full URL private. The flow receives
ordinary SMS text and replies from the number in **Source**.

## Lark bot messages

Enable the bot capability in a tenant's Lark custom app and subscribe
to **Receive messages** (`im.message.receive_v1`) using **long connection**
delivery. Publish and install the app with the permissions needed for
direct messages or group mentions. Group messages that Lark delivers
depend on the app's permissions.

Enter the app ID, app secret and workspace tenant key in Karakuri.
For a direct or group conversation, set the target to
`{"type":"chat_id","id":"oc_..."}` using its Lark chat ID. Enable
**Receive bot messages** and add the approved users' open IDs
(`ou_...`). Use IDs from the same app and workspace. A deployed flow
can reply to the source message, including when it belongs to a topic.

## Google Chat bot messages

Create an interactive Google Chat app with an HTTP endpoint. Use
the **HTTP endpoint URL** authentication audience option. Configure
Karakuri with the Chat app's service account JSON from the same
project. Save the service to obtain the callback path, then enter
the full public HTTPS URL in **Public receive URL** and in Google
Chat's connection settings.

Use the bare space ID as the endpoint target, enable **Receive bot
messages**, and add approved user resource names such as `users/123456789`.
Add the app to the space and address it there, or send it a direct message.
Replies use the source space and its thread when available.
[Google Chat app configuration](https://developers.google.com/workspace/chat/configure-chat-api).

## Signed HTTP bridge

An HTTP webhook service can receive text from a peer that signs JSON.
Set a private **Receive secret** of 32–256 bytes and put it in the peer's
configuration as well. Use the peer's reply URL as the endpoint target,
enable **Receive bot messages**, and enter the sender IDs it may present.
Save the service and append its callback path to Karakuri's public HTTPS origin.

The peer sends an HTTP POST with `Content-Type: application/json` and
`X-Karakuri-Signature` containing the hexadecimal HMAC-SHA256 of the
exact request bytes, using the receive secret. The body contains these
fields. Use the actual send time in RFC 3339 format and a stable
message ID when retrying.

```json
{
  "connection_id": "the-connection-uuid",
  "endpoint_id": "helpdesk",
  "sender_id": "operator-42",
  "message_id": "message-423",
  "sent_at": "2026-12-04T18:00:00Z",
  "text": "status"
}
```

Sender and message IDs use 1–128 letters, digits, underscores or hyphens.
The reply uses the saved endpoint URL, method and headers. Its JSON gives
the rendered `subject` and `message`, plus the original `sender_id` and
`reply_to` message ID. A synchronous 200 acknowledgement of an incoming
message is independent of whether the flow replies later.


## WeChat Official Account bot messages

Create a WeChat connection with the Official Account's app ID and app
secret. For receiving, add its original ID (`gh_...`), server
verification token and EncodingAESKey. Use the approved contact's
OpenID for the endpoint and enable **Receive bot messages**.

Save and enable the service. Reopen it to copy the callback path and
append it to Karakuri's public HTTPS origin. In the Official Account's
server settings, enter that URL, the verification token and the
EncodingAESKey. Choose **Safe Mode** for encrypted messages.

The account needs the customer service messaging API permission.
Reply to the source OpenID within 48 hours of the incoming text.
WeChat enforces its account-specific sending limits.

## DingTalk app bot messages

Create an internal enterprise app with the robot capability, select
**Stream Mode**, and publish it. In the DingTalk notification service,
enter the app's Client ID, app secret and enterprise CorpID. For a
direct conversation use `user:<employee-id>` as the target. For a
group use `group:<open-conversation-id>`, add the approved employee
IDs, and have them mention the bot. Enable **Receive bot messages**.

Replies use the session DingTalk issued for the original message.
Send the reply before that session expires. Explicit notifications
from the app robot require the matching proactive message permissions.
For a custom webhook robot, leave the app fields blank and use the
robot access token as the endpoint target.

## Pushbullet chat messages

Enter the account's Pushbullet API token and set **Recipient mode** to
`chat`. Use an existing Pushbullet contact's email address as the
endpoint target and enable **Receive bot messages**. Karakuri checks
the account for incoming text notes about every five seconds and
verifies the contact's account before sending a reply. Add the
contact in Pushbullet first. The default `device` mode continues to
send to the named device.


## Email bot messages

Use the mailbox that will receive the incoming mail as the sending address.
Add each approved sender's email address as an endpoint and enable
**Receive bot messages**. In the flow, use `payload.text` for the body and
`payload.subject` for the subject when present. The reply uses the original
message's thread headers and the approved sender address. Messages with a
different Reply-To address or automated mail are skipped.

### Signed email relay

SMTP, Amazon SES, Mailgun, Mailtrap transactional sending, and SendGrid
can receive signed deliveries from a trusted mail relay. Configure the
relay to verify sender identity before forwarding. Give it the public
HTTPS callback URL shown under the saved connection and a private
**Receive secret** of 32–256 bytes. Use the same secret in Karakuri.
Only forward authenticated deliveries for the mailbox used by the
connection.

The relay sends HTTP POST JSON with `X-Karakuri-Signature` containing
the hexadecimal HMAC-SHA256 of the exact body bytes. Pass the authenticated
sender, SMTP envelope recipient, absolute receipt time, original Message-ID,
and extracted plain text. Include the actual Reply-To when present, and
set `automated` for mailing-list, bounce, or automated mail.

```json
{
  "connection_id": "the-connection-uuid",
  "sender": "person@example.com",
  "recipient": "bot@example.com",
  "message_id": "<status-query-42@example.com>",
  "received_at": "2026-12-04T18:00:00Z",
  "subject": "Status",
  "text": "Check the system",
  "automated": false
}
```

### SendGrid Inbound Parse

Configure an Inbound Parse webhook for the receiving domain. Enable
raw MIME delivery and attach a signature security policy. Enter its
Base64 public key as **Parse signature public key** and use the connection's
HTTPS callback URL. Accepted mail needs a DKIM signature from the
sender's domain that covers the source and recipient headers, Message-ID
and the content headers present. Use the mailbox directly in the To field.
[SendGrid webhook security](https://www.twilio.com/docs/sendgrid/for-developers/parsing-email/securing-your-parse-webhooks).

### Mailgun store route

Use an incoming Mailgun domain and set **Sender address** to the receiving
mailbox. Enter the account's **Mailgun webhook signing key** and a private
**Receive secret** of 32–128 letters, digits, underscores or hyphens. Create
a route that matches the mailbox and uses `store(notify="...")`. Use this
connection's public HTTPS callback URL with `?token=<receive-secret>`
appended. Give the Mailgun API key permission to retrieve stored messages.

Karakuri fetches the original message from Mailgun and accepts text with
an aligned DKIM signature covering the sender, recipient and message
headers. Replies use the Mailgun sender and original thread headers.
Leave the signing key blank when using a signed email relay.
[Mailgun storage and retrieval](https://documentation.mailgun.com/docs/mailgun/user-manual/receive-forward-store/storing-and-retrieving-messages).

### Amazon SES receipt rule

Add an SES receipt rule for the receiving mailbox, with spam and virus
scanning enabled. Publish the Base64 email content to an SNS topic
configured for signature version 2. Subscribe a dedicated standard SQS queue
with raw delivery disabled and grant the Karakuri credentials permission to
receive and delete queue messages. Use a topic and queue in the same AWS
account and region and restrict the queue policy to the configured topic.
Enter both resource addresses in the notification service. Karakuri
discards mail that fails the SES authentication or scanning checks.
[SES SNS receipt rule](https://docs.aws.amazon.com/ses/latest/dg/receiving-email-action-sns.html).

## AWS End User Messaging SMS

Select **Amazon SNS / AWS SMS** and set **Recipient mode** to `sms`.
Enter your AWS credentials, region and an SMS-enabled origination number in
E.164 format. Add the approved remote number as the endpoint target.
Leave the mode blank to publish to SNS topics.

For receiving, enable two-way SMS on the origination number and select
an SNS topic with signature version 2. Subscribe a dedicated standard SQS queue
with raw delivery disabled in the same account and region. Restrict the
queue policy to the configured topic and grant the Karakuri credentials
permission to receive and delete queue messages. Enter the topic ARN and
queue URL in Karakuri and enable **Receive bot messages**. Replies use the
origination number that received the message.

## Textmagic SMS bot messages

Create a two-way dedicated SMS number and get its numeric resource ID
from the Textmagic API. Enter your Textmagic username and API key, then
set **Dedicated sending number** to that number in E.164 format and enter
its **Dedicated number ID**. Set the same number as the account's default
sender when configuring Textmagic routing.

Add the approved remote phone number in E.164 format and enable
**Receive bot messages**. Karakuri polls the authenticated Textmagic
inbox for messages received after the receiver starts. Replies check
Textmagic's send preview and fail if it resolves a different sender or
recipient. Leave the dedicated number fields blank
to use the account's existing outbound-only sending preferences.
[Textmagic API](https://docs.textmagic.com/).

## X direct messages

Use an X app with user authentication and approved read, write and Direct
Message access. Enter the OAuth 1.0a consumer key and secret and the user
access token and secret. Use a numeric X user ID for a direct endpoint or
`group:<conversation-id>` for a group. A receiving group requires the
numeric IDs of approved senders. For direct messages, the endpoint user is
the approved sender.

Enable **Receive bot messages** to poll X API v2 DM events. The reply uses
the original conversation ID. This mode covers DMs available through the
v2 DM API. End-to-end encrypted XChat messages require separate provider support.
[X Direct Message API](https://docs.x.com/x-api/direct-messages/lookup/introduction).

## Microsoft Teams bot messages

Register a single-tenant bot in Microsoft's public cloud and enable its
Teams channel. Install the bot in the Teams conversations you want to use.
Enter the bot application ID, application secret, Microsoft Entra tenant ID
and Bot Connector service URL. Use the exact `serviceUrl` sent in Teams
activities for that bot. Save the connection and set its public HTTPS callback
URL as the bot's messaging endpoint in Azure.

Use the installed conversation ID as the endpoint target. For a channel,
use the conversation ID without the `;messageid=...` suffix. Add approved
senders' Entra object IDs and enable **Receive bot messages**. In a group
or channel, senders must mention the bot. Replies preserve the conversation
and source activity. To use an existing Teams channel webhook, leave the
bot fields blank and use the webhook URL as the endpoint target.
[Microsoft Teams bot connectivity](https://learn.microsoft.com/en-us/microsoftteams/platform/agents-in-teams/agent-connectivity).

## Reddit Modmail bot messages

Use a Reddit-approved OAuth app and obtain a refresh token for a moderator
with access to the community's Modmail. Request the `identity` and
`modmail` scopes. Enter the app credentials and **Moderator refresh token**.
Use an endpoint in the form `modmail:community/username`, without the
`r/` or `u/` prefixes, and enable **Receive bot messages**.

Karakuri polls public messages from the approved participant. Replies post
as the community in the originating Modmail thread. This mode covers
community Modmail. Personal Reddit Chat requires a provider API for that
conversation type. Existing username and password settings remain available
for legacy private-message connections subject to Reddit's API access.
[Reddit Modmail API](https://www.reddit.com/dev/api/#GET_api_mod_conversations).

## One-way services

Bark, Firebase Cloud Messaging, Lark custom webhooks, PagerDuty, Pushbullet
SMS, Pushover, Syslog, Web Push and dashboard alerts send one-way through the
notification nodes. For Lark receiving, use a Lark custom app. For dashboard
input, use dashboard actions. For custom apps and services that can
authenticate and accept their own replies, use the signed HTTP bridge.
