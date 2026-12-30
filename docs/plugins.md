# Plugins

A Karakuri plugin is a directory containing a `manifest.yaml` and any
combination of optional contributions. For example, the weather plugin provides
nodes, a widget, settings, an HTTP API, a provider, and permissions, while the
clocks plugin provides three widgets with no Go code.

| Contribution | Declared by | Purpose |
| --- | --- | --- |
| Node types | `Registrar.RegisterNode` | Flow palette nodes that validate, retry, and test-run like built-ins |
| Connection kinds | `Registrar.RegisterConnectionKind` | Connection types with config forms, drivers, validation, and tests |
| Port types | `Registrar.RegisterPortType` | Wire compatibility, labels, colors, and value parameter support |
| Field controls | `Registrar.RegisterFieldControl` | Custom config field editors with automatic base-type fallback |
| AI providers | `Registrar.RegisterAIProvider` | Entries in the AI Provider connection's provider dropdown |
| Dashboard widgets | `widgets:` in `manifest.yaml` | Entries in the dashboard widget picker, served under `/widgets/{package}/` |
| Widget scope | `scope:` under a widget in `manifest.yaml` | Data bindings, WebSocket topics, and plugin API routes accessible to dashboard viewers |
| Settings | `Configurable.SettingsSchema` | Plugin settings panel stored under `plugins.{name}.{key}` |
| HTTP API | `HTTPPlugin.HandleHTTP` | Custom routes mounted at `/api/plugins/{name}/*` |
| Providers | `HostAPI.RegisterProvider` | Typed endpoints discoverable at `/api/providers/{type}` |
| Permissions | `HostAPI.RegisterPermission` | Custom permissions for roles and API keys |

AI provider registrations are pure metadata naming one of the host's wire
formats (`chat-completions`, `anthropic`, or `gemini`), a default endpoint, and
whether models support tools. No plugin RPCs run during model requests.

When a plugin ships multiple widgets, give each widget its own `description` in
`manifest.yaml` so they do not all inherit the plugin's top-level description
in the picker.

Manage plugins under **Settings > Plugins** or via `GET /api/plugins` (gated on
`api:plugins:read` and `api:plugins:write`). Built-in plugins compiled into the
server (`core`, `mqtt`, `homeassistant`, `ai`, `energy`, `esphome`, `nvr`,
`openhab`, and `agent-lifecycle`) appear read-only and cannot be unloaded.

## Directory layout and manifest

```text
plugins/weather/
  manifest.yaml
  main.go nodes.go handler.go openmeteo.go ...     # executable source
  widgets/weather/{package.json,src/,dist/}        # widget bundle

plugins/clocks/
  manifest.yaml                                    # widget-only plugin
  widgets/{analog-clock,binary-clock,fuzzy-clock}/
```

```yaml
name: "weather"
version: "0.1.0"
description: "Weather forecasts for dashboards and flows."
author: "James Coleman"

# Optional executable contributing nodes, connections, API routes, or settings.
entryPoint: "weather"

# Optional: start disabled on first discovery until an admin enables it.
# Saved enable/disable choices take precedence afterward.
defaultDisabled: true

# Optional widget packages. Defaults: path = widgets/<packageName>,
# entryPoint = index.js, version/author/description = plugin values.
widgets:
  - name: "Weather"
    packageName: "weather"
    tagName: "weather-widget"
    configTagName: "weather-config"
    tags: ["weather", "forecast"]
    defaultProvider: "openmeteo"
```

Each widget entry can include `configSchema` (JSON Schema in YAML) and
`defaultConfig`. Both appear in `list_widget_types`, and `validate_dashboard`
merges stored configs over `defaultConfig` and checks them against
`configSchema` (local `$ref` works; remote schemas are never fetched). Widgets
without a schema are reported as unchecked during validation.

Widget assets are served from disk at `plugins/<name>/widgets/<package>/`, so
keeping the plugin directory available on disk is required to serve widgets.
`packageName` serves as both the URL slug and the identifier stored in
dashboards; duplicate widget package names or AI provider names are rejected.
Node types, connection kinds, port types, and field controls overwrite earlier
registrations by name, so choose distinct names.

