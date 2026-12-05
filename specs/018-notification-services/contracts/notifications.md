# Notification contracts

Settings reuse `/api/connections` CRUD with kind `notification` and config
`{service, credentials, endpoints: [{id,label,target}]}`. MCP uses save_connection.
Read/write permissions and masked-secret updates match ordinary connections.

`GET /api/notification_services` and MCP `list_notification_services` expose
catalog IDs, labels, credential fields, target formats and unavailable reasons.
`GET /api/connections/{id}/notifications/endpoints` and MCP
`list_notification_endpoints` return only endpoint IDs/labels. Discovery requires
connection read permission.

`POST /api/connections/{id}/notifications/send` and MCP `send_notification` accept
`endpoint`, `subject`, `message` and `timeout` (integer 1–120, default 30).
Direct actions require connection invoke permission and enforce the same allowlist
as nodes. Success means the selected provider call accepted the send; it does not
prove the recipient received or read it. Timeout/failure may leave delivery uncertain.

`notification` is an impure Network node with Any input/output and an Error
output. Fields are `connection`, `endpoint`, `subject`, `message`, `timeout`.
Subject/body support normal interpolation. Endpoint IDs are literal, including
when supplied through parameter inputs. No raw receiver URL or credential can
be supplied by the node. On success the input envelope passes through unchanged;
on failure the engine routes a sanitized nonretryable error.

## Two-way contracts

Settings add an optional `receive` object to connection config for
provider-specific receiver settings when required, and an opt-in
`endpoints[].receive` flag. Telegram and Discord encrypt `endpoints[].allowed_senders` alongside their
chat targets. Discord accepts optional credential `receive_message_content`
for the privileged Gateway intent. Twilio uses `from_phone_number` for the
receiving number, an endpoint number for the approved sender, and credential
`receive_url` for the complete public HTTPS callback URL. The catalog reports
inbound transports, conversation types, reply support, prerequisites and
unavailable reasons. Endpoint discovery can expose receiving eligibility
with the same permissions as existing endpoint discovery. Existing send
requests, responses and graph fields retain their current meaning. Details
of the additive fields follow [the data model](../data-model.md).

A connection-scoped callback at `/api/notification_ingress/{id}`,
exists only for a configured callback adapter. Request format, authentication,
challenge response and success response follow the provider's envelope.
The callback never waits for flow output. It is separate from flow webhooks,
connection CRUD and direct send endpoints.

**Bot message** (`notification-message`) selects a connection and one
receive-enabled endpoint. Its `out` port emits an object. For example:

```json
{
  "text": "status",
  "provider": "slack",
  "connection_id": "e29cb6ef-e0d4-4f12-a7f8-4b84acd908a3",
  "endpoint_id": "home",
  "message_id": "1712592000.000100",
  "sent_at": "2026-12-04T16:00:00Z",
  "conversation_type": "direct"
}
```

Text, provider, connection and endpoint are required. Optional fields
include opaque `message_id`, RFC 3339 `sent_at`, `conversation_type`
(`direct`, `group`, `email`, `sms` or `modmail` where specified by the provider), and `subject` when available.
Sample test runs supply a local payload and cannot establish a live origin.

**Reply to bot message** (`notification-reply`) takes the current message,
required response text template, optional subject where applicable, and the
ordinary notification timeout. It uses only the originating live run for
destination and thread data. It passes the input to `out` on successful
acceptance and routes sanitized nonretryable failures to `error`. Lack of
live origin is a failure, including tests with copied provider payloads.
Ordinary Send notification remains the action for explicit allowed destinations.

### Discord and Twilio provider behavior

Discord uses the bot identity and the Gateway's message event timestamp.
An endpoint binds a channel or thread ID and an explicit user allowlist.
Reply uses Discord's exact channel and message reference, fails if the
reference is missing, and suppresses mentions.

Twilio accepts signed form POSTs at `/api/notification_ingress/{id}`. The
signature uses the configured public URL and account auth token. Callback
routing fields must match the configured account and receiving number.
Approved SMS deliveries use the provider message record's creation time
to exclude messages sent before arming. A handled callback returns empty
TwiML and the action replies asynchronously from the receiving number.

### Slack and Matrix provider behavior

Slack receiving uses the bot token, configured `app_id`, and masked
`app_token`. Socket Mode hello and delivery data must match the app. The
callback authorization must match the workspace and bot user from the bot
token. Only approved channel and sender IDs are admitted. A message and
app mention with the same workspace, channel and message timestamp share
one receipt. The reply keeps Slack's existing thread timestamp or starts
a thread at the source message.

Matrix receiving uses the existing homeserver, user ID and access token,
with explicit room and sender approval. The token's account must match
the configured user ID. The first filtered sync establishes a cursor.
Incremental sync skips self-messages, edits and encrypted rooms. The reply
checks current room encryption and uses the originating room and event ID,
with the thread root when present.

### Mattermost and Rocket.Chat provider behavior

Both use explicit endpoint and sender approval. Mattermost uses the saved
token to resolve its account and authenticate an outbound WebSocket. It
admits ordinary posted events and uses the source channel and
`root_id` when replying. For a top-level post, its ID becomes the reply root.

Rocket.Chat 8.9 and later uses authenticated REST room history. Each room
has a timestamp watermark and remembers message IDs tied at that timestamp.
The poll examines up to five history pages of up to 50 messages per room.
Rocket.Chat may apply a lower response page size. Overflow drops older
entries and is reported. Each reply verifies that the exact room is still
unencrypted and sends using the originating room ID and thread root.


### LINE and WhatsApp provider behavior

Both providers accept bounded JSON POSTs at
`/api/notification_ingress/{id}`. LINE verifies the original body against
`X-Line-Signature` and checks `destination` against the channel token's
bot user ID. Only active text events from an approved user or approved
group or room and sender are eligible. The webhook event ID deduplicates
redeliveries. Replies use the one-time token and expire one minute
after intake.

WhatsApp answers the GET verification challenge using the configured
verify token. POSTs require a valid `X-Hub-Signature-256` over the original
body. Entries must match the business account and phone number IDs.
Approved direct text contacts match the business-scoped sender ID, its
parent ID, or the normalized phone number, in that order. The phone number
ID and message ID deduplicate delivery. Replies address the matched sender
from the original business phone number, with the source message ID in the
Cloud API request, within 24 hours of the incoming message timestamp.

### Textmagic, X, Microsoft Teams, Reddit and Mailgun behavior

Textmagic polls inbound SMS and binds delivery to the approved remote
number and the account's configured dedicated number. Each receiver
session starts after the newest inbound message found at startup. Sending
with that number requires an exact sender and recipient match in the send
preview.

X uses authenticated v2 DM event lookup, requires the expected direct
conversation or group and allowed sender, and ignores self messages.
A reply uses the event's original conversation ID. Proactive sends use
the saved user ID or group ID.

Teams verifies the signed Bot Connector service URL, app audience and
tenant. Direct or addressed group and channel messages must match the
configured conversation and sender. Replies use the activity endpoint
with the exact original conversation and activity IDs.

Reddit matches the community and participant under a moderator OAuth
grant. Only public text from the approved participant can dispatch.
Replies recheck both parties and post as the community to the exact thread.
Receiving status reports overflow if every conversation on a full result page
was updated at or after the prior watermark.

Mailgun verifies signed store notifications with the configured signing key
and route token, then checks the provider's stored MIME against the mailbox
and approved sender. The native and trusted relay modes both use email's
shared origin and threading rules.
