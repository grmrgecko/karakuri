# Feature specification: Configured notification services

**Feature**: `specs/018-notification-services`
**Created**: 2026-10-06
**Status**: Outbound notifications and two-way Telegram, Discord, Twilio SMS, Slack, Matrix, Mattermost, Rocket.Chat, LINE, WhatsApp Business Cloud, Viber, Plivo, Lark, Google Chat, signed HTTP bridge, WeChat, DingTalk, Pushbullet chat, email intake and AWS SMS implemented. Other two-way providers planned.
**Input**: Send notifications using every service supported by nikoksr/notify. Settings configure each service and its allowed endpoints. Let a message sent to any supported bot-capable provider start a flow that processes it and responds. Implement each provider in Karakuri using provider SDKs or direct protocol calls.

## User scenarios and testing

### User story 1: Configure services and destinations (Priority: P1)

An operator saves credentials and named allowed endpoints under Settings,
then reuses that service from flows without copying credentials into graphs.

**Why this priority**: Settings own both connectivity and allowed destinations.
**Independent test**: Save, read, edit and restart a configured service. Its
credentials and endpoint targets remain protected and usable.

**Acceptance scenarios**:

1. Given a service, when the operator creates named endpoints, then only those
   endpoint IDs are available to notification nodes.
2. Given saved secrets, when settings are read and saved without changing them,
   then the real values stay private and the unchanged values remain usable.
3. Given malformed credential settings or duplicate endpoint IDs, when settings are saved,
   then the request fails without changing the previous configuration.
4. Given an adapter whose provider is retired or whose implementation cannot
   deliver, when it appears in the catalog, then its unavailable reason is
   visible and sending cannot report success.

### User story 2: Send to an approved endpoint (Priority: P1)

An author selects a configured service and endpoint, supplies a subject and
message using incoming values, and routes failures through the normal error port.

**Why this priority**: This is the requested automation action.
**Independent test**: Run a notification node against a local receiver and
verify the exact payload and destination. Attempt a destination outside settings.

**Acceptance scenarios**:

1. Given an enabled service and approved endpoint, when a node executes, then it
   sends once to that endpoint and preserves the input envelope on success.
2. Given a missing, disabled or removed endpoint, when a node executes, then it
   fails before constructing a sender or performing network activity.
3. Given an arbitrary URL or recipient in a message, when it is supplied as an
   endpoint, then the request is refused unless it is an allowed endpoint ID.
4. Given a provider rejection or cancellation, when delivery fails, then the
   error port receives a useful error without credentials, targets or message
   contents, and the action does not retry automatically.

### User story 3: Use the full service catalog (Priority: P2)

Operators configure any deliverable service variant in the established notification catalog, with settings describing its credentials and receiver format.

**Why this priority**: The user explicitly chose every upstream service.
**Independent test**: Compare the settings catalog with the established service
and variant inventory; verify an explicit adapter or unavailable reason for each.

**Acceptance scenarios**:

1. Given the supported service inventory, when settings are opened, then every
   variant appears with its fields and endpoint format or unavailable reason.
2. Given an upstream adapter with default destinations, when one endpoint is
   selected, then the send does not fan out to other destinations.

### User story 4: Handle a bot message in a flow (Priority: P1, planned)

An operator opts in to receiving from an approved conversation or sender. A
flow author uses Bot message to receive text and Reply to bot message to answer
in its originating conversation. The same nodes work across providers.

**Why this priority**: Users can request information or start an automation
from the messaging service they already use.
**Independent test**: Deploy the same text-processing flow for a chat bot and
a text messaging number. Send `status` to each and verify each reply reaches
its original conversation.

**Acceptance scenarios**:

1. Given an enabled receiving endpoint on a supported provider, when an
   approved user sends text, then each matching armed trigger attempts one
   run with normalized text and the approved endpoint ID.
2. Given an unapproved conversation, an unapproved sender in a group, or a
   send-only endpoint, when a message arrives, then it starts zero runs.
3. Given a disabled flow, an undeployed draft, or a flow whose run user
   lost access to the connection, when approved text arrives, then that flow
   starts zero runs.
4. Given an armed flow, when receiving is removed, its sender is revoked,
   or its connection is disabled, subsequent deliveries cannot start that trigger.
5. Given a test with sample text, the trigger can run without starting a
   provider listener. Reply to bot message fails without live reply context.
   An explicitly wired Send notification still performs a real send.
