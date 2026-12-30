# ESPHome

An ESPHome connection communicates with a single ESPHome node over its native
API (the same protocol Home Assistant uses), so the firmware needs no changes
and Home Assistant can stay connected at the same time. You can import the
node's entities as Karakuri devices and call or receive actions in flows.

## Connecting

Add a connection of kind **ESPHome** under **Settings > Connections**:

| Field | Description |
| --- | --- |
| Host | Node hostname or IP address, such as `garage-controller.local`. Click **Find nodes** (or call `discover_esphome_nodes` over MCP) to discover nodes advertising via mDNS on the server's local subnet and fill in host and port. Nodes on other subnets must be entered by address. |
| Port | `6053` by default, unless overridden in the node's `api:` config. |
| Encryption key | Base64 key from `api: encryption: key:` in the node's YAML. Stored encrypted and never shown again. |
| Password | Legacy API password for nodes that predate encryption keys. Leave empty when using an encryption key. |

Clicking **Test** connects once and reports the node name, board, ESPHome
version, MAC address, and entity count, or reports the failure (`connection
refused`, `wrong key`, `the node requires an encryption key`, or `invalid
password`).

The connection stays open continuously, pinging the node every 20 seconds and
marking it disconnected if a ping goes unanswered for 10 seconds. It then
reconnects automatically with exponential backoff from 1 second up to 60
seconds, re-resolving the hostname on the network in case the node's IP address
changed.

## Entities as devices

Open **Settings > Devices > Add from ESPHome** (or use
`discover_esphome_entities` / `add_esphome_entities`, or `discover_entities` /
`add_entities` over MCP) to list a connected node's entities and the device kind
each becomes. All supported entities start checked and default to `<node>
<entity>` (for example, `garage Porch`), which you can rename. To add every
entity automatically on connect, enable auto import on the connection; see
[Device auto import](device-auto-import.md).

| ESPHome entity | Device kind | Accepts commands |
| --- | --- | --- |
| `switch` | Toggle | Yes |
| `binary_sensor` | Toggle (labeled by device class, such as Open/Closed for `door` or Detected/Clear for `motion`) | No |
| `light` | Light (brightness, color, color temperature, and effects as supported) | Yes |
| `cover` | Cover (position and tilt when supported) | Yes |
| `fan` | Fan (speed mapped to a percentage of speed steps, oscillation, direction, and presets) | Yes |
| `lock` | Lock | Yes, unless a code is required |
| `climate` | Thermostat (modes, target or range, current temperature, action, and fan modes) | Yes |
| `number` | Number (inherits min, max, step, and unit) | Yes |
| `select` | Dropdown | Yes |
| `text` | Text | Yes |
| `button` | Buttons (single button) | Yes |
| `sensor` | Number (read-only, inherits unit and precision) | No |
| `text_sensor` | Text (read-only) | No |
| `event` | Text (read-only, last event type) | No |
| `mediaplayer` | Media player (volume, mute, stop, and power as reported) | Yes |

Alarm panels, sirens, valves, update entities, date/time entities, and cameras
appear in discovery lists but cannot be imported as devices yet. Because
ESPHome's native API exposes media player state, volume, and mute without track
metadata, skip, seek, or source controls, those unsupported controls stay
disabled, Karakuri rejects skip commands locally, and announcements report as
`playing`.

Imported ESPHome devices work anywhere other Karakuri devices do: dashboard
widgets, visibility conditions, history forwarding, and the Device Value,
Command Device, Device Changed, and Device Availability nodes. Karakuri
validates commands against the device kind before sending them and updates the
stored value only when the node reports the new state back.

Devices track entities by `object_id`, which persists across firmware reflashes.
If a reflash removes an entity, its device is marked missing and shown as
unavailable until the entity returns.

Devices report online while their node is connected and unknown while
disconnected, triggering both Connection Status and Device Availability nodes.
After a Karakuri restart, devices display their last known values marked stale
until the node reports fresh state.

## Nodes

ESPHome nodes are located in the **ESPHome** folder:

- **ESPHome Action** (`esphome-action`) calls a custom action declared under
  `api: actions:` in the node's YAML (`call_esphome_action` does the same over
  MCP). Pass arguments by name; Karakuri validates them against the declared
  types (`bool`, `int`, `float`, `string`, and lists of each). A field
  containing a single `{{ }}` expression preserves its resolved type, so
  `"times": "{{ payload.count }}"` sends an integer:

  ```json
  { "connection": "<esphome connection>", "action": "beep", "args": { "times": "{{ payload.count }}" } }
  ```

- **ESPHome Node Action** (`esphome-node-action`) triggers when a node calls
  `homeassistant.action` or fires `homeassistant.event`. The payload contains
  `action`, `data`, `is_event`, `connection_id`, and `node`. Set the `action`
  filter to listen for one specific action name.

## Limits

| Limit | Value |
| --- | --- |
| Entities per node | 500 |

Karakuri does not implement ESPHome's Bluetooth proxy, voice assistant, camera
streams, firmware updates, or the ESPHome dashboard and compiler.
