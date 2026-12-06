# Home Assistant

A Home Assistant connection reads entity states, calls services, and follows
state changes over Home Assistant's WebSocket API. Karakuri also reads where
each entity sits, so flows can target rooms, and its entities can be added as
devices.

## Connecting

Add a connection of kind **Home Assistant** under **Connections**:

| Field | Meaning |
| --- | --- |
| Base URL | The instance's root URL, such as `http://homeassistant.local:8123`. |
| Access token | A long-lived access token from the Home Assistant profile page. |

Each time the connection signs in, including after a reconnect, it reads the
registries described below before it reports the state changes it missed, so
area and label triggers place those changes correctly.

## Pin a Karakuri dashboard

Use a Home Assistant connection whose access token belongs to a Home Assistant
administrator. In Karakuri's server configuration, set `server.base_url` to the
address your browser uses for Karakuri, including the scheme and any non-default
port, then restart Karakuri.

```yaml
server:
  base_url: https://karakuri.example.com
```

1. Deploy the dashboard in Karakuri and open its **Share** page.
2. Under **Home Assistant sidebar**, select the connection for that instance.
   You need admin access to both the connection and the dashboard, and the
   dashboard has to be yours or shared with you. Set the sidebar title and
   choose or type a Material Design icon such as `mdi:home`. You can also limit
   sidebar visibility to Home Assistant administrators.
3. Leave **Let people operate controls from Home Assistant** off for a pin that
   only shows readings. Turn it on to let people press switches and buttons
   from the pin. You can turn it on only if you may operate the dashboard
   yourself.
4. Select **Pin to Home Assistant**. The new entry appears in the Home
   Assistant sidebar. Use **Update pin** to change its settings or **Unpin**
   to remove it. Unpin a dashboard before deleting it in Karakuri.

The pin opens the dashboard without signing in to Karakuri. It shows what you
can see on the dashboard, and presses made through it act as you and appear in
the activity log under the pin's key. If you lose access to the dashboard, the
pin stops opening it. If you can no longer operate the dashboard, the pin shows
readings only.

Each pin has its own key, listed under **Settings → API Keys** as a Home
Assistant pin. Anyone who can open the pin can copy its address and open the
dashboard outside Home Assistant, so limit the pin to administrators if that
matters. Unpinning, or deleting the key there, stops the address from working.
When another administrator updates your pin, it is given a new key of theirs.

Uploaded images and videos on a pinned dashboard load only when Karakuri is
served over HTTPS. If Home Assistant uses HTTPS, Karakuri must use HTTPS too,
because browsers refuse to show a plain HTTP page inside an HTTPS one.

### Sign-in embed address

