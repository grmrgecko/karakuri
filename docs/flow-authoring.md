# Authoring flow graphs

A flow is stored as a JSON graph of nodes connected by edges. The visual
editor, REST API, and MCP tools all read and write this same format.

## Lifecycle

Every flow has an editable **draft** saved with lenient validation (allowing
incomplete config fields and nodes from currently unloaded plugins).

- **Deploy** strictly validates every branch reachable from a trigger
  (including value dependencies; shared subflows and triggerless flows are
  validated in full) and freezes the entire draft into an immutable numbered
  version. Unconnected work-in-progress nodes do not block deployment.
- **Enable** arms triggers on the deployed version.
- **Test run** strictly validates the branch reachable from the chosen start
  node and executes it directly against the draft without deploying.
- `validate_flow_graph` with `strict: true` checks the entire submitted graph.

Browser editors and MCP clients edit the same shared draft, and open editors
refresh automatically when another client saves (preserving node selection if
the draft revision is unchanged). Read `draft_revision` from `get_flow` and
pass it as `expected_revision` to `save_flow_graph` or `patch_flow_graph` to
prevent overwriting concurrent edits. Use `diff_flow` to inspect changes
against the deployed version before deploying. Restoring a version replaces the
draft (graph, name, description, and error routing) without deploying or
changing enablement.

Typical programmatic workflow: save or patch the draft, run
`validate_flow_graph` with `strict: true`, execute `run_flow_test`, inspect
per-node results with `get_flow_run`, then deploy and enable.

## Ownership and sharing

A flow's creator owns it and can share it with users or groups at four
cumulative levels:

| Level | Access granted |
| --- | --- |
| `faceplate` | View and apply the flow's faceplate tabs only (no graph access). |
| `view` | Read graph, versions, run history, active runs, pending waits, export, and flow event log entries. |
| `edit` | Edit draft, test, deploy, enable/disable, trigger runs, and cancel runs or waits. |
| `admin` | Share and delete the flow (owners always have `admin`). |

