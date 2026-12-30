# Feature specification: Dashboard sharing and rendering

**Feature**: `007-dashboard-access-rendering`
**Created**: 2026-10-04
**Status**: Implemented baseline
**Input**: Share panels without exposing unrelated devices or owner credentials, and
render the same scoped view as images or documents. Let the render page list and
generate API keys that only open one dashboard's render URLs, and put a chosen key
into the copied render, embed, and schedule addresses. Let Home Assistant users
pin live dashboard views and open the Karakuri flow list from its sidebar. A pin
carries its own key, so it opens without signing in to Karakuri or setting a
framing origin, and it may operate the dashboard when its pin allows that. A Home
Assistant connection also pins the Flows page, framed like a dashboard pin, and
Karakuri lets the addresses Home Assistant reports, plus a configured list, frame
its signed-in pages.

## User scenarios and testing

### User story 1: Share a bounded view (Priority: P1)

An owner shares a panel with a housemate or public viewer without granting
whole-subsystem access.

**Why this priority**: Publishing one tile must not expose every device in the house.

**Independent test**: Read bound and unbound entities using a dashboard-scoped
restricted viewer.

**Acceptance scenarios**:

1. **Given** a public deployed dashboard bound to one HA entity, **When** an anonymous
   viewer requests its entity data, **Then** only that bound entity is returned.
2. **Given** a private dashboard outside a user's shares, **When** the user guesses its
   slug or dashboard header, **Then** the layout remains inaccessible and the header
   grants nothing.

### User story 2: Separate reading from control (Priority: P1)

An owner chooses whether anonymous viewers may press controls and marks readings as
display-only.

**Why this priority**: Public visibility must not implicitly grant device operation.

**Independent test**: Exercise the same binding as anonymous, shared signed-in, and
display-only viewers.

**Acceptance scenarios**:

1. **Given** a public dashboard with public_control off and a bound object without
   independent `allow_public` access, **When** an anonymous viewer
   invokes a bound action, **Then** the action is denied.
2. **Given** a signed-in viewer holding a view share or above on a bound control
   without an independent write grant or `allow_public` access, **When** the viewer
   invokes it, **Then** the permitted bound action runs unless the binding is
   display-only.
3. **Given** a signed-in user with public access and no dashboard share, **When**
   `public_control` is off and the user invokes an action through dashboard scope
   without independent authorization,
   **Then** the action is denied.
4. **Given** a private dashboard shared with a housemate at read level, **When** the
   housemate opens it, **Then** it shows its readings, its widgets draw no controls,
   and a bound action invoked through dashboard scope is denied unless
   `public_control` allows it.
5. **Given** a share request naming an unknown access level, **When** it is
   submitted, **Then** it is refused and no share is stored.

### User story 3: Render a panel without operating it (Priority: P2)

A viewer requests a dashboard image or an operator schedules recurring renders at a
stable address.

**Why this priority**: Rendering must use a scoped read credential without adding
control permissions.

**Independent test**: Render a deployed or editor draft view and probe another dashboard
with the job credential.

**Acceptance scenarios**:

1. **Given** a pending render job for one dashboard, **When** the browser loads it,
   **Then** its read-only credential admits only that view and its scoped data.
2. **Given** a recurring render schedule, **When** a new result finishes, **Then** the
   stable result address serves the latest completed output.
3. **Given** a private dashboard, **When** its owner adds a render key named "Hallway
   ESP32" on the render page and copies the render URL with that key in use, **Then** the URL opens the
   render without signing in, and the same key opens no other dashboard's render and
   no API route.
4. **Given** a render key, **When** its owner loses view access to the dashboard or
   deletes the key, **Then** URLs carrying it stop working.

### User story 4: Open Karakuri from Home Assistant (Priority: P2)

A Home Assistant administrator pins a deployed dashboard and the Flows page.

**Independent test**: Pin a deployed dashboard as a Home Assistant Webpage dashboard
with `security.frame_origins` empty, open it from the sidebar in a browser that is
not signed in to Karakuri, then pin Flows from the Home Assistant connection and
open it from the sidebar.

**Acceptance scenarios**:

1. **Given** a deployed dashboard, **When** the dashboard administrator pins it from
   the Share page, **Then** Home Assistant shows a sidebar entry with the chosen
   title, icon, and visibility. Opening it shows the live deployed view without a
   Karakuri sign-in, as readings unless the pin allows operation.
