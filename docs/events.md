# Event log

The event log records activity across Karakuri and your connected devices: what
happened, what object it affected, and who triggered it (a user on a dashboard,
an API key, a flow run, a remote agent, or Karakuri itself). View the log under
**Activity** in the navigation bar, embed it on a dashboard with the Activity
widget, work with it in flows using the Log Event and Event Logged nodes, or
query it via REST and MCP.

## What is recorded

| Category | Events recorded |
| --- | --- |
| Device | Control value changes (with old and new values), every press of a Buttons control (including repeated presses of the same button), commands sent to devices, devices going offline or coming back online, auto-imported device additions and removals, and state changes for Home Assistant entities configured in event settings. |
| Connection | Connection errors, initial connections, reconnects after failure, stopped connections, share changes, and auto-import errors. |
| Flow | Run failures (with error message and run link), deployments, enable/disable changes, and flow or folder share changes. |
| Agent | Agent enrollments, connections, disconnections, and share changes. |
| Security | Sign-ins, failed sign-ins, lockouts after repeated failures, sign-outs, revoked sessions, reused refresh tokens; creating, editing, or deleting users, passwords, groups, memberships, roles, permissions, role assignments, API keys, and connections; editing, deleting, or revoking agents, minting enrollment tokens, and rotating the CA; downloading or restoring backups; and rotating the encryption key. |
| System | Backup completions and failures, server start and stop, available update notices, update installs and failures, post-upgrade summaries, and downgrade warnings. |
| Custom | Entries written by flows using the **Log Event** node. |

To keep the log readable, Karakuri omits frequent sensor readings (such as
temperature sensors reporting every few seconds), device attributes other than
availability, Home Assistant entities not listed in event settings, and any
controls placed on the exclusion list. If a control mirrors a noisy sensor, add
it to the exclusion list in settings.

Secrets are never written to the event log. Failed sign-ins record the submitted
username without the password. Configuration edits record which field names
changed without their values, and changes to connection secrets appear only as
`credentials`.

## Actors

Every log entry records who or what caused the event:

| Actor | Displayed as |
| --- | --- |
| Signed-in user | Username, with `on a dashboard` for dashboard actions and `through MCP` for MCP calls. |
| API key | Key name and owner, such as `kitchen tablet (admin)`. |
| Flow | Flow name with a link to the run. |
| Agent | Agent name. |
| Karakuri | Internal actions such as schedules, recovery, connection status changes, and CLI commands (which include the OS user for `config rotate-key` and `backup restore`). |
| Unauthenticated client | Source address, such as a client making a failed sign-in attempt. |

## Deduplicating repeats

When the same event occurs on the same subject, by the same actor and source
address, within one minute, Karakuri collapses it into the subject's latest
entry and increments a repeat counter (displayed as `×12`). A connection
retrying every few seconds shows up as one entry with a counter. Intervening
changes are always kept separate: turning a light on, off, and back on creates
three entries, and identical actions from different actors or IP addresses get
separate entries.

## Activity page

**Activity** shows entries newest first and updates live as new events arrive,
loading older entries a page at a time. You can filter by category, severity
level, time range, subject (click any subject name in an entry), or free text
matching the message, subject, or actor.

Security entries are visible only to users with the `api:events:audit`
permission.

## Settings

Users with `api:events:write` can configure retention and filters under
**Settings > Event log**:

| Setting | Description |
| --- | --- |
| Keep entries for | Retention period per category in days, from 1 to 3650 (default 30 days; 365 days for `security`). |
| Most entries kept | Total entry cap from 10,000 to 10,000,000 (default 1,000,000). When exceeded, the oldest non-security entries are removed first; security entries are pruned only when they reach their age limit. |
| Controls not logged | Control IDs to exclude from logging, one per line. |
| Home Assistant entities logged | Lines of `<connection-id> <entity_id>` (up to 500 entries). Listed entities are logged whenever their state changes. |

Pruning runs on server startup and every six hours afterward.

## Dashboards

The **Activity** widget displays live log entries for the controls, devices, and
Home Assistant entities bound to its rows, along with who triggered each entry.
Each row is display-only, so viewers of a shared or public dashboard can read
only events for those specific subjects and can never read security entries.

## Flows

**Log Event** (`log-event`) writes a custom entry. It takes a message template
supporting `{{ }}` expressions (such as `{{payload.room}}`), a level, an
optional target control or device, and an option to attach the payload as
details. The entry is attributed to the flow and run, and the input message
passes through unchanged.

**Event Logged** (`event-logged`) triggers a flow when a matching entry is
written. You can filter by categories, levels, a specific control or device, and
substring text in the message. Collapsed repeat counts do not re-trigger the
node, and entries caused by the same flow are ignored so a flow cannot trigger
itself in a loop. Leaving categories empty matches every category except
`security`; matching `security` requires the flow's owner to hold
`api:events:audit`.

The trigger payload contains `id`, `category`, `level`, `message`,
`subject_kind`, `subject_id`, `subject_name`, `actor_kind`, `actor_name`,
`count`, `details`, and `at`. For failed sign-in alerts, trigger on category
`security` and level `warning` and wire the output to a notification node.

## Permissions, REST, and MCP

| Permission | Allows | Default roles |
| --- | --- | --- |
| `api:events:read` | Reading all categories except `security`, and reading event settings. | Admin, User |
| `api:events:audit` | Reading `security` entries. | Admin |
| `api:events:write` | Modifying event log settings. | Admin |

| Route | Permission |
| --- | --- |
| `GET /api/events` | `api:events:read`, or view access to a dashboard that binds the requested subjects |
| `GET /api/events/settings` | `api:events:read` |
| `PUT /api/events/settings` | `api:events:write` |

`GET /api/events` returns `{events, next_before}` and accepts these query
parameters:

- `category`, `level`, and `subject` (repeatable). Subjects use `kind:id`, such
  as `control:<uuid>` or `ha_entity:<connection>/<entity>`.
- `actor`, as `kind` or `kind:id`.
- `q`, for text search.
- `from` and `to`, as RFC 3339 timestamps or relative durations such as `now-24h`.
- `before`, set to the `next_before` cursor from the previous page.
- `limit`, from 1 to 500.

Requesting `security` entries without `api:events:audit` is rejected.

Live updates are published over WebSockets on `events` (requires
`api:events:read`), `events:security` (requires `api:events:audit`), and
`events:subject:{kind}:{id}` (requires `api:events:read` or a dashboard binding
that subject). New entries arrive as `event` messages, and repeat increments
arrive as `event_update`.

Over MCP, `list_events` accepts the same filters under the parameter names
`categories`, `levels`, `subjects`, `actor`, `query`, `from`, `to`, `before`,
and `limit`. `get_event_settings` returns the current retention and filter
configuration. MCP does not expose a tool to write log entries; use the **Log
Event** flow node for custom entries.

Because the event log is stored in the database, backups include it, and a
restore records itself as the first entry of the restored installation.
