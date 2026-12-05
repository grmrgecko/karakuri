# Design plan: Configured notification services

**Feature**: `specs/018-notification-services` | **Date**: 2026-10-06 | **Updated**: 2026-12-04 | **Spec**: [spec.md](spec.md)

## Summary

Karakuri sends to the existing notification catalog through direct provider
clients. The connection owns credentials and allowed targets. Flows store
connection and endpoint IDs plus templates. Shared Bot message and Reply
to bot message nodes use provider text and private source routing across
chat, SMS, email and HTTP.

## Technical context

- Go 1.26.5 and Svelte 5. The catalog retains 36 service variants plus
  Karakuri dashboard alerts.
- `pkg/integrations/notification` owns provider implementations, validation,
  nested secret handling and per-send client construction.
- Telegram sends use `github.com/go-telegram/bot`, Discord uses `discordgo`,
  Matrix uses `mautrix` and other providers use their SDK or HTTP protocol.
- Existing encrypted Connection rows own settings. An additive receipt table
  deduplicates incoming deliveries across restarts.
- `pkg/connops` resolves running notification drivers; REST and MCP use it.
- `frontend/src/routes/settings/Notifications.svelte` renders catalog-driven
  credentials and explicit endpoint rows. ConfigForm adds an endpoint picker.
- At most four sends remain active, including timed-out SDK operations. Endpoint
  lists hold 1–100 entries, targets up to 32 KiB, subject/body up to 4/64 KiB,
  and node timeouts accept 1–120 seconds (default 30).

## Constitution check

- The node is impure and nonretryable. Delivery may be uncertain after errors.
- Draft/node tests have real effects; settings changes affect future sends.
- Connections read/write/invoke permissions govern discovery/configuration/direct
  sends. Flow actions retain existing execution authorization.
- Encryption and persistent formats remain readable. Stored notification config
  is a new connection kind, not an application DB migration.
- Verify through real local receivers, Makefile builds/tests, MCP and browser.

## Design and contracts

Catalog metadata supplies service-specific string credential fields and endpoint
formats. Parse structured credentials/endpoints or JSON strings for the generic
connection form. Validate before persistence. Extend ConnectionKind with mask and
restore hooks for structured secrets; notification hooks redact credential fields
and all endpoint targets. Sentinels restore by stable endpoint ID, never position.
Service type is fixed after creation. Removed endpoint targets are discarded.

Send-only drivers start without contacting providers. Construct a fresh
provider client after checking enabled state and exact endpoint membership.
A provider send takes the single resolved target directly. Karakuri uses
provider SDKs and implements the provider HTTP or socket operations it needs.
FCM must use explicit inline credentials and inspect rejected-token responses;
Lark must not create a hidden heartbeat; SMTP uses a cancellable connection.
LINE Notify appears unavailable because the provider retired it. WhatsApp uses the Business Cloud API with explicit business phone credentials.

A send acquires a cancellable four-slot lease. Its worker retains that lease until
the underlying operation ends, even if the caller's deadline has already expired.
Context-aware clients stop network work, but delivery may already have been
accepted. HTTP clients supplied by Karakuri have a timeout and refuse
redirects. Keep upstream errors private because
they can contain credentials, receiver addresses and response bodies; public
errors state the failure category without raw upstream text.

Settings expose the catalog and use existing connection CRUD. Discovery returns
only endpoint IDs and labels. Direct REST/MCP sends share connection operations.
The notification node interpolates subject/body, uses the selected ID literally,
and preserves the message after successful acceptance. The endpoint picker derives
its options from the selected masked connection; stale selections remain visible.

## State and data model

See [data-model.md](data-model.md) and [contracts/notifications.md](contracts/notifications.md).
Existing dependency tracking identifies the node's connection field, so deletion
is blocked for referenced services and exports clear connection IDs as usual.

## Verification

Real HTTP fixtures verify selected-recipient delivery, malformed/rejected requests,
redaction, cancellation and no network activity for unknown endpoints. API fixtures
verify encrypted nested-secret round trips, ID-based restoration and permissions.
Catalog coverage compares all 36 variants with the pinned upstream inventory.
Run server/frontend builds and tests through Makefile, restart and verify the
service. Use a local receiver for MCP sending. Inspect settings and live endpoint
selection/parameter ports in the browser, capture screenshots and check console.

## Risks and open decisions

Importing all providers adds their SDK dependency trees. Some upstream SDKs have
limited cancellation and may occupy execution slots after callers time out.
No live credentials are available for paid/cloud providers, so local checks do not
claim delivery to every external service.

## Two-way notification architecture

Telegram, Discord, Twilio SMS, Slack, Matrix, Mattermost, Rocket.Chat, LINE
and WhatsApp Business Cloud implement these contracts, alongside Viber,
Plivo, Lark, Google Chat and the signed HTTP bridge. Other provider
transports and companion setups remain in the rollout. LINE and WhatsApp
share bounded signed JSON intake on the connection-scoped callback route.
LINE resolves the destination from the channel token using its SDK. WhatsApp
checks the configured business account and phone number IDs and uses
`github.com/wapikit/wapi.go` for signature verification and text sends. Reply origins enforce the provider's reply window.

