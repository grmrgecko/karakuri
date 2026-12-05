# Validation: Configured notification services

Run `make dev`, `make test TARGET=server`, and `make test TARGET=frontend`.
Restart `karakuri-dev.service`, verify active state and localhost:8080.

1. Start a disposable local HTTP receiver and configure its URL as one named
   endpoint of an HTTP notification service under Settings → Notifications.
2. Read/update the service without retyping targets; verify the receiver still
   gets the exact subject/body while reads and history contain no target secret.
3. Create an undeployed Value/Notification/Debug flow; send through MCP and the
   node, then try an unknown ID and a URL in place of an ID. Count receiver calls.
4. Reorder/remove endpoint rows and verify ID-based preservation and revocation.
5. Inspect all service choices, credential fields, target help and unavailable
   reasons. Switch selected services in a node and inspect endpoint options live.
6. Exercise notification parameter ports, capture settled screenshots and inspect
   browser console. Remove disposable settings/flows when functional checks end,
   or report any remaining development records.

## Evidence recorded on 2026-10-06

- `make dev` built server, frontend, agent, automation and plugins. Server and
  frontend `make test` targets passed. Go tests include the real REST permission
  chain, encrypted nested-secret edits, endpoint reordering/removal, real engine
  interpolation/envelope/retry behavior, HTTP cancellation and SMTP wire/MIME
  delivery. The pinned inventory fixture covers all 36 variants.
- MCP discovery returned 36 variants, including the two unavailable variants.
  Six requests reached a disposable loopback receiver across direct sends,
  single-node/full-flow runs, wired subject/body inputs and a masked settings edit.
  Raw URL/unknown ID attempts and the routed error run added no requests.
  Duplicate-ID saves were rejected. The error Debug node executed normally.
- Browser checks covered the complete settings dropdown, FCM credential help,
  WhatsApp's disabled save, the notification canvas, subject/message parameter
  handles and endpoint choices. Switching A to B changed the picker to B's
  endpoint while preserving A's ID as unavailable. Screenshots were captured
  after interactions. Console inspection found only an earlier 404 for a
  different flow's run endpoint, with no notification-related console error.
  The shared preview intermittently failed automation calls; the successful
  snapshots and DOM checks above were repeated after reconnecting.
- The notification verification flow and both temporary connections were deleted.
  The loopback receiver stopped. No notification test records remain. Existing
  development flows and connections were preserved.
- External-provider credentials were not available. Compilation and adapter
  inspection cover the full catalog; local checks do not claim live delivery
  to every cloud or paid provider.

## Planned validation for two-way providers

1. Run `make dev`, `make test TARGET=server` and `make test TARGET=frontend`.
   Restart `karakuri-dev.service`, verify it is active, and check HTTP.
2. Use local fixtures for an outbound poller, persistent stream and signed
   callback. Configure each with one approved conversation and another
   disallowed recipient or group sender. Check masked settings round trips
   and ensure a pre-upgrade outbound-only config still sends.
3. In the browser add Bot message → text processing → Reply to bot message.
   Switch connections and endpoint eligibility while the canvas is open.
   Verify the picker refreshes and keeps a stale selection visibly invalid.
   Capture settled screenshots after each canvas interaction and check the
   console. Leave visual-only drafts unsaved.
4. Use MCP to run a draft with sample text into Debug. Confirm no provider
   listener is started from the draft and a reply node reports missing
   origin. Deploy the flow and deliver a real fixture message. Rewrite its
   payload in the processing branch. Verify one run and one response to the
   original conversation and thread, including email reference headers when
   that adapter supports them.
5. Resend the fixture update, alter its signature, substitute another
   provider account, and try an unauthorized sender. Confirm no extra
   starts. Repeat after disabling or redeploying the flow, revoking a
   connection share and replacing endpoint settings. Confirm a parked
   run cannot redirect a reply after a settings edit. Simulate provider
   rejection, expired reply context and a restart between intake and reply.
6. For each adapter, run the same minimal intake and response check against
   its test account when available. Cover conversation types, required
   app credentials, provider ack deadlines, reconnect and exact reply
   routing before enabling its displayed capabilities. Record fixture
   coverage and actual live evidence separately. Remove disposable
   development records or report those left in place.

## Direct-send verification on 2026-12-04

- `make dev TARGET=server` and
  `make test TARGET=server PKGS='./pkg/integrations/notification ./pkg/api ./pkg/nodes/core'`
  passed. Telegram and Discord fixture checks verify destination, formatting
  and credentials on the wire. Notification and API checks cover the saved
  catalog, allowlist, cancellation, masked config and SMTP.