A plugin directory matching a built-in name (such as `plugins/core/` or
`plugins/homeassistant/`) may define `widgets:` only (no `entryPoint`),
attaching those widgets to the built-in catalog entry.

## Declaring a widget's scope

Because dashboard viewers often have no direct server permissions, a widget's
`scope` in `manifest.yaml` defines what placing that widget on a deployed
dashboard allows its viewers to access. Widgets without `scope` expose nothing,
and widgets whose plugin is unloaded grant nothing.

### Bindings

`bindings` names the config key holding standard host bindings (`{source,
connectionId, entityId, controlId, deviceId, flowId, trigger, triggers, camera,
variable, scope, displayOnly}`), either as a single object or an array. Use
`"."` when the widget's root config object is itself a binding:

```yaml
  - name: "Entities Card"
    packageName: "entities-card"
    scope:
      bindings: "rows"
  - name: "Entity Control"
    packageName: "entity-control"
    scope:
      bindings: "."
```

See
[What each binding lets viewers read and operate](dashboard-security.md#what-each-binding-lets-viewers-read-and-operate)
for exact access rules per binding source.

### Topics and API routes

For plugin-owned data (such as weather forecasts or calendar events), declare
the WebSocket topics and plugin HTTP routes the widget needs:

```yaml
    scope:
      topics:
        - "weather:forecast:*"
      api:
        - "GET /*/forecast/*"
```

- **Topics**: colon-separated segments where `*` matches one or more segments.
  You can include `{dashboard}` and `{widget}` placeholders, which expand to
  each placement's dashboard ID and placement ID (for example,
  `myplugin:{dashboard}:{widget}:data` scopes access to that single placement).
  Every topic a plugin publishes must also register a WebSocket gate during
  `Init` via `HostAPI.RegisterTopicPermission`; unregistered topics are denied
  to everyone.
- **API routes**: entries formatted as `METHOD /path/pattern` relative to
  `/api/plugins/{name}` (`*` matches one segment; `**` matches remaining
  segments; `{dashboard}` and `{widget}` placeholders are supported). Entries
  missing a method or path are ignored. Include only routes the runtime widget
  calls (leaving config-panel routes like geocoding out). The server attaches
  the authorizing dashboard ID to forwarded requests, readable via
  `apiutil.PluginDashboardGrant(r)`.

Never store secrets in widget config (every dashboard viewer receives full
placement config). Store credentials in plugin settings or connections and gate
config routes with `CheckDashboardAccess`.

## Load and unload

Enabling and disabling work uniformly for executable and widget-only plugins:

| Contribution | On load | On unload |
| --- | --- | --- |
| Executable | Starts process; registers nodes, connections, permissions, providers, topic gates, HTTP, and messaging | Stops process; withdraws nodes, connections, permissions, providers, topic gates, and subscriptions |
| Widgets | Adds to picker and serves bundles | Stops serving bundles; existing dashboard placements keep their saved config |

Port types and field controls stay registered after unload so existing port
colors do not shift. Widgets are enabled or disabled through their parent
plugin. `GET /api/widgets` returns currently servable widget packages (read-only).

Enable/disable state persists across restarts, and **Settings > Plugins** shows
the last load error if a plugin failed to start. Deleting a plugin directory
removes its stored state, settings, and widget entries on the next scan; a
directory that fails to load preserves them.

## Writing a plugin

```go
type myPlugin struct{}

func (myPlugin) Manifest() plugin.Manifest {
    return plugin.Manifest{Name: "zigbee", Description: "Zigbee nodes and coordinator connection."}
}

func (myPlugin) Register(r plugin.Registrar) error {
    r.RegisterNode(MyTriggerNode{})
    r.RegisterNode(MyActionNode{})
    r.RegisterConnectionKind(integrations.ConnectionKind{
        Kind: "zigbee", Label: "Zigbee",
        ConfigSpec: []flow.FieldSpec{
            {ID: "serial_port", Label: "Serial port", Type: flow.FieldString, Required: true},
            {ID: "network_key", Label: "Network key", Type: flow.FieldString, Control: "password"},
        },
        Secrets: []string{"network_key"},
        Factory: newDriver,
        Test:    testConnection,
    })
    return nil
}

func main() { sdk.Serve(myPlugin{}) }
```