### Implement each provider in Karakuri

Keep the `notification` connection kind, service IDs, endpoint IDs, masked
secret handling and public send contracts. Use the provider SDK directly
where it supplies the needed operations. Implement transport calls in
Karakuri where needed. The existing service switch dispatches sends and
provider implementations own their specific lifecycle and receive/reply
logic. Share connection policy, normalized events and the two node contracts.
There is no separate registry, notification framework, or external bot
runtime to maintain. The outbound migration removes `nikoksr/notify`.

The [provider matrix](providers.md) accounts for each existing variant.
Implement transport families in slices, then complete all supported rows.
A catalog entry is advertised as two-way after the provider-specific
fixtures pass. App replacements for webhook-only variants have distinct IDs
and setup. Existing connection graphs keep their configured bot identity.

### Connection lifecycle and ingress

- Add optional inbound configuration to the encrypted connection settings.
  Reuse endpoint IDs, add opt-in receiving and separate allowed sender IDs
  for shared conversations, and mask private values. Existing rows remain
  send-only until opted in. Resolve an incoming provider account,
  conversation and sender to exactly one configured receiving endpoint.
  Reject ambiguous bindings on save where the provider ID is known and at
  arming or intake otherwise. Compare canonical account-scoped stable IDs.
- For poll and stream transports, use the driver's context, a lease scoped to
  the actual provider consumer identity and bounded reconnect/backoff. Use
  provider-supported resume where it does not replay traffic from before
  arming. Apply provider-supported rate-limit delays. Publish sanitized
  credential, permission, disconnect and competing consumer status. Leave
  configured send availability independent of receiving state.
- Route public provider callbacks to a dedicated connection-scoped ingress in
  `pkg/http`. The connection ID is routing only. The provider adapter must
  validate the original request using its official signature or token
  protocol, timestamp and replay rules where available, and verify that its
  account or tenant matches the connection. Handle setup challenges and
  required acknowledgements without starting a run. Use bounded bodies and
  batches, trusted public endpoint configuration and an explicit opt-in.
  Use a documented authenticated relay for providers whose inbound format
  cannot be verified directly. Never take reply URLs from arbitrary message
  content or accept redirects to a different provider host.
- Filter off-account, unauthorized and unsupported traffic before it reaches
  the engine. Suppress self-messages, bot messages and automated mail where
  reliably identified. Normalize accepted text and safe message metadata.
  Dispatch each event to matching subscriptions with independent envelopes.
  Use deployed triggers, rearm on connection change, and check cancellation,
  current driver identity and the version's run user's current access right
  before emit. Use a transport-specific boundary to skip traffic sent while
  disarmed. Mark an adapter incapable of safe catch-up if it cannot reliably
  distinguish old events from fresh ones.
- Store bounded receipt claims keyed by connection, provider account scope
  and stable event ID hash. Claim atomically before dispatch, retain through
  that adapter's documented retry window, prune expired claims at intake
  and purge claims on connection deletion. Derive receipt IDs from stable provider identities, not body text.
  Reject work at capacity and use provider backpressure where supported.
  Acknowledge only after the dispatch decision and independently of flow
  completion. Invalid and unauthorized traffic produces no receipt backlog.
  A crash after claiming and before dispatch can lose an event. Receipts do
  not store message bodies, queue runs or replay work on restart.

### Flow authoring and safe replies

Register `notification-message` (Bot message) and `notification-reply`
(Reply to bot message) in `pkg/nodes/core`. The trigger uses a connection
field and one eligible endpoint. Test execution uses ordinary supplied
payloads. Catalog and connection discovery drive dependent settings and
pickers. Draft saves permit incomplete config. Deployment and arming validate
resolved settings and use access, including dependencies resolved through
parameter ports at arming. Keep stale choices visibly invalid.

Give the built-in reply node read access to a private, typed origin attached
to a live run by the trusted trigger path. Extend the engine's built-in
context as needed. Do not carry reply authority in `Msg`, script arguments,
run variables, public run options, serialized waits or the plugin protocol.
Copies of the payload, manual tests, reruns and runs restored across process
restart cannot acquire an origin. Ordinary nodes and value edges can transform
the text without changing the destination. In-memory waits within that same
live run preserve the origin until policy expiry.

The origin binds account, provider event, endpoint, original conversation
and optional thread or reply credential. It also binds the settings revision
used when accepting the message. Resolve the current running connection and
verify its account, receiving config, endpoint, sender and the live run
user's access immediately before network I/O. Refuse a changed destination,
expired window or removed thread. An adapter can reply in the same
conversation when it never offered thread context. It cannot silently
flatten a known thread or substitute a user-supplied address. Provider
callback acknowledgements are independent of flow reply timing. For fast
reply tokens, enforce the deadline or use a provider-documented asynchronous
reply to the verified origin. Use nonretryable sanitized failures and the
existing send concurrency and timeout rules.

### Compatibility and rollout

