# Authoring dashboards

Read `get_dashboard` with `view: "draft"` before making programmatic edits.
Each widget placement and section has its own UUID; a widget package name
identifies its widget type, while the placement UUID identifies one instance on
a dashboard. Call `list_widget_types` to inspect installed widget packages
(`get_node_type` is for flow nodes only).

## The dashboard list

The dashboard list at `/dashboards` updates live without reloading. Dashboards
and folders added, renamed, moved, shared, or deleted in another tab, by
another user, or over MCP appear immediately.

## Addresses and slugs

A dashboard's canonical address uses its UUID, and internal links use IDs.
Slugs are human-readable aliases and do not have to be unique. Visiting
`/dashboard/kitchen` opens the matching dashboard if only one visible dashboard
uses that slug (including public dashboards for anonymous visitors), or shows a
picker if multiple dashboards match. Over the API, an ambiguous slug returns
`AMBIGUOUS` with the matching IDs, and `GET /api/dashboards/by_slug/{slug}`
lists all matches. Because Dashboard Command nodes and notification endpoints
resolve a slug only when it matches a single dashboard uniquely, use dashboard
IDs there.

## Layout and themes

Use `update_dashboard` to update a dashboard's name, description, grid,
spacing, or theme. Pass a numeric `theme_id` from `list_themes` (or `0` to
clear the theme). Themes apply at the dashboard level, never inside individual
widget configs.

Layout modes:

- `layout_mode: "fit"`: scales `grid_cols` and `grid_rows` to fill the viewport.
- `layout_mode: "scroll"`: uses `row_height` in pixels and supports collapsible
  sections.
