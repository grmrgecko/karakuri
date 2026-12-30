# openHAB

An openHAB connection syncs items from an openHAB server over its REST API and
event stream. You can import items as Karakuri devices for dashboards and flows,
or use the openHAB flow nodes to trigger on changes, send commands, and read
item states. openHAB 4 and later are supported.

## Connecting

Add a connection of kind **openHAB** under **Settings > Connections**:

| Field | Description |
| --- | --- |
| Base URL | Server root URL, such as `http://openhab.local:8080` (do not include `/rest`). |
| API token | Optional when openHAB allows anonymous API access. If authentication is enabled, generate a token under **API tokens** on your openHAB profile page. |

Clicking **Test** reports the openHAB version, item count, and authentication
status (for example, `openHAB 5.2.3, 18 items, authenticated`), or an error such
as `unauthorized: check the API token` or
`not found: is this an openHAB server?`.

On connect, Karakuri fetches all items and then listens to the event stream for
state changes and item additions, updates, or removals. If the stream goes
silent for 30 seconds, the connection enters an error state and reconnects with
exponential backoff from 1 second up to 30 seconds. After reconnecting, each
item whose state changed during the outage is emitted once with its latest state
and marked `caught_up: true`. Unchanged items are skipped, and the initial
connection after server startup does not count as an outage.

## Locations

Karakuri derives locations from openHAB's semantic model. Each item is placed at
its own location, or else the location of the equipment it is a point of, or
else the nearest location group it belongs to. A location's floor comes from the
floor group containing it. Item pickers group entries by floor and location, with
unassigned items listed last. Servers without semantic tags display a flat list.

Use `GET /api/connections/{id}/openhab/items` or the MCP tool
`list_openhab_items` to list items with their type, state, read-only flag,
location, and floor. `list_openhab_items` can filter by `location` (name or
label, including rooms on a floor), `type`, and text search.
`send_openhab_command` sends a command to an item or group.

## Items as devices

Open **Settings > Devices > Add from openHAB** (or use `discover_entities` and
`add_entities` over MCP) to browse items grouped by floor and location along
with the Karakuri device kind each becomes. Nothing is checked by default, and
device object IDs match the openHAB item names. To import matching items
automatically as they appear, enable auto import on the connection with a
location or item type filter; see [Device auto import](device-auto-import.md).

| Item type | Device kind | Commands sent |
| --- | --- | --- |
| `Switch` | Toggle | `ON`, `OFF` |
| `Contact` | Toggle (labeled Open / Closed, read-only) | None |
| `Dimmer` | Light with brightness | Percentage, `ON`, `OFF` |
| `Color` | Light with brightness and color | `h,s,b` (converted from hex), percentage, `ON`, `OFF` |
| `Rollershutter` | Cover with position | `100 - position`, `UP`, `DOWN`, `STOP` |
| `Number`, `Number:Dimension` | Number (inherits min, max, step, and unit) | Numeric value |
| `String` (with state options) | Dropdown | Option string |
| `String` | Text | Text string |
| `DateTime` | Date and time | RFC 3339 timestamp |
| `Player` | Media player (play, pause, next, previous) | `PLAY`, `PAUSE`, `NEXT`, `PREVIOUS` |
| `Location` | Location (latitude and longitude, read-only) | None |
| `Group` (with a base type) | Matches base type | Sent to the group, which forwards to its members |

Because openHAB treats rollershutter `0` as open while Karakuri covers treat
`100` as open, Karakuri translates positions in both directions. Color items
convert between hue/saturation/brightness and Karakuri's hex color and
brightness fields. Number units such as `°C` carry over automatically; openHAB 4
and later expose the unit even before an item has a state, while older versions
only include it inside the state string.

openHAB itself accepts commands outside an item's state description (such as a
number above its maximum or an unlisted option), but Karakuri validates commands
against the item's min, max, options, and read-only flag before sending.
Read-only items import as sensors and reject commands.

Imported openHAB devices work anywhere other Karakuri devices do. Their stored
value updates only when openHAB reports the new state. Items in `NULL` or
`UNDEF` state leave the device value unset. If an item is removed in openHAB,
its device is marked missing until an item with that name reappears. Because
openHAB treats renaming an item as a deletion and addition, re-add renamed
items.

Groups without a base type, `Image` items, and `Call` items cannot be imported
as devices; trigger on a group's member items instead.

## Nodes

All openHAB nodes appear in the **openHAB** folder, and item fields autocomplete
from the connection's items grouped by location:

- **openHAB Item Changed** (`openhab-item-changed`) triggers when an item's
  state changes. Watch explicit item names, all members of one or more groups
  (at any nesting depth), or all items inside a location. Group and location
  watches can be narrowed by item type (`Number` matches dimensioned numbers as
  well), and any watch can filter by `from` and `to` states. Group and location
  membership is evaluated on each event. The payload is
  `{item, type, label, old, new, location}`, with `caught_up: true` for changes
  observed after a reconnect (enable **Ignore changes caught up after a
  reconnect** to skip those).
- **openHAB Send Command** (`openhab-send-command`) sends a templated command
  string to an item or group. If openHAB rejects the command, the node fails
  with openHAB's error message.
- **openHAB Get Item** (`openhab-get-item`) is a value node that returns
  `{item, state, type, label, location}` from the connection's current item
  cache.