- After restarting the development service, MCP listed all 37 entries and
  delivered the exact subject and body once to a disposable HTTP endpoint.
  An unapproved endpoint was rejected, and the connection read masked the
  receiver target. The temporary connection was removed and no test flow
  was created.
- Provider fixture results cover the direct clients exercised locally.
  Live third-party delivery and the planned incoming and reply paths are
  separate checks.

## Telegram verification on 2026-12-04

- Server build and targeted server tests passed. The Telegram transport
  fixture sent an approved and unapproved group message and replayed the
  batch. Only the approved update was dispatched once. Its reply addressed
  the source message and thread. The fixture also checked refusal after a
  driver replacement.
- Frontend checks passed. In Chromium, the settings panel displayed the
  receiving and sender controls. Switching services on the canvas changed
  the endpoint list, excluded the send-only endpoint and kept the former
  selection visible as unavailable. Screenshots captured each tested state.
  The console showed a 404 when asking for the temporary draft's nonexistent
  last run.
- MCP verified sender masking, an unchanged-value settings edit, trigger
  output from a sample, and refusal to reply to a synthetic event. Test flows
  and the temporary settings connection were removed. The development service
  stayed active and its configured address answered HTTP.
- Telegram round trips were exercised with a fixture. Discord, Twilio and
  other provider receive/reply implementations remain pending.
- One later server run failed the queued-wait redeploy assertion
  `TestRedeployResumesQueuedWaitsOnNewVersion`. The same server package set
  passed on rerun.

## Discord and Twilio verification on 2026-12-04

- The Discord fixture established a Gateway WebSocket, delivered an approved
  message once across a replay, and skipped an unapproved sender. The reply
  fixture checked the original channel and message reference and suppressed
  mentions.
- The Twilio fixture refused an invalid signature, verified a signed message
  through the message resource, deduplicated its delivery, and sent from the
  receiving SMS number to the original sender.
- The running development server exposed Telegram, Discord and Twilio as
  receive-capable through MCP. Its real Twilio callback route refused an
  invalid signature and acknowledged a signed request from an unapproved
  sender. The temporary connection was removed.
- Chromium showed Discord's sender and Message Content controls and Twilio's
  public callback instructions. Screenshots captured both states. There were
  no console errors and no visual-test settings were saved.
- The server build and targeted HTTP and notification tests passed. The
  frontend type check and all 246 frontend tests passed. Provider testing
  used local fixtures. Live Discord and Twilio delivery is unverified.

## Slack and Matrix verification

- The Slack WebSocket fixture refused an event for another app, acknowledged
  each delivered envelope and admitted one start attempt for duplicate
  message and mention events. The reply fixture checked the channel and
  thread timestamp.
- The Matrix sync fixture skipped the first snapshot, an encrypted room,
  an unapproved sender and a duplicate delivery. Its reply fixture checked
  the original event and thread root and refused a room that was encrypted
  before the reply.
- The development server built and the notification, core node and HTTP
  test packages passed. MCP verified masked settings edits, receiving
  endpoint discovery and sample trigger execution for both providers.
  Chromium verified provider-specific setup fields and captured both
  settings states. The console had no errors. The two temporary
  connections were removed and no test flows were saved.
- Provider verification used local fixtures. Live Slack and Matrix
  account delivery remains unverified.

## Mattermost and Rocket.Chat verification

- The Mattermost fixture opened an authorized WebSocket, skipped self and
  unapproved posts, and dispatched one start attempt for a replayed post.
  The reply request retained its original channel ID and thread root.
- The Rocket.Chat fixture processed two history pages in chronological
  order, skipped stale and unapproved messages, and ignored repeated
  history. It verified the exact reply thread and refusal after room
  encryption was enabled.
- The server build and notification, core node and HTTP tests passed. MCP
  verified masked edits, receiving endpoint discovery and local test
  payloads. Chromium verified the provider-specific settings and captured
  screenshots without console errors. Both temporary connections were
  removed, and no test flows were saved.
- Provider checks used local fixtures. Live Mattermost and Rocket.Chat
  account delivery remains unverified.

## LINE and WhatsApp Business Cloud verification

- LINE fixtures verified webhook signatures, bot destination scope,
  conversation and sender matching, redelivery deduplication and the
  native SDK reply request with the originating token.
