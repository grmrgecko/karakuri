# Notification services

Manage notification providers and destinations under **Settings >
Notifications**. Each service holds provider credentials and one or more
endpoints. An endpoint has a stable ID, a display label, and a provider target
(the form describes the target format for each provider). Flows pick a service
and one of its configured endpoint IDs.

Supported providers: Amazon SES, Amazon SNS / AWS SMS, Bark, DingTalk, Discord,
Firebase Cloud Messaging, Google Chat, HTTP webhook, Karakuri dashboard, Lark
custom app, Lark webhook, LINE Messaging API, SMTP mail, Mailgun, Mailtrap,
Matrix, Mattermost, Microsoft Teams, PagerDuty, Plivo SMS, Pushbullet,
Pushbullet SMS, Pushover, Reddit, Rocket.Chat, SendGrid, Slack, Syslog,
Telegram, TextMagic, Twilio SMS, Twitter / X, Viber, Web Push, WeChat, and
WhatsApp Business Cloud.

LINE Notify appears as unavailable because LINE retired the service on March
31, 2025; use LINE Messaging API instead.

## Karakuri dashboard

The **Karakuri dashboard** provider delivers alerts directly to open dashboard
viewers. Set the endpoint target to a dashboard ID or slug. Sending raises the
same alert as the Dashboard Command node, using the notification subject as the
title and the message as the body. Service options:

- `style`: `toast` (default) or `fullscreen`.
- `level`: `info` (default), `success`, `warning`, or `error`.
- `duration`: seconds from `0` to `86400` (default `10`). `0` keeps the alert
  visible until cleared.
- `speak`: when `true`, open viewers read the alert aloud.

Sending to a deleted dashboard returns an error. Anyone with permission to
configure notification services can target any dashboard, and every viewer of
that dashboard (including anonymous viewers on a public dashboard) sees the
alert text. See [What a dashboard exposes](dashboard-security.md).

## Settings and secrets

Notification services are stored as connections of kind `notification`, with
credentials encrypted using `security.encryption_key`. Existing services keep
their saved credentials and endpoint IDs across upgrades. Connection read,
write, and invoke permissions govern listing, editing, and direct sends.

API reads mask secret credential fields, every endpoint target, and
`allowed_senders`. Saving a masked placeholder preserves the existing secret,
and target masks follow endpoint IDs if you reorder rows. Renaming an endpoint
ID requires re-entering its target and updating flows that reference the old
ID; deleting an endpoint revokes its ID. A service's provider type is fixed
after creation.

Example configuration payload for the connection API:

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
| Endpoints per service | 1 to 100 |
| Endpoint ID | 1 to 64 characters (letters, digits, `_`, or `-`), unique per service |
| Label | 120 bytes |
| Target | 32 KiB |

Google providers require inline service account JSON; credential file paths and
ambient cloud credentials are not used. SMTP takes `host:port`, upgrades with
STARTTLS when offered, and assigns one recipient email address per endpoint.
Syslog endpoints take a JSON object specifying network and address.

## Send notification node

The **Send notification** (`notification`) node is in the **Network** folder.
Select a notification service and one of its configured endpoint IDs, then fill
in an optional subject and required message. Both subject and message accept
`{{ }}` expressions and parameter-port bindings. Binding the endpoint
dynamically still must resolve to a configured endpoint ID; raw URLs or
recipient addresses are rejected.

For example, set the subject to `Room {{ payload.room }}` and the message to
`Temperature {{ payload.temperature }}`. On success, the input message passes
through `out`; failures route to `error`. An accepted send means the provider
accepted the request, not that the recipient saw it.

| Limit | Value |
| --- | --- |
| Subject | 4 KiB, no line breaks or NUL bytes |
| Message | 64 KiB |
| Timeout | 1 to 120 whole seconds (default 30); built-in HTTP, SMTP, and Syslog transports cap individual send operations at 30 seconds |
| Concurrent sends | 4 |

