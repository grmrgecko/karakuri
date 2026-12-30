# What a dashboard exposes

Dashboard viewers (housemates, wall tablets, or visitors using a public link) do
not need broad permissions like `api:connections:read` (which would expose
every Home Assistant entity, MQTT device, and control on the server). Instead,
a dashboard's layout controls what its viewers can read and operate.

Placing a widget bound to `light.lamps` lets that dashboard's viewers read
`light.lamps` and nothing else on that connection. If a dashboard has no
widgets bound to a connection, viewers cannot read anything on it.

Which version of the layout sets those boundaries depends on deployment:

- **Deployed dashboards**: viewers receive bindings from the deployed version.
  Draft edits expose nothing until deployed.
- **Editors**: users with `edit` access also receive the draft's bindings while
  editing.
- **Never-deployed dashboards**: viewers see the draft. If an undeployed
  dashboard is public, saving draft edits immediately changes what the public
  can access, so deploy a public dashboard before making structural edits.
- **Corrupted deployed versions**: if a deployed version fails to load, viewers
  receive an error and never fall back to the draft.

## Viewer capabilities

| Viewer | Read bound items | Operate bound items | Access unbound items |
| --- | --- | --- | --- |
| Anonymous visitor | Only if the dashboard is public | Only if **Public control** is enabled | No |
| Signed-in user viewing via public link only | Yes | Only if **Public control** is enabled | No |
| Read share (**View only** in the share dialog) | Yes | Only if **Public control** is enabled | No |
| View, edit, or admin share, or owner | Yes | Yes | No |
| Headless render (including with a render key) | Yes | No | No |
| Home Assistant pin | When the pinning user can view it | Only when the pin allows operation and the pinning user can operate it | No |
| User with direct subsystem permission | Yes | Yes | Yes (via that permission) |

**Public control** is off by default next to **Public dashboard** in dashboard
settings. Making a dashboard public allows viewing only; enable **Public
control** only when anyone with the URL should be able to flip switches and
press buttons.

Sharing with a user or group at `view` or higher allows them to operate
controls, with actions attributed to their account in the event log. Use a
`read` share for guests or shared-room displays that should be view-only.
Signing in to Karakuri does not by itself grant access to private dashboards.

Viewers who cannot operate see read-only displays instead of interactive
switches, sliders, and buttons. The server also enforces this policy on every
command request, so modified client requests are rejected.

### Share levels

Share levels are `read`, `view`, `edit`, and `admin`, where each level includes
those below it. Creating a share without specifying a level defaults to `view`.

| Action | Required access |
| --- | --- |
| View the dashboard | `read` or `view` share, public dashboard, or ownership |
| Edit layout and place widgets | `edit` |
| Deploy a version | `edit` plus the `api:dashboards:deploy` role permission |
| Restore a version into the draft | `edit` plus `api:dashboards:deploy` in the web interface and over REST; `edit` alone via the MCP `restore_dashboard_version` tool |
| Manage sharing or delete | `admin` |
| Create a dashboard inside a group | `edit` on the group |
| Move a dashboard to another group | `admin` on the dashboard and `edit` on the target group |
| Reorder dashboards within a group | `edit` on each dashboard |

Dashboards inherit shares from their group, and a group's owner has `admin` on
every dashboard in that group. Moving a dashboard into a different group
therefore updates who can access it.

