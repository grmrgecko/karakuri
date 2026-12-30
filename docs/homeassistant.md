# Home Assistant

A Home Assistant connection reads entity states, calls services, and streams
live state changes over the Home Assistant WebSocket API. Karakuri also syncs
areas, floors, devices, and labels so flows can target entire rooms, and you
can import Home Assistant entities as Karakuri devices.

## Connecting

Add a connection of kind **Home Assistant** under **Settings > Connections**:

| Field | Description |
| --- | --- |
| Base URL | Root URL of your Home Assistant instance, such as `http://homeassistant.local:8123`. |
| Access token | A long-lived access token created from your Home Assistant profile page. |

Whenever Karakuri connects or reconnects, it loads the registries described
below before processing missed state changes, so area and label triggers match
correctly right away.

## Pin a Karakuri dashboard

To pin a dashboard to the Home Assistant sidebar, use a Home Assistant
connection whose access token belongs to a Home Assistant administrator. First,
set `server.base_url` in Karakuri's `config.yaml` to the URL your browser uses
to reach Karakuri (including scheme and non-default port) and restart the
server:

```yaml
server:
  base_url: https://karakuri.example.com
```

Then pin the dashboard:

1. Deploy the dashboard in Karakuri and open its **Share** page.
2. Under **Home Assistant sidebar**, choose the Home Assistant connection. You
   need admin access to both the connection and the dashboard, and the dashboard
   must be yours or shared with you. Enter a sidebar title and choose or type a
   Material Design icon such as `mdi:home`. Optionally restrict visibility to
   Home Assistant administrators.
3. Leave **Let people operate controls from Home Assistant** off for a read-only
   panel, or turn it on to allow operating switches and buttons (available only
   if you have permission to operate the dashboard yourself).
4. Click **Pin to Home Assistant**. The entry appears in the Home Assistant
   sidebar. Use **Update pin** to edit settings or **Unpin** to remove it.
   Unpin a dashboard before deleting it in Karakuri.

A pinned dashboard opens without signing in to Karakuri. It shows whatever your
account can see on that dashboard, and any control actions run under your
identity and appear in the event log under the pin's key. If you lose access to
the dashboard, the pin stops loading; if you lose operate access, the pin
becomes read-only.

Each pin generates its own key, visible under **Settings > API Keys** as a Home
Assistant pin. Anyone who can open the pin can copy its URL and load the
dashboard outside Home Assistant, so restrict visibility to administrators if
needed. Unpinning the dashboard or deleting the key revokes the URL. If another
administrator updates your pin, it is reissued under their key.

Uploaded images and videos on a pinned dashboard load only when Karakuri is
served over HTTPS. If Home Assistant runs over HTTPS, Karakuri must use HTTPS as
well because browsers block HTTP iframes inside HTTPS pages.

### Sign-in embed address

