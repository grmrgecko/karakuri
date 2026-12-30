# Design plan: Dashboard sharing and rendering

**Feature**: `007-dashboard-access-rendering` | **Date**: 2026-10-04 | **Spec**:
[spec.md](spec.md)
**Status**: Implemented baseline

## Summary

Share panels without exposing unrelated devices or owner credentials, and render the
same scoped view as images or documents.

This plan records the design supporting the baseline requirements. It is not
a pending implementation queue. Requirement IDs are local to this feature.

## Technical context and design

`pkg/dashscope` parses registered host binding shapes and derives grants
from the applicable layout. REST handlers first evaluate their normal permission
and consult dashboard scope where supported. `pkg/mq` combines registered topic
gates with scope for WebSocket subscriptions. `X-Karakuri-Dashboard` identifies
the requested document; it never authenticates the caller. Plugin topic and route
patterns have `{dashboard}` and `{widget}` replaced per placement before they enter
the scope. A refused subscription is answered with an `error` frame naming the topic;
the page's socket store logs it and never dispatches it to topic handlers, since its
payload is the refusal and not a reading.

`pkg/render` queues bounded jobs and uses go-rod with Chromium to load the
actual dashboard page. It supplies a job credential rather than the owner's
session. Render scope shares the binding parser but is always read-only. A draft
job carries an explicit draft flag through HTTP and WebSocket scope checks.

Render-token validity is checked for HTTP requests, when resolving a new socket's
identity, and on every revalidation of an open socket, which closes a socket whose job
has settled. Removed shares and unloaded topic gates withdraw existing subscriptions on
the next revalidation, which those changes trigger. Uploaded files are checked by
`uploads.ServeFile` against the placement's dashboard; `TestWidgetUploadsFollowDashboardAccess`
pins anonymous refusal, cookie access, public access, and unpublished placements.

## State and data model

Share rows and live public policy sit outside version snapshots. A derived
scope is computed from registered widgets and the authorized layout. Render
and ordinary scopes use draft bindings when nothing has been deployed. Public draft
edits therefore change public grants immediately. On a cache miss, `servedPlacements`
returns an error for a deployed version it cannot find or parse, so the scope is empty;
`TestUnreadableDeploymentServesNoDraft` pins that against the earlier draft fallback.
Render scope never permits control. Ordinary scope permits control for owners and
direct/group shares at view level or above, or when `public_control` is enabled.
A read share, or being signed in to see a public dashboard, does not grant control.
`dashscope.CanOperate` is that decision; the single-dashboard response reports it as
`can_operate`, and the widget bridge's `canOperate()` lets core widgets draw readings
instead of controls. Share creation refuses levels outside read, view, edit, and admin,
and `TestDashboardShareLevels` pins both the refusal and `can_operate` per level.
Plugins asking `CheckDashboardAccess` to serve watched data ask for `read`. Render
records store token digests and lifecycle state; validity ends at completion,
failure, or sweeper settlement. Files are retained for the configured ad-hoc
period; scheduled results remain until replacement or their 30-day expiry. Uploaded widget files
remain separately addressed by placement/upload identity.

## Contracts and failure handling

HA writes need explicit allowed entity IDs and reject area/device/floor/label
selection in both request containers. MQTT device views omit scripts and broker
configuration. Plugin grants use METHOD/path patterns and registered topics;
plugins keyed by dashboard must compare the trusted `DashboardGrant` to path
identity. Renderer output supports the six documented formats. Diagnostics
remove URL credentials, query strings, fragments, and render tokens.
Controls and named widget triggers with `allow_public` keep their independent public
REST paths. A dashboard's display-only setting or render scope adds no write grant,
but also does not revoke those public routes or ordinary subsystem permissions.

HA writes from a dashboard must also use a service of the bound entity's domain; the
`script` domain admits only `turn_on`, `turn_off`, and `toggle`, because every script
is its own service and `shell_command`, `rest_command`, and `recorder.purge_entities`
take `entity_id` as data. List endpoints (HA states, controls, MQTT devices) filter to
the scope; single-entity routes (history, to-do, camera, art) refuse an unbound
entity, and art is relayed only from HA's `/api/media_player_proxy/` path. A row
stored as `control: "value"` reads as display-only, since frozen versions cannot be
rewritten. Deploying a `flow-trigger` binding needs edit access to the flow, and a
flow the deployer holds nothing on is reported as missing.

