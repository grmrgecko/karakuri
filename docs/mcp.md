# MCP

Karakuri exposes a Model Context Protocol (MCP) server at `/mcp` so AI agents
such as Claude Code can author and deploy flows, inspect run failures, manage
controls, connections, devices, and dashboards, and read the embedded guides.
MCP tools call the same service layer and enforce the same permissions and
validation rules as the web UI and REST API.

`/mcp` uses stateless streamable HTTP: every request is a standalone `POST`
with no session header and no server-initiated push messages. Set
`mcp.enabled: false` in `config.yaml` to disable the endpoint.

## Authentication and permissions

Authenticate requests with the same `Authorization: Bearer <token>` header used
by `/api` (either a session token or an API key). Four checks govern every MCP
call:

1. **MCP access**: requires the `api:mcp:use` permission. Administrators hold
   it via `api:*`; other users need a role granting `api:mcp:use`.
2. **Tool permission**: each tool checks the same `api:*` permission as its
   REST equivalent (for example, `list_flows` requires `api:flows:read`,
   `deploy_flow` requires `api:flows:deploy`, `set_control` requires
   `api:controls:set`). Refusals report the missing permission.
3. **Flow access**: flow tools check the caller's share level under
   [Ownership and sharing](flow-authoring.md#ownership-and-sharing) (`view` to
   read, `edit` to modify or run, `admin` to delete). `list_flows`,
   `list_active_runs`, `find_references`, and `list_events` filter to flows the
   caller can read, and `get_document_dependencies` marks inaccessible flows as
   `unchecked` without revealing their names.