- WhatsApp fixtures verified the subscription challenge, webhook
  signatures, business account and phone number scope, direct contact
  matching, deduplication, origin expiry and exact reply requests for a
  phone number and a business-scoped user ID.
- MCP verified masked settings round trips and trigger samples for both
  providers. A signed WhatsApp callback started one deployed flow, and
  replaying it added no run. Both temporary connections and the temporary
  flow were deleted.
- Chromium verified provider-specific credential and receiving controls,
  each saved connection's callback path, and the WhatsApp status after
  delivery. It captured screenshots and reported no console errors.
  Live LINE and WhatsApp account delivery remains unverified.
- The server build and the full server and frontend test targets passed.
  The server suite passed after rerunning the MQTT node package, whose
  test broker connection timed out during earlier runs. The development
  service was restarted and answered HTTP requests on its configured
  listener.

## Viber, Plivo, Lark, Google Chat and HTTP bridge verification

- Provider fixtures checked unauthorized, malformed and repeated deliveries,
  provider/account scope, and the exact outbound user, number or thread.
  Relevant server and frontend test targets passed.
- Local MCP checks verified receiving endpoint discovery and masked edits.
  A deployed HTTP bridge flow received a signed event and sent one reply
  to a local receiver with the source sender and message ID. A duplicate,
  invalid signature and unapproved sender added no run or reply.
- Chromium checked the receiving controls and the saved bridge callback
  path and status before and after delivery. Screenshots were captured
  without console errors. Temporary flows and connections were removed.
- The development service restarted and answered HTTP. Live delivery
  through the four external providers was not exercised.

## WeChat, DingTalk and Pushbullet chat verification

- Local fixtures checked the WeChat challenge, encrypted delivery, App ID
  and original account checks, and customer-service reply payload.
- DingTalk fixtures checked the authenticated gateway request, mention
  policy, approved staff IDs, organization isolation and session reply.
- Pushbullet fixtures checked paged inbox filtering, repeated note IDs,
  contact account verification and the outbound reply payload.
- Relevant server tests and the development server build passed.
  MCP checked masked edits, endpoint discovery and WeChat's signed
  challenge at the running server. Chromium checked the three settings
  forms and captured screenshots without console errors. Temporary
  connections were removed. Live account delivery was not exercised.

## Authenticated email intake and AWS SMS verification

- Local fixtures verified signed mail relay intake, mailbox and sender
  enforcement, unrelated Reply-To rejection, and native thread headers.
  SendGrid fixtures checked signed multipart delivery and aligned DKIM.
  SNS fixtures checked topic and certificate scope and signed event
  handling. SES fixtures covered verdict checks and MIME extraction.
  AWS SMS fixtures checked exact origination and reply destination.
- The notification, HTTP, MCP and core node test packages and the
  frontend test target passed. Chromium checked the settings controls
  for the five mail services and AWS SMS without console errors.
- MCP deployed a signed mail relay flow on the running service. The
  signed message produced one reply to a local SMTP receiver with its
  original sender, thread headers, rendered subject and body. A
  duplicate, invalid signature and unrelated Reply-To produced no
  additional reply. The temporary flow and connection were deleted.
- The development server build and restart passed. Live cloud-provider
  delivery was not exercised.

## Textmagic, X, Microsoft Teams, Reddit and Mailgun verification

- The development server build, full server suite and all 246 frontend tests
  passed. The development service was restarted and answered HTTP on its
  configured listener.
- Transport fixtures checked the dedicated SMS number and rejection of a
  substituted Textmagic sender, X direct and group routing and v2 sends,
  Teams JWT audience and signed URL plus thread replies, public Modmail
  participant matching and same-thread replies, and Mailgun's signed
  storage callback, constrained MIME retrieval and aligned DKIM.
- The development server's MCP catalog returned 37 entries, of which 27
  offer receive and reply modes. MCP verified masked updates and Bot
  message samples for the five new provider paths. HTTP requests with
  missing callback credentials were refused for Teams and Mailgun.
- Chromium verified the final five settings forms, sender controls,
  provider-specific help, the send-only Lark webhook guidance, and the
  LINE Notify retirement message. Screenshots were captured without
  console errors. The settings form was cancelled without saving.
- A deployed flow received signed local email and returned exactly one
  threaded SMTP reply to the approved original sender. The flow and
  all temporary connections were deleted.
- Provider credentials and installations for live third-party deliveries
  were unavailable. The provider setup sections describe the account
  modes and prerequisites for those checks.