The `pkg/mq` gate denies a topic no registered gate matches, so a plugin topic without
`RegisterTopicPermission` is cut off. The hub revalidates every socket every 30
seconds, after each successful API or MCP write, on plugin gate unload, and when a
render job settles. A session that stops validating leaves the socket anonymous with
`auth_expired`, and the browser re-presents a token in an `auth` frame without
reconnecting; a subscription that no longer passes is withdrawn with a `revoked`
frame. Uploaded files authenticate through the `karakuri_media` cookie, scoped to
`/widget/`, mirroring the page's access or render token because `<img>` and `<video>`
carry no Authorization header; refusals answer not found.

Dashboard writes follow dashboard sharing (`edit` to edit and deploy, `admin` to
share and delete), with `api:dashboards:manage` and `api:dashboard-groups:manage` as
the overrides. Moving a dashboard between groups needs `admin` on it and `edit` on the
target group. The embedded owner is redacted to ID and username for callers who are
neither the owner nor holders of `api:dashboards:read`.

Render keys (FR-019, FR-020) are API keys with `dashboard_id` set and no
permissions. The ordinary auth middleware treats one as no credential: `Auth`
answers 401 and `OptionalAuth` leaves the request anonymous. Only the render URL
group uses `RenderURLAuth`, which admits it, and `renderViewable` requires
`RenderKeyAllows` (the key names this dashboard) and `CanView` under the key's empty
limit, so the manage override never opens a dashboard for it. Creation refuses a
dashboard the creator sees only through manage, since such a key could open
nothing. `Dashboard.Delete` removes the dashboard's keys in its transaction.
`GET /api/api_keys/{id}/value` decrypts a render key for its owner over a session
only. The render page lists keys by `dashboard_id` in a table, adds one under a name
the author gives, deletes one, remembers the key in use per dashboard in local
storage, and appends `token` to the copied render, embed, and schedule addresses. `TestRenderKeyOpensOnlyItsDashboardRender` pins the
contract.

Home Assistant pinning uses its native Webpage dashboard type and sidebar toggle.
The Share page calls authenticated REST endpoints that check dashboard management,
connection administration, and connection invocation. The driver uses the existing
authenticated WebSocket session and Home Assistant stores the pin. A UUID-based
reserved path and marker identify managed content. The driver creates the dashboard
hidden, saves the webpage strategy, and then enables sidebar visibility. Retrying
resumes a hidden entry bearing its pending marker at the reserved path. Updates use the same dashboard,
and unpinning only hides it. The embed URL comes from `server.base_url`.

Pins carry a pin key (FR-026 to FR-028): an `APIKey` row with `dashboard_id` set
and `embed` true, plus `operate`. `IsRenderKey` excludes it, so render URLs, the
render page's key list, and value reveal never treat it as a render key. The pinned
address is `/embed/dashboard/<uuid>?token=<key>`, and Home Assistant stores it, so
Karakuri finds a pin's key by reading the pin's address back and resolving its
token; no other record links them. Saving a pin reuses that key when the caller
owns it, updating `operate`, and otherwise creates a key for the caller, saves the
pin with it, and deletes the old key. A failed save deletes the new key. Unpinning
deletes the key before hiding the entry, so a retry after a failed hide still hides
it. `Dashboard.Delete` already removes every key naming the dashboard.

`OptionalAuth` resolves a pin key into a `RenderContext` for its dashboard with an
`Embed` grant naming the key, its owner, and `operate`. It never yields a
`UserContext`, and `Auth` refuses it, so only routes that already honour a render
token's view of one dashboard admit it: the dashboard reads, live data routes,
uploads, charts, and variables. Resolution requires
`models.CanAccessDashboard(read)` for the owner, which counts ownership, shares,
and public dashboards but not the manage permission. `dashscope.FromContext` gives
the render scope `Control` when the grant's `operate` is set and
`dashscope.CanOperate` holds for the owner, and `canOperateDashboard` reports the
same to the viewer. The request's event actor is the key and its owner. The
WebSocket render resolver in `serve.go` accepts the same key, so revalidation
closes a pinned socket within one pass of unpinning or of the owner losing access.