Notification sends never retry automatically, even if a node-level retry policy
is configured. Karakuri sanitizes provider error messages before exposing them
so targets, credentials, response bodies, and message contents do not leak into
errors.

HTTP-based providers do not follow redirects. Because some providers cannot
cancel an in-flight delivery, a timeout or error can leave delivery uncertain;
do not assume a timed-out send was never delivered. A timed-out send continues
occupying one of the four concurrent send slots until the underlying provider
call returns.

## API and MCP

- `GET /api/notification_services`: returns the provider catalog and field
  schemas.
- `GET /api/connections/{id}/notifications/endpoints`: returns each endpoint's
  ID, label, and `receive` flag.
- `POST /api/connections/{id}/notifications/send`: sends directly with
  `endpoint`, `subject`, `message`, and optional integer `timeout`.

Matching MCP tools are `list_notification_services`,
`list_notification_endpoints`, and `send_notification`. Manage notification
connections with `list_connections`, `save_connection`, and
`delete_connection`. Listing requires `api:connections:read` and direct sends
require `api:connections:invoke`. Running a **Send notification** node inside a
flow uses the flow's connection access rules.

## Telegram bot messages

Create or edit a Telegram service with your bot token. For each chat the bot
should listen to, add its numeric chat ID as an endpoint and enable **Receive
bot messages**. In private chats, the chat owner is approved automatically; in
groups and supergroups, list the numeric user IDs allowed to trigger flows. In
groups where Telegram bot privacy mode is enabled, Telegram delivers only
addressed commands and direct replies.

Make sure no webhook or second polling client is using the same bot token, as
Telegram only allows one active update consumer. Settings displays the receive
status along with any authentication or polling errors.

To handle incoming messages in a flow, place **Bot message** (from the
**Network** folder), select the service and receiving endpoint, wire your
processing nodes, and end with **Reply to bot message**. For a simple echo,
wire them directly and set the reply text to `You said: {{ payload.text }}`.
Deploy and enable the flow before testing with a live message. Replies return
to the originating Telegram message or topic. You can test a draft with a
sample payload like `{"text":"status"}`, though **Reply to bot message**
requires a live incoming message and pending replies expire on settings changes
or server restarts. For unsolicited sends to an endpoint, use **Send
notification**.

Message reception is best-effort, and messages sent before the trigger armed
are skipped. Received text is stored in the flow's run history and visible to
anyone who can read that flow's runs.

## Discord bot messages

Configure a Discord service with a bot token. Add a channel, thread, or DM
channel ID as an endpoint, enable **Receive bot messages**, and list the
numeric Discord user IDs allowed to trigger flows (at least one approved user
is required per receiving endpoint). To receive regular server messages, enable
the **Message Content** intent in the Discord developer portal (obtaining
Discord approval first if required) and set **Receive ordinary server
messages** to `true`. With that off, the bot still receives DMs and direct
mentions.

Ensure the bot has permission to read and send in each configured channel or
thread (use a thread's own ID to listen inside it). **Reply to bot message**
replies to the triggering message in the same channel or thread. Discord OAuth2
connections still support outbound sends, while receiving requires a bot token.

## Twilio SMS bot messages

Create a Twilio SMS service with an SMS-capable number, entering your Account
SID, Auth Token, and **From phone number** in E.164 format (such as
`+15551234567`). Add an endpoint for each approved sender's E.164 number.

After saving, reopen the service, copy its callback path, and append it to your
Karakuri server's public HTTPS origin. Paste that full URL (with no query
string) into **Public receive URL**, enable **Receive bot messages** on the
approved endpoints, and save. Set the exact same URL as the Twilio number's
incoming-message webhook using HTTP POST with account-token signature
validation. Settings shows **Waiting for webhook** until the first valid
request arrives.

Wire **Bot message** to the sender's endpoint; incoming SMS text arrives in
`payload.text`, and **Reply to bot message** replies to that sender from the
receiving number.

## Slack bot messages

