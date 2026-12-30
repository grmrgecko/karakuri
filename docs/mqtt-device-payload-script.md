# The payload script

An MQTT device's payload script translates a control interaction into the MQTT
topic and payload to publish. Karakuri runs the script on the server each time
a dashboard viewer, flow, or API caller commands the device. Defining command
formatting on the device keeps every dashboard row consistent and lets viewers
operate the device without having script-editing permissions.

## What it receives

| Variable | Value |
| --- | --- |
| `field` | Name of the control attribute being set (such as `on`, `brightness`, `position`, or `mode`), matching the keys in the [state script](mqtt-device-state-script.md#the-keys-the-control-reads). |
| `value` | New value, already validated against the device's control kind and bounds. |
| `on` | Boolean direction for two-state attributes; unset for other attributes. |
| `previous` | Previous value stored on the device before this command. |

Single-value kinds send their primary key in `field`: Toggle sends `on`;
Number, Dropdown, and Text send `value`; Lock sends `state`.

## What it returns

Return an object with `topic` and `payload`:

```javascript
return { topic: "home/lamp/set", payload: on ? "ON" : "OFF" };
```

Because the script chooses the topic dynamically, a single device can publish
different attributes to different topics by branching on `field`:

```javascript
if (field === "brightness") {
  return { topic: "home/lamp/brightness/set", payload: String(value) };
}
return { topic: "home/lamp/set", payload: { state: on ? "ON" : "OFF" } };
```

String payloads are published verbatim; all other values (objects, numbers,
booleans, arrays) are serialized as JSON. The second branch above publishes
`{"state":"ON"}`.

`brightness`, cover `position`, fan `percentage`, and media player `volume`
arrive as `0`–`100` percentages. Convert them to whatever range your hardware
expects:

```javascript
if (field === "brightness") {
  return {
    topic: "zigbee2mqtt/lamp/set",
    payload: { brightness: Math.round((Number(value) / 100) * 254) },
  };
}
```

Return `null` or `undefined` (or an object with no `topic`) to skip publishing
without failing the command:

```javascript
// This IR blaster only has a power-on code.
if (!on) return null;
return { topic: "cmnd/obk1F39F2A9/IRSend", payload: "Samsung 0x707 0x99 1" };
```

## QoS and retain

Commands publish using the device's **Command QoS** and **Retain commands**
settings (under **Delivery** in the device editor). Retained commands stay on
the broker so sleeping or rebooting devices receive them when they reconnect
(common for thermostat setpoints).

Override either setting for a single message by returning `qos` (`0`, `1`, or
`2`) or `retain` (`true` or `false`):

```javascript
if (field === "target") return { topic: "hvac/set/target", payload: String(value), retain: true };
return { topic: "hvac/set/" + field, payload: String(value), retain: false };
```

Invalid values for `qos` or `retain` fail the command. To clear a retained
message on the broker, publish an empty string with `retain: true`:

```javascript
return { topic: "hvac/set/target", payload: "", retain: true };
```

## Buttons

A Buttons device defines a list of actions with labels and values. When a user
presses an action, its configured value arrives in `value`. One action renders
as a single button; multiple actions render as a button row (such as Up, Stop,
and Down). For an IR blaster:

| Label | Value |
| --- | --- |
| `On` | `Samsung 0x707 0x99 1` |
| `Off` | `Samsung 0x707 0x98 1` |

```javascript
return { topic: "cmnd/obk1F39F2A9/IRSend", payload: value };
```

Buttons devices keep no state.

## Media players

For a Media player device, `field` is one of the following (only for features
enabled in the device's options):

- `state`: `playing`, `paused`, `idle` (stop), or `on`/`off` (when power
  control is enabled).
- `volume`: `0`–`100`.
- `muted`: boolean.
- `source`: source name.
- `position`: playback position in seconds.
- `command`: `next` or `previous` (one-shot action; never stored in device
  state and should not be returned by the state script).

Example for a Squeezebox-style bridge with per-action topics:

```javascript
const base = "squeeze/kitchen/set/";
if (field === "state") return { topic: base + {playing: "play", paused: "pause", idle: "stop"}[value], payload: "" };
return { topic: base + field, payload: String(value) };
```

## Testing it

Click **Test** in the device editor to run the script against an editable JSON
input:

```json
{
  "field": "on",
  "value": true,
  "on": true,
  "previous": false
}
```

Test runs show `console.log` output and the topic/payload that would be
published without sending anything to the broker. If the script skips sending,
the test reports `{ "action": "none" }`.

## Error handling

If a script fails to compile, throws an error, times out, or returns a value
that is not a valid `{topic, payload}` object (other than `null`/`undefined`;
see [What it returns](#what-it-returns)), the command fails with the script's
error and nothing is published.

## Runtime details

- **Sandbox and timeout**: payload scripts run in the same JavaScript sandbox
  as the script node, with no network or filesystem access. The default timeout
  is 2000 ms, configurable per device via **Payload script limit** (100 to
  10000 ms). The caller waits until the script completes.
- **Read-only devices**: leave the payload script empty for devices that only
  report telemetry. Dashboards display them as read-only values, and the server
  rejects commands sent to them.