`frameHeaders` in `pkg/http/router.go` wraps every SPA page. It allows
`frame-ancestors http: https:` on `/embed/dashboard/<uuid>` when the request carries a
`token` query parameter, and otherwise the trusted origins from
`api.TrustedFrameOrigins`, removing `X-Frame-Options`; with no trusted origin the
`DENY` from `SecurityHeaders` stands. Trusted origins (FR-030) are
`security.frame_origins`, into which configuration loading folds the older
`security.home_assistant_origin` after `config.FrameOrigin` validates and lowercases
each, plus `homeassistant.FrameOrigins()`. The Home Assistant driver records its
connection address's origin on `Start`, adds the origins of `external_url` and
`internal_url` from `get_config` after each authenticated session, and forgets them on
`Stop`; a discovery finishing after `Stop` records nothing. Addresses
`config.FrameOrigin` refuses, such as IPv6 hosts, are skipped. A keyed page holds no ambient credential:
the SPA's API client takes the URL token in key mode, never reads or writes the
stored session or refresh token, skips `auth.init`, and treats a 401 as the pin no
longer opening rather than a reason to sign in. In key mode it sets the media
cookie only over HTTPS, as `SameSite=None; Secure; Partitioned`, so the framed
page's uploads authenticate without replacing the first-party cookie.

The Share page splits into a Home Assistant card, holding the pin form, its
operation checkbox, and the credential-free embed address, and a users and groups
card. The pin options endpoint reports a blocking reason only for
`server.base_url`; the pin form shows it in a warning beside a disabled button. It
also reports a non-blocking warning when `server.base_url` is HTTP and a trusted
origin is HTTPS, since the browser refuses that frame.

The Flows pin (FR-031) shares the driver's managed-page code with dashboard pins: a
`managedPage` names the reserved path, pending title, marker key and value saved beside
the iframe strategy, and the path the framed address must end with. Dashboard pins
use `karakuri-<uuid>` with `karakuri_dashboard_id`; Flows uses `karakuri-flows` with
`karakuri_page: flows` and `server.base_url` + `/flows`. The Flows address carries no
key, because the editor needs a full account; the framed SPA signs in with its own
stored session, which the browser partitions per framing site. The routes are
`GET|PUT|DELETE /api/connections/{id}/home-assistant/flows-pin`, behind
`api:connections:write` and connection admin; `GET` also returns the trusted origins
and the same error and warning as dashboard pins. The connection's edit dialog shows
the form for an enabled Home Assistant connection the caller administers. A framed
signed-in page sets the media cookie `SameSite=None; Secure; Partitioned` over HTTPS,
like a keyed view, so it never replaces the first-party cookie.

Karakuri Assist (FR-032) registers `/karakuri_assist/karakuri-sidebar.js` as a frontend
extra module, versioned by the integration version, and a `karakuri_assist/info`
command answering `{"features": ["sidebar_bottom", "sidebar_new_tab", "icon_kuri"]}`. The driver's
`AssistFeatures` reads it and treats `unknown_command` as none, so older integrations
offer nothing. The Flows pin's `GET` returns `assist_features`, and `PUT` refuses
`below_settings` unless `sidebar_bottom` is reported and `new_tab` unless
`sidebar_new_tab` is. The settings form turns each reported option on for a new pin.
A pin saved with either stores `karakuri_below_settings: true` or
`karakuri_new_tab: true` beside its strategy; `findPage` reads them back, and a save
writes the configuration only when the address or a flag changes. With neither flag,
the module withdraws its row and Home Assistant's own row stays. The module
finds `ha-sidebar` through the app's shadow roots, hides `#sidebar-panel-karakuri-flows`
and its tooltip with a style in the sidebar's shadow root, and inserts its own
`ha-list-item-button` after `#sidebar-config`, or first in the fixed navigation for
people without Settings, or after the hidden row when only `new_tab` is set. It reads the pin's `lovelace/config` once per panel record,
which Karakuri's save replaces, and shows nothing until it has, so the row never
switches mode under the pointer. A new-tab row links to the stored address with
`target="_blank"`. It re-applies on sidebar mutations, on `location-changed`, and
every two seconds to find a replaced sidebar, and withdraws its row and style
whenever `window.CustomSidebar` exists or the inline extra module loader names
`custom-sidebar`, or when Home Assistant does not render the pin.