4. **Connection and agent access**: connections and agents must be shared with
   the caller (see [Connections and agents](#connections-and-agents)). Naming
   an inaccessible connection or agent returns not found, and listing,
   reference, and dependency tools omit them.

### Connections and agents

Whoever creates a connection or mints an agent's enrollment token owns it and
can share it with users or groups via **Settings > Connections**, **Settings >
Agents**, or `POST /api/connections/{id}/shares` /
`POST /api/agents/{id}/shares` with `{"username": "...", "permission": "use"}`
(or `group_name`):

| Level | Access granted |
| --- | --- |
| `use` | View and use in flows, dashboards, devices, history, energy, and memory stores; invoke connections and run agent nodes. |
| `edit` | Also edit and test connections, or rename, enable, and disable agents. |
| `admin` | Also share and delete connections or agents, and revoke agents. |

`api:connections:manage` and `api:agents:manage` grant `admin` on all
connections or agents (included in Admin's `api:*`). Role permissions govern
general capability (`api:connections:write`, `api:agents:enroll`, etc.), while
shares control which specific resources a user can access.

For an external AI assistant, create a dedicated user and group with a role
granting `api:mcp:use` plus only the specific `api:*` permissions it needs,
then mint an API key for that user. For local development from `build/`:

```sh
./karakuri token list admin --name=mcp --raw
./karakuri token create admin mcp   # if no token exists yet
```

### Limiting an API key

You can scope an API key to a subset of permissions (supporting wildcards)
under **Settings > API Keys > Create key > Only the permissions I choose** or
by passing `permissions` to `POST /api/api_keys`. A scoped key passes a check
only when both the user's roles and the key's permission list grant it. This
applies across REST, MCP, plugin routes, and manage permissions (for example,
an admin's key limited to `api:mcp:use` and `api:flows:read` sees only flows
the admin owns or is shared on, because `api:flows:manage` is excluded). You
cannot assign permissions you do not hold, and a scoped key can mint only keys
within its own scope. `GET /api/api_keys/permissions` lists assignable
permissions.

## Connecting

Example with Claude Code:

```sh
claude mcp add --transport http karakuri http://localhost:8080/mcp \
  --header "Authorization: Bearer kk_..."
```

Any streamable-HTTP MCP client connects the same way by sending the bearer
token to `/mcp`. Browser-based MCP clients are not supported.

## Tools

Inspect exact input/output JSON Schemas via `tools/list`. Summary by group:

| Group | Tools | Permission |
| --- | --- | --- |
| Flows | `list_flows`, `get_flow`, `create_flow`, `update_flow`, `delete_flow`, `save_flow_graph`, `patch_flow_graph`, `diff_flow`, `validate_flow_graph`, `list_flow_versions`, `restore_flow_version`, `export_flow`, `import_flow` | `api:flows:read` / `write` |
| | `deploy_flow`, `set_flow_enabled` | `api:flows:deploy` |
| Nodes | `list_flow_nodes`, `get_flow_node`, `list_flow_edges` | `api:flows:read` |
| Runs | `run_flow_test`, `test_flow_node`, `test_node` | `api:flows:write` |
| | `get_flow_run`, `list_flow_runs`, `list_active_runs` | `api:runs:read` |
| | `cancel_run` | `api:runs:cancel` |
| Catalog | `list_node_types`, `get_node_type`, `list_port_types`, `preview_schedule` | `api:flows:read` |
| Controls | `list_controls`, `save_control`, `delete_control`, `set_control` | `api:controls:read` / `write` / `set` |
| | `list_control_kinds` | Signed in |
| Connections | `list_connections`, `list_connection_kinds`, `list_ai_models`, `get_ha_states`, `get_ha_registry`, `list_ha_services`, `list_openhab_items`, `capture_mqtt_messages` | `api:connections:read` |
| | `save_connection`, `delete_connection`, `test_connection` | `api:connections:write` |
| | `call_ha_service`, `publish_mqtt` | `api:connections:invoke` |
| Time series | `query_timeseries`, `list_timeseries_metadata`, `list_history_forwards`, `get_history_status` | `api:connections:read` |
| | `save_history_forward`, `delete_history_forward` | `api:connections:write` |
| Charts | `get_chart_data` | Dashboard view access (`edit` reads draft) |
| Devices | `list_mqtt_devices`, `get_auto_import_status` | `api:connections:read` |
| | `save_mqtt_device`, `delete_mqtt_device`, `test_mqtt_device_script`, `discover_zigbee2mqtt_devices`, `add_zigbee2mqtt_devices`, `regenerate_mqtt_device`, `discover_esphome_nodes`, `discover_esphome_entities`, `add_esphome_entities`, `discover_entities`, `add_entities`, `discover_mqtt_discovery_devices`, `add_mqtt_discovery_devices` | `api:connections:write` |
| | `command_mqtt_device`, `call_esphome_action`, `send_openhab_command` | `api:connections:invoke` |
| NVR | `list_nvr_cameras`, `list_nvr_events`, `get_nvr_snapshot` | `api:connections:read` |
| Energy | `list_energy_sources`, `list_energy_candidates`, `list_energy_groups`, `list_energy_tariffs`, `get_energy_rollups`, `get_energy_price`, `find_cheapest_energy_window` | `api:connections:read` |
| | `save_energy_source`, `delete_energy_source`, `import_energy_history`, `save_energy_group`, `delete_energy_group`, `save_energy_tariff`, `delete_energy_tariff` | `api:connections:write` |
| | `create_energy_dashboard` | `api:dashboards:write` |
| Notifications | `list_notification_services`, `list_notification_endpoints` | `api:connections:read` |
| | `send_notification` | `api:connections:invoke` |
| Events | `list_events`, `get_event_settings` (`security` requires `api:events:audit`) | `api:events:read` |
| Backups | `list_backups`, `get_backup_schedule` | `api:backups:read` |
| | `create_backup`, `verify_backup`, `delete_backup`, `save_backup_schedule` | `api:backups:write` |
| Dashboards | `create_dashboard`, `import_dashboard` | `api:dashboards:write` |
| | `update_dashboard`, `add_dashboard_widget`, `update_dashboard_widget`, `remove_dashboard_widget`, `add_dashboard_section`, `update_dashboard_section`, `remove_dashboard_section`, `add_dashboard_page`, `update_dashboard_page`, `remove_dashboard_page`, `export_dashboard`, `list_dashboard_versions`, `restore_dashboard_version` | Owner, `edit` share, or `api:dashboards:manage` |
| | `deploy_dashboard` | `edit` access plus `api:dashboards:deploy` |
| | `delete_dashboard` | Owner, `admin` share, or `api:dashboards:manage` |
| | `list_dashboards`, `get_dashboard`, `list_widget_types`, `list_themes` | Signed in (filtered to accessible dashboards) |
| Live dashboards | `get_dashboard_live`, `command_dashboard`, `resolve_dashboard_variables` | Owner, `edit` share, or `api:dashboards:manage` |
| Dashboard inspection | `diff_dashboard`, `validate_dashboard` | `edit` access |
| Faceplates | `get_flow_faceplates`, `apply_flow_faceplates` | `faceplate` share or higher; see [Faceplates](flow-authoring.md#faceplates) |
| Dependencies | `get_document_dependencies` | Flow `view` or dashboard `edit` (subsystems checked separately) |
| References | `find_references` | Referenced subsystem read, plus flow read / dashboard `edit` |
| Persisted state | `inspect_flow_state` | `api:flows:read` and `api:runs:read` |
| Pending waits | `cancel_flow_wait` | `api:runs:cancel` |
| Overview | `get_attention`, `list_upcoming`, `list_unfinished_work` | Signed in (per-source permission checks) |
| Agents | `list_agents`, `get_agent_status` | `api:agents:read` |
| Previews | `render_dashboard` | `edit` for draft; `view` for deployed |
| Plugins | `list_plugins`, `get_plugin_settings` | `api:plugins:read` |
| | `set_plugin_enabled`, `update_plugin_settings` | `api:plugins:write` |
| Guides | `read_guide` | Signed in |
| Scripts | `test_script` | `api:flows:write` |

Recommended flow authoring loop: read `karakuri://guides/flow-authoring`, call
`save_flow_graph` or `patch_flow_graph`, run `validate_flow_graph` with
`strict: true`, run `run_flow_test`, and inspect per-node states with
`get_flow_run`. Pass `config` to `get_node_type` to resolve ports that depend
on configuration.

`get_flow_faceplates` and `apply_flow_faceplates` read and apply faceplate
settings under the same rules as the UI tabs; add a `faceplate` node via graph
tools to create one.

## Resources

Every guide under **Help** is exposed as an MCP resource at
`karakuri://guides/<name>` (such as `karakuri://guides/flow-authoring`) and via
the `read_guide` tool.

## Operations intentionally omitted from MCP

User, group, role, and API key administration remain REST/UI-only so an MCP
client cannot escalate its own permissions. Agent enrollment, revocation, and
updates, render schedules, and direct flow rerun are also omitted (use
`run_flow_test` with a `payload` override to replay a trigger payload).

## Editor chat

**Kuri** (the editor assistant) uses these same tools under the signed-in
user's permissions without requiring `api:mcp:use` and keeps working even when
`mcp.enabled: false`. See
[Editing dashboards and flows with AI](ai.md#editing-dashboards-and-flows-with-ai).

## Shared drafts and deployment

REST, MCP, and Kuri edit the same draft and broadcast live refreshes to open
editors. Pass `draft_revision` from `get_flow` as `expected_revision` to
`save_flow_graph` or `patch_flow_graph` so concurrent edits fail with a
conflict instead of overwriting each other.

- `deploy_flow` freezes the graph, name, description, and error routing.
- `deploy_dashboard` freezes layout, widgets, sections, pages, display settings
  (variables, dimming, pixel shift, page interval), name, description, and
  theme. Sharing and slug settings apply immediately outside deployments.
- `restore_flow_version` and `restore_dashboard_version` overwrite the draft
  with a stored version (omitting `version` discards edits since the active
  deployment) without deploying or toggling flow enablement. Versions saved by
  older releases did not record presentation or error-routing settings;
  restoring one leaves those settings as they were at the upgrade.

## Testing, previews, and diffs

- **Flow test runs**: `run_flow_test` executes the draft (performing real
  actions) and returns `run_id`. Pass `run_id` to `get_flow_run` for per-node
  `node_states` (add `include_events: true`, optional `node_id`,
  `after_event_id`, and `limit` 1–500 to page raw events). `list_flow_runs`
  browses the 100 retained completed runs plus active runs.
- **Connection tests**: `test_connection` returns `ok`, `error`, and optional
  probe `detail`.
- **Visual dashboard previews**: `render_dashboard` returns a JPEG screenshot
  of `draft` (default, requires `edit`) or `deployed` (`view`) at `width` by
  `height` (default `1280x800`, 100–2048 px) using temporary read-only access.
  Add `diagnostics: true` to include layout bounds, off-screen/overflow flags,
  console/uncaught errors, and HTTP 4xx/5xx failures (URL credentials, queries,
  and fragments are stripped; caps at 100 issues, 500 placements, and 10,000
  inspected elements).
- **Focused patches**: `patch_flow_graph` applies 1 to 200 atomic operations
  (`add_node`, `update_node`, `remove_node`, `add_edge`, `update_edge`,
  `remove_edge`, optional `subgraph_path`) against `expected_revision`. Both
  `save_flow_graph` and `patch_flow_graph` include a strict `validation` object
  in their response.
- **Diffs**: `diff_flow` and `diff_dashboard` compare `from` (default
  `deployed`) against `to` (default `draft`, or any version string), reporting
  JSON Pointer paths, edge-order changes on flows, and parsed widget configs
  (excluding sharing and flow enablement).
- **Dependencies and validation**: `get_document_dependencies` (`kind`, `id`,
  `view`) classifies references as `available`, `missing`, `unavailable`,
  `invalid`, `dynamic`, or `unchecked` (capped at 32 nested graphs or 2,000
  entries). `validate_flow_graph` checks a supplied `graph`, or checks the
  stored draft when given `flow_id` without `graph`. `validate_dashboard`
  checks geometry, sections, widget packages, schemas (with defaults applied),
  and bindings without modifying anything.
- **Agents**: `list_agents` lists enrolled hosts, connection status, and
  capability counts; `get_agent_status` lists each host's node type IDs.

## Isolated node tests

- **`test_node`** runs any catalog node type directly without creating a flow
  or saving history (real connections, fresh ephemeral stores/variables,
  timeout 1–120s, default 30s, output cap 1,000 items / 1 MiB):

  ```json
  {
    "type": "script",
    "config": {"language": "javascript", "script": "return payload * 3;"},
    "inputs": {"in": {"payload": 11}},
    "timeout_seconds": 30
  }
  ```

  Node errors return `status: "failed"` (invalid config/inputs return tool
  errors; `status: "canceling"` means cancellation exceeded the 5-second stop
  window). Supply permanent port fields in `config` (base64 for binary) and
  `inputs.__trigger__` for triggers. Subflows, routing nodes, and graph tools
  require `run_flow_test`.

- **`test_flow_node`** runs one placed draft node (or a node inside a local
  `subgraph_id`) with explicit `inputs` and optional `config_overrides` (supply
  overrides for wired value inputs since upstream nodes do not execute):

  ```json
  {
    "id": "FLOW_UUID",
    "node_id": "transform",
    "inputs": {"in": {"payload": 42, "topic": "test"}},
    "config_overrides": {"script": "return payload * 2;"}
  }
  ```

  Executes real actions with the node's retry policy and shares top-level node
  store state with normal runs (subgraph tests isolate state under
  `@subgraph/<key>/`). For a trigger node, pass `inputs.__trigger__` or omit
  `inputs` to use its saved test payload. Inspect outputs via `get_flow_run`
  with `include_events: true`.

## Discovery and state inspection

- **`list_ha_services`**: pages Home Assistant's service catalog (`offset`,
  `limit` 50 default / 100 max, optional `domain` and `service` filters) with
  full schemas and selectors. Requires `api:connections:read`.
- **`capture_mqtt_messages`**: captures messages matching `topic_filter`
  (`+`/`#` allowed; shared subscriptions refused) for `duration_seconds`
  (default 5, range 1–30) up to `max_messages` (default 20, range 1–100)
  without publishing. Includes retained messages, reports `encoding` (`utf8` or
  `base64`), `stop_reason` (`timeout`, `message_limit`, `byte_limit`),
  `subscription_active`, and `connection_state`. Caps at 128 KiB per payload
  and 1 MiB total. Requires `api:connections:read`.
- **`preview_schedule`**: validates cron expressions (5-field, optional
  seconds, descriptors) and returns upcoming RFC 3339 timestamps in `location`
  (`count` default 5, range 1–20). Requires `api:flows:read`.
- **`find_references`**: locates declared references (not inside script text)
  for `kind` (`connection`, `control`, `mqtt_device`, `flow`, `ha_entity` with
  connection `owner`, or `agent`) across accessible flows and editable
  dashboards, paging 50 flows and 50 dashboards per `page` (max 2,000 matches
  per page; keep paging while `has_more` is true and check `incomplete` and
  `issues`).
- **`inspect_flow_state`**: inspects a flow's stored `variables` (default),
  `nodes` (optional `node_id`), or live `waits`. For `variables` and `nodes`,
  results return `source: "persisted"` with optional `key`, `limit` (default
  50, max 100), and `after_id` paging (values over 64 KiB or beyond the 1 MiB
  page cap set `value_omitted: true`). For `store: "waits"`, results return
  `source: "engine"` with all active pending waits (ignoring `key`, `limit`,
  and `after_id`), each cancelable via `cancel_flow_wait` with `id`,
  `node_id`, and `key`. Requires `api:flows:read` and `api:runs:read`. It does
  not show global variables, and it returns whatever data the flow stored, so
  those two permissions grant access to that data.
- **Notifications**: `list_notification_services` and
  `list_notification_endpoints` (`api:connections:read`), plus
  `send_notification` (`api:connections:invoke`, `timeout` 1–120s, default 30,
  no automatic retries). See [Notification services](notifications.md).