Install a Slack app as a bot in your workspace, enable **Socket Mode**, and
create an app-level token with the `connections:write` scope. Enter the bot
token, Slack app ID, and Socket Mode app token in Karakuri (use one dedicated
Slack app per receiving connection).

Subscribe the app to the bot events you need (`app_mention`, `message.im`,
`message.channels`, `message.groups`, or `message.mpim`), grant the matching
read scopes plus `chat:write`, and invite the bot to each channel. Add each
conversation ID as an endpoint, enable **Receive bot messages**, and list the
approved Slack member IDs. Because Socket Mode connects outbound, no public
callback URL is needed.

**Reply to bot message** responds in the same thread or starts a thread on a
top-level message. When Slack delivers a message as both a regular message and
an `app_mention`, Karakuri deduplicates it and runs the flow once.

## Matrix bot messages

Configure a Matrix service with your homeserver URL, a dedicated bot user ID,
and its access token. Join the bot to each unencrypted room it should watch
with permission to post. Add the room ID as an endpoint, enable **Receive bot
messages**, and list the approved Matrix user IDs.

**Bot message** triggers on new text messages from approved users, and **Reply
to bot message** posts back in the originating room or thread. Only unencrypted
rooms are supported; encrypted rooms are ignored, and a pending reply fails if
a room enables encryption.

## Mattermost bot messages

Configure a Mattermost service with your server URL and a bot access token
(username/password credentials support outbound sends only). Make sure the bot
can read and post in the channel. Add the channel ID (for a shared channel or
DM channel) as an endpoint, enable **Receive bot messages**, and list approved
Mattermost user IDs.

Karakuri listens over the Mattermost WebSocket. Replies post in the originating
channel and thread, starting a new thread for top-level posts.

## Rocket.Chat bot messages

Configure a Rocket.Chat service with the server host, scheme, bot user ID, and
personal access token. Use an unencrypted channel or DM room the bot can read
and post in. Enter the stable room ID as the endpoint (channel names still work
for outbound sends), enable **Receive bot messages**, and list approved user
IDs.

Receiving requires Rocket.Chat 8.9 or later. Karakuri polls room history about
every five seconds (including thread messages) and replies in the originating
room and thread. A burst exceeding the history batch size may skip older
messages and report a receiving error in Settings.

## LINE bot messages