Home Assistant accepts any `prefix:name` icon over the WebSocket and draws a prefix
other than `mdi` from `window.customIcons`, so the pin names `karakuri:kuri` and the
module registers `customIcons.karakuri` (FR-033). The `kuri` path is one `nonzero`
path, since `ha-svg-icon` sets no fill rule: hair, face outline, key, gear, and cable
run clockwise, and the face interior and gear hub counterclockwise, with the eyes and
smile clockwise inside the face. An `ha-icon` that rendered before the set existed
marks itself legacy and never retries, so each pass resets any legacy `karakuri:` icon
in the sidebar. The Flows pin endpoint accepts `mdi:` and `karakuri:` icons and refuses
`karakuri:` without `icon_kuri`.

The dashboard share page supplies a stable `/embed/dashboard/<uuid>` address
without a token. The SPA mounts the existing deployed dashboard view without
navigation, ignores draft selection and URL credentials there, and asks the
viewer to sign in to Karakuri if a dashboard is unavailable anonymously.
Karakuri checks access with the same API and live subscriptions as a direct
visit. An undeployed dashboard displays an unavailable message. Removing a pin
only changes Home Assistant's dashboard settings. Home Assistant renders every
sidebar entry as an internal link, so neither pin can open a new tab or sit below
Settings.

## Constitution check

- Keep the authorization and failure boundaries described above explicit.
- Route authoring through shared operations and preserve draft/deployment separation
  where applicable.
- Pin keys add the `embed` and `operate` columns to `api_keys`, both defaulting to
  false, so existing render and ordinary keys keep their meaning. Existing pins keep
  their credential-free address and work as before until they are next updated,
  which gives them a key. No identity or encryption format changes.
- `security.frame_origins` is new and defaults to empty. An existing
  `security.home_assistant_origin` keeps working and is folded into it, but now lets
  that origin frame every signed-in page rather than only the credential-free embed
  address. Home Assistant connections add their reported origins automatically, so an
  upgraded installation with a running connection trusts Home Assistant's addresses
  to frame Karakuri without a configuration change.
- Use the component checks below and the service handoff checks in `AGENTS.md`.

## Verification

Run `make dev TARGET=server` and `make test TARGET=server`. Dashboard scope, topic gate,
render job, and API tests check the authorization matrix, forbidden HA targets, and
token lifecycle. Rendering changes require real Chromium previews at the requested
viewport. UI sharing changes also need frontend checks and browser verification.

For Home Assistant, verify configured and unconfigured framing headers, keyed embed
framing, a logged-out private view, a deployed view opened from a pin with no framing
origin, a press through a pin that allows operation and its refusal through one that
does not, and that unpinning stops the pinned address. `TestPinKeyOpensOnlyItsEmbed`
pins the key contract. `TestFrameHeaders`, `TestFrameOrigin`,
`TestFrameOriginsKeepsTheOlderSetting`, `TestFrameOriginsFollowTheConnection`, and
`TestFlowsPinLifecycle` pin trusted origins, discovery, and the Flows entry. In a
browser, pin Flows from the connection, open it from the Home Assistant sidebar, sign
in inside the frame, and confirm an untrusted page cannot frame `/flows`.
`TestAssistFeatures` and the new tab and below Settings steps of
`TestFlowsPinLifecycle` pin feature detection and the saved flags. In a browser with Karakuri Assist loaded, confirm the
entry sits below Settings when the pin says so, keeps its position otherwise, opens
a new tab or navigates in place as the pin says, and returns to Home Assistant's own row when Custom Sidebar is present.

These are the acceptance checks for changes to this feature. They do not claim
that every live scenario ran while the baseline documents were written.

## Risks and limits

Ordinary subsystem permissions still grant their full subsystem access. Plugin scope
patterns can intentionally grant a namespace, such as forecasts for other locations.
Upload URLs and public render-result URLs must be treated according to their documented
access behavior.

New behavior needs reviewed requirements and an update to this plan.

## References

- [Server and agent audit](../server-agent-audit.md)

- [System architecture](../architecture.md)
- [docs/dashboard-security.md](../../docs/dashboard-security.md)
- [pkg/dashscope/scope.go](../../pkg/dashscope/scope.go)
- [pkg/dashscope/request.go](../../pkg/dashscope/request.go)
- [pkg/mq/gate_test.go](../../pkg/mq/gate_test.go)
- [pkg/render/render.go](../../pkg/render/render.go)
- [pkg/render/scheduler.go](../../pkg/render/scheduler.go)
- [pkg/api/dashscope_test.go](../../pkg/api/dashscope_test.go)

## Small screens

Apply narrow form styles to the render options page only. Compare a 360 by 240
PNG before and after changing the form, and verify the fields at 360 pixels.
