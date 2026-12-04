# Data model: Configured notification services

- Connection kind: `notification`, using the existing encrypted Config column.
- Config: `service` catalog ID, `credentials` object of service-defined string
  fields, and `endpoints` array. Service selection is immutable after creation.
- Endpoint: `id` (1–64 ASCII letters/digits/underscore/hyphen), `label` (1–120
  bytes), `target` (1–32768 bytes). IDs are unique within the service.
- Credentials: only catalog fields, with required values and secret declarations.
  Inline JSON credential documents stay encrypted; no credentials-file paths.
- Public config: declared credential secrets and every endpoint target replaced
  by the unchanged-value sentinel. IDs and labels remain visible.
- Runtime: immutable driver configuration, cancellation on stop, and process-wide
  four-slot send capacity. No queued messages persist or resume after restart.
- Node config: connection ID, endpoint ID, subject/body templates, timeout 1–120
  seconds default 30. One execution targets one endpoint.

## Planned inbound and reply state

- **Provider capabilities.** Catalog metadata reports the transport, supported
  conversation types, reply behavior, required app setup and the reason for
  unsupported modes. Catalog IDs for existing sends remain stable.
- **Inbound configuration.** Optional encrypted connection settings store
  provider app credentials, account binding and relay/subscription setup.
  Endpoints add a receiving flag and approved sender IDs. Omitted receiving
  settings mean send-only. Mask connection secrets and recipient values
  including sender IDs. Restore unchanged masks by endpoint ID before
  comparing normalized values. Uniqueness covers provider account,
  conversation and any configured topic selector.
- **Accepted event.** A fresh trigger payload carries text and provider,
  connection and endpoint IDs, with optional subject, opaque message ID,
  sent time and conversation type. Keep credentials, raw provider objects,
  private addresses and reply-routing data outside the payload.
- **Reply origin.** Private state attached to the live run carries the
  provider account, authorized sender, conversation, optional thread or
  reply credential, message identity and expiry. Bind to the accepting
  connection settings revision. Drop on run completion, expiry or server
  restart. It is absent from serialized runs, waits and plugin messages.
- **Receipt claims.** An additive table holds connection ID, an account-scoped
  provider event ID hash and expiry with a unique claim constraint.
  Expire promptly and delete with the connection. Receipts do not retain
  messages or initiate work. They are included by the normal model backup.
- **Runtime.** Driver contexts, provider consumer leases, receive status,
  checkpoints for transport-specific reconnect and trigger subscriptions
  live in memory. Retire them on disable, rearm, replacement or shutdown.