Configure a LINE Messaging API service with your channel secret and channel
access token. Set the endpoint target to a LINE user, group, or room ID and
enable **Receive bot messages**. For groups and rooms, list the approved LINE
user IDs; direct user endpoints approve their own target user ID. Find your
own ID under **Basic settings** in the LINE Developers Console, or inspect
webhook events for other IDs (see
[LINE user IDs](https://developers.line.biz/en/docs/messaging-api/getting-user-ids/)
and
[LINE group chats](https://developers.line.biz/en/docs/messaging-api/group-chats)).

Save and enable the service, reopen it to copy the callback path, and append it
to your public HTTPS origin. Register and verify that URL as the channel
webhook in the LINE Developers Console and turn on webhook delivery (and enable
group chats if needed).

Because LINE issues a single reply token valid for one minute, wire **Reply to
bot message** once per incoming event and complete it within a minute. **Send
notification** uses LINE's push API.

## WhatsApp Business Cloud bot messages

Configure a WhatsApp Business Cloud service with your Meta access token and
business phone number ID. Set each endpoint target to an approved contact's
international phone number or WhatsApp business-scoped user ID, and enable
**Receive bot messages**. If an incoming message carries multiple approved
identities, the scoped user ID takes precedence over its parent scoped ID and
phone number.

To enable receiving, also enter the WhatsApp business account ID, Meta app
secret, and a random webhook verify token (16 to 256 bytes). Save and enable
the service, reopen it for its callback path, and append that path to your
public HTTPS origin. Enter the URL and verify token in Meta's WhatsApp webhook
settings and subscribe to the `messages` field.

**Reply to bot message** responds to the incoming text through the configured
business number within WhatsApp's 24-hour customer service window. **Send
notification** also sends free-form text within an open customer service
window; template messages and group chats are not supported here.

## Viber bot messages

Configure a Viber service with your commercial bot's app key and sender name.
Set the endpoint target to a bot-specific Viber user ID (from bot events or
subscriber records) and enable **Receive bot messages**.

Save and enable the service, reopen it to copy the callback path, append it to
your public HTTPS origin, and register it via Viber's
[Set webhook API](https://developers.viber.com/docs/api/rest-bot-api/#setting-a-webhook).
The bot receives direct text messages from approved users and replies in the
same conversation under Viber's subscriber and account rules.

## Plivo SMS bot messages

Configure a Plivo service using an account or subaccount with an SMS-capable
number, entering that number in E.164 format under **Source**. Add each
approved sender's E.164 number as an endpoint. Save to generate the callback
path, then reopen the service, enter the public HTTPS URL (without query
parameters) in **Public receive URL**, set a random 32-to-128-character
URL-safe **Receive secret** (letters, digits, `_`, or `-`), enable **Receive
bot messages**, and save.

In Plivo, set the application's **Message URL** to `<public receive
URL>?token=<receive secret>` using HTTP POST and attach the application to your
receiving number. Keep the full URL with its token private. Flows receive
incoming SMS text and reply from the **Source** number.

## Lark bot messages

Enable the bot capability on a Lark custom app and subscribe to **Receive
messages** (`im.message.receive_v1`) using **long connection** delivery.
Publish and install the app with the required direct-message or group-mention
permissions.

Enter the app ID, app secret, and workspace tenant key in Karakuri. Set each
endpoint target to `{"type":"chat_id","id":"oc_..."}` using the Lark chat ID,
enable **Receive bot messages**, and list the approved users' open IDs
(`ou_...`) from the same app and workspace. Replies return to the source
message or topic.

## Google Chat bot messages

Create an interactive Google Chat app with an HTTP endpoint using the **HTTP
endpoint URL** authentication audience option. Configure Karakuri with the
app's service account JSON from the same project. Save to generate the callback
path, then enter the full public HTTPS URL in both Karakuri's **Public receive
URL** and Google Chat's connection settings (see
[Google Chat app configuration](https://developers.google.com/workspace/chat/configure-chat-api)).

Use the bare space ID as the endpoint target, enable **Receive bot messages**,
and list approved user resource names such as `users/123456789`. Add the app to
the space and address it there, or message it directly. Replies return to the
originating space and thread when available.

## Signed HTTP bridge

Any HTTP webhook service can receive text messages from a custom peer that
signs its requests. Set a 32-to-256-byte **Receive secret** in both Karakuri
and the peer. Set the endpoint target to the peer's reply URL, enable **Receive
bot messages**, and list the allowed sender IDs. Save the service and append
its callback path to your public HTTPS origin.

The peer sends an HTTP POST with `Content-Type: application/json` and an
`X-Karakuri-Signature` header containing the hex-encoded HMAC-SHA256 of the raw
request body computed with the receive secret. Provide the actual send time in
RFC 3339 format and keep `message_id` stable on retries:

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

Both `sender_id` and `message_id` allow 1 to 128 characters (letters, digits,
`_`, or `-`). Replies are sent to the saved endpoint URL using its configured
method and headers, with a JSON body containing the rendered `subject`,
`message`, `sender_id`, and `reply_to` message ID. The immediate HTTP 200
acknowledgement confirms receipt only and does not wait for the flow to reply.

## WeChat Official Account bot messages

Configure a WeChat service with your Official Account's app ID and app secret.
For receiving, also fill in **Official Account original ID** (`gh_...`),
**Token**, and **Encoding AES key**. Set the endpoint target to the approved
contact's OpenID and enable **Receive bot messages**.

Save and enable the service, reopen it to copy the callback path, and append it
to your public HTTPS origin. Configure that URL, the token, and the Encoding
AES key in the Official Account's server settings and choose **Safe Mode** for
encrypted messages.

The account requires the customer service messaging API permission. Replies
must be sent within 48 hours of the incoming message and follow WeChat's
account sending limits.

## DingTalk app bot messages

Create an internal enterprise app with the robot capability, enable **Stream
Mode**, and publish it. In Karakuri's DingTalk service, fill in **App Client
ID**, **App secret**, and **Organization ID**. Set the endpoint target to
`user:<employee-id>` for direct chats or `group:<open-conversation-id>` for
groups (listing approved employee IDs for groups, where senders must mention
the bot), and enable **Receive bot messages**.

Replies use the DingTalk session issued for the triggering message and must be
sent before that session expires. Proactive outbound notifications require the
matching DingTalk permissions. To use a custom webhook robot instead, leave the
app fields blank and put the robot access token in the endpoint target.

## Pushbullet chat messages

Enter your Pushbullet API token and set **Recipient mode** to `chat` (the
default `device` mode sends one-way pushes to a named device). Add an existing
Pushbullet contact's email address as the endpoint target and enable **Receive
bot messages**. Karakuri polls for incoming text notes about every five seconds
and verifies the contact before replying. Add the contact in Pushbullet first.

## Email bot messages

Set the service's sending address to the mailbox that receives incoming mail.
Add each approved sender's email address as an endpoint and enable **Receive
bot messages**. Flows receive the body in `payload.text` and the subject (when
present) in `payload.subject`. Replies preserve the original thread headers and
send to the approved sender. Mail with a mismatched `Reply-To` header or
automated/mailing-list headers is skipped.

### Signed email relay

SMTP, Amazon SES, Mailgun, Mailtrap transactional sending, and SendGrid can
receive messages from a trusted mail relay that authenticates senders before
forwarding. Configure the relay with Karakuri's public HTTPS callback URL
(shown after saving the connection) and a shared 32-to-256-byte **Receive
secret**. Forward only authenticated deliveries addressed to the connection's
mailbox.

The relay posts JSON with `X-Karakuri-Signature` set to the hex-encoded
HMAC-SHA256 of the raw body bytes, including the authenticated sender, SMTP
envelope recipient, receipt time, original `Message-ID`, extracted plain text,
actual `Reply-To` (when present), and an `automated` flag for bounces or list
mail:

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

Create an Inbound Parse webhook for the receiving domain with raw MIME delivery
and a signature security policy. Copy its Base64 public key into **Parse
signature public key** and point the webhook at Karakuri's HTTPS callback URL.
Incoming mail must carry a valid DKIM signature from the sender's domain
covering the sender, recipient, `Message-ID`, and content headers, with the
receiving mailbox directly in the `To` header (see
[SendGrid webhook security](https://www.twilio.com/docs/sendgrid/for-developers/parsing-email/securing-your-parse-webhooks)).

### Mailgun store route

Use an incoming Mailgun domain, set **Sender address** to the receiving
mailbox, and enter both **Mailgun webhook signing key** and a 32-to-128-char
**Receive secret** (letters, digits, `_`, or `-`). Create a Mailgun route
matching that mailbox with `store(notify="...")` pointed at
`<callback URL>?token=<receive-secret>`, and make sure the Mailgun API key can
retrieve stored messages.

Karakuri fetches the raw message from Mailgun and requires an aligned DKIM
signature covering the sender, recipient, and message headers. Replies use the
Mailgun sender and original thread headers. Leave the webhook signing key blank
when using the signed email relay instead. See
[Mailgun storage and retrieval](https://documentation.mailgun.com/docs/mailgun/user-manual/receive-forward-store/storing-and-retrieving-messages).

### Amazon SES receipt rule

Create an SES receipt rule for the receiving mailbox with spam and virus
scanning enabled, publishing Base64 email content to an SNS topic configured
for signature version 2. Subscribe a dedicated standard SQS queue (with raw
delivery disabled) in the same AWS account and region, restrict the queue
policy to that topic, and grant your Karakuri AWS credentials permission to
receive and delete queue messages. Enter the topic ARN and queue URL in
Karakuri. Mail failing SES authentication or scanning checks is discarded (see
[SES SNS receipt rule](https://docs.aws.amazon.com/ses/latest/dg/receiving-email-action-sns.html)).

## AWS End User Messaging SMS

Select **Amazon SNS / AWS SMS**, set **Recipient mode** to `sms` (leave it
blank to publish to SNS topics), and enter your AWS credentials, region, and an
SMS-enabled origination number in E.164 format. Add each approved remote phone
number as an endpoint target.

To receive replies, enable two-way SMS on the origination number pointing to an
SNS topic using signature version 2. Subscribe a dedicated standard SQS queue
(raw delivery disabled) in the same account and region, restrict its queue
policy to the topic, and grant Karakuri permission to receive and delete
messages. Enter the topic ARN and queue URL in Karakuri and enable **Receive
bot messages**. Replies go out from the receiving origination number.

## Textmagic SMS bot messages

Provision a two-way dedicated SMS number and look up its numeric resource ID
via the [Textmagic API](https://docs.textmagic.com/). Enter your Textmagic
username and API key, set **Dedicated sending number** in E.164 format, enter
its **Dedicated number ID**, and configure the same number as the account's
default sender in Textmagic routing.

Add each approved remote phone number in E.164 format and enable **Receive bot
messages**. Karakuri polls the Textmagic inbox for messages arriving after the
receiver starts, and checks Textmagic's send preview before replying (failing
if Textmagic resolves a different sender or recipient). Leave the dedicated
number fields blank for outbound-only sending using your account defaults.

## X direct messages

Create an X app with user authentication and approved read, write, and Direct
Message permissions. Enter the OAuth 1.0a consumer key and secret plus user
access token and secret. Set the endpoint target to a numeric X user ID for DMs
(which automatically approves that user) or `group:<conversation-id>` for a
group conversation (listing approved numeric user IDs).

Enable **Receive bot messages** to poll X API v2 DM events. Replies go back to
the original conversation ID. Only DMs exposed by the
[X Direct Message API](https://docs.x.com/x-api/direct-messages/lookup/introduction)
v2 are supported; end-to-end encrypted XChat messages are not covered.

## Microsoft Teams bot messages

Register a single-tenant bot in Microsoft's public cloud with the Teams channel
enabled, and install it in the target conversations. Enter the bot application
ID, application secret, Microsoft Entra tenant ID, and the exact Bot Connector
`serviceUrl` delivered in Teams activities. Save the connection and configure
its public HTTPS callback URL as the bot's messaging endpoint in Azure (see
[Microsoft Teams bot connectivity](https://learn.microsoft.com/en-us/microsoftteams/platform/agents-in-teams/agent-connectivity)).

Set each endpoint target to an installed conversation ID (for channels, omit
any `;messageid=...` suffix), list approved senders' Entra object IDs, and
enable **Receive bot messages**. Senders in groups and channels must mention
the bot. Replies preserve the conversation and source activity. To send via an
existing Teams channel webhook instead, leave the bot fields blank and put the
webhook URL in the endpoint target.

## Reddit Modmail bot messages

Create a Reddit-approved OAuth app with `identity` and `modmail` scopes and
obtain a refresh token for a moderator who has Modmail access. Enter the app
credentials and **Moderator refresh token**, set each endpoint target to
`modmail:<community>/<username>` (without `r/` or `u/`), and enable **Receive
bot messages**.

Karakuri polls public Modmail messages from approved participants and replies
as the community in the same thread (see
[Reddit Modmail API](https://www.reddit.com/dev/api/#GET_api_mod_conversations)).
Personal Reddit Chat is not supported. Legacy username/password settings remain
available for private-message connections where Reddit's API permits them.

## One-way services

Bark, Firebase Cloud Messaging, Lark custom webhooks, PagerDuty, Pushbullet
SMS, Pushover, Syslog, Web Push, and Karakuri dashboard alerts are outbound
only. For two-way messaging on Lark, use a Lark custom app; for dashboard input,
use dashboard controls or triggers; for custom services, use the signed HTTP
bridge.