2. **Given** a running Home Assistant connection, **When** its administrator pins
   Flows from the connection's settings, **Then** Home Assistant shows a sidebar
   entry that frames the Karakuri flow list, which asks for a Karakuri sign-in the
   first time and then works as it does in its own tab.
3. **Given** a page whose origin is neither in `security.frame_origins` nor reported
   by a running Home Assistant connection, **When** it frames any Karakuri page other
   than a keyed dashboard view, **Then** the browser refuses to display it.
4. **Given** a managed pin, **When** the dashboard administrator updates or unpins
   it from Karakuri, **Then** Home Assistant updates or hides the same entry, and
   unpinning stops the pinned address from opening the dashboard anywhere.
5. **Given** a disconnected connection or one without Home Assistant administrator
   credentials, **When** the administrator tries to pin, **Then** Karakuri reports
   the failure and leaves the request available to retry.
6. **Given** a pin that allows operation, pinned by a user who may operate the
   dashboard, **When** someone presses a control in the pinned view, **Then**
   Karakuri performs it and the event log names the pin's key and its owner.
7. **Given** a pin, **When** its owner loses view access to the dashboard, **Then**
   the pinned view stops loading; **When** its owner keeps view access but loses
   the right to operate, **Then** the pinned view shows readings only.
8. **Given** a Home Assistant whose external or internal URL is set, **When** its
   connection runs, **Then** Karakuri allows that origin to frame its pages without
   configuration, and stops allowing it when the connection stops.
9. **Given** Home Assistant with Karakuri Assist set up and no Custom Sidebar,
   **When** Flows is pinned with its defaults, **Then** its entry sits directly below
   Settings and selecting it opens Karakuri's flow list in a new browser tab while
   Home Assistant stays where it was; **When** either option is turned off, **Then**
   the entry keeps Home Assistant's position or opens inside Home Assistant.

### Edge cases

- Unknown WebSocket topics fail closed; raw MQTT access is not granted by a device tile.
- A dashboard HA call targeting an area/device/floor/label or omitting the entity target
  is refused.
- Disabled widget plugins grant no capabilities even if stored placements remain.
- An uploaded widget file on a private dashboard is refused to a request without view
  access, and answered as not found.
- Public control and trigger routes remain available independently of display-only
  bindings and render credentials.
- A render key presented to an API route, a viewer page, or another dashboard's render
  URL authenticates nothing.
- A pin key presented to another dashboard, an editing or account route, or a render
  URL authenticates nothing, and it never signs anyone in.
- A pinned view opened in a browser that is also signed in to Karakuri uses the pin
  key alone, so it shows what the pin grants rather than what that person may do.

## Requirements

### Functional requirements

- **FR-001**: The system MUST apply dashboard ownership, user/group shares, public
  visibility, and read/view/edit/admin access on the server. Read shows the dashboard;
  view also operates it. Each level includes the ones below it. Creating a share MUST
  refuse any other level.
- **FR-002**: The system MUST require edit access for layout/deploy operations and admin
  access for sharing/deletion, allowing the explicit management permission.
  A dashboard group's shares and ownership reach the dashboards in it, so moving a
  dashboard into another group MUST require admin access to the dashboard and edit
  access to the target group, and listing a group's shares MUST require edit access
  to the group.
- **FR-003**: The system MUST treat a dashboard header or subscribe-frame dashboard ID
  as a claim, requiring actual view access before deriving grants.
- **FR-004**: The system MUST derive ordinary viewer capabilities from deployed
  registered widget bindings when a deployment exists, otherwise from the undeployed
  draft served to viewers. An editor's draft MUST also grant its authoring-view bindings.
  A binding that references dashboard variables MUST grant what each combination of
  their option values produces, including options a query resolves, as feature 025
  bounds it. A variable that follows an entity MUST grant a read of that entity.
- **FR-005**: The system MUST filter control, HA state, and MQTT device lists to granted
  bindings for callers without subsystem read permissions, also including controls
  marked `allow_public` independently of dashboard bindings.