The **Share** page also provides a **Sign-in embed address** if you want to
embed a dashboard manually in Home Assistant. Because this URL has no embedded
key, each viewer signs in to Karakuri inside the frame and sees what their own
account permits. Home Assistant's origin must be trusted to frame Karakuri; see
[Pages inside Home Assistant](#pages-inside-home-assistant).

Older pins created before pin keys existed use this sign-in embed URL and keep
working while Home Assistant's origin is trusted. Click **Update pin** to
upgrade one to a pin key.

## Show Karakuri Flows in the sidebar

A Home Assistant connection can add a **Karakuri Flows** entry to the Home
Assistant sidebar so you can open Karakuri's flow list inside Home Assistant.
Configure `server.base_url` as shown under
[Pin a Karakuri dashboard](#pin-a-karakuri-dashboard) and use an administrator
access token.

1. Open **Settings > Connections** and edit the Home Assistant connection (admin
   access required).
2. Under **Home Assistant sidebar**, enter a title and icon. The default icon is
   `mdi:transit-detour`, or `karakuri:kuri` (Karakuri's mascot) when Karakuri
   Assist is installed. Any Material Design icon works. **Visible only to Home
   Assistant administrators** is enabled by default.
3. Click **Pin Flows to Home Assistant**. Use **Update sidebar entry** to change
   it or **Unpin** to remove it.

This sidebar entry carries no key. The first time someone opens it, they sign in
to Karakuri inside the frame, and browsers keep that session separate from a
standalone Karakuri tab.

By default, Home Assistant places the entry alongside other dashboards above
**Settings** and opens it embedded. If you install and set up the
[Karakuri Assist](https://github.com/grmrgecko/karakuri-assist) integration, two
extra options appear (both enabled by default for new pins):

- **Show below Settings**: places the entry directly below **Settings**.
- **Open in a new tab**: opens Karakuri in a separate browser tab instead of
  embedding it.

Reload Home Assistant in your browser after installing or updating Karakuri
Assist.

### With Custom Sidebar

If you use the **Custom Sidebar** frontend plugin, Karakuri Assist defers to it,
so **Show below Settings** and **Open in a new tab** have no effect. Instead,
position the pinned `/karakuri-flows` entry in Custom Sidebar's `order` list, or
add a custom shortcut that opens Karakuri's flow list in a new tab. See the
plugin's
[Installation](https://elchininet.github.io/custom-sidebar/installation) and
[Configuration file](https://elchininet.github.io/custom-sidebar/configuration/configuration-file)
guides for your Home Assistant version.

Add these entries to your `order` list. If `/config` is already present, place
`Karakuri Flows` directly after it; if your list uses numeric `order` values,
assign the next position and shift following entries accordingly. Replace the
example URL with your Karakuri address:

```yaml
order:
  - item: /config
    match: href
    exact: true
    bottom: true
  - item: Karakuri Flows
    new_item: true
    bottom: true
    icon: mdi:source-branch
    href: https://karakuri.example.com/flows
    target: "_blank"
```

Reload Home Assistant in your browser after saving.

## Pages inside Home Assistant

Karakuri allows framing only from trusted origins. Any running Home Assistant
connection automatically trusts:

- the origin of its configured Base URL, and
- the origins of the **External URL** and **Internal URL** configured under Home
  Assistant's **Settings > System > Network**.

The connection's edit dialog lists the currently trusted origins under **Home
Assistant sidebar**. If your browser accesses Home Assistant through another
address (such as a reverse proxy or remote access domain), add it to
`security.frame_origins` in `config.yaml` and restart Karakuri:

```yaml
security:
  frame_origins:
    - https://ha.example.com
    - https://remote.example.com
```

Each entry is a scheme and host (with an optional port) and no path. Use a
hostname if Home Assistant runs on IPv6. Because a trusted origin can frame any
Karakuri page including sign-in, only add addresses you control. Pinned
dashboards carry their own key and do not require an entry here.

If Home Assistant uses HTTPS, Karakuri must also use HTTPS; both sidebar forms
warn when a mixed-content mismatch is detected.

## Areas, floors, devices, and labels

Karakuri mirrors Home Assistant's floors, areas, devices, entities, and labels.
Registry edits made in Home Assistant (such as adding a device or moving an
entity to another area) arrive in Karakuri about two seconds after Home
Assistant finishes updating. Karakuri reads these registries without modifying
them; manage areas, devices, and labels in Home Assistant.

| Registry lookup | How Karakuri resolves it |
| --- | --- |
| Area | The entity's own area, or its parent device's area if unset. |
| Floor | The floor assigned to that area. |
| Labels | Both the entity's labels and its device's labels. Targeting a label also matches every entity in an area carrying that label. |
| Display name | The entity's `friendly_name`. |

Disabled entities and devices are excluded. Hidden entities are loaded but kept
out of pickers unless you toggle **Show hidden**.

Home Assistant versions older than 2024.4 do not expose floors or labels. If a
registry cannot be read, Karakuri leaves it empty and loads the remaining ones.
Both `GET /api/connections/{id}/ha/registry` and the MCP tool `get_ha_registry`
report each registry as `loaded` or include the error explaining why it is empty.

## Pickers

Entity pickers in flow nodes and dashboard widgets group entities by floor and
area and display each entity's parent device. Searching matches entity IDs,
friendly names, device names, areas, floors, and labels. Entities without an
area appear at the end. Dashboard widget pickers include a **Show hidden**
switch.

Area, floor, device, and label fields autocomplete from the registries and store
comma-separated registry IDs, displaying their friendly names underneath. Areas
created in the Home Assistant UI have opaque IDs such as
`761b686f283b4b77b5dfdf1bf9e4b394` instead of `kitchen`, so select them from the
picker or look them up with `get_ha_registry`. In **HA Call Service**, these
target fields also accept `{{ }}` expressions; **HA State** and **HA Get State**
take literal comma-separated IDs.

Over MCP:

- `get_ha_registry` lists floors, areas, devices, and labels with their IDs.
- `get_ha_states` includes each entity's `area`, `floor`, `device`, and
  `labels`, and filters by `area`, `floor`, `device`, or `label` (matching
  either ID or name).
- `list_ha_services` lists available services and their schemas, and
  `call_ha_service` invokes a service directly.

## Entities as devices

Open **Settings > Devices > Add from Home Assistant** (or call
`discover_entities` and `add_entities` over MCP) to browse entities grouped by
floor and area along with the Karakuri device kind each becomes. Nothing is
checked by default. Object IDs use the Home Assistant entity ID, and device
names default to the entity's friendly name. To import matching entities
automatically (including ones added later), enable auto import on the connection
with an area or domain filter; see [Device auto import](device-auto-import.md).

Dashboards use the same domain mapping, so an imported device and a direct
Home Assistant card row render the same controls and values:

| Domain | Device kind |
| --- | --- |
| `light` | Light (brightness, color, color temperature, and effects as supported) |
| `switch`, `input_boolean`, `siren`, `humidifier` | Toggle |
| `fan` | Fan |
| `cover` | Cover |
| `climate`, `water_heater` | Thermostat |
| `lock` | Lock |
| `media_player` | Media player (features from `supported_features`) |
| `number`, `input_number` | Number |
| `select`, `input_select` | Dropdown |
| `text`, `input_text` | Text |
| `scene`, `script`, `automation`, `button`, `input_button` | Buttons (single press) |
| `person`, `device_tracker` | Location (read-only) |
| All other domains | Text (read-only) |

Imported Home Assistant devices behave like any other Karakuri device across
dashboard widgets, visibility conditions, history forwarding, the event log, and
the Device Value, Command Device, Device Changed, and Device Availability nodes.
Karakuri validates commands against the device kind and supported features before
calling the matching Home Assistant service (such as `light.turn_on` with
`brightness_pct` or `media_player.media_pause`). The device's stored state
updates only when Home Assistant reports the new state back. A device shows as
offline while its entity state is `unavailable` or `unknown`.

If you rename an entity ID in Home Assistant, its Karakuri device follows the
new ID automatically. If the entity disappears, the device is marked missing
until it returns. Karakuri reads supported features when the device is first
added; if an entity later gains or loses capabilities, edit the device's options
or remove and re-add it.

## Nodes

All Home Assistant nodes appear in the **Home Assistant** folder:

- **HA State** (`ha-state`) triggers when matching entities change state. Target
  individual entities or any combination of areas, floors, devices, and labels,
  optionally filtered by `domain` and `device_class`:

  ```json
  { "connection": "<home assistant>", "floor_id": "downstairs", "domain": "binary_sensor",
    "device_class": "motion", "to": "on" }
  ```

  Registry membership is evaluated on every state change, so a sensor added to a
  downstairs room later starts triggering without redeploying the flow. The
  payload adds `area_id`, `area`, and `device_id`. A target that currently
  matches no entities still arms and logs
  `watching on Downstairs: no matching entities yet`.

  Enable **Emit initial state** (leaving **From** empty) to evaluate the current
  value when the flow arms; **To** still filters and **Held for** starts
  counting once observed. Initial messages set `payload.initial` and
  `meta.initial` to `true` with a `null` previous value. Enable **Ignore changes
  caught up after a reconnect** (`ignore_caught_up`) to skip state changes
  reported during reconnect catch-up.

- **HA Event** (`ha-event`) triggers on Home Assistant event bus events of a
  given event type.

- **HA Call Service** (`ha-call-service`) invokes a Home Assistant service
  against any combination of entities, areas, floors, devices, and labels
  (all supporting `{{ }}` expressions). When no explicit entity is listed and
  registries are loaded, Karakuri verifies that at least one entity of the
  service's domain exists in the target and fails (for example,
  `no light entities in Hallway`) if none match. Domain-independent services
  like `homeassistant.turn_off` skip this domain check. Enable **Confirm
  observed state** to poll an entity until it reaches an expected value or
  exits on the `timeout` port; see
  [Home Assistant targets and observed confirmation](flow-authoring.md#home-assistant-targets-and-observed-confirmation).

- **HA Get State** (`ha-get-state`) reads a single entity, or returns
  `{states: [...], count}` when given an area, floor, device, or label. Each
  entity includes `last_reported` when provided by Home Assistant, which updates
  even when the reading stays identical. To detect stale sensors, wire a
  Schedule to a Watchdog, feed **HA Get State** into the Watchdog's **Report
  value** input, set **Timestamp property** to `payload.last_reported`, and use
  a schedule shorter than **Maximum age**; see
  [Watchdog](flow-authoring.md#watchdog).

- **HA Assist** (`ha-assist`) connects a flow to Home Assistant's Assist
  voice/conversation pipeline when the Karakuri Assist custom integration is
  installed. See [AI nodes](ai.md#the-ai-agent-node) for wiring AI responses
  back to Assist.

Dashboard service calls can only target explicitly bound entities. Karakuri
rejects area, floor, device, and label targets from dashboards because dashboard
permissions are scoped to individual bound entities.