`api:flows:manage` (included in Admin's `api:*`) grants `admin` on all flows.
Role permissions (`api:flows:read`, `api:flows:write`, `api:flows:deploy`) gate
flow capabilities globally, while ownership and shares determine which specific
flows a user can act on. Inaccessible flows return 404.

Share from the flow list, editor toolbar, or `POST /api/flows/{id}/shares` with
`{"username": "...", "permission": "edit"}` (or `group_name`). Share changes
are logged in the event log and are independent of version history. Only
holders of `api:flows:manage` can transfer ownership via `owner_id` on
`PUT /api/flows/{id}`.

**Folders** share recursively via `POST /api/folders/{id}/shares`: a flow's
effective level is the highest of its own shares and every ancestor folder's
shares. Renaming a folder requires `edit`; moving, deleting, or sharing it
requires `admin`. Placing an item in a folder requires `edit` on the
destination (and `admin` on a moved flow, since destination shares apply to
it). Users do not see folders they lack access to; flows shared out of an
inaccessible folder appear at root.

The flow list updates live across tabs and users. Status dots indicate live
state: orange (running), green (succeeded), yellow (succeeded with handled
errors), red (failed), gray (canceled), and hollow (never run).

Flow names only need to be unique among flows you can see. Internal links use
flow UUIDs; slugs like `/flows/porch-light` open a unique match or show a
picker when multiple accessible flows share a slug
(`GET /api/flows/by_slug/{slug}` lists matches).

Cross-resource access rules:

- **Shared subflows**: adding a new shared-subflow reference requires `view`
  access on that subflow (existing references stay saveable; imports check all
  references). Deployed flows resolve subflows as the system so losing view
  access later does not break an active deployment. Exporting or calling
  `import_subflow` requires `view` on every referenced subflow.
- **Error flows**: assigning a new `error_flow_id` requires `view` on that
  flow.
- **Widget triggers**: triggering via `api:flows:trigger` or deploying a
  dashboard bound to a flow's widget trigger requires `edit` on that flow.
  Dashboard viewers then fire triggers under the dashboard's control policy;
  see [What a dashboard exposes](dashboard-security.md).
- **Connections and agents**: test runs execute as the caller; deployed flows
  execute as whoever deployed them (preserved across faceplate applies).
  Deployment rejects connections or agent nodes the deployer cannot use. At
  runtime, any node referencing a connection (including dynamic/scripted ones)
  or agent no longer shared with the run user fails before making external
  calls.

Default `User` role accounts can create and deploy their own flows, and need
explicit shares to collaborate on another user's flows.

## The graph document

```json
{
  "nodes": [
    {"id": "n1", "type": "manual", "position": {"x": 0, "y": 0},
     "config": {"payload": {"value": 42}}},
    {"id": "n2", "type": "switch", "position": {"x": 240, "y": 0},
     "config": {"property": "payload.value",
                "rules": [{"id": "high", "operator": "gt", "value": "10"}]}},
    {"id": "n3", "type": "debug", "position": {"x": 480, "y": 0}}
  ],
  "edges": [
    {"id": "e1", "source": "n1", "source_handle": "out",
     "target": "n2", "target_handle": "in"},
    {"id": "e2", "source": "n2", "source_handle": "high",
     "target": "n3", "target_handle": "in"}
  ],
  "viewport": {"x": 0, "y": 0, "zoom": 1}
}
```

Node and edge IDs are arbitrary unique strings within the graph. For generated
graphs, `{"x": 0, "y": 0, "zoom": 1}` is a fine default `viewport`; the editor
centers nodes at 100% zoom on open (use fit-to-view for large graphs) and
restores camera positions when navigating back out of subflows.

## Focused draft patches

`patch_flow_graph` applies an atomic batch of 1 to 200 operations against
`expected_revision`, targeting nodes and edges by ID:

```json
{"op":"update_node","id":"n2","value":{"config":{"_label":"Kitchen"}}}
```

Supported operations: `add_node`, `update_node`, `remove_node`, `add_edge`,
`update_edge`, and `remove_edge`. Updates deep-merge objects, replace arrays,
and remove keys set to `null`. Removing a node removes its connected edges.
Pass `subgraph_path` (array of local subgraph keys) to patch inside a local
subgraph. Invalid operations or stale revisions leave the draft unchanged. Both
`save_flow_graph` and `patch_flow_graph` return a strict `validation` summary
alongside the save result.

For **Switch** nodes, `rules` is an array of `{id, operator, value, label}`
where `id` becomes the output port handle, `operator` is e.g. `eq`, `gt`, or
`expression`, and `value` is always a string (omitted only for `exists` and
`otherwise`). When switching on **HA State**, `payload.new` is the new state or
attribute value and `payload.new_state` is the full state object; matching
explicit states avoids treating `unknown` or `unavailable` as `off`.

## Nodes

Each node has `{id, type, position, config}`. Inspect available types with
`list_node_types` and `get_node_type` (which returns `config_spec`, port
definitions, optional `value_schema` on structured fields, and optional
`payload_schema` on output ports). Config keys must match declared `config_spec`
field IDs.

Optional node fields:

- `retry`: overrides default retry policy on retryable nodes
  (`{"max_attempts": 3, "delay_ms": 1000, "backoff": 2, "max_delay_ms": 30000,
  "jitter": 0.2}`).
- `bypass`: skips execution and forwards messages from matching-type inputs to
  outputs without unwiring.
- `execute_once`: runs the node only for the first message that reaches it in a
  run.
- `params`: list of config field IDs exposed as value input ports (see
  [Value edges](#value-edges)).
- `width`, `height`, `collapsed`: canvas presentation metadata only.

Presentation keys inside `config` (`_label`, `_color`, `_rotation`) are ignored
at runtime and during validation.

## Edges and ports

Edges connect `source` + `source_handle` to `target` + `target_handle` using
port IDs from `get_node_type` (typically `in`, `out`, rule IDs on Switch, and
`error` for failure routing).

Each input port accepts one incoming edge (fan-out from an output is
unlimited). The sole exception is a `multi` value parameter port (such as AI
Agent's `tools` and `images`), which accepts multiple value edges delivered as
an array in edge order.

Port types describe the **payload** only; every message still carries
`payload`, `topic`, and `meta`. `any` matches any payload type, and `binary`
represents raw bytes. An `any` output may feed a typed input, while incompatible
concrete types (such as `string` into `number`) fail validation. Source nodes
parse according to their configured format (`webhook.body_format`,
`mqtt-in.format`, `http-request.response_format`) and fail on mismatched bytes
without guessing. Pass-through nodes (such as Delay) propagate their upstream
port type.

## Value edges

A value edge (`"kind": "value"`) supplies a node's config field from a `pure`
source node (`manual`, `file-read`, `ha-get-state`, `control-get`, etc.). The
consumer pulls the value on demand once per run. To bind an ordinary config
field, add its field ID to `params` on the target node and wire to
`target_handle: "param:<field>"` (its literal config value stays as a
fallback). Trigger nodes with wired value fields read them once when armed (and
again on redeploy).

Fields marked `port` in `config_spec` (**port fields**) are permanent value
input ports (never listed in `params` and never edited as text), such as AI
Agent's `param:model`, `param:tools`, `param:memory`, and `param:images`.
Required port fields must be wired before deployment.

For **Tool** node wiring (`out` to `param:tools`, `call`/`return` loop, and
`arg:<id>` value outputs), see [AI nodes](ai.md#wiring-notes-for-flow-graph-json).

## Script node calls

JavaScript, Python, and Bash script nodes can invoke eligible catalog nodes
synchronously through `nodes` / `node` without wiring separate nodes on the
canvas. Literal calls are checked statically on test runs and deploy, while
dynamically computed configs validate at runtime. Each call appears as its own
invocation record in run history, and starting any call disables retries on the
outer script node so prior side effects cannot replay. Pure value pulls can
call only pure nodes. See [Scripting](scripts.md#calling-nodes) for the full
API and error model.

## Triggers and test runs

Runs begin at a trigger node (or at a pure source node when test-running a
triggerless draft). When a flow has multiple possible starts, pass
`trigger_node_id` to `run_flow_test`.

Triggers seed test runs in one of three ways:

- `manual` uses its configured payload, and `schedule` synthesizes a tick.
- `webhook` and many event triggers (`connection-status`, `file-watch`,
  `control-changed`, `widget-trigger`, `event-logged`, `backup-result`,
  `calendar-event`, `energy-price-period`, `nvr-event`, `nvr-review`,
  `esphome-node-action`, `mqtt-device-changed`, `mqtt-device-availability`,
  `openhab-item-changed`, `ha-assist`) synthesize a default sample if
  `test_params` is empty.
- External-stream triggers that cannot synthesize a sample (`mqtt-in`,
  `ha-state`, `ha-event`, `tcp-in`, `udp-in`, `websocket-in`,
  `notification-message`) require either `test_params` on the node or a
  `payload` override on `run_flow_test`.

`get_flow_run` returns per-node `node_states` (`pending`, `running`,
`retrying`, `succeeded`, `failed`, `skipped`), attempt counts, errors, and
whether an error branch handled a failure. Karakuri retains the 100 most recent
completed runs per flow plus all active runs; use `list_flow_runs` to browse
history and pass `run_id` to inspect a specific run.

Additional testing and inspection tools:

- `test_node`: runs any catalog node type directly without creating a flow
  (real connections, ephemeral stores/variables, 30s default timeout).
- `list_flow_nodes`, `get_flow_node`, `list_flow_edges`: inspect placed nodes
  and resolved ports in a draft or deployment.
- `test_flow_node`: runs one draft node in isolation with explicit `inputs` and
  optional `config_overrides` (wired value parameters need overrides since
  upstream producers do not run). Performs real actions and applies the node's
  retry policy; inspect results via `get_flow_run` with `include_events: true`.

## Faceplates

A **Faceplate** node adds a settings tab to a flow so operators can tune
parameters without opening the node graph. Its config holds a tab `name`,
ordered `controls`, applied `values`, and an optional change `script`. Each
control exposes a typed value output port by ID; wire it into the parameter it
drives. Faceplates have no message ports and pull on demand.

| Control type | Value | Output port |
| --- | --- | --- |
| `number` | Number constrained by `min` and `max` | `number` |
| `boolean` | `true` or `false` | `bool` |
| `string` | Text, or one of `options` | `string` |
| `entity` | `{"connection_id": "...", "entity_id": "sensor.lux"}` (displays live state beside the picker) | `object` |
| `array`, `object` | JSON (typically edited via a custom template) | `object` |

Flows with faceplates open on the first faceplate tab (editors can reorder tabs
with arrow buttons). Clicking **Apply** validates values, saves, and deploys:

- With `edit` access: saves all draft edits together with the new faceplate
  values and deploys.
- With a `faceplate` share: sees only faceplate tabs; Apply updates only the
  faceplate values on the currently deployed version (leaving any editor's
  draft changes undeployed) and syncs the values into the draft.
- With a `view` share: read-only access to the tabs.

REST routes live under `/api/flows/{id}/faceplates` (`GET`, `POST .../apply`
with `{"values": {"<key>": {"<control>": value}}}`, `POST .../order` with
`{"keys": [...]}`, and `GET .../readings`). Faceplate keys are `<nodeId>` at
root, `<subgraph>/<nodeId>` in a local subgraph, or `<subflowNode>><innerKey>`
inside a shared subflow.

**Custom templates**: a control's `template` (HTML/JS) runs inside a sandboxed
iframe with network access blocked, communicating via `window.karakuri`
(`value`, `control`, `values`, `reading`, `readings`, `theme`, `onUpdate(fn)`,
`setValue(v)`). Broken templates fall back to the default editor.

**Change scripts**: a faceplate's `script` runs in the same sandbox whenever
any faceplate value in the flow changes (capped at 10 cascading rounds).
`faceplate.get(tab, control)` reads a value and `faceplate.set(tab, control, v)`
writes one, where `tab` may be a tab name or key:

```js
faceplate.onChange((change) => {
  // change: { tab, control, value, old }; tab is the faceplate key.
  if (change.control === 'max') {
    faceplate.set('Advanced', 'curve', [{ x: 0, y: 10 }, { x: 100, y: change.value }]);
  }
});
```

**Shared subflows**: a Faceplate inside a shared subflow appears as a tab on
each calling flow (labeled by the subflow node), with applied values stored per
caller. Exporting a flow embeds the shared subflow as a local subgraph with
that caller's values baked in.

## Subflows

A subflow node runs either a **local subgraph** (`subgraph_id` referencing a
key in the document's `subgraphs` map) or a **shared subflow** (`subflow_id`
referencing the deployed version of another flow marked `is_subflow`). Inside a
subflow, boundary port nodes declare its interface and `port_type`. Validation
enforces port contracts, nesting depth, and acyclicity.

## Variables

Four scopes are available to scripts and variable nodes (default scope `msg`,
default path `payload`): `msg` (single message), `run` (whole run), `flow`
(persisted per flow), and `global` (persisted server-wide). `flow` and `global`
survive restarts.

## Failure handling and webhooks

Only retryable node types accept retry policies. When retries are exhausted, a
wired `error` port receives the message and the run continues; otherwise the
run fails and triggers `error_flow_id` if configured. Failed value-parameter
pulls happen before the consumer runs, do not retry, and do not trigger the
consumer's `error` port. Failures inside AI tool branches return to the model
as tool errors.

Run timeout (`engine.default_run_timeout`, `0` to disable) tracks active
execution time, pausing while any node sits in a delay or tool wait (retry
backoff is not paused). `engine.max_concurrent_runs_per_flow` caps parallel
runs per flow (`0` for unlimited).

Canceling a run stops scheduling new nodes and signals active nodes to cancel.
An unhandled failure stops new nodes while allowing already-running sibling
nodes to finish. On server shutdown, Karakuri waits up to 5 seconds for active
runs before abandoning them. A pure value source caches its result once it
succeeds in a run; if a pull fails, subsequent consumers try again.

The webhook endpoint (`/hook/{token}`) accepts all HTTP methods (`POST`, `GET`,
`PUT`, `PATCH`, `DELETE`, `HEAD`, and `ANY`), filtered by each trigger's
configured methods, IP allowlist, and optional HMAC verification over the raw
body. When `server.trust_proxy` is enabled, `X-Forwarded-For` is evaluated from
the right only for peers in `server.trusted_proxies` (loopback by default). If
two armed triggers share a token, the most recently armed trigger wins with a
logged warning. Webhook bodies cap at 1 MiB (optional truncation for text or
binary), and synchronous responses time out after 30 seconds by default without
canceling the running flow.

## Discovering inputs and inspecting state

- `list_ha_services`: browse Home Assistant service fields and targets before
  configuring `ha-call-service`.
- `capture_mqtt_messages`: sample live/retained MQTT payloads for up to 30
  seconds without publishing.
- `preview_schedule`: validate cron expressions and preview upcoming times in a
  timezone without arming a trigger.
- `find_references`: locate all flows and editable dashboards referencing a
  connection, control, MQTT device, flow, HA entity, or agent before modifying
  it.
- `inspect_flow_state`: inspect persisted flow variables, durable node state,
  or active [pending waits](#pending-waits) (`store: "waits"`).

## Time windows

**Time window** (`time-window`, under **Time**) routes messages to `inside` or
`outside` while preserving payload, topic, metadata, and group. Leave weekdays
empty for every day, leave `location` empty for server-local time (or set an
IANA timezone like `America/Chicago`), and leave `time` empty for the current
time (or name a message property holding RFC 3339, Unix seconds, or Unix
milliseconds).

Each endpoint selects `clock` (`HH:MM`, defaults `08:00` and `18:00`) or `sun`
(named solar event plus offset from `-12h` to `12h`, using explicit or server
coordinates). Start is inclusive, end is exclusive, and windows where end is
before start wrap past midnight under the start date's weekday. Identical
endpoints fail. Missing solar events route to `outside` with
`meta.time_window_reason: "no_sun_event"`. Invalid config or timestamps route
to `error`.

## Connection, device, and integration triggers

- **Connection status** (`connection-status`, under **Network**): watches one
  connection for `connecting`, `connected`, `error`, or `disabled` transitions
  (empty matches all; repeated identical states are ignored). Enable
  `emit_initial` to emit the current status on arming. Payload:
  `{connection_id, connection_name, connection_kind, state, previous_state,
  error, since, initial}` with topic set to the connection UUID. Buffers up to
  64 status transitions before dropping oldest.
- **Device Availability** (`mqtt-device-availability`): triggers when one or
  any device transitions to `online`, `offline`, or `unknown`, carrying
  `{device_id, name, availability, previous, source, at}`. See
  [The state script](mqtt-device-state-script.md#availability).
- **ESPHome Action** (`esphome-action`) and **ESPHome Node Action**
  (`esphome-node-action`): see [ESPHome](esphome.md).
- **NVR Event** (`nvr-event`), **NVR Review** (`nvr-review`), and **NVR Image**
  (`nvr-image`): see [Frigate NVR](frigate.md).
- **Energy Usage** (`energy-usage`), **Energy Price** (`energy-price`), and
  **Energy Price Period** (`energy-price-period`): see [Energy](energy.md).
- **Log Event** (`log-event`) and **Event Logged** (`event-logged`): see
  [Event log](events.md).
- **Back up** (`backup-create`) and **Backup finished** (`backup-result`): see
  [Backup](backup.md).

## Numeric transforms

**Numeric transform** (`numeric-transform`, under **Logic**) reads `source` and
writes `target` (both default `payload`, supporting nested paths like
`payload.reading` or `meta.reading`) while keeping other fields intact:

| Operation | Behavior |
| --- | --- |
| `scale` | `value * factor + offset` (defaults `1` and `0`). |
| `map` | Linearly maps an input range to an output range (reversed ranges allowed; optional `clamp`; equal input endpoints fail). |
| `clamp` | Constrains value between `min` and `max` (defaults `0` and `100`). |
| `round` | Rounds to integer `decimals` (`-12` to `12`) using nearest-ties-away-from-zero, floor, ceiling, or truncate. |
| `convert` | Converts compatible units across temperature, length, speed, pressure, power, energy, and angle (default Celsius to Fahrenheit). |

Missing/non-finite numbers, incompatible units, and overflow route to `error`.
Scalar payloads derive `number` ports, nested payload paths derive `object`,
and metadata writes keep the incoming payload type.

## Merge

**Merge** combines 2 to 16 independent inputs onto one **Out** branch. Any
input may be left unwired, and each arriving message passes through unchanged.

## Stateful node behavior

- **Hysteresis**: tracks numeric readings against separate lower and upper
  thresholds (high-active or low-active), emitting only on state transitions to
  `active` or `inactive` (each optional `key` starts inactive and persists
  across restarts/redeploys; a reset-only input clears that key silently).
- **Condition wait**: polls an optional pure **Observed value** wire (or tests
  the incoming payload and live flow/global variables) until a boolean
  condition holds for **Held for** or times out. Wire a trigger to **Check** to
  force immediate re-evaluation across all active waits on that node without
  emitting or altering deadlines. Use **Track separately by** to key waits,
  with policies **Allow another wait** (default), **Ignore new starts**, or
  **Replace pending waits**, plus a **Cancel** input. Enable **Exit on false**
  to leave on **Unmatched** immediately on any false reading. Outputs keep the
  original message and add `meta.condition_value` and `meta.condition_wait_ms`.
- **Delay and Trigger**: accept an optional `key` property (missing keys fail)
  to isolate state per device or topic. Trigger reset cancels that key's arm.
  Delay reset clears rate schedules and marks queued/debounced messages
  `superseded` (fixed/random delays stay untouched). Rate-limited messages exit
  `dropped`, replaced debounce messages exit `superseded`, and debounce
  `max_wait` bounds total wait from first arrival.
- **Dedupe**: optional `expiry` forgets remembered values or watermarks after
  the configured duration from last admission (duplicates do not extend the
  timer; deadlines survive restarts). Suppressed messages exit `duplicate`, and
  reset clears history silently.

## Watchdog

**Watchdog** tracks how long it has been since the last valid report. Leave
**Timestamp property** empty to refresh on arrival time, or set an RFC 3339
property like `payload.last_reported` to measure age from the source (equal or
older timestamps do not refresh; missing, invalid, or future timestamps route
to **Error**). Use **Track separately by** for per-source timers.

Outputs: **Fresh** on the first current report, **Stale** once when the timer
expires (carrying the last valid report, or immediately if the first sample is
already old), and **Recovered** when a fresh report arrives after **Stale**.
Deadlines survive restarts and redeploys (each active key holds a parked run,
so size `max_concurrent_runs_per_flow` accordingly).

Example for monitoring a Home Assistant sensor: wire a 30-second **Schedule**
to Watchdog's **In**, wire **HA Get State** to **Report value**, set
**Timestamp property** to `payload.last_reported`, **Track separately by** to
`payload.entity_id`, and **Maximum age** to `3m`. Wire **Stale** to cancel a
Condition wait and **Recovered** to restart it.

## Pending waits

Deployed runs persist in-flight waits for **Trigger**, **Delay**, **Wait
until**, **Condition wait**, **Watchdog**, **Join**, **Batch**, **Aggregate**,
and sequence-mode **Limit** / **Sort** so they survive server restarts and
redeploys (draft test runs keep waits in memory only).

After a restart, each pending wait resumes in a new run starting at the waiting
node at its original deadline (carrying its held message including binary
payloads, plus `meta.resumed` with `from_run_id`, `deadline`, and `late_ms`,
and `resumed_from_run_id` on the run; run variables and sibling branches do not
carry over). Rate-limited queues drain one interval apart from restart in
original order. Condition waits resume polling and restart their hold timer
(timing out at the original deadline if insufficient time remains).

When a deadline passes while offline, Watchdog emits **Stale** immediately;
other nodes follow `missed_deadline` (`deliver` default, or `drop`) and
`missed_grace` (default `30s`, delivering waits late by less than the grace
even under `drop`). Dropped waits record a canceled run. A crash at the exact
emission instant can lose one message without duplicating it; clean shutdowns
lose nothing. Waits over 1 MiB run in memory only, and the run notes that they
will not survive a restart.

Redeploying preserves waits on nodes keeping the same ID and type (dropping
waits on removed or changed nodes); disabling a flow drops all its waits.
Inspect or cancel waits from the run panel, `GET /api/flows/{id}/waits`,
`DELETE /api/flows/{id}/waits/{node_id}?key=...`, or MCP
`inspect_flow_state` (`store: "waits"`) and `cancel_flow_wait` (requires
`api:runs:read` / `api:runs:cancel`). Keep data needed after a durable wait in
the message payload/metadata instead of run variables.

For example, to return a house-mode select control from `guest` to `home` after
four hours, feed the message that sets `guest` into a **Trigger** with a `4h`
duration whose **Expired** output sets `home` (and wire **Reset** to cancel it
early). Because the wait is stored, a restart or redeploy during those four
hours still switches back on time.

## Locations and presence

A `location` control stores `state` (`home`, `not_home`, or a zone name),
`latitude`, `longitude`, `accuracy` (meters), `source`, and read-only `since`
(updated automatically when `state` changes). Writing a bare string sets
`state`; writing an object merges fields so GPS updates do not overwrite the
zone. `restrict_zones` rejects states outside `zones`. New location controls
start empty.

**Control Changed**'s `ignore_writes` controls loop suppression: `own_flow`
(default, skips writes from this flow), `any_flow`, or `none` (dashboard, API,
and MCP writes always fire). Cross-flow control chains stop past `loop_limit`
(default `8`), and the trigger records a skipped start whose reason names the
chain of flows and controls. Setting `attribute: state` triggers only when
`state` changes (exposing `attribute_value` and `attribute_old`), ignoring
coordinate-only updates.

Multi-source presence pattern (mark home as soon as any source reports home;
mark away after all sources report away for 10 minutes):

1. Convert each Home Assistant or MQTT source into a toggle or location
   control, then watch all of them with one **Control Changed** node (`control`
   plus `also_watch`).
2. Wire into a **Script** node with outputs `home` and `away`:

   ```javascript
   const sources = get("presence_sources", "flow") || {};
   const v = payload.value;
   sources[payload.name] = v === true || v?.state === "home";
   set("presence_sources", sources, "flow");
   return Object.values(sources).some(Boolean) ? { home: "home" } : { away: "not_home" };
   ```

3. Wire `home` to **Set Control** (`home`) and to a **Trigger** node's **Reset**
   input.
4. Wire `away` to that **Trigger** node (**Send now**: Nothing, **Then wait**:
   `10m`, **A message while waiting**: Is ignored), and wire its **Expired**
   output to **Set Control** (`not_home`). Because the Trigger wait is durable,
   restarts during the 10-minute window still complete on time.

## Home Assistant rooms and openHAB items

- **Home Assistant**: **HA State**, **HA Get State**, and **HA Call Service**
  accept `area_id`, `floor_id`, `device_id`, and `label_id` (comma-separated
  registry IDs from `get_ha_registry`) alongside entities. See
  [Home Assistant](homeassistant.md).
- **openHAB**: **openHAB Item Changed**, **openHAB Send Command**, and
  **openHAB Get Item** work with items, recursive groups, and semantic
  locations. See [openHAB](openhab.md).

## Weather station overrides

**Weather Override** (`weather-override`, from the weather plugin) injects
local weather station readings into forecasts served within `radius_km`
(default `10`; nearest override wins on overlap). Each metric expires
independently after `max_age` (default `15m`, max `24h`), reverting to the
upstream provider when stale. `operation: clear` clears all overrides for that
location.

Specify location by `latitude`/`longitude` or `postal_code` + ISO `country`
(resolved via Open-Meteo geocoding to the place center, so size `radius_km`
accordingly). Supported fields: `temp`, `feels_like`, `dew_point`, `humidity`,
`pressure` (sea level), `wind_speed`, `wind_deg`, and `uvi`, in `metric` (°C,
m/s, hPa) or `imperial` (°F, mph, inHg). Empty, `null`, `unknown`,
`unavailable`, or `none` values leave the provider value untouched; invalid or
out-of-range values route to `error`. Output returns metric values along with
`updated_at` and `expires_at`. Multiple nodes targeting the same location merge
their metrics; overrides are in-memory and reset on restart.

## Media players

A `media` control has primary `state` (`off`, `on`, `idle`, `playing`,
`paused`, or `buffering`), writable `volume` (`0`–`100`), `muted`, `source`,
and `position` (seconds), and read-only reports `title`, `artist`, `album`,
`art`, `duration`, `position_at`, and `sources`. Feature flags default to
`volume`, `mute`, `skip`, and `stop` enabled, and `seek`, `power`, and `source`
disabled. Writes targeting disabled features, `buffering`, out-of-range volumes,
unlisted sources, or positions past `duration` are rejected locally. Writing
`idle` stops playback; `on`/`off` require `power`.

Skip commands (`next` and `previous`) write the transient `command` attribute,
firing **Control Changed** (`attribute: command`) on every press without being
stored in control state. Whole-value updates may report `buffering` and
read-only track fields, excluding `command`. ESPHome speakers, MQTT media
devices, and imported Home Assistant media players accept the same attributes
via **Command Device**.

## Calendars

The calendar plugin provides **Calendar (ICS feed)**, **Calendar (CalDAV)**,
and **Calendar (Google)** connections (public API key or Google `oauth2`
connection with `calendar.readonly`). Recurring events expand in their own
timezone with exceptions and cancellations honored; failed refreshes keep
serving cached events for up to 24 hours.

- **Calendar Event** (`calendar-event`): triggers on event `start`, `end`, or
  `both` (with optional `start_offset` and `end_offset`), filtered by `match`
  (title), `calendars`, and `all_day` (`include`, `exclude`, `only`). Payload:
  `{edge, event, moment, fired_at}`. Fires once per occurrence, catches up
  missed events up to 7 days back under `missed_deadline` / `missed_grace`, and
  ignores events already in progress when first armed.
- **Calendar Events** (`calendar-events`): pure value source returning
  `in_progress` and `upcoming` (within `window_days`, up to `limit`).

To drive a house mode from a calendar, feed a **Calendar Event** with
`edges: both` and a `match` (such as `Vacation`) into a **Set Control** whose
value is `{{ payload.edge == "start" ? "away" : "home" }}`. For overlapping
overrides, save the prior mode and count active overrides in flow variables: on
`start`, save the current mode when the count is zero and increment it; on
`end`, decrement it and restore the saved mode when the count reaches zero.

## Home Assistant targets and observed confirmation

`ha-call-service` accepts comma-separated `entity_id`, `area_id`, `floor_id`,
`device_id`, and `label_id` targets (all supporting `{{ }}` expressions).

Enable `confirm: true` to poll one `confirmation_entity_id` (and optional
`confirmation_attribute`) until it matches `confirmation_value` (expressions
supported), checking every `confirmation_interval` (default `1s`) up to
`confirmation_timeout` (default `30s`) with optional `confirmation_stable_for`.
Success exits `out` and timeout exits `timeout` with `ha_result`, `confirmed`,
`confirmation_entity`, and `confirmation_value` in metadata. Timeouts and poll
errors do not resend the command; poll errors route to `error`.

`ha-state`'s `held_for` waits until a matching state or attribute holds
continuously per entity (reset by any contrary change, disconnect, reconnect,
or lost event). After a reconnect, Karakuri emits one `caught_up: true` event
per entity that changed, appeared, or disappeared during the outage (use
`ignore_caught_up` to skip these; initial startup emits nothing).

## HTTP retry controls

`http-request.retry_mode` defaults to `safe` (`GET`, `HEAD`, `OPTIONS`), with
options `all` (idempotent endpoints only) and `none`. `retry_statuses` defaults
to `408,429,500,502,503,504` (any comma-separated `400`–`599` codes). Transport
errors retry; TLS errors, invalid config, malformed responses, and size
overflows do not. Set `fail_on_error_status: false` to treat HTTP error
statuses as normal output.

Default HTTP retry policy: 3 attempts, 500 ms initial delay, backoff `2`, 5 s
max delay, 20% jitter (`jitter` is `0`–`1` in JSON). `Retry-After` headers
(seconds or HTTP dates) override shorter backoff delays up to `max_delay_ms`
(`0` for uncapped). Valid bounds: 1–1000 attempts, nonnegative delays, backoff
`0` (constant) or `>= 1`.

Error routes keep the incoming envelope and add `error`, `attempts`, `node_id`,
`retryable`, optional `retry_after_ms`, and `error_details` (HTTP details
include method, stripped URL, status, diagnostic headers up to 1024 bytes each
excluding cookies and authorization, and up to 64 KiB of response body with
`body_truncated`). Paginated requests emit no partial output and restart from
page 1 on retry.

## SQL query

**SQL query** (under **Storage**) runs single SQLite statements against an
isolated in-memory database persisted to `<data>/sql/flow-<uuid>.db`
(**This flow**, shared with called subflows) or `<data>/sql/global.db`
(**Global**, shared across all flows).

Keep **SQL** literal and pass dynamic values via **Parameters** (evaluated
against the incoming message) so inputs are always bound safely:

```sql
INSERT INTO readings (room, value) VALUES (?, ?)
```

Set **Parameters** to `[payload.room, payload.value]`, or use named placeholders
like `WHERE room = :room` with `{":room": payload.room}` (including the `:`,
`@`, or `$` prefix). Supported parameter types: string, finite number, boolean,
null, and binary bytes.

Output payload: `{columns, rows, changes, last_insert_id}` (`rows` is an array
of column-keyed objects; alias duplicate column names; binary values encode as
base64). Limits: 1–60s timeout (default 5s), 1–10,000 max rows (default 1,000),
1 MiB result cap, 64 KiB SQL cap, 16 MiB database cap, 4 concurrent queries
(serialized per database). Failures roll back and route to `error` without
retrying. `ATTACH`, `DETACH`, `VACUUM`, `PRAGMA`, extensions, file functions,
virtual tables (including JSON table functions), temporary objects, and
explicit transactions are blocked; standard aggregate, date, window, and scalar
JSON functions are available.

Snapshots replace atomically on successful writes and survive restarts and
redeploys (include `sql/` in backups; deleting a flow leaves its file for
manual cleanup). Draft tests share the flow's database; standalone `test_node`
runs use a temporary private database for flow scope while global scope writes
the shared global database.

## Notifications, bot messages, sockets, and browser prompts

- **Bot message** and **Reply to bot message**: trigger deployed flows from
  approved chats/SMS and reply in-thread; see
  [Notification services](notifications.md#telegram-bot-messages).
- **Send notification** (`notification`, under **Network**): sends to a
  configured service and endpoint ID without automatic retries; see
  [Notification services](notifications.md).
- **Network sockets**: TCP In/Out/Request, UDP In/Out, and WebSocket In/Out;
  see [Network socket nodes](network-sockets.md).
- **Browser prompt** (`browser-prompt`, under **Utility**): pauses a branch to
  present a Markdown prompt with optional attachments (`attachment:key`),
  `title` (default `"Help needed"`), `buttons: [{id, label}]`, `timeout`
  (default `15m`, `1s`–`24h`), and optional `feedback` / `require_feedback` in
  an agent's browser; see [Browser prompts](browser-prompts.md).

## Using a phone

On a phone, swipe the toolbar sideways to reach more actions. Tap a node, then
**Config / Run** to inspect it. Use **Run** for test results. Close the panel to
return to the canvas. Opening or closing panels here leaves your desktop
preferences alone.