- **FR-006**: The system MUST permit owners and users with a direct or group dashboard
  share at view level or above to operate writable permitted bindings. Read-share,
  anonymous, and signed-in public-only viewers MUST also require `public_control` for
  operation through dashboard scope. A single-dashboard response MUST report whether
  the caller may operate it, and widgets MUST draw readings instead of controls when
  the caller may not.
- **FR-007**: Dashboard scope MUST grant no writes from display-only bindings and MUST
  restrict flow-trigger actions to the bound trigger name. Independent subsystem grants
  and object-level `allow_public` policy MUST retain their own authorization paths.
- **FR-008**: The system MUST restrict dashboard HA writes to explicit bound entities
  and reject broad targets in both target and service_data. The service MUST be in
  each targeted entity's domain, and a `script` call MUST be `turn_on`, `turn_off`, or
  `toggle`, since every script is also a service of its own.
- **FR-009**: The system MUST keep raw MQTT publish and raw topic subscriptions
  permission-only and deny subscriptions without a matching registered topic gate.
- **FR-010**: The system MUST honor plugin-declared topic/API scope patterns and carry a
  trusted dashboard grant outside client-provided headers.
- **FR-011**: The system MUST keep unknown/unloaded widget grants empty and enforce
  placement/dashboard substitutions in the topic and API patterns of plugin scopes that
  declare them, so a pattern naming `{dashboard}` and `{widget}` grants only that
  placement's own topic or route.
- **FR-012**: The system MUST mint a per-render job credential stored as a digest, valid
  only while pending or processing and scoped to one dashboard with no control
  permission.
- **FR-013**: The system MUST allow deployed renders with view access and explicit draft
  renders with edit access, without allowing ordinary render credentials to request
  drafts.
- **FR-014**: The system MUST bound render workers, queued jobs, execution time, and
  retained files, refusing a full queue.
- **FR-015**: The system MUST render PNG, JPG, PDF, GIF, BMP, or TIFF and support
  cron/timezone schedules serving the latest output at a stable URL. Scheduled outputs
  MUST expire when replaced or after 30 days without replacement.
- **FR-016**: The system MUST settle abandoned jobs and expire their grants; redact
  credentials and URL secrets from diagnostics and omit request headers/bodies.
- **FR-017**: The system MUST serve uploaded widget files only to callers who may view
  the placement's dashboard, resolving the `karakuri_media` cookie or a bearer token,
  and MUST require edit access for a placement the deployed version does not hold. A
  render credential MUST see only its own dashboard's files.
- **FR-018**: Controls marked `allow_public` MUST allow reads/sets, and named widget
  triggers marked `allow_public` MUST allow invocation through their public REST paths
  without a dashboard grant. Dashboard `public_control` and display-only bindings
  MUST NOT revoke this object-level policy.
- **FR-019**: A dashboard render key MUST be an API key naming one dashboard and holding
  no permissions. It MUST authenticate only that dashboard's direct and schedule render
  URLs, and only while its owner may view the dashboard; everywhere else it MUST
  authenticate nothing. Deleting the dashboard MUST delete its render keys.
- **FR-020**: The render page MUST list the caller's render keys for the dashboard in a
  table with each key's name, prefix, creation, and last use; add a key under a name the
  caller gives, such as the device that will carry it, with the API key write
  permission and view access; delete a key; and let the caller use one key, which the
  copied render URL, embed snippet, and schedule URLs carry as `token`. A key's value
  MUST be revealed only to its owner over a signed-in session, and render keys MUST
  also appear in the API key settings list.
- **FR-021**: Deploying a dashboard MUST refuse when its deployer cannot use a
  connection that an entity, device, camera, condition, variable, or chart binding
  reaches, and saving a chart or time-series variable query MUST refuse a connection
  the editor cannot use, as [feature 047](../047-connection-agent-access/spec.md)
  defines. Viewers keep reaching what the deployed layout binds.
- **FR-022**: A refused WebSocket subscription MUST NOT be delivered to that topic's
  widget handlers as a reading. A widget whose live data is refused keeps what it read
  over HTTP, or shows its own error, in the browser and in renders alike.

- **FR-023**: The share page MUST offer a stable, credential-free Home Assistant
  URL for a deployed dashboard. Its embedded view MUST omit app navigation and
  draft layouts, and use existing Karakuri sign-in and dashboard access.