6. Given a live message in a supported conversation or thread, when the
   graph rewrites its payload before replying, the reply still reaches the
   original conversation or thread. Given expired reply context, revoked
   access or a rejected provider call, the reply fails through the normal
   error output without falling back to another destination.
7. Given a group bot whose provider supplies only mentions or addressed
   commands, settings describe that limit and ordinary unaddressed messages
   do not start flows.

### User story 5: Diagnose a bot receiver (Priority: P2, planned)

An operator can see whether their bot is receiving messages and act on
credential, provider, or competing-consumer problems.

**Why this priority**: An operator needs to tell a broken receiver from one
that has received no matching messages.
**Independent test**: Open a send-only webhook connection and a bot connection whose listener
conflicts with another consumer. Confirm settings distinguish them and offer
app setup or a conflict reason as appropriate.

**Acceptance scenarios**:

1. Given a provider webhook or another poller for the bot, when receiving
   starts, then the connection reports a sanitized conflict and outbound
   sending remains available to approved endpoints.
2. Given a temporary failure, when the provider is reachable again, then
   receiving resumes after bounded backoff where Karakuri owns the receiver.
3. Given send-only credentials, when the service has a separate bot offering,
   settings identify the required bot connection and setup. A provider without
   a supported two-way path explains its limitation.

### Edge cases

- Empty allowlists, missing subjects or bodies, overlong content, malformed JSON
  subscriptions, and invalid receiver identifiers have explicit validation.
- A timeout or disconnect may leave delivery uncertain. It must not cause a retry.
- Settings edits apply to later sends; an already-started send may complete with
  the configuration it acquired. Revoking an endpoint prevents subsequent sends.
- Draft and standalone tests perform real notification actions.
- Incoming text is untrusted input and follows normal flow run-history
  visibility and retention once admitted. Ignored messages produce no runs or
  message-body logs.
- Updates sent before a trigger was armed are skipped. A brief provider
  outage during the same arming may delay messages. Restarts, refused run
  starts, and provider retention limits can cause message loss.
- Two matching triggers start two independent runs. Filtering and response
  routing remain explicit in the graph.

## Requirements

### Functional requirements

- **FR-001**: Settings MUST preserve the existing notification service IDs and destinations when moving to direct provider implementations. Unavailable adapters MUST have a visible reason.
- **FR-002**: Each saved service MUST own an explicit allowlist of stable endpoint IDs, labels and provider targets. Nodes MUST select one allowed ID per execution.
- **FR-003**: Service credentials and endpoint targets MUST be encrypted at rest, masked on read, preserved by unchanged-value edits and absent from graphs, discovery responses and execution errors.
- **FR-004**: Configuration writes MUST validate the service, required fields, endpoint uniqueness and target format before changing stored state. An empty allowlist MUST be refused.
- **FR-005**: The notification node MUST accept a configured service, approved endpoint ID, subject and body templates, and a bounded timeout; it MUST preserve the input message on success.
- **FR-006**: Endpoint membership and enabled service state MUST be checked before sender construction. Arbitrary URLs or recipients MUST NOT bypass the allowlist.
- **FR-007**: Selecting one endpoint MUST deliver only to that destination without invoking default or broadcast recipients.
- **FR-008**: Delivery failures MUST use normal error routing without automatic retries. Cancellation and timeout limitations of upstream adapters MUST be described accurately.
- **FR-009**: Settings operations and service discovery MUST share REST/MCP rules. Configuration uses connection read/write permissions; direct sends use connection invocation permission. Connection use and edits MUST also respect object-level grants. Flow execution follows existing flow authorization.
- **FR-010**: The editor MUST list endpoints from the selected configured service and refresh that list when the service changes. Removed selections MUST remain visibly invalid instead of switching destination.
- **FR-011**: Existing application databases, encrypted secrets and enrolled identities MUST remain readable without regeneration or migration.
- **FR-012** (planned): Receiving MUST be opt-in per approved endpoint.
  Existing endpoint settings default to send-only. For shared conversations,
  operators MUST approve both the conversation and the allowed senders.
- **FR-013** (planned): Bot message MUST select a receiving connection and
  approved endpoint. It MUST expose normalized text, connection, endpoint,
  provider, and available message metadata. Ignore unsupported events,
  unapproved traffic, messages from the connection's own account and other
  automated messages that the provider can identify.
