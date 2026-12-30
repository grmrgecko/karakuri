# The state script

An MQTT device combines one or more subscribed topics with a JavaScript state
script. Karakuri runs the script once for each incoming message and merges the
returned object into the device's state. If you use Zigbee2MQTT, Karakuri can
generate the state script for you; see
[Zigbee2MQTT devices](#zigbee2mqtt-devices). ESPHome nodes and Frigate camera
switches do not require scripts; see the [ESPHome](esphome.md) and
[Frigate NVR](frigate.md) guides.

## What it receives

| Variable | Value |
| --- | --- |
| `topic` | Exact topic the message arrived on (after wildcard matching). |
| `payload` | Message body as a UTF-8 string (or base64 if `meta.binary` is `true`). |
| `meta.binary` | `true` when the raw payload was not valid UTF-8 text. |
| `meta.state` | The device's current stored state object, useful for deltas or running totals. |
| `meta.retained` | `true` if the broker delivered this message from its retained store on subscribe; `false` for live publishes. |

`binary`, `state`, and `retained` are also available as top-level variables
without the `meta.` prefix.

## What it returns

Return an object containing only the keys carried by this message. Any keys you
omit keep their previous values. This partial-merge behavior lets a device
report brightness in one message and color in another without wiping out
earlier attributes.

```javascript
const d = JSON.parse(payload);
return d;
```

Return `null` or `undefined` to ignore a message. This is useful when watching
a wildcard topic that carries messages unrelated to the device:

```javascript
if (topic.endsWith("/lwt")) return null;
```

Returning anything other than a plain object, `null`, or `undefined` fails the
message and leaves the previous state intact.

## The keys the control reads

Each device has a control kind that determines which state keys dashboard
widgets read. Return those standard keys so every widget renders the device
properly with no extra mapping. The device editor also lists the expected keys
for the chosen kind below the script box.

| Control kind | State keys |
| --- | --- |
| Toggle | `on` |
| Number, Dropdown, Text, Date and time | `value` |
| Buttons | None (stateless actions) |
| Lock | `state`: `locked`, `unlocked`, `locking`, `unlocking`, or `jammed` |
| Light | `on`, `brightness`, `color`, `color_temp`, `effect` |
| Cover | `state`: `open`, `opening`, `closed`, `closing`, `stopped`; `position`, `tilt` |
| Thermostat | `mode`, `target`, `target_low`, `target_high` (when range mode is enabled), `current`, `action`, `fan_mode` |
| Fan | `on`, `percentage`, `preset`, `oscillating`, `direction` |
| Location | `state`: `home`, `not_home`, or a zone name; `latitude`, `longitude`, `accuracy` (meters), `source` |
| Media player | `state`: `off`, `on`, `idle`, `playing`, `paused`, or `buffering`; `volume`, `muted`, `title`, `artist`, `album`, `art` (URL), `position` and `duration` (seconds), `position_at`, `source`, `sources` |

Normalize `brightness`, cover `position`, fan `percentage`, and media player
`volume` to `0`–`100` regardless of the device's native scale (for example,
converting Zigbee's `0`–`254` brightness). `color` uses a hex string like
`#ff8800`, and `color_temp` is in kelvin. For media players, `position_at` is
an RFC 3339 timestamp of when `position` was measured; if omitted, dashboards
estimate progress from when the position or playback state last changed.

```javascript
const d = JSON.parse(payload);
return {
  on: d.state === "ON",
  brightness: Math.round((d.brightness / 254) * 100),
};
```

Any extra keys you return (such as `battery` or `linkquality`) are also stored
and can be displayed on separate dashboard rows.

## A phone over OwnTracks

OwnTracks publishes to `owntracks/<user>/<device>`. Create a Location device on
that topic with this script so region transitions update the zone while GPS
updates move only the coordinates:

```javascript
const m = JSON.parse(payload);
if (m._type === "transition") {
  if (m.event === "leave") return { state: "not_home" };
  const zone = String(m.desc || "");
  return { state: zone.toLowerCase() === "home" ? "home" : zone };
}
if (m._type === "location") {
  return { latitude: m.lat, longitude: m.lon, accuracy: m.acc, source: "gps" };
}
return null;
```

Name your home region `Home` in the OwnTracks app. Other region names are
stored as written; list them in the device's zones to give them display labels.
Leaving any region sets `not_home` even if the phone is still inside a larger
overlapping region, so handle nested regions in a flow if you use them.
Karakuri updates `since` automatically whenever `state` changes and ignores any
`since` field returned by the script.

## Availability

Every MQTT device has an availability status of `online`, `offline`, or
`unknown`, persisted across restarts and reflected in the device list and on
dashboards. Availability is determined by:

- **Broker connection**: while the MQTT connection is down, every device on it
  is `unknown`.
- **Availability topic**: typically the firmware's last-will topic. Online and
  offline payloads default to `online` and `offline` (exact match; a JSON
  object with a matching `state` field also works, as Zigbee2MQTT publishes).
  For Tasmota `LWT`, set `Online` and `Offline`. Unrecognized payloads are
  logged on the device without changing availability. After a broker reconnect,
  a device with an availability topic stays `unknown` until a message arrives
  on that topic (a retained LWT resolves it immediately).
- **Expected reporting interval** (`expect_every_s`, at least 60 seconds): for
  devices without reliable LWT messages. If no message arrives on any
  subscribed topic (including ignored messages) within that interval, the
  device switches to `offline` until the next message. Karakuri checks
  intervals every 15 seconds.
- **Default**: if neither an availability topic nor an interval is configured,
  the device is `online` whenever its broker connection is up. Removing an
  availability topic or interval clears its previous verdict immediately.

Commands to an `offline` device are rejected with the time it went offline,
unless **Send commands while offline** is enabled (useful for sleeping battery
devices that pick up queued commands when they wake). Commands to an `unknown`
device are allowed through. Use the **Device Availability** trigger node to run
a flow when availability changes.

## Zigbee2MQTT devices

Open **Settings > Devices > Add from Zigbee2MQTT** (or call
`discover_zigbee2mqtt_devices` and `add_zigbee2mqtt_devices` over MCP) to read
the retained device list on `<base>/bridge/devices` (default base topic
`zigbee2mqtt`). Discovery is read-only and publishes nothing. It displays each
device's model, power source, inferred control kind, and extra properties,
excluding the coordinator and any unsupported, uninterviewed, disabled, or
already-imported devices. To import Zigbee2MQTT and Home Assistant MQTT
discovery devices automatically, enable auto import on the MQTT connection; see
[Device auto import](device-auto-import.md).

An imported Zigbee2MQTT device is a standard MQTT device. Karakuri picks its
primary control kind from its main capability (light, switch, cover, lock, fan,
or thermostat first; then binary sensors such as contact, occupancy, or leak;
then a button's `action`; then the first non-diagnostic reading). All other
properties (battery, power, energy, link quality) are kept in state under their
original keys. The generated state script converts brightness to `0`–`100`,
mireds to kelvin, and XY color to hex. The generated payload script publishes
to `<base>/<ieee address>/set`, and the availability topic uses
`<base>/<friendly name>/availability`.

Enable availability in Zigbee2MQTT's own settings if you want devices to report
offline; otherwise configure an expected reporting interval on the device.

Karakuri tracks Zigbee2MQTT bridge updates automatically. Renaming a device in
Zigbee2MQTT updates its state and availability topics while keeping your
Karakuri device name, scripts, and custom topics. If a device disappears from
Zigbee2MQTT's bridge list, Karakuri marks it missing and unavailable until it
returns (it is only deleted if auto import is enabled with **Remove after**
configured). Clicking **Regenerate** (or calling `regenerate_mqtt_device`)
rebuilds the device's kind, options, scripts, and topics from Zigbee2MQTT's
current definition, overwriting manual edits. For multi-gang switches, the
first endpoint becomes the primary control and the others appear as extra state
fields; add a second device manually if you need to command the extra endpoints
directly.

## Several topics

Use `topic` to handle devices that split attributes across multiple topics:

```javascript
if (topic.endsWith("/brightness")) return { brightness: Number(payload) };
if (topic.endsWith("/color")) return { color: payload };
if (topic.endsWith("/state")) return JSON.parse(payload);
return null;
```

Subscribe the device to `home/lamp/#` so this single script covers all three.

## Working from the last value

Read `meta.state` (or `state`) when you need to compute a running total or
delta from the previous state:

```javascript
const { state } = meta;
return { total: (state.total || 0) + Number(payload) };
```

## Binary payloads

If an incoming message is not valid UTF-8, `payload` arrives base64-encoded and
`meta.binary` is `true`. Because the JavaScript sandbox does not include `atob`
or `Buffer`, decode base64 in the script when reading raw bytes:

```javascript
function decodeBase64(text) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  const bytes = [];
  let bits = 0;
  let value = 0;
  for (const c of text.replace(/=+$/, "")) {
    value = (value << 6) | alphabet.indexOf(c);
    bits += 6;
    if (bits >= 8) {
      bits -= 8;
      bytes.push((value >> bits) & 0xff);
    }
  }
  return bytes;
}

if (meta.binary) {
  return { level: decodeBase64(payload)[0] };
}
```

## Retained messages

Brokers replay retained messages whenever Karakuri subscribes, which restores
state for devices that only publish on change. For stateless event messages
such as button presses, check `retained` so reconnecting does not replay an old
button press:

```javascript
const d = JSON.parse(payload);
if (retained && d.action) return null;
return d;
```

## Testing it

Click **Test** in the device editor to run the script against an editable JSON
sample:

```json
{
  "topic": "zigbee2mqtt/lamp",
  "payload": "{\"state\":\"ON\",\"brightness\":128}",
  "retained": false
}
```

Set `"retained": true` to test replayed messages, or include a `"state"` object
to populate `meta.state`. Test runs display `console.log` output alongside the
returned object without subscribing to the broker or modifying the live device.
If the script returns `null` or `undefined`, the test output reports
`{ "action": "ignored" }`.

## Error handling

If a script has a syntax error, throws an exception, times out, or returns a
non-object value, the message fails and the device keeps its last valid state.
Karakuri logs the error once (avoiding log spam on repeated identical failures)
and surfaces it to dashboards watching the device.

## Runtime details

- **Sandbox and timeout**: state scripts run in the same JavaScript sandbox as
  the script node, with no network or filesystem access. The default timeout is
  250 ms per message, configurable per device via **State script limit** (50 to
  5000 ms). Raise the limit only for devices publishing large payloads.
- **QoS**: devices subscribe to their state and availability topics at the
  configured **State QoS** (`0`, `1`, or `2`). If the broker grants a lower
  QoS, the device editor displays the granted level.
- **Always listening**: devices subscribe as soon as they are saved, whether or
  not any dashboard is open.
- **State persistence**: Karakuri flushes merged device state to disk at most
  every five seconds and reloads it on startup. Restored values are marked
  stale until the device publishes again (REST and MCP include `stale` and
  `reported_at`, `mqtt-device-get` adds `meta.stale` and `meta.reported_at`,
  and dashboards label the value as last known). Restoring on startup does not
  fire `mqtt-device-changed`, and `meta.state` starts with the restored state.
  Changing a device's control kind clears its stored state.