- **FR-024**: A Home Assistant administrator MUST be able to pin and unpin the
  embedded view from Karakuri’s Share page using an existing Home Assistant connection.
  The user MUST be able to choose the sidebar title, MDI icon, administrator-only
  visibility, and whether people may operate controls from the pin, which is off by
  default, and update those choices without creating duplicates.
- **FR-025**: Pin management MUST require dashboard admin, connection admin and
  permission to invoke connections. Karakuri MUST use the connection credentials
  server-side and preserve the dashboard's existing access checks. It MUST leave
  unrelated or manually configured Home Assistant dashboard entries alone.
- **FR-026**: Pinning MUST create a pin key, an API key naming one dashboard and the
  pinning user that holds no permissions, and save it in the pinned address as
  `token`. A pin key MUST open only that dashboard's deployed embedded view, its
  live updates, and its uploaded files, and only while its owner may view the
  dashboard as its owner, through a share, or because it is public; the manage
  permission does not count. It MUST grant control only when the pin allows
  operation and its owner may operate the dashboard, and actions it takes MUST be
  recorded under the key and its owner. Pinning MUST refuse operation for a user who
  may not operate the dashboard and refuse a user who sees the dashboard only
  through manage. Updating a pin MUST keep its key when the same user updates it and
  replace it with one the updating user owns otherwise. Unpinning and deleting the
  dashboard MUST delete the key.
- **FR-027**: An embedded view opened with a pin key MUST ignore any Karakuri session
  in the browser and MUST be allowed in a frame on any page, because the key is its
  only credential. Pinning MUST NOT require any framing configuration.
- **FR-028**: Pin keys MUST appear in the API key settings list marked as Home
  Assistant pins, where deleting one stops its pin. The render page's key list MUST
  omit them, and their values MUST NOT be revealed again.
- **FR-029**: The Share page MUST present Home Assistant pinning and user and group
  sharing as separately titled sections. When pinning is unavailable, it MUST show
  why beside a visibly disabled pin control. The credential-free embed address MUST
  sit inside the Home Assistant section as the sign-in alternative to pinning.
- **FR-030**: Karakuri's pages other than a keyed dashboard view MUST be framed only
  by trusted origins: those listed in `security.frame_origins`, the older
  `security.home_assistant_origin`, and the origins of each running Home Assistant
  connection's address and of the internal and external URLs Home Assistant reports.
  With no trusted origin, every such page MUST refuse framing. A configured origin
  MUST be an HTTP or HTTPS origin with a hostname or IPv4 address and no path,
  wildcard, or second source; an invalid one MUST stop configuration loading. A
  discovered address that is not such an origin MUST be skipped.
- **FR-031**: A Home Assistant connection's administrator MUST be able to pin, update,
  and unpin a Flows sidebar entry from the connection's settings, choosing its title,
  MDI icon, and administrator-only visibility. The entry MUST frame
  `server.base_url` + `/flows`, carry no credential, and use a reserved path and
  marker so updates reuse it and an entry Karakuri did not make is never changed.
  The settings MUST list the trusted frame origins and warn when Home Assistant is
  reached over HTTPS while `server.base_url` is HTTP. A signed-in page shown in a
  frame MUST keep its uploaded files loading over HTTPS without replacing the
  browser's own Karakuri cookie.
- **FR-032**: Karakuri Assist MUST report the sidebar features it provides through a
  `karakuri_assist/info` WebSocket command, and the connection's Flows pin MUST offer
  showing the entry below Settings and opening it in a new tab only when that command
  reports each. Both options MUST default on for a new pin when reported, and each
  choice MUST be saved in the pin's Home Assistant configuration. While Karakuri
  Assist is set up, it MUST show the Flows entry directly below Settings and open it
  in a new tab when the pin says so, without changing Home Assistant's own sidebar rendering, and MUST leave the
  sidebar untouched whenever Custom Sidebar is loaded.
- **FR-033**: The Flows pin's icon MUST default to `mdi:transit-detour`,
  or to `karakuri:kuri` when Karakuri Assist reports `icon_kuri`. Karakuri Assist MUST
  register the `karakuri` icon set, whose `kuri` icon is a single-color 24×24 Kuri in
  the style of Material Design Icons. Saving a `karakuri:` icon MUST be refused when
  Karakuri Assist does not report `icon_kuri`, and dashboard pins keep `mdi:` icons
  only.