- **FR-014** (planned): Live delivery MUST reach only enabled, deployed
  triggers with current access. Provider retries within the documented
  deduplication window MUST produce no extra start attempts. Test starts MUST
  use supplied sample input without reading the provider.
- **FR-015** (planned): Reply to bot message MUST use the originating
  conversation and thread when supported. It MUST recheck current authority
  and eligibility. An edited payload, forged test event, expired reply
  context or changed destination MUST NOT authorize a reply. Missing or
  rejected replies use the ordinary nonretryable error output. Send
  notification remains available for an explicit send to an approved endpoint.
- **FR-016** (planned): Settings MUST expose sanitized receiving status and
  setup needs, including credentials, consumer conflicts and rate limits.
  Transient receiver failures MUST use bounded recovery. A failed receiver
  MUST NOT independently block an otherwise valid outbound send.
- **FR-017** (planned): The editor MUST offer only eligible services and
  receiving endpoints for Bot message, refresh them when the connection
  changes, and display stale selections as invalid.
- **FR-018** (planned): Every current notification variant MUST have an
  explicit two-way disposition in the catalog. Providers with a supported,
  authenticatable text receive path and reply API MUST have a
  two-way implementation in Karakuri, including when the existing variant needs an app or
  inbound service companion. Providers with no such path MUST explain their
  limitation. A provider's supported account modes, room types, permissions,
  reply windows and hosting requirements MUST be visible during setup.
- **FR-019** (planned): Callback and stream events MUST be authenticated and
  bound to the configured provider account before admission. Event text,
  provider-supplied URLs and visible graph fields MUST NOT grant access or
  select reply targets. Disabled or revoked endpoints cannot admit new
  callbacks. Ignored, duplicate and rejected events MUST avoid logging message
  text, secrets or private addresses.

### Key entities

- Notification service: named enabled connection with provider credentials.
- Allowed endpoint: stable ID and label with an encrypted provider target.
- Notification request: service ID, endpoint ID, rendered subject/body and deadline.
- Incoming bot message: plain text received for an opted-in endpoint with
  its provider identity, available message ID and timestamp.
- Reply context: server-held origin and reply constraints for one live run.

## Success criteria

- **SC-001**: Every upstream service variant has a settings entry and either a working adapter or a stated upstream unavailability reason.
- **SC-002**: A local receiver gets the expected notification once; invalid endpoint tests produce no requests.
- **SC-003**: Settings round trips preserve secrets without revealing them, including reordered and removed endpoints.
- **SC-004**: Relevant Makefile builds/tests and MCP/browser checks pass; the development service remains active and answers HTTP.
- **SC-005** (planned): For each two-way adapter, one approved text starts a
  deployed flow and returns one response to its original conversation or
  thread. A duplicate, an unauthorized sender and a disabled flow produce
  zero additional starts or replies.
- **SC-006** (planned): Masked settings edits preserve credentials and targets.
  Disabling receipt stops new runs while an explicit allowed send still works.
- **SC-007** (planned): The provider inventory accounts for every existing
  variant. Each published two-way mode passes its authenticated intake,
  duplicate-delivery and exact-reply fixture and has a documented live check.

## Assumptions and scope

- Saved notification services reuse encrypted integration connections and existing permissions.
- One node sends to one endpoint. Authors can fan out deliberately in the graph.
- Provider-specific advanced attachments and interactive messages are outside this change.
- Live paid-service delivery requires credentials; local fixtures verify transport and allowlist contracts without contacting third parties.
- Scope includes direct messages, groups or channels, email and SMS where a
  supported provider API exposes conversation input and response. Plain text
  and commands as text are the common first milestone for each adapter.
  Reactions, attachments, buttons and incident-state actions require separate
  contracts.
- A separate app, supported business account, subscribed number, mail intake
  route or relay may be required. A platform's send-only variants keep their
  existing contracts. Unsupported and unverified features are labelled as such.
- Intake is best effort. A provider may delay or drop events during outages.
  No replay is promised when the flow was disarmed or the server was down.
  Reply context belongs to the originating live run and may expire according
  to provider policy. Explicit sends still use current endpoint settings.

## References

- [Provider coverage](providers.md)
- [Connection requirements](../004-connections-devices/spec.md)
- [Flow authoring](../../docs/flow-authoring.md)
- [Connection access](../047-connection-agent-access/spec.md)
- [Flow execution](../003-flow-execution/spec.md)
- [Upstream library](https://github.com/nikoksr/notify)