The Share page also offers a sign-in embed address under **Sign-in embed
address**, for a Home Assistant dashboard you set up yourself. It carries no
key, so people sign in to Karakuri inside it and see what their own account
allows. Home Assistant has to be at a trusted address to show it; see
[Pages inside Home Assistant](#pages-inside-home-assistant).

A pin made before pins had keys uses this address and keeps working while Home
Assistant's address is trusted. Select **Update pin** to give it a key.

## Show Karakuri Flows in the sidebar

A Home Assistant connection can add a **Karakuri Flows** entry to the Home
Assistant sidebar that shows Karakuri's flow list inside Home Assistant. Set
`server.base_url` as described under
[Pin a Karakuri dashboard](#pin-a-karakuri-dashboard) first, and use a
connection whose access token belongs to a Home Assistant administrator.

1. Under **Connections**, edit the Home Assistant connection. You need admin
   access to the connection.
2. Under **Home Assistant sidebar**, set the title and icon. The icon starts as
   `mdi:transit-detour`, or as `karakuri:kuri`, Karakuri's mascot,
   when Karakuri Assist is installed. Any Material Design icon works too.
   **Visible only to Home Assistant administrators** is on by default.
3. Select **Pin Flows to Home Assistant**. Use **Update sidebar entry** to change
   it or **Unpin** to remove it.

The entry carries no key. The first time someone opens it, they sign in to
Karakuri inside it, and from then on it works as Karakuri does in its own tab.
Browsers keep that sign-in separate from an ordinary Karakuri tab.

Home Assistant on its own lists the entry with the other dashboards, above
**Settings**, and opens it inside Home Assistant. With the
[Karakuri Assist](https://github.com/grmrgecko/karakuri-assist) integration
installed and set up, the connection's sidebar section adds two options, both
on for a new pin:

- **Show below Settings** moves the entry directly below **Settings**.
- **Open in a new tab** opens Karakuri in its own tab instead of inside Home
  Assistant.

Reload Home Assistant in your browser after installing or updating Karakuri
Assist.

### With Custom Sidebar

If you use **Custom Sidebar**, Karakuri Assist leaves the sidebar to it, and
**Show below Settings** and **Open in a new tab** have no effect. Arrange the pinned `/karakuri-flows` entry
with Custom Sidebar's `order` list, or add a separate shortcut that opens
Karakuri's flow list in a new tab as shown below. Follow the plugin's
installation and configuration guides for your Home Assistant version.
[Installation](https://elchininet.github.io/custom-sidebar/installation) ·
[Configuration file](https://elchininet.github.io/custom-sidebar/configuration/configuration-file)

Add these entries to the plugin's `order` list in the order shown. If Settings
is already in the list, put Karakuri Flows immediately after it. If the existing
entries use numeric `order` values, give Karakuri the next position and adjust
any entries that follow it. Replace the example URL with the address you use
to reach Karakuri.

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

Reload Home Assistant in your browser after saving the sidebar configuration.

## Pages inside Home Assistant

Karakuri lets a page show it in a frame only from a trusted address. A running
Home Assistant connection trusts, without any configuration:

- the origin of its base URL, and
- the origins of the **External URL** and **Internal URL** set under
  Home Assistant's **Settings → System → Network**.

The connection's edit dialog lists the trusted addresses under **Home Assistant
sidebar**. If your browser reaches Home Assistant at another address, such as a
reverse proxy or remote access URL, add it to `security.frame_origins` and
restart Karakuri:

```yaml
security:
  frame_origins:
    - https://ha.example.com
    - https://remote.example.com
```

Each entry is a scheme and host with an optional port, without a path. Use a
hostname for Home Assistant if it runs on IPv6. A trusted address can show
every Karakuri page, including sign-in, so trust only addresses you control.
Dashboard pins do not need a trusted address, because each carries its own key.

If Home Assistant uses HTTPS, Karakuri must use HTTPS too, because browsers
refuse to show a plain HTTP page inside an HTTPS one. Both sidebar forms warn
when that applies.

## Areas, floors, devices, and labels

Karakuri reads Home Assistant's floors, areas, devices, entities, and labels.
A change made in Home Assistant, such as adding a device or moving an entity
to another area, reaches karakuri about two seconds after Home Assistant
finishes it. Karakuri only reads these registries. Manage areas, devices, and labels in
Home Assistant.

| Question | Answer |
| --- | --- |
| Which area is an entity in? | Its own area, or its device's area when it has none |
| Which floor? | Its area's floor |
| Which labels? | Its own and its device's. A label target also reaches every entity in an area that carries the label. |
| What is it called? | Its `friendly_name` |

Karakuri leaves out disabled entities and devices. It keeps hidden entities
but leaves them out of pickers unless asked for.

Home Assistant older than 2024.4 has no floors or labels. When a registry
cannot be read, karakuri leaves it empty and loads the rest. `get_ha_registry`
and `GET /api/connections/{id}/ha/registry` report each registry as `loaded`
or give the reason it is empty.

## Pickers

Entity pickers in flow nodes and in dashboard widget settings group entities
under floor and area headings and show each entity's device. A search matches
the entity ID, its name, its device, its area and floor, and its labels.
Entities in no area come last. The widget picker has a **Show hidden** switch.

Area, floor, device, and label fields complete against the registries and
store comma-separated registry IDs, which read back as names under the field.
Areas created in Home Assistant's interface have opaque IDs such as
`761b686f283b4b77b5dfdf1bf9e4b394` rather than `kitchen`, so pick them or look
them up with `get_ha_registry` instead of typing a name. You can also type a
`{{ }}` expression.

Over MCP, `get_ha_registry` lists floors, areas, devices, and labels with their
IDs. `get_ha_states` adds each entity's `area`, `floor`, `device`, and
`labels`, and filters by `area`, `floor`, `device`, or `label`, by ID or name.

## Entities as devices

**Settings, Devices, Add from Home Assistant** (or `discover_entities` and
`add_entities` with the Home Assistant connection) lists entities by floor and
area with the device kind each becomes. None is ticked by default. Object IDs
are entity IDs, and devices take the entity's friendly name. To add entities
without picking them, including ones added later, turn on auto import on the
connection with an area or domain filter; the Device auto import guide under
**Help** covers it.

The dashboard uses the same mapping to draw a Home Assistant entity, so a
device and a card row bound to the same entity show the same face and value:

| Domain | Device kind |
| --- | --- |
| light | Light, with brightness, colour, colour temperature, and effects as the entity supports |
| switch, input_boolean, siren, humidifier | Toggle |
| fan | Fan |
| cover | Cover |
| climate, water_heater | Thermostat |
| lock | Lock |
| media_player | Media player, with the features `supported_features` reports |
| number, input_number | Number |
| select, input_select | Dropdown |
| text, input_text | Text |
| scene, script, automation, button, input_button | Buttons, one press |
| person, device_tracker | Location, read only |
| anything else | Text reading, read only |

A Home Assistant device works like any device: dashboard rows, conditions,
history forwarding, the event log, and the Device Value, Command Device, Device
Changed, and Device Availability nodes. Karakuri checks a command against the
kind and the entity's features, then sends the matching service call, such as
`light.turn_on` with `brightness_pct` or `media_player.media_pause`. The
device's value changes when Home Assistant reports the new state, never before.
A device is offline while its entity is `unavailable` or `unknown`.

A device follows its entity. When you rename the entity ID in Home Assistant,
the device moves to the new ID. An entity that disappears marks its device
missing until it returns.

Karakuri reads kind options when the device is added. When the entity gains or
loses features in Home Assistant, edit the device's options, or delete the
device and add it again.

## Nodes

Nodes are in the **Home Assistant** folder.

**HA Call Service** targets entities, areas, floors, devices, and labels, in
any combination, and Home Assistant acts on all of them. When the call names no
entity and the registries are loaded, karakuri checks the target first. A call
whose areas, floors, devices, and labels hold no entity of the service's domain
fails with `no light entities in Hallway` instead of reporting success. A
service whose domain has no entities of its own, such as
`homeassistant.turn_off`, is not narrowed by domain.

**HA State** watches entities, or areas, floors, devices, and labels,
optionally narrowed by `domain` and `device_class`:

```json
{ "connection": "<home assistant>", "floor_id": "downstairs", "domain": "binary_sensor",
  "device_class": "motion", "to": "on" }
```

Karakuri matches each change against the registries as they are at that
moment. A sensor added to a downstairs room next month fires the trigger from
its first change, with no redeploy. The payload adds `area_id`, `area`, and
`device_id`. A target that matches nothing yet still arms and logs
`watching on Downstairs: no matching entities yet`.

Turn on **Emit initial state** to evaluate the current value when the flow
arms. Leave **From** empty. **To** still filters the value, and **Held for**
starts counting when Karakuri observes it. Initial messages have
`payload.initial` and `meta.initial` set to true, with a null previous value.
Reconnects after the initial observation use the normal catch-up behavior.

**HA Get State** reads one entity, or, given an area, floor, device, or label,
every matching entity as `{states: [...], count}`. Each entity includes
`last_reported` when Home Assistant provides it. The timestamp can advance
even if the reading stays constant. To detect a gap in reports, wire a
Schedule to a Watchdog and connect HA Get State to the Watchdog's **Report
value** input. Set **Timestamp property** to `payload.last_reported` and use a
schedule interval shorter than **Maximum age**. See the
[freshness example](flow-authoring.md#watchdog).

Service calls from a dashboard name entities only. Karakuri refuses an area
target from a dashboard, because a dashboard's viewers are granted the entities
it shows, not the rooms they sit in.
