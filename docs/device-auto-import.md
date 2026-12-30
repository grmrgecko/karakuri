# Device auto import

Enabling auto import on a connection adds every device the connection reports
as a Karakuri device (including devices added later) and can automatically
remove devices that stop reporting. Auto import is available on MQTT, ESPHome,
Frigate NVR, Home Assistant, and openHAB connections. When auto import is off,
you can still pick devices manually using the **Add from** buttons under
**Settings > Devices**.

## Turning it on

Edit a supported connection under **Settings > Connections** and enable **Auto
import devices**. Saving reconnects the connection and immediately imports
every matching device it reports.

| Field | Connection kinds | Description |
| --- | --- | --- |
| Auto import devices | All | Automatically add every device the connection reports. |
| Remove after | All | Remove an auto-imported device if its source has not reported it for this duration (such as `12h` or `7d`, minimum `1h`). Leave empty to never remove devices automatically. |
| Discovery prefix | MQTT | Topic prefix used for Home Assistant MQTT discovery (default `homeassistant`). |
| Zigbee2MQTT base topic | MQTT | Base topic of the Zigbee2MQTT instance to import from (default `zigbee2mqtt`; set to `off` to disable Zigbee2MQTT import). |
| Only areas, Only domains | Home Assistant | Comma-separated area IDs, area names, or floors, and entity domains such as `light, switch`. |
| Only locations, Only item types | openHAB | Comma-separated location item names, labels, or floors, and item types (`Number` matches dimensioned numbers too). |

An empty filter matches everything, and an entity must match every filter you
configure. Because a typical Home Assistant instance exposes hundreds of
diagnostic entities, set at least one area or domain filter there.

Opening the connection's edit dialog shows auto-import status since server
startup: total imported count, skipped devices with reasons, and the last
import and removal timestamps. Over MCP, `get_auto_import_status` returns the
same information.

## What each connection imports

| Connection | Devices imported |
| --- | --- |
| MQTT | Devices announcing themselves via Home Assistant MQTT discovery under the configured prefix, plus Zigbee2MQTT devices that have completed their interview. |
| ESPHome | Every supported entity on the node. Entities added after a reflash are imported when the node reconnects. |
| Frigate NVR | Every camera's switches (`detect`, `record`, `snapshots`, `motion`). New cameras appear on the next stats poll. |
| Home Assistant | Every entity matching the configured filters, including newly added ones. |
| openHAB | Every item matching the configured filters, including newly added ones. |

Auto-imported devices behave identically to manually added devices on
dashboards and in flows, and carry an **auto** badge in the device list. Edits
to an auto-imported device's name, kind, or scripts are preserved; subsequent
discovery updates only adjust its topics and availability topic.

## Home Assistant MQTT discovery

Tasmota, Shelly, ESPHome (in MQTT mode), Zigbee2MQTT, and other firmwares
announce themselves with retained configs on
`<prefix>/<component>/<object_id>/config`,
`<prefix>/<component>/<node_id>/<object_id>/config`, or device-based configs on
`<prefix>/device/<object_id>/config`. Home Assistant does not need to be
running. Karakuri parses abbreviated keys, the `~` base topic, and
multi-component device configs, and generates the device's state and payload
scripts automatically.

| Component | Device kind |
| --- | --- |
| `switch` | Toggle |
| `binary_sensor` | Toggle (read-only, labeled by device class such as Open/Closed for `door` or Detected/Clear for `motion`) |
| `sensor` | Number (with unit) when a unit or state class is present; otherwise Text |
| `light` | Light (default and JSON schemas, with brightness, color, color temperature, and effects) |
| `cover` | Cover (position and tilt) |
| `lock` | Lock |
| `fan` | Fan (speed, presets, oscillation, and direction) |
| `climate` | Thermostat (modes, target or range, current temperature, action, and fan modes) |
| `number` | Number (bounds, step, and unit) |
| `select` | Dropdown |
| `button` | Buttons (single button) |
| `text` | Text |

Jinja value and command templates are translated to JavaScript for the
generated scripts. Translation supports `value` and `value_json` paths,
arithmetic, comparisons, boolean logic (`and`, `or`, `not`), inline `if`/`else`,
`is` tests (`defined`, `none`, `number`, `string`), string/dict methods
(`.lower()`, `.upper()`, `.strip()`, `.split()`, `.replace()`, `.get()`), and
filters (`float`, `int`, `round`, `default`/`d`, `lower`, `upper`, `string`,
`trim`, `abs`, `length`/`count`, `bool`, `tojson`/`to_json`, `from_json`).
Configs using `{% %}` statement blocks or unsupported expressions are skipped
and reported in the auto-import status, as are unsupported components such as
device triggers, cameras, and alarm panels.

Publishing an empty payload to a discovery topic marks its device missing.
While a Zigbee2MQTT base topic is configured, Zigbee2MQTT devices are imported
from its bridge list so they are not duplicated by Zigbee2MQTT's own Home
Assistant discovery messages.

To import MQTT discovery devices manually without auto import, use **Settings >
Devices > Add from MQTT discovery** (or `discover_mqtt_discovery_devices` and
`add_mqtt_discovery_devices` over MCP).

## Automatic removal

When **Remove after** is set, Karakuri deletes an auto-imported device (along
with its stored state) once its source has not reported it for that duration.
Each removal is logged in the event log with the last-reported timestamp.
Manually added devices are never removed automatically.

What counts as a report:

- **MQTT**: a live (non-retained) discovery config, state message, or `online`
  availability message. Retained messages replayed by the broker on reconnect do
  not count.
- **ESPHome, Frigate, Home Assistant, openHAB**: the entity appearing in the
  connection's active list while connected.

If an MQTT broker, Frigate, Home Assistant, or openHAB server goes unreachable,
the removal timer pauses and resets when the connection comes back online. For
ESPHome, the connection talks directly to the node itself, so unreachable time
counts toward removal.

A device removed for inactivity returns on its next live report (retained
discovery messages replayed on reconnect will not recreate it).

## Deleting an imported device

If you delete an auto-imported device while auto import is still active on its
connection, it will be re-created the next time its source reports it (the
delete confirmation warns about this). To exclude a device permanently, narrow
the connection's filters or turn off auto import. Turning off auto import keeps
all previously imported devices as ordinary devices.

## Notes

- Deleting a connection keeps its imported devices, matching manual picker
  behavior.
- To auto-import from multiple Zigbee2MQTT instances on the same broker, create
  one MQTT connection per Zigbee2MQTT base topic.
- Karakuri does not publish a Home Assistant birth message and never deletes
  retained discovery configs from the broker.
- New ESPHome nodes are not discovered automatically by auto import; add a
  connection and encryption key for each node.