The `api:dashboards:write` permission allows creating your own dashboards, while
`api:dashboards:manage` (included in Admin's `api:*`) grants access to all
dashboards (`api:dashboard-groups:manage` does the same for groups). Private
dashboards are omitted from listings for unauthorized users and return 404 by
URL.

Viewers who are neither the owner nor holders of `api:dashboards:read` see only
the owner's ID and username, never their email address or preferences.

## What each binding lets viewers read and operate

A binding is any data source referenced by a widget row, tile, condition, or
status cue. Because viewers reach connections through dashboard bindings,
deploying a dashboard requires access to every connection used by its entities,
devices, cameras, conditions, variables, and charts. Saving a chart query or
time-series variable query likewise requires access to that connection.

| Source | Viewers can read | Viewers can operate (when allowed by control policy) |
| --- | --- | --- |
| `ha` | Bound entity state, plus history, to-do items, camera snapshots/streams, and media player cover art where widgets show them | Services in the entity's own domain targeting that entity only |
| `control` | Bound control value | Setting the bound control |
| `mqtt` | Bound device name, controls, buttons, and current state | Commands to the bound device |
| `flow-trigger` | Nothing | Firing the bound trigger names individually |
| `nvr` | Bound camera images, stream, and events (or all cameras on the connection if `camera: "*"`) | Nothing |

Important boundaries:

- **Filtered lists**: API requests for entities, controls, or devices through a
  dashboard return only the items bound by that dashboard, never the rest of
  the server's inventory.
- **Entity-scoped Home Assistant calls**: a dashboard bound to `light.lamps`
  can call `light.turn_on` on `light.lamps`, but cannot invoke services without
  a target, services targeting an area, device, floor, or label, or services in
  other domains. Script bindings allow only `script.turn_on`, `script.turn_off`,
  and `script.toggle` on the bound script.
- **Private MQTT device configuration**: viewers never see a device's state or
  payload scripts, broker connection, or MQTT topics.
- **Server-side credentials**: Karakuri fetches camera streams, snapshots, and
  Home Assistant-hosted cover art using the connection's token on the server
  and relays the media to viewers. Externally hosted cover art URLs load
  directly from the viewer's browser.
- **Camera streams**: each browser viewing a live Home Assistant camera opens
  its own upstream stream. Frigate NVR cameras share one upstream stream across
  viewers with matching parameters; see [Frigate NVR](frigate.md).
- **Flow-trigger deployments**: deploying a dashboard with a `flow-trigger`
  binding requires `edit` access to that flow (inaccessible flows report as
  missing during deploy). Previously deployed dashboard versions keep working.
- **No raw MQTT access**: subscribing to or publishing raw MQTT topics always
  requires connection permissions; bind an MQTT device instead.

The **Activity** widget reads event log entries only for its bound subjects and
never returns `security` entries; see [Event log](events.md).

### Display only

Enabling **Display only** (`displayOnly: true`) on a binding blocks all write
commands regardless of sharing or public control settings. Mark any binding
that viewers should only observe as display-only.

### Conditions, status cues, and states

Visibility conditions and status cues grant read-only access to the sources
they inspect, matching a display-only binding. For example, hiding a camera
until a garage door opens grants viewers read access to that garage door
sensor.

Time conditions and variable conditions read no external sources and grant no
access. A binding's `states` rules read only that binding itself.

## Variables

A templated binding such as `"entityId": "sensor.${person}_steps"` grants
access to the substituted target for each valid option of that variable (for
example, `sensor.james_steps` and `sensor.sam_steps`). Viewers cannot pass
arbitrary values: URLs naming unlisted values are ignored, and commands naming
unlisted values are rejected.

- **All options are accessible**: viewers can read bindings for every option of
  a variable, regardless of which option is currently selected. Put private
  per-user data on separate dashboards.
- **Dynamic query options**: Home Assistant query variables reflect live
  entities (new `person.*` entities become readable within about 30 seconds).
  Use a tighter pattern or regex if the allowed set should stay bounded.
- **Combination cap**: if a placement's variables expand to more than 256
  combinations, Karakuri grants none of its bindings and `validate_dashboard`
  flags it.
- **Followed helpers**: a variable following an `input_select` or `select`
  entity grants viewers read access to that entity's state.
- **Option visibility and query permissions**: all dashboard viewers can read
  resolved variable options. Previewing an unsaved query requires `edit`
  access, and saving or previewing a new or modified Prometheus, InfluxDB, or
  SQL query variable also requires `api:connections:read`.
- **Time ranges**: time-range variables control time windows only and grant no
  data access.

A **Variable Buttons** widget with `scope: "dashboard"` lets viewers change
that variable's dashboard-wide value subject to the dashboard's control policy
(editors can always change it). With `scope: "screen"`, clicks affect only the
viewer's own browser and require no control permission. See
[Variables](dashboard-authoring.md#variables).

## Charts and feeds

Chart queries run on the server from the saved placement config. Viewers never
submit raw query text, and variable substitutions are restricted to resolved
options.

Anyone who can view the dashboard (including public, shared, and render
viewers) can load its charts. Because query text is stored in placement config,
viewers can inspect it. Use a database account with read-only access to the
relevant tables; PostgreSQL queries also execute inside read-only transactions.

Saving or previewing modified chart queries (in the editor, over MCP, or via
import) requires `api:connections:read`, preventing a dashboard editor from
querying connections they cannot otherwise read. Repositioning, resizing, or
restyling a chart requires only dashboard `edit` access. See
[Time-series connections and history](timeseries.md).

The **News Feed** widget fetches only URLs saved in the placement config (with
valid variable options substituted), preventing viewers from triggering
arbitrary server-side HTTP requests.

## What to keep out of placement config

Every dashboard viewer receives the full JSON config for every placement on the
dashboard, including hidden widgets and widgets on other pages. Never store
secrets in placement config:

- The **Wi-Fi QR** widget stores the Wi-Fi password in placement config, making
  it readable to all viewers (just as scanning the QR code reveals it).
- **Chart** widget query text is visible to all viewers.
- **Calendar** widgets store only references to calendar connections
  (`calendar-ics`, `calendar-caldav`, `calendar-google`) in the calendar plugin;
  API keys and OAuth2 credentials stay encrypted on those connections.

## Plugin widgets

A plugin widget exposes only what its `scope` section declares in
`manifest.yaml`. Widgets with no `scope` (such as clocks or static images)
expose nothing, and widgets belonging to an unloaded plugin expose nothing. See
[Plugins](plugins.md).

Some plugins deliberately use broader scopes: viewing a dashboard with the
**Weather**, **Crypto**, or **Stock** widget lets that viewer request
forecasts, prices, or quotes for other locations or symbols through the
plugin's scoped routes. Viewing a dashboard with the **Calendar** widget grants
read access only to that widget's configured events; managing its sources stays
restricted to dashboard editors.

## Public controls and triggers

Enabling **Allow public** on a control or flow widget trigger makes that object
accessible globally, outside any dashboard. Dashboard settings such as
display-only rows, public control, and renders do not restrict an object marked
**Allow public**. Prefer dashboard sharing for normal access control, and use
**Allow public** only when the underlying control or trigger itself should be
public.

## Live display state and commands

Anyone who can view a dashboard (including headless renders) can read its live
display state over REST (`GET /api/dashboards/{id}/live`) and WebSockets:
hidden placements, active page, alerts, dim override, pushed content, and
dashboard-wide variable values. Alert titles, messages, and pushed content are
visible to all viewers, including anonymous visitors on public dashboards. Over
MCP, `get_dashboard_live` requires dashboard `edit` access.

Sending live commands over REST or MCP requires `edit` access. The **Dashboard
Command** flow node and **Karakuri dashboard** notification endpoints can
target any dashboard; access to those is controlled by flow deployment and
connection write permissions respectively. Commands can hide/show placements,
push content, display alerts, and pick existing variable options, and cannot
widen what data a dashboard exposes.

## Renders

On a phone, swipe across the editor toolbar to find the camera button. Choose the
width and height for the target display. These values set the image size even when
your phone screen is smaller.

A headless render opens the dashboard in Chrome or Chromium without any user
session (not even the owner's). Each render job receives a short-lived,
read-only grant scoped strictly to the deployed layout of that single dashboard
and cannot operate controls (unless a control is globally marked **Allow
public**).

Editors can preview the draft via `render_dashboard`, which uses the same
read-only isolation scoped to the draft layout. Appending `view=draft` to a
regular render URL does not expose the draft.

Anyone with view access to a dashboard can render its deployed layout.
Concurrency is bounded by `render.workers` and `render.max_queue_size` in
`config.yaml`; requests exceeding the queue cap are rejected.

Reading render diagnostics requires `edit` access for drafts and `view` access
for deployed layouts. Diagnostics omit request headers and bodies and strip
credentials, query strings, and fragments from URLs. Dependency inspection and
validation require `edit` access and report references the caller cannot read
as `unchecked`.

### Render keys

Because `<img>` tags, e-ink displays, and photo frames cannot hold login
sessions, render URLs (`/dashboard/{id}/render/...` and scheduled latest-render
URLs) accept a `token` query parameter. On a private dashboard's render page,
you can create **render keys**, which are API keys bound to one dashboard with
no other permissions:

- A render key authorizes direct and scheduled render URLs for its single
  dashboard only. Everywhere else (REST API, viewer pages, plugins, other
  dashboards) it is rejected as unauthenticated.
- It remains valid only while its owner can view the dashboard (via ownership,
  a share, or public visibility). Holding `api:dashboards:manage` alone does not
  satisfy this check, so an admin who only sees a dashboard through manage
  cannot create a render key for it.
- Unsharing the dashboard from the key's owner, deleting the key, or deleting
  the dashboard invalidates every render URL carrying that key.
- Treat any render URL containing a token like a password for that dashboard's
  image.

The render page's **Access keys** table shows each key's prefix, creation time,
and last use. Click **Add key** to mint a named key per device (so revoking one
display leaves others intact), **Use** to insert a key into copied URLs and
embed snippets, or the trash icon to delete it.

Over REST, `GET /api/api_keys?dashboard_id={id}` lists your render keys for a
dashboard and `POST /api/api_keys` with `dashboard_id` creates one (requires
API key write permission and view access to the dashboard).
`GET /api/api_keys/{id}/value` retrieves a render key's value for its owner
when signed in via session cookie (never via another API key).

## Home Assistant pin keys

Pinning a dashboard to a Home Assistant sidebar from its **Share** page issues
a dedicated pin key so the embedded view opens without signing in to Karakuri:

- A pin key opens that dashboard's embedded view, live values, and uploaded
  widget files only. It creates no Karakuri session, cannot access render URLs,
  and is rejected by unrelated API routes.
- It reflects the pinning user's view access (via ownership, share, or public
  visibility; `api:dashboards:manage` does not count).
- It allows operating controls only when the pin has operation enabled and the
  pinning user can operate the dashboard. Actions appear in the event log under
  the pin key and that user.
- Pages opened with a pin key ignore any Karakuri login session in the same
  browser, so framing the pin URL cannot reach the viewer's session.
- All other Karakuri pages (including sign-in and a pinned Flows sidebar entry)
  can be framed only by trusted origins listed in `security.frame_origins` or
  registered automatically by running Home Assistant connections.
- Anyone who can open the pin can copy its URL. Unpinning the dashboard,
  deleting the key under **Settings > API Keys**, or deleting the dashboard
  revokes access.

## Uploaded files

Widget uploads (such as images and videos) are served at
`/widget/{placement}/{upload}/{filename}` only to callers who can view that
placement's dashboard. Public dashboard files load anonymously; private
dashboard files stop loading if the dashboard is unshared or made private.
Files on undeployed placements require `edit` access, and renders can fetch
only their own dashboard's files. Unauthorized requests return 404.

## Revoking access

Unsharing a dashboard, making it private, changing roles, revoking sessions, or
unloading a plugin takes effect on already-open tabs as well as new loads. Most
changes made in the app or via MCP stop unauthorized live updates immediately,
and all changes take effect within about 30 seconds.
