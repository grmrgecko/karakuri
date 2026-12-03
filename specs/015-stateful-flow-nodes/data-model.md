# Data model: Stateful flow nodes

- Hysteresis: durable map of key to active boolean, atomic transition updates.
- Rate timer: durable next-admission timestamp; existing unkeyed `next_at` remains.
- Debounce/trigger: transient owned arm, deadline and optional pending message.
  Keyed state must not consume another key's timer. Reset invalidates ownership.
- Dedupe: existing `seen`, `max`, `latest` values with optional admission timestamp records.
  Rejected messages do not move timestamps; expired entries are removed lazily.
- Fresh pull: isolated in-memory values/inflight cache per observation. No ordinary
  run cache writes, persisted values, or repeated producer success events.
- Condition wait: each `exec:` row retains its message, absolute deadline,
  start time and optional key. The transient node registry owns a wake channel
  and cancellation context per active observer. Registration, terminal claims,
  and keyed policies are serialized on the node registry. Rows lacking a key
  are readable as members of the unkeyed bucket.
- Watchdog: one row per watched key. Pending rows hold the newest timestamp,
  its message, and the absolute expiry. A checkpoint turns an expired row
  into state only, retaining the timestamp for rejecting old reports and
  detecting recovery.
- HA hold: live per-entity arm plus connection continuity. Never persisted.
- HTTP error: message, retry permission, optional minimum delay and JSON-compatible
  bounded safe details. Error branches preserve the original input envelope.

No database schema changes, secret re-encryption, identity changes or migration
of existing graph documents is required.