Plugin nodes implement `engine.NodeType` (`Meta()` and `Execute`) just like
built-ins; triggers also implement `engine.TriggerType`.

## Connection kinds

`integrations.ConnectionKind` defines the config fields (`[]flow.FieldSpec`),
secret field names to encrypt and mask (`Secrets`), driver `Factory`, and
optional `Validate`, `Test`, and `Probe` hooks. `Probe` behaves like `Test` and
also returns a summary string (such as discovered calendars) shown next to the
test result; when both exist, tests call `Probe`. The settings UI generates the
connection form automatically from `ConfigSpec`.

## Port types

Register port types with `flow.PortTypeDef`:

- `Name` and `Label`: identifier and UI label.
- `WidensTo`: directional compatibility (for example, `integer` widens to
  `float` and `number`).
- `Value`: allows use as a subflow value parameter.
- `Script`: allows declaration on script node ports (enabled for data types,
  disabled for capability types like `ai-tool`).

Registered port types are served at `GET /api/nodetypes/porttypes`. Because
socket colors follow registration order, append new port types at the end and
avoid reordering existing ones.

## Field controls

A field's `Type` governs validation and value-edge compatibility. Setting
`Port` turns the field into a permanent value input port (**port field**) that
receives values solely over value edges (`Multi` accepts multiple edges as an
array).

`Control` names a `flow.FieldControlDef` (listed at
`GET /api/nodetypes/controls`), each declaring a `Base` fallback type so custom
controls remain editable even without dedicated frontend support. Built-in
controls beyond the type defaults are `password`, `list` (string array), `map`
(string key/value object), and `tokens` (comma-separated string edited as chips).

## External plugin processes

External plugins compile as standalone binaries calling `sdk.Serve` from
`pkg/plugin/sdk` and communicate with the server over gRPC.

Search order when `plugins.paths` is unset in `config.yaml`: if `plugins/`
exists beside the `karakuri` binary, only that directory is scanned; otherwise
Karakuri scans `~/.config/karakuri/plugins`, `~/.local/share/karakuri/plugins`,
`/etc/karakuri/plugins`, and `/usr/share/karakuri/plugins`. Set `plugins.paths:
[]` to disable external plugins.

Runtime details for external plugins:

- **Execution**: nodes receive merged config, resolved ports, and inputs
  (including binary payloads) up to 128 MiB per gRPC message. Node errors
  report as node failures separately from plugin process crashes.
- **Callbacks**: run state, variables, expressions, Debug, Emit, and Park work
  through `ExecContext` using the server's clock. Keep `NodeStore.Update`
  callbacks side-effect free, as concurrent updates can retry them.
- **Missed events**: triggers can record skipped occurrences via
  `engine.TriggerRecorder`, appearing in run history as canceled runs.
- **Waits**: parked plugin waits stay in memory and do not survive server
  restarts or redeploys.
- **Drivers**: drivers run in the plugin process; if the process exits, its
  connections switch to error state. `Connection(id)` inside a plugin node
  resolves only connections of kinds registered by that same plugin.
- **OAuth tokens**: `HostAPI.ConnectionAccessToken` fetches fresh access tokens
  from server `oauth2` connections (rejecting stopped or non-token connections).

At startup, malformed plugin directories are logged and skipped without
blocking sibling plugins, and missing-plugin cleanup is deferred while any
directory fails to load. `make dev` builds every `plugins/<name>/` into
`build/plugins/<name>/`. See `plugins/weather/` for a full reference example.

## Settings, HTTP, and messaging

Optional plugin interfaces alongside `plugin.Plugin`:

