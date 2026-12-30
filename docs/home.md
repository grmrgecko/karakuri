# Home and overview

The root URL (`/`) opens each user's configured start page. Clicking the
Karakuri logo in the navigation bar or signing in takes you there. The flow list
is at `/flows`.

## Start page

Each user can choose their start page under **Settings > Profile**:

| Choice | What `/` opens |
| --- | --- |
| Default | The overview for users who can read flows. Users who cannot read flows go to their only accessible dashboard, or to the dashboard list if they have access to more than one. |
| Overview | Always opens the overview, regardless of permissions. |
| A dashboard | Opens that specific dashboard. |

If a chosen dashboard is deleted or unshared, the profile shows "Unavailable
dashboard" without its name, and `/` falls back to the default behavior. API
clients can set the `start_page` preference via `PUT /api/auth/preferences`
using an empty/omitted value, `"overview"`, or a dashboard ID.

## Overview

The overview shows system health, upcoming scheduled work, and pinned
dashboards. It updates automatically (throttled to at most once every two
seconds) as runs start and finish, flows and dashboards change, and warnings or
errors are logged. It also polls every 30 seconds while the browser tab is
visible and refreshes when the window regains focus.

Each section is displayed only if the signed-in user has permission to read its
contents:

| Section | Shows | Required permissions |
| --- | --- | --- |
| Needs attention | Active issues listed below, or an all-clear summary of checked sources. | Any of `api:connections:read`, `api:agents:read`, `api:runs:read`, or `api:backups:read`. |
| Coming up | Scheduled triggers and pending wait deadlines in the next 12 hours, ordered soonest first (up to 20 items). Waits can be canceled directly from this list. | `api:flows:read`. Waits also require `api:runs:read`; canceling a wait requires `api:runs:cancel` and `edit` access on the flow. |
| Running now | Currently executing runs with a cancel button. Hidden when idle. | `api:runs:read`. |
| Unfinished work | Up to 10 flows and 10 dashboards that have undeployed draft edits or have never been deployed, newest first. Hidden when empty. | `edit` access on each item, plus `api:flows:write` or `api:dashboards:write`. |
| Quick launch | Pinned dashboards shown as tiles in pin order. | `api:dashboards:read`. |
| Recent problems | The 8 most recent warnings and errors from the last 24 hours, linked to **Activity** filtered to those levels. | `api:events:read`. |

As on every other page, flows, waits, runs, and failures are filtered to flows
the user has access to.

To pin a dashboard, click the pin icon in the dashboard list. You can unpin it
from the list or from its tile, and reorder tiles with the arrow buttons. Pins
are per user and stored in the `pinned_dashboards` preference as an ordered list
of dashboard IDs.

## What needs attention

| Source | Condition | Severity | Required permission |
| --- | --- | --- | --- |
| Connections | An enabled connection is in the `error` state (shows the error and downtime). | error | `api:connections:read` |
| | An enabled connection has been in the `connecting` state for more than 2 minutes. | warning | |
| | A connected connection failed 3 or more times in the past hour (counted from connection failure entries in the event log). | warning | |
| Agents | An enabled agent has no active session (shows when it was last seen). | error | `api:agents:read` |
| Flows | Failed runs in the past 24 hours, grouped by flow and error message with a count and link. If the flow's most recent finished run succeeded, earlier failures are downgraded to warnings. Failures caught by an error branch count as succeeded and are excluded. | error or warning | `api:runs:read` and view access on the flow |
| Backups | The most recent finished backup failed, or its archive failed verification. | error | `api:backups:read` |
| | The backup schedule is enabled and the first scheduled run after the newest successful backup is more than an hour overdue. | warning | |
| History | A writable time-series connection has a history writer that is failing to deliver points. | warning | `api:connections:read` |
| Updates | A newer Karakuri release is available that this server cannot install automatically (such as in a container), linked to update instructions. Clears once the running version catches up. | warning | `api:plugins:write` |

Items are sorted with errors first, then newest first. Disabled connections and
disabled agents are ignored because they were turned off intentionally. Having
no backup schedule configured is also ignored. Offline devices are excluded as
well so battery-powered sensors do not drown out real outages; device
availability changes still appear in the event log and in **Recent problems**.

If a source cannot be queried (for example, when the agent hub is stopped), the
section names the unchecked source so it never falsely reports all clear.
Because the unstable-connection check reads the event log, it will not flag
flapping connections if connection logging is disabled.

## REST and MCP

| Route | MCP tool | Response |
| --- | --- | --- |
| `GET /api/home/attention` | `get_attention` | `items`, `checked`, `unchecked`, and `summary` (the all-clear counts). |
| `GET /api/home/upcoming?hours=12` | `list_upcoming` | `items` with `kind` (`schedule` or `wait`), `at`, flow and node details, plus `key` and `can_cancel` for waits. `hours` accepts 1 to 24. |
| `GET /api/home/unfinished` | `list_unfinished_work` | `flows` and `dashboards`, each with `id`, `name`, `updated_at`, and `deployed`. |

All three endpoints require an authenticated user or API key. Each attention
source checks its own permission independently, so a restricted API key sees
only the sources it is allowed to read. To cancel a wait returned by
`list_upcoming`, call `cancel_flow_wait` with the wait's `flow_id` (as `id`),
`node_id`, and `key`.

## Using a phone

On a phone or small tablet, open **Menu** for flows, dashboards, Activity, Help,
Settings and sign out. The choices depend on your access. In Settings, use the
selector above the page to switch sections. Swipe sideways inside a wide table to
reach more columns and actions. In Help, open **Guides and sections** to switch
guides or jump to a heading.