- `layout_mode: "regions"`: anchors placements to named screen regions; see
  [Region layout](#region-layout).

Use `add_dashboard_section`, `update_dashboard_section` (title, collapsed
default, `sort_order`), and `remove_dashboard_section` to manage sections in
scroll mode. Removing a section also deletes its widgets, so move widgets out
first if you want to keep them. Switching from `scroll` to `fit` flattens
sections.

`add_dashboard_widget` takes a package name, dashboard ID, optional section ID,
`x`, `y`, `width`, `height`, and a `config` object. Coordinates are zero-based
grid units with positive sizes; `y` is relative to the section (omit
`section_id` to place in the sectionless area). Keep placements within the grid
without overlaps. On a 12-column grid, `x=0, y=0, width=4, height=2` is a
typical size for a clock.

`update_dashboard_widget` updates placement fields (passing an empty
`section_id` moves the widget to the sectionless area). Its `config` replaces
the stored object whole, so merge your edits into the existing config first and
pass the placement's `config_revision` as `expected_config_revision`. If
another writer modified the config in the meantime, the call fails with a
conflict so you can re-read and reapply. `update_dashboard` takes
`expected_display_revision` for the `display` object in the same way. Because
`get_dashboard` returns stored widget configs as JSON strings, parse them into
objects before editing and omit the runtime `dashboardId` and
`dashboardWidgetId` fields that the browser injects.

## Region layout

Region layout anchors widgets to named areas of the screen. Each placement
specifies a `region` and stacks within that region ordered by `y`, then `x`.
Each widget is `height` rows of `row_height` pixels tall and `width / grid_cols`
of its region wide. Left regions align narrower widgets to the start, right
regions align to the end, and center/bar regions center them.

| Region | Position |
| --- | --- |
| `top_bar`, `bottom_bar` | Full-width top and bottom bars |
| `top_left`, `top_center`, `top_right` | Three columns below `top_bar` |
| `upper_third`, `middle_center`, `lower_third` | Three vertical zones in the middle area (top, center, bottom aligned) |
| `bottom_left`, `bottom_center`, `bottom_right` | Three columns above `bottom_bar` |
| `fullscreen_below`, `fullscreen_above` | Full viewport behind or in front of all other regions |

Placements without a `region` render in `middle_center`. Region mode preserves
existing `x` coordinates and section assignments in storage so switching back
to `fit` or `scroll` restores the grid. In the editor, click a region outline to
target new widgets and use the Display panel to move or reorder widgets within
a region. For smart mirrors, the `mirror` theme renders black, borderless
tiles.

## Pages

Pages split a dashboard into multiple views. Manage them with
`add_dashboard_page`, `update_dashboard_page`, and `remove_dashboard_page`. A
placement's `page_id` assigns it to a single page; leaving `page_id` empty
shows it on every page (useful for a persistent clock or header). Removing a
page moves its placements to appear on all pages instead of deleting them.
Pages are stored in the draft and deployed with the layout.

Set `display.page_interval` to 5 through 3600 seconds to rotate pages
automatically, or `0` to change pages only manually or via commands. Each open
viewer runs its own rotation timer, and a `page` command resets it.

## Display settings

`update_dashboard` accepts a `display` object that replaces the existing
display settings (an empty object clears them) and deploys with the layout:

| Field | Description |
| --- | --- |
| `page_interval` | Seconds between automatic page rotations (`0`, or `5` to `3600`). |
| `night_dim` | `{from, to, level}`: dims to `level` percent between two `HH:MM` times in the viewer's local clock (windows may cross midnight). |
| `idle_dim` | `{after, level}`: dims to `level` percent after `after` seconds without touch, keyboard, or scroll input. |
| `pixel_shift` | Shifts the rendered dashboard by up to `0`–`16` pixels every two minutes to reduce OLED/screen burn-in. |
| `phone_layout` | `stack` shows widgets in one scrolling column on screens up to 600 pixels wide. Omit it to keep the authored layout. |
| `variables` | Named dashboard variables for templating widgets; see [Variables](#variables). |

When both `night_dim` and `idle_dim` are active, the darker level wins. A live
`dim` command overrides both until `undim`. User input wakes a dimmed screen
for the idle timeout (or 30 seconds if `idle_dim` is unset), and the first tap
on a dimmed screen wakes it without activating any control underneath. Headless
renders ignore dimming, pixel shift, page rotation, and reload commands.

## Placement display

Each placement has a `display` object controlling visibility, animations, tile
appearance, and status cues independently of the widget's `config`.
`update_dashboard_widget` replaces it whole (an empty object clears it):

| Field | Description |
| --- | --- |
| `name` | Human-readable label shown in pickers such as the Dashboard Command node. |
| `hidden` | Start hidden under the `start` lock; see [Commanding a live dashboard](#commanding-a-live-dashboard). |
| `conditions`, `match` | Show the widget only when `all` (default) or `any` conditions pass. |
| `animate_in`, `animate_out`, `duration` | Transition effect (`none`, `fade`, `slide-up`, `slide-down`, `slide-left`, `slide-right`, or `zoom`) up to `5000` ms (defaults to `fade` for `300` ms). |
| `style` | Per-tile visual overrides; see [Tile style](#tile-style). |
| `cues` | Conditional animated tile borders; see [Status cues](#status-cues). |

A state condition uses standard binding fields to compare a live value:

```json
{"kind":"state","source":"ha","connectionId":"<uuid>","entityId":"binary_sensor.garage_door",
 "attribute":"","operator":"equals","value":"on"}
```

`source` can be `ha`, `control` (with `controlId`), or `mqtt` (with
`deviceId`). Set `attribute` to inspect a Home Assistant attribute, composite
control attribute, or device field; leave it empty to check the primary state
or value (such as a location's `state` or thermostat's `mode`). Supported
operators are `equals`, `not_equals`, `contains` (case-insensitive), `above`,
and `below` (numeric). Unloaded or missing sources evaluate to false so
conditional widgets stay hidden while loading. Dashboard viewers receive
read-only access to sources named in conditions.

A time condition (`{"kind":"time","from":"22:00","to":"06:00","days":[5,6]}`)
uses the viewer's local clock. `days` uses `0` (Sunday) through `6` for the
window's start day (empty means every day), and identical `from` and `to` times
match the entire day.

A variable condition (`{"kind":"variable","variable":"person","operator":"equals",
"value":"sam"}`) compares the viewer's current value for that variable using
`equals`, `not_equals`, or `contains`.

Hidden placements hold their grid cell in `fit` and `scroll` layouts, and
collapse out of the stack in `regions` layout. They stay mounted in the browser
so flipping pages does not reload them.

### Tile style

`style` overrides the theme for a single placement's container cell, working
across all widget packages:

```json
{"style":{"background":"#1e3a5f","border_color":"#ff8800","border_width":3,
          "radius":0,"text_color":"#ffe08a","accent_color":""}}
```

| Field | Description |
| --- | --- |
| `background` | CSS color, or `transparent` to remove the tile background, border, and shadow (useful for smart mirrors). |
| `border_color`, `border_width` | Border width from `0` to `16` px (setting `border_color` alone draws a 1 px border). |
| `radius` | Corner radius from `0` to `64` px (`0` for square corners; unset inherits the theme). |
| `text_color`, `accent_color` | Text and accent colors inherited by theme-aware widgets. |

Omitted or empty fields inherit the dashboard theme. Colors must be CSS color
strings of at most 64 bytes and cannot contain `;`, braces, angle brackets,
quotes, backslashes, or `url(`.

### Status cues

`cues` draw a static or animated border around a tile when conditions match.
Each cue defines `conditions`, `match` (`all` or `any`), `color`, and
`animation` (`static`, `pulse`, `blink`, `breathe`, `comet`, or `ants`; default
`static`). Cues are evaluated in order and the first matching cue wins, so put
higher-priority alerts first. A cue with no conditions always matches:

```json
{"cues":[
  {"color":"#f38ba8","animation":"blink","conditions":[
     {"kind":"state","source":"ha","connectionId":"<uuid>","entityId":"cover.garage","operator":"equals","value":"open"},
     {"kind":"time","from":"22:00","to":"06:00"}]},
  {"color":"#f9e2af","animation":"breathe","conditions":[
     {"kind":"state","source":"ha","connectionId":"<uuid>","entityId":"cover.garage","operator":"equals","value":"open"}]}]}
```

Each placement supports up to 8 cues. State sources in cues grant viewers
read-only access just like visibility conditions, and unloaded sources evaluate
to false so borders do not flash on page load. Viewers with reduced motion
enabled and headless renders draw the cue color statically. The editor canvas
previews cues live.

## Variables

Variables let you parameterize widget configs and conditions so one dashboard
can switch between people, rooms, time ranges, or hosts dynamically:

```json
{"variables":[
  {"name":"person","label":"Person","type":"query",
   "query":{"source":"ha_entities","connection_id":"<uuid>","pattern":"person.*",
            "regex":"^person\\.(?<value>.+)$"}},
  {"name":"range","label":"History","display":"menu","default":"24",
   "options":[{"value":"6","label":"6 hours"},{"value":"24","label":"24 hours"}]},
  {"name":"ha","type":"constant","value":"<uuid>"}]}
```

`variables` is stored in the dashboard's `display` object and deploys with it
(up to 8 variables per dashboard). Names start with a letter followed by up to
31 letters, digits, or underscores. Each variable accepts an optional `label`,
a `description` (picker tooltip), and `display`:

| `display` | Picker location |
| --- | --- |
| `above` (default) | Toolbar above the dashboard, with label |
| `label_hidden` | Toolbar above the dashboard, without label |
| `menu` | Dropdown button in the top-right corner (good for mirrors and wall panels) |
| `hidden` | No picker; controlled via URL parameters, commands, or followed helpers |

### Types

| `type` | Behavior |
| --- | --- |
| `custom` (default) | Explicit `options` list (1 to 50 `{value, label}` pairs, unique values up to 200 bytes). `default` must match an option (defaults to the first). |
| `constant` | Fixed `value`, never shown in a picker or changeable by commands. Useful for sharing a connection ID like `${ha}` across many widgets. |
| `query` | Options resolved dynamically from Home Assistant or a time-series connection. |
| `time_range` | Span `from,to` used by charts. `options` holds up to 30 `{value, label}` presets (defaults to built-in quick ranges when empty). `default` defaults to `now-6h,now`. Accepts any valid range expression from a picker, URL, or command. |
| `interval` | Duration `options` such as `1m`, `5m`, `1h`. With `auto: true`, an `auto` option computes the nearest step from `1s` to `30d` at or above `range_variable / steps` (default `30`), clamped at `min_interval`. |

Home Assistant query sources use `connection_id` and either:

- `ha_entities`: lists entities whose ID matches `pattern` (`*` wildcard,
  other characters literal), using entity ID as value and friendly name as
  label.
- `ha_select`: reads the `options` attribute of an `input_select` or `select`
  entity (`entity_id`). With `follow: true`, the dashboard-wide variable value
  tracks that entity's state live (and `variable` commands are rejected).

Time-series query sources read from Prometheus, InfluxDB, or PostgreSQL (see
[Time-series connections and history](timeseries.md)). Saving or previewing a
new or modified time-series query requires `api:connections:read`:

| `source` | Returned options |
| --- | --- |
| `prometheus_label_values` | Values of `label`, optionally restricted to series matching `match` (such as `up{job="node"}`) |
| `prometheus_metrics` | Metric names, optionally filtered by `match` |
| `prometheus_query` | Instant query `text`, using each result's `label` value or series name |
| `influx_query` | First column of `text` using `language` `influxql` (default), `flux`, or `sql` |
| `sql_query` | `__value` and `__text` columns of `text`, or the first and second columns |

Time-series `text` and `match` fields can reference earlier variables (for
example, `node_filesystem_size_bytes{nodename="${host}"}`). Changing a parent
variable re-resolves dependent variables and falls back to their default if the
selected value is no longer present. Time macros use `range_variable` (or the
last 6 hours by default).

All query variables accept an optional `regex` to transform each item (using
the named `value` group, else the first capture group, else the whole match,
plus an optional `text` group for the label; non-matching items are dropped)
and `sort` (`""`, `asc`, or `desc` by label). Queries cap at 50 options, and an
unmatched `default` falls back to the first option.

`GET /api/dashboards/{id}/variables` returns resolved options for viewers,
commands, renders, and validation. New Home Assistant entities appear within
about 30 seconds. Over MCP, `resolve_dashboard_variables` returns current
options and any query errors; in the editor, click **Run query** to preview an
unsaved query.

### References

Inside any string in a placement's `config` or a state condition's source and
comparison fields, `${name}` expands to the current value and `${name:text}`
expands to its display label (for example, `"entityId":
"sensor.${person}_steps"` or `"name": "${person:text}'s day"`). Object keys
are never expanded, and unknown variable names stay literal. If a string value
is a single variable reference whose value parses as a number or boolean,
Karakuri converts it to that JSON type (so `"hours": "${range}"` passes a
number to a history graph). Widgets rebind live when variable values change
without reloading.

For `time_range` variables, `${range:from}` and `${range:to}` expand to the
range endpoints. Inside chart query text, plain `${name}` is escaped for string
literals in that query language (backslashes and double quotes for PromQL/Flux,
backslashes and single quotes for InfluxQL, single quotes for SQL). Write the
surrounding quotes yourself, such as `{host="${host}"}`. You can also use
`${name:raw}` (unescaped), `${name:regex}` (regex-escaped), and
`${name:sqlstring}` (quoted SQL string). Outside chart queries, those formats
insert the plain value.

Time-range pickers provide quick presets, custom start/end inputs, step
back/forward, and zoom out. URLs carry ranges as `var-range=now-7d,now`, and
dragging across a chart updates the range in Unix milliseconds.

Viewers can read bindings produced by any valid option combination. If a
placement's variables produce more than 256 combinations, none of its bindings
are granted and `validate_dashboard` flags an error. `validate_dashboard` also
checks undefined variable references, failing or truncated queries, and schema
validity using each variable's default value. See
[What a dashboard exposes](dashboard-security.md#variables).

### Value precedence

Each viewer maintains its own active values:

1. URL parameter `var-<name>` (such as `/dashboard/mirror?var-person=sam`), if
   it matches a valid option.
2. Otherwise the dashboard-wide value (from a followed Home Assistant helper or
   a `variable` command).
3. Otherwise the variable's default.

After load, whichever changes most recently (the viewer's picker or a
dashboard-wide update) takes effect. Pass `pin=<name>` (or `pin=*` for all
variables) in the URL to lock a display to its own value regardless of
dashboard-wide commands (for example, `?var-person=sam&pin=person`). Picking a
value in the browser updates the URL so sharing or bookmarking it preserves the
selection.

### Editing variables

Manage variables in the **Variables** tab of the dashboard settings dialog.
Custom options are entered one per line as `value | label` (if a value contains
`|`, surround the separator with spaces and include a label, such as
`web|api | Front ends`). Each variable displays which widgets reference it. Use
the toolbar's **Preview** button to test variable values on the editor canvas
without affecting live viewers.

Widget config panels offer `${name}` entries in connection, control, and device
dropdowns, accept templated entity IDs like `person.${person}` with live
preview of the resolved entity, and accept variable references in history-graph
hour fields.

### Widgets with built-in variable support

- **Variable Buttons** (`variable-buttons`): renders a variable's options as
  buttons for touch screens. Set `variable` to the variable name, `scope` to
  `screen` (default, local to this viewer) or `dashboard` (updates the
  dashboard-wide value for all viewers, subject to the control policy),
  `layout` (`row`, `column`, or `grid`), `size` (`small`, `medium`, `large`, or
  `fit`), and `showLabel`. When authoring `scope: "dashboard"` via JSON or MCP,
  also include `"source": "variable"` and `"displayOnly": false` (the editor
  panel sets these automatically; the package default sets `displayOnly: true`,
  which prevents dashboard-wide writes).
- **News Feed** (`news-feed`): feed URLs can reference variables such as
  `http://example.com/${topic}.xml`. The server substitutes only valid option
  values when fetching feeds.
- **Calendar** (`calendar`): set `showTags` to a comma-separated list of source
  tags or a variable reference such as `"${person}"` (empty shows all sources).

For other plugin settings read on the server, place separate widgets and toggle
them with variable visibility conditions.

Renders accept variable overrides via the `variables` parameter on
`render_dashboard` and `POST /api/dashboards/{id}/renders`, or via `var-<name>`
query parameters on direct render URLs. Invalid options and overrides for
constants are rejected. Scheduled renders use the current dashboard-wide
values.

## Commanding a live dashboard

Live commands update open viewers without altering the draft or deployed
layout. Send commands from the **Dashboard Command** flow node, MCP
`command_dashboard`, `POST /api/dashboards/{id}/commands`, or a Karakuri
dashboard notification endpoint. Inspect current live state via
`get_dashboard_live` (MCP), `GET /api/dashboards/{id}/live` (REST), or the
`dashboard:{id}:live` WebSocket topic.

| Action | Fields | Effect |
| --- | --- | --- |
| `hide` | `targets`, `lock` | Add a hide lock (default `command`) to each target placement |
| `show` | `targets`, `lock`, `force` | Release that lock; `force: true` clears all locks including `start` |
| `page` | `page` | Switch to a page by ID, title, or 1-based index (empty goes to the first page) |
| `next_page`, `previous_page` | | Advance or go back one page on each viewer |
| `alert` | `title`, `message`, `level`, `style`, `duration`, `speak` | Show a `toast` or `fullscreen` alert for `duration` seconds (default `10`; `0` stays until cleared). `speak: true` reads it aloud on currently open viewers |
| `clear_alert` | `alert_id` | Dismiss one alert or all alerts when omitted |
| `dim`, `undim` | `dim_level` | Override screen dimming (default `100`) or return to the dim schedule |
| `reload` | | Reload every open viewer |
| `content` | `targets`, `value`, `format` | Push text, Markdown, or JSON content to target widgets (omitting `value` clears it) |
| `variable` | `variable`, `value` | Set a dashboard-wide variable by option value or label (empty resets to default; rejected for constants and followed helpers) |

A placement is visible when it holds no hide locks, its visibility conditions
pass, and it belongs to the active page. Named locks let independent
automations hide a widget without interfering with each other; the widget
reappears once every lock is released. Target IDs must exist in the served
layout (deployed version, or draft if never deployed).

Live display state stays in memory and resets on server restart (leaving only
authored `start` locks, the first page, default variable values, and no alerts,
dim override, or pushed content). Karakuri retains up to 5 active alerts
(dropping the oldest). Limits: 200 bytes per alert title, 4 KiB per alert
message, and 64 KiB of JSON for pushed content. Content `format` accepts
`text`, `markdown` (rendered server-side with raw HTML escaped), or `json`.

## Widget configuration

Check `list_widget_types` for each package's `config_schema` and
`default_config`. Omitted fields take package defaults; when editing an
existing placement, preserve any unknown fields. You can add any widget with
`{}` and configure it afterward in the UI.

### Digital clock

Package `digital-clock`:

- `timezone`: IANA timezone string, or `""` for browser local time.
- `format`: `24h` (default) or `12h`.
- `showSeconds`: boolean (default `true`).
- `fontStyle`: `monospace` (default), `sans`, or `segmented`.
- `color`: CSS color, or `""` to follow the theme.
- `layout`: `standard-inline`, `stacked-vertical`, `big-date`, `world-list`,
  `retro-lcd`, `time-progress`, or `sidebar-date`.
- `worldTimezones`: array of `{timezone, label}` objects for `world-list`.

```json
{"timezone":"America/Chicago","format":"12h","showSeconds":false,"layout":"big-date"}
```

### Entity control and entities card

`entity-control` displays a single binding alongside `showName` and `showState`
booleans (both default `true`). `entities-card` displays a titled list:
`{"title": "Room", "rows": [...]}` where each row is a binding with a unique
string `id`.

| `source` | Required binding fields | Discovery tool |
| --- | --- | --- |
| `control` | `controlId` | `list_controls` |
| `ha` | `connectionId`, `entityId` | `list_connections`, `get_ha_states` |
| `mqtt` | `deviceId` | `list_mqtt_devices` |
| `flow-trigger` | `flowId`, `trigger`, or `triggers` array | `list_flows` and inspect the flow's widget triggers |
| `nvr` | `connectionId`, `camera` (`*` for all cameras), display-only | `list_connections`, `list_nvr_cameras` |

Optional fields: `name` (label override), `icon` (Line Awesome class such as
`la-lightbulb`), and `displayOnly` (`true` disables controls; `false` renders
the control appropriate to the source automatically).

- **Locations**: Home Assistant `person` and `device_tracker` entities,
  location controls, and MQTT location devices display the zone label (`Home`,
  `Away`, or zone name), time in zone, and optionally coordinates with accuracy
  (set `showCoordinates: true` on the binding to show coordinates; for Home
  Assistant entities this is the only coordinate toggle). Location controls
  with `manual` enabled render a zone picker; Home Assistant locations are
  read-only.
- **openHAB items**: import items under **Settings > Devices > Add from
  openHAB** and bind them with `source: "mqtt"` and their `deviceId`.
- **Home Assistant areas**: the entity picker groups by floor and area and
  searches areas, devices, and labels. Clicking **Add an area** on an entities
  card appends rows for an area's visible non-diagnostic entities (as a
  one-time snapshot; future area changes are not synced automatically).
- **Media players**: Home Assistant `media_player` entities, media controls,
  and MQTT media devices render playback controls matching their reported
  features. Entities Card rows show title/state, play/pause, and volume; Entity
  Control adds artist, live progress, previous, next, stop, mute, source, and
  power. Entity Control displays cover art from absolute URLs only; use the
  `media-player` widget to relay Home Assistant-hosted cover art.
- **Flow triggers**: `flow-trigger` bindings accept a `triggers` array of
  `{id, label, flowId, trigger, payload, payloadFormat, confirmFirst}` where
  `payload` is a string and `payloadFormat` is `json` or `yaml`.

### States and value formats

`entity-control`, `entities-card` rows, and `button` accept `states` (up to 16
ordered conditional appearance rules):

```json
{"source":"control","controlId":"<uuid>","icon":"la-microphone",
 "states":[{"operator":"equals","value":"on","icon":"la-microphone-slash",
            "background":"#c0392b","color":"#ffffff","iconColor":"#ffffff","label":"Muted"},
           {"label":"Live"}]}
```

Each rule tests the binding's own value (or a composite control's `attribute`)
using `equals`, `not_equals`, `contains` (case-insensitive), `above`, or
`below` (numeric). A rule without an `operator` matches unconditionally as a
fallback. Switches compare as `on`/`off` (`true`/`false` also match). The first
matching rule overrides any set `icon`, `iconColor`, `background`, `color`, or
`label` (which can include `{value}` and `{name}`). Rules do not apply while
the source is unavailable or unloaded. For styling based on a different entity,
use [Status cues](#status-cues).

Set `format` to format numeric values: `duration` (`3:07`, `3:07:42`, or
`1d 1:01:01`), `bytes` (1024-based, e.g. `1.5 KB`), `bytes_per_second`
(`3.5 MB/s`), `percent` (`12.5 %`), or `number` (keeps unit). `precision` sets
decimal places for `number` and `percent`. Non-numeric values render as-is.

### Button

Package `button` renders a single binding as a large icon button with label and
optional value. It accepts binding fields, `states`, `format`, `precision`,
`showLabel` (default `true`), `showValue` (default `false`), and
`confirmFirst`.

Tapping triggers the binding's single action: toggles switches, lights, or
fans; toggles locks; runs scenes, scripts, button entities, or single-action
Buttons controls; or fires a flow trigger's first entry. Non-actionable types,
display-only bindings, and view-only users see the reading without triggering
an action. With `confirmFirst`, the first tap shows "Tap again" for 3 seconds
and a second tap executes the command. Failures flash the border and display
the error on hover.

### Image and video

- `image`: displays static images or slideshows using `images` (array of
  `{type: "url", url, label}` entries). Defaults: `layout: "static"`,
  `fit: "cover"`, `refreshInterval: 0`, `slideInterval: 5`,
  `transition: "fade"`. Keep existing uploaded-image entries intact when
  patching the list.
- `video`: plays a video from `source` URL with `layout: "player"`,
  `sizing: "contain"`, and booleans `autoplay`, `loop`, and `mute` (all
  default `false`). Upload local files through the widget's config panel.

### Weather

Package `weather` displays forecasts for `latitude`, `longitude`, and
`locationName`. Default `provider` is `openmeteo` (no API key required);
`openweathermap` requires an API key in the weather plugin settings.

Options: `backgroundStyle` (`none` default, `image` for condition photos, or
`gradient`; avoid stacking an Image widget behind Weather), `iconTheme`
(`static` default or `animated`), `units` (`metric` default or `imperial`), and
`language` (`en` default). Check `list_widget_types` for available layouts.

For a full-screen weather display (such as an ESP32 e-ink screen), place one
Weather widget across the full `fit` grid with `padding`, `gap`, and
`widget_padding` set to `0`, and preview it at the display's exact pixel
dimensions:

```json
{"latitude":34.7304,"longitude":-86.5846,"locationName":"Huntsville, AL",
 "provider":"openmeteo","units":"imperial","layout":"current",
 "backgroundStyle":"image","iconTheme":"static"}
```

Changing provider, coordinates, units, or language clears cached data so stale
forecasts never display. If a refresh fails for unchanged settings, the last
forecast stays visible with an error banner and a Retry button. Local weather
station readings from a flow's **Weather Override** node automatically replace
current conditions for widgets within the override radius and refresh open
widgets when updated or expired.

### Weather air quality

The `air-quality` layout displays the AQI and category, a 24-hour trend,
particulates and gases, and pollen where Open-Meteo provides it (Europe). Set
`aqiScale` to `us` (default) or `european`. Air quality is fetched from
Open-Meteo's free air-quality API alongside the forecast (OpenWeatherMap
forecasts do not include air quality, and an air-quality fetch error leaves the
weather forecast intact).

### Rotating message, flow text, and news feed

- `rotating-message`: cycles through lines defined in `lists` (an object of
  string arrays). Built-in time keys (`morning`, `afternoon`, `evening`,
  `anytime`) follow `morningStart` (`3`), `morningEnd` (`12`),
  `afternoonStart` (`12`), and `afternoonEnd` (`17`). Date keys (`YYYY-MM-DD`
  with `.` wildcards like `....-12-25`) match dates, five-field cron keys match
  minutes, and any other key matches an optional display-only `weather` binding
  (such as `weather.home` reporting `rainy`). Options include
  `specialDayUnique` (show only date/cron lines when matched), `interval`
  (seconds), `fade` (ms), `align` (`left`, `center` default, `right`), and
  `size` (`small`, `medium`, `large`, `fit` default). A `content` command with
  a string or array replaces the lines until cleared.
- `flow-text`: displays text, Markdown (external images stripped), or formatted
  JSON pushed via a `content` command. Options: `title`, `placeholder`,
  `columns` (order and subset of table columns for object arrays),
  `columnLabels` (`{"key": "Header"}`), `maxRows` (`0` for all), `align`, and
  `size`.
- `news-feed`: displays RSS/Atom headlines from up to 5 `feeds`
  (`[{"url": "https://example.com/rss", "title": "Local"}]`), fetched and
  cached server-side for 5 minutes. Options: `layout` (`ticker` or `list`),
  `listSize`, `interval`, `reload` (minutes), `maxItems`, `maxAgeHours`,
  `showDescription`, `showSource`, and `showTime`. Supports `content` commands
  `next`, `previous`, and `details`.

### Camera, media, list, and graph widgets

| Package | Binding | Options |
| --- | --- | --- |
| `camera` | Root-level `ha` `camera.` entity or `nvr` camera (`source: "nvr"`, `camera`), display-only | `mode` (`live` MJPEG default or `snapshot`), `interval` (seconds, default `10`), `fit` (`cover` or `contain`), `showName`, `bbox` (Frigate object boxes) |
| `nvr-events` | Root-level `nvr` binding (`camera: "*"` for all cameras) | `labels`, `zones` (comma-separated), `limit` (`1`–`100`, default `10`), `showThumbnails`. Tapping an event plays its clip |
| `media-player` | Root-level `ha` `media_player.`, `control` (media), or `mqtt` (media) binding | `layout` (`card` or `compact`), `showArt`, `showControls`, `showVolume`. Controls follow player capabilities and control policy |
| `todo-list` | Root-level `ha` `todo.` entity | `title` (defaults to list name), `showCompleted`, `allowAdd`, `maxItems` (`0` for all). Checking and adding items require a writable binding and control policy |
| `activity` | `rows`: array of display-only `control`, `mqtt`, or `ha` bindings with `id` | `categories`, `levels` (comma-separated), `limit` (`1`–`50`, default `10`), `showActor`. Live event log entries for bound subjects only (never `security`); see [Event log](events.md) |
| `history-graph` | `series`: array of display-only rows (`id`, `source`, source IDs, optional `deviceField` for MQTT device fields, `name`, `color`) | `hours` (`1`–`168`, default `24`), `style` (`line`, `area`, or `step`), `min`, `max`, `showLegend`, `showCurrent` |

Live Home Assistant cameras open one upstream stream per viewer, while Frigate
NVR cameras share one stream per matching `(camera, height, fps, bbox)`; both
fall back to snapshots during reconnects (see [Frigate NVR](frigate.md)).
Home Assistant-hosted cover art is relayed through Karakuri; external cover art
loads directly in the browser. `history-graph` pulls history from Home
Assistant's recorder for `ha` series; control and MQTT series plot live values
from page load onward (`on`/`off` and `true`/`false` map to `1` and `0`).

### Charts

Package `chart` plots queries from time-series connections and energy tracking;
see [Time-series connections and history](timeseries.md):

```json
{"viz":"timeseries","timeRange":"${range}","refresh":"30s",
 "queries":[{"refId":"A","connectionId":"<uuid>","language":"influxql",
   "text":"SELECT mean(\"value\") FROM \"temperature\" WHERE $timeFilter AND \"room\" = '${room}' GROUP BY time($__interval)",
   "legendFormat":"{{room}}"}],
 "fieldConfig":{"defaults":{"unit":"celsius","decimals":1},"overrides":[]},
 "transformations":[],"options":{"legend":{"displayMode":"table","calcs":["mean","max"]}}}
```

- `viz`: `timeseries`, `trend`, `barchart`, `stat`, `gauge`, `bargauge`,
  `table`, `piechart`, `state-timeline`, `status-history`, `heatmap`,
  `histogram`, `candlestick`, or `xychart`.
- `queries`: 1 to 10 queries with `refId`, `connectionId`, `language`
  (`promql`, `influxql`, `flux`, `sql`, `ha_history`, `ha_statistics`, or
  `energy`), `text`, `ha` (`entities`, `attribute`, `statistic_ids`, `period`,
  `types`), or `energy` (`targets`, `measure`, `period`; see
  [Energy](energy.md#charts)), plus `legendFormat`, `maxDataPoints` (defaults
  to chart pixel width), `minInterval`, `instant`, `format` (`time_series` or
  `table`), and `hide`. As a known limitation, `validate_dashboard` reports an
  error for energy queries, and the chart still works.
- `timeRange`: `from,to` or a `time_range` variable (defaults to last 6 hours).
  `relativeTime` (such as `1h`) overrides the span and `timeShift` (such as
  `1d`) shifts it earlier; zooming overrides `relativeTime` until zoomed out.
  `refresh` accepts a duration (`>= 5s`), `off`, or an `interval` variable.
- `fieldConfig`: units, decimals, min/max, display name, color schemes,
  thresholds, value mappings, no-value display, and overrides by name, regex,
  query, or type.
- `transformations`: organize, rename by regex, filter by name or value,
  reduce, calculate, join by field, merge, series to rows, labels to fields,
  group by, sort by, limit, and convert field type.

Dragging across a time axis updates the bound time-range variable (or zooms
that chart locally), and double-clicking zooms out. Headless renders wait for
all chart queries to finish. Logs, traces, maps, and free canvases are not
included.

### Countdown and Wi-Fi QR

- `countdown`: tracks `events` (`{label, date: "YYYY-MM-DD", time?, yearly?}`)
  with `layout` (`single` or `list` up to `maxItems`), `units` (`days` or
  `auto`), `showPast`, and `todayLabel` (default `"Today"`). Yearly events roll
  forward once their date passes.
- `wifi-qr`: generates a network-join QR code from `ssid`, `password`,
  `security` (`WPA`, `WEP`, or `nopass`), `hidden`, optional `label`,
  `showPassword`, and `colors` (`plain` for black-on-white scanning reliability,
  or `theme`). The password is stored in placement config and readable by all
  dashboard viewers.

### Other bundled widgets

| Package | Common fields |
| --- | --- |
| `analog-clock` | `timezone`, `secondHand` (`tick`), `faceStyle` (`dark`), `accentColor`, `layout` (`classic`), `secondTimezone` |
| `binary-clock` | `timezone`, `format` (`24h` or `12h`), `ledShape` (`circle` or `square`), `activeColor`, `inactiveColor`, `layout` (`bcd-grid`) |
| `fuzzy-clock` | `timezone`, `fuzziness` (`3`), `language` (`en`), `typography` (`serif`), `layout` (`single-sentence`) |
| `stock` | `symbols` (ticker array), `provider` (`yahoo`), `layout` (`single-quote`), `interval` (`1D`) |
| `crypto` | `pair` (`BTC/USD`), `provider` (`coinbase`, `binance`, or `coingecko`; set explicitly in JSON), `layout` (`price-card`), `quoteCurrency` (`USD`) |
| `calendar` | `layout` (`monthly`), `startOfWeek` (`0`), `showTags`. Sources are managed in the widget panel and stored by the calendar plugin, referencing calendar connections (`calendar-ics`, `calendar-caldav`, `calendar-google`) while keeping credentials encrypted on those connections |

## Drafts and deployment

Edits save to the draft immediately and sync across open browser tabs and MCP
clients. An already-deployed dashboard keeps serving its deployed version until
`deploy_dashboard` is called; a never-deployed dashboard serves its draft.
Deploying freezes the layout, widgets, sections, pages, display settings, name,
description, and theme selection, while sharing and slug settings take effect
immediately. Updating a theme or widget package later still updates how
deployed dashboards render.

`restore_dashboard_version` replaces the draft with a stored version (omitting
the version discards draft edits since the active deployment) without deploying
it.

Before deploying, run `validate_dashboard` to check grid geometry, widget
config schemas, and bindings, then run `render_dashboard` with
`diagnostics: true` to inspect a real headless screenshot alongside widget
bounds, overflow flags, and browser console/network errors. `diff_dashboard`
shows pending draft changes against the deployed version.

Validation runs only when requested: `deploy_dashboard` snapshots the draft
as-is without calling `validate_dashboard`. Overlapping widgets and widgets
without config schemas produce warnings during validation. Direct writes over
REST or MCP can save invalid geometry or name a package whose plugin is not
loaded; `validate_dashboard` reports both, and widgets from an unloaded plugin
expose nothing to viewers. Revision checks (`expected_config_revision` and
`expected_display_revision`) prevent concurrent writers from silently
overwriting each other.

## Using a phone

Swipe across the editor toolbar to reach more actions on a phone. Tap a widget to
open its settings.

A dashboard keeps the layout you designed on a phone unless you turn on **Stack
widgets in one column on phones** under **Layout** in its settings, then deploy.
On screens up to 600 pixels wide, widgets then take the full width and scroll in
one column, row by row from left to right. Sections still fold, and pages and
visibility conditions still apply. Widgets keep their height in rows, up to the
height of the screen. Turn the phone sideways to see the designed layout.

Renders, embeds, and Home Assistant pins always use the designed layout. A wall
panel 600 pixels wide or less also stacks, so leave the setting off for its
dashboard.