- **FR-034**: At phone widths the render form MUST keep size and format fields
  readable and wide tables locally scrollable. The width of the form MUST NOT
  change the requested image dimensions.

### Key entities

- Dashboard share and scope: access level and layout-derived read/write bindings.
- Render job: dashboard/view, output parameters, status, token digest, and resulting
  file.
- Render schedule: cron/timezone, enabled state, and stable latest-result identity.
- Render key: an API key bound to one dashboard with no permissions.
- Pin key: an API key bound to one dashboard with no permissions, owned by the user
  who pinned it, that opens the dashboard's embedded view and may operate it.

## Success criteria

- **SC-001**: All unbound entity/control/device requests in the fixture are denied or
  filtered out for a restricted viewer, except independently public controls.
- **SC-002**: Public binding reads succeed while anonymous and signed-in public-only
  writes fail without `public_control` when the fixture has no independent write grant;
  display-only bindings contribute no write capability.
- **SC-003**: A render credential grants zero control capabilities and cannot read
  another private dashboard, an unauthorized draft, or permission-only APIs. Independently
  public objects remain accessible through their public routes.
- **SC-004**: A full render queue rejects work and a completed/expired job credential no
  longer opens its view.
- **SC-005**: A render key opens its private dashboard's render URL and schedule URL, and
  is refused by another dashboard's render URL and by every `/api` route in the fixture.

- **SC-006**: A deployed dashboard opens from a Home Assistant sidebar pin in a
  browser not signed in to Karakuri, with no framing origin configured. The Flows
  sidebar entry shows the flow list inside Home Assistant once its address is
  trusted, and the same page is refused when framed by an untrusted origin.
- **SC-007**: A pin key reads its dashboard and is refused by another dashboard, by
  `/api/auth/me`, and by its dashboard's render URL. It operates a bound control
  only when its pin allows operation, and an unpinned key opens nothing.

## Assumptions and scope

Ordinary subsystem permissions still grant their full subsystem access. Plugin scope
patterns can intentionally grant a namespace, such as forecasts for other locations.
Public render-result URLs must be treated according to their documented access behavior.
Render scope grants no writes, but it does not disable anonymous routes. Public controls
and public widget triggers can still be operated without using the render grant.
An undeployed public dashboard serves its mutable draft, so draft binding edits change
public scope immediately. There is no published version to isolate those edits.

A deployed version that cannot be found or parsed grants nothing and serves no layout; it
never falls back to draft bindings, which would expose unpublished bindings to ordinary
viewers.

Render sockets are revalidated with every other socket, so a settled job's socket is
closed, and unsharing or plugin unload withdraws existing subscriptions, as feature 001
FR-016 states.

A pinned view loads uploaded widget files through a cookie. Browsers send a cookie
to a page framed by another site only when it is marked Secure, so those files load
in a pin only when Karakuri is served over HTTPS. Anyone who can open a pin can copy
its address, which opens the dashboard outside Home Assistant until it is unpinned.

A trusted frame origin may frame every signed-in Karakuri page, so trusting Home
Assistant's address extends Karakuri's clickjacking boundary to whatever runs at that
address. Home Assistant has no sidebar entry that opens a new tab and keeps its bottom group
for its own items, so placing the Flows entry below Settings or opening it in a new
tab depends on Karakuri Assist's frontend module. That module follows Home
Assistant's sidebar markup, so a Home Assistant release that changes the markup can
return the entry to the dashboard list until the module is updated. The framed Flows page
keeps its own sign-in, which browsers store separately for each framing site.

## References

- [Design plan](plan.md)
- [System architecture](../architecture.md)
- [docs/dashboard-security.md](../../docs/dashboard-security.md)
- [pkg/dashscope/scope.go](../../pkg/dashscope/scope.go)
- [pkg/dashscope/request.go](../../pkg/dashscope/request.go)
- [pkg/mq/gate_test.go](../../pkg/mq/gate_test.go)
- [pkg/render/render.go](../../pkg/render/render.go)
- [pkg/render/scheduler.go](../../pkg/render/scheduler.go)
- [pkg/api/dashscope_test.go](../../pkg/api/dashscope_test.go)