1. Add receiving config and catalog fields, normalized trigger and
   private reply context. Prove the shared contract with a polling chat,
   persistent chat stream and authenticated SMS/webhook adapter in the first
   implementation slice. Telegram, Discord and Twilio are representative
   fixtures for those three paths.
2. Implement remaining chat adapters, including separate app modes, then
   SMS and email companions and restricted provider cases in the
   [provider matrix](providers.md). Keep both outbound regression and
   inbound/reply fixtures for each adapter. Preserve each working send
   contract while adding the needed provider methods.
3. Finish provider-specific setup in [the notification guide](../../docs/notifications.md)
   and introduce the two flow nodes in the flow authoring guide as providers
   ship. Review readiness with [the verification sequence](quickstart.md).
   Show setup for receiving modes and explain one-way entries in the catalog.

Existing databases, flow JSON, REST/MCP send calls, exports, backup keys and
encrypted settings remain readable. Receipt storage uses an additive
migration. Deploy and invoke still use current permissions. Provider modes
requiring new credentials get optional fields or distinct service entries,
with explicit setup and stable old IDs. Send verification exercises the saved destinations, payload formats and
error handling after the direct provider migration.


## Additional provider transport choices

- Viber verifies the body HMAC using the bot token. Its Go callback model
  supplies the event, sender, timestamp and message token. Outbound HTTP
  stays cancellable and uses the exact subscriber ID.
- Plivo verifies the V2 URL signature and a private callback query token.
  V2 alone covers the base URL and nonce. The account messaging API
  checks the inbound record's direction, type, numbers and receipt
  timestamp. The reply uses the same receiving number.
- Lark uses the official SDK long connection and a per-app receiving
  lease. The driver owns cancellation and reconnection. Match app ID,
  tenant, chat ID and approved user open ID before delivery. The existing
  message SDK replies to the source message ID and preserves its topic.
- Google Chat uses the Google ID-token validator with the callback URL as
  audience and checks the verified Chat system account. App credentials
  authorize replies through the Chat API, with required thread matching
  when the event supplies a thread.
- HTTP bridges sign text, stable routing fields and a timestamp with HMAC
  SHA-256. The endpoint pins the reply URL. Existing outbound HTTP
  sends retain their subject and message payload.

- WeChat checks the callback signature before using the provider's
  encrypted-message decoder. It requires the configured App ID and
  original account ID and replies through the customer service API.
- DingTalk uses its Stream SDK frame and callback types over a
  lifecycle-managed WebSocket with bounded messages and a per-app
  lease. Direct and addressed group text must match configured
  organization and senders. The reply uses the provider's session
  route only on the fixed DingTalk host and within its expiry.
- Pushbullet chat mode polls the authenticated account's Push API
  by modification watermark and filters by creation time, direct
  direction, account and saved contact. Each reply verifies the
  active provider chat user before sending and checks the recipient
  ID in the response.

- SMTP, SES, Mailgun, transactional Mailtrap and SendGrid accept a
  trusted relay envelope signed over the full JSON body. The relay
  attests envelope recipient, authenticated sender, MIME Message-ID
  and receipt time. Recheck saved endpoint eligibility, exact
  mailbox, reply-to equality and automatic-message metadata. Native
  providers send plain-text replies with In-Reply-To, References
  and Auto-Submitted headers. Existing outbound payloads are preserved.
- SendGrid also verifies the Inbound Parse ECDSA signature over the
  original multipart body before reading MIME, then requires an
  aligned valid DKIM signature, signed recipient and message headers,
  and matching SMTP envelope. Amazon SES can use a dedicated SQS
  subscription with trusted receipt verdicts and Base64 MIME.
- Amazon SNS offers an explicit End User Messaging SMS mode. SMS
  and SES queue receivers validate the configured regional SNS topic,
  signature version, certificate origin and receipt age, and
  acknowledge only after admission decisions. AWS SMS uses the
  exact receiving number as the origination identity for replies.

- Textmagic uses the official SDK to verify the dedicated number and
  poll the incoming inbox by numeric message ID. Seed the watermark with the
  newest inbox ID and retry failed startup reads with backoff. Verify the outgoing
  preview resolves to the original receiving and remote numbers.
- X uses OAuth 1.0a user authentication and v2 direct-message endpoints.
  Match the authenticated account to the direct conversation, or match
  the configured group conversation and approved sender. Preserve
  numeric targets and route replies to the original conversation ID.
- Teams validates Bot Connector RS256 tokens against Microsoft discovery,
  Teams-endorsed keys, the bot audience and the signed service URL. Keep
  cached keys when discovery fails and throttle refresh attempts. Check
  tenant, installation and sender before admitting the activity. Use the
  single-tenant bot grant and exact source activity when replying.
- Reddit polls Modmail through an approved moderator OAuth grant. Match
  the community and stable participant identity, accept public text only,
  and recheck both parties before replying in the same thread. Send the
  application user agent on token refresh and API calls. Report overflow
  when all entries on a full page are at or after the watermark.
- Native Mailgun intake verifies the store callback signature and private
  route token, restricts retrieval to Mailgun's storage host and saved
  domain, and checks aligned DKIM, envelope sender and receiving mailbox.
  The signed relay mode remains available.