| Interface | Purpose |
| --- | --- |
| `Initializer` | `Init(ctx, host)`: read settings and register non-node capabilities |
| `Shutdowner` | Clean up resources acquired during `Init` |
| `Configurable` | JSON Schema describing plugin settings |
| `HTTPPlugin` | Serve HTTP routes under `/api/plugins/{name}/*` |
| `OpenAPIPlugin` | Expose plugin routes in `/api/docs` |
| `MessagePlugin` | Handle broker messages on subscribed topics |

Settings load at `Init`, so saving settings reloads the plugin. Schema defaults
populate automatically on first load under `plugins.{name}.{key}`, and
`"format": "password"` masks values in the UI.

For HTTP routes, `pkg/plugin/sdk/httpsdk` provides `NewService`, `ServeHTTP`,
`RequirePermission`, `Allowed`, and `OpenAPISpec`:

```go
func (p *WeatherPlugin) HandleHTTP(_ context.Context, req *plugin.HTTPRequestParams) (*plugin.HTTPResponseResult, error) {
    return httpsdk.ServeHTTP(p.service, req)
}

func (p *WeatherPlugin) OpenAPISpec() string { return httpsdk.OpenAPISpec(p.service) }
```

`plugin.HostAPI` methods available from `Init`:

- `GetConfig` / `SetConfig`: read and write this plugin's settings namespace.
- `Publish` / `Subscribe` / `Unsubscribe`: internal message broker. Subscribing
  to `topic:<pattern>:count` delivers ordered viewer counts so polling plugins
  can start when count > 0 and stop at 0.
- `RegisterPermission` / `UnregisterPermission` / `SeedRoleDefaults` /
  `CheckPermission`: register permissions and seed defaults.
- `RegisterProvider` / `UnregisterProvider`: advertise typed providers (such as
  `weather`/`openmeteo`) via `/api/providers/{type}`.
- `RegisterTopicPermission` / `UnregisterTopicPermission`: gate WebSocket topic
  subscriptions behind a permission.
- `CheckDashboardAccess`: check whether a user holds `read`, `view`, `edit`, or
  `admin` access on a specific dashboard (`read` allows viewing; `view` rejects
  read-only shares). Use this instead of blanket dashboard permissions when
  storing per-widget configuration.
- `CheckConnectionAccess`: verify whether a user is allowed to use a specific
  connection.
- `ConnectionAccessToken`: retrieve a current access token from a server
  `oauth2` connection.

## Securing plugin routes

The server authenticates incoming requests before forwarding them, providing
`apiutil.PluginUserID(r)` and `apiutil.PluginUsername(r)` (both empty for
anonymous callers).

Protect routes with `httpsdk.RequirePermission(host, permission)`:

```go
s.With(httpsdk.RequirePermission(host, "api:weather:read")).
    Method(http.MethodGet, "/{provider}/forecast/{lat}:{lon}",
        nethttp.NewHandler(p.forecastInteractor()))
```

This returns 401 for anonymous callers and 403 when either the user's roles or
a scoped API key lacks the permission. Inside a handler, use
`httpsdk.Allowed(host, r, permission)` instead of calling `host.CheckPermission`
directly, because `host.CheckPermission` ignores API key permission scopes.

Requests authorized through a widget's `scope.api` arrive with an unforgeable
dashboard grant readable via `apiutil.PluginDashboardGrant(r)`.
`RequirePermission` allows requests carrying a valid dashboard grant without
requiring user permissions. For routes parameterized by dashboard ID, always
verify that the grant matches the requested dashboard ID so a viewer of one
public dashboard cannot query a private dashboard:

```go
func (p *myPlugin) widgetData(w http.ResponseWriter, r *http.Request) {
    dashboardID := chi.URLParam(r, "dashboardID")
    if grant := apiutil.PluginDashboardGrant(r); grant != "" && grant != dashboardID {
        http.Error(w, "forbidden", http.StatusForbidden)
        return
    }
    // Without a grant, check the signed-in user directly:
    // host.CheckDashboardAccess(r.Context(), apiutil.PluginUserID(r), dashboardID, "read")
}
```
