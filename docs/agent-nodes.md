# Agent nodes

Remote agents let your flows run commands, manage files and services, probe
networks, and automate desktop applications on other computers. Agent nodes
always run with the operating-system privileges of the agent process, with no
sandbox. Each agent registers its node types under `agent.<agent id>.<type>`.
To hide a node type from the server, add it to `disable` in `agent.yaml`.

## Installing an agent

### Downloading the agent

Download the `karakuri-agent` archive matching your server release and host
platform from [GitHub releases](https://github.com/grmrgecko/karakuri/releases).
Archives are named `karakuri-agent-<version>.<os>-<arch>`:

| Host | Archive |
| --- | --- |
| Linux | `linux-amd64`, `linux-arm64`, or `linux-armv7` (32-bit ARM, such as older Raspberry Pi boards) |
| macOS | `darwin-arm64` (Apple silicon) or `darwin-amd64` (Intel) |
| Windows | `windows-amd64` or `windows-arm64` (`.zip`) |
| FreeBSD | `freebsd-amd64` or `freebsd-arm64` |

Every non-Windows archive is a `.tar.gz` containing only the `karakuri-agent`
binary.

### Installing for your user

For most machines, install and run the agent under your own user account. A
user-level install can access your desktop session directly and owns its own
binary so automatic updates work.

On Linux and FreeBSD, unpack the binary into `~/.local/bin`:

```sh
mkdir -p ~/.local/bin
tar xzf karakuri-agent-<version>.linux-amd64.tar.gz
install karakuri-agent-<version>.linux-amd64/karakuri-agent ~/.local/bin/
```

If `karakuri-agent` is not on your `PATH`, add `~/.local/bin` to your shell
profile (on macOS, `~/.zprofile`) and open a new terminal. If you downloaded an
unsigned macOS build from a browser and macOS blocks it, clear the quarantine
attribute:

```sh
xattr -dr com.apple.quarantine karakuri-agent-<version>.darwin-arm64
```

On Windows, extract the `.zip` into `%LOCALAPPDATA%\Programs\karakuri-agent`
and either run `karakuri-agent.exe` from there or add that folder to your user
`PATH`.

Next, mint a join token under **Settings > Agents** and run the enroll command
as yourself (without `sudo`) to enroll and install the user service in one
step:

```sh
karakuri-agent enroll --server karakuri.example:9443 --token <join token> --service
```

This creates a `systemd --user` unit on Linux, a launchd LaunchAgent on macOS,
or a logon scheduled task on Windows. On Linux, user services stop on logout
unless lingering is enabled; run `sudo loginctl enable-linger <user>` once if
the agent should stay online while logged out.

If you omit `--service`, you can test in the foreground with
`karakuri-agent run` and register the service later with
`karakuri-agent service install` and `karakuri-agent service start`.
`karakuri-agent service` also supports `stop`, `restart`, `status`, and
`uninstall`, plus `--scope=user` and `--scope=system`.

To run inside Docker instead, see
[Running in a container](#running-in-a-container).

### Installing as root

Install as root (or as a Windows system service) only on headless servers or
when flows require administrative access. A root agent executes commands and
scripts as root. Its desktop and GUI nodes still act inside the active desktop
user's session via a per-user helper, meaning anyone allowed to use that agent
in flows can control both the machine and the logged-in desktop.

Place the binary in `/usr/local/bin` and run enrollment with `sudo` so the
identity and service both belong to root:

```sh
sudo install karakuri-agent-<version>.linux-amd64/karakuri-agent /usr/local/bin/
sudo karakuri-agent enroll --server karakuri.example:9443 --token <join token> --service
```

Manage the system unit or launchd daemon with `sudo` (for example,
`sudo karakuri-agent service restart`). On Windows, run the enroll command from
an elevated Administrator prompt to register a system service.

### Updating

An agent running as a service checks GitHub releases daily, downloads any newer
archive for its platform, verifies checksums, confirms the new binary starts,
swaps it in, and restarts via its service manager. If the new binary fails to
stay up across three starts, the agent rolls back to the previous binary.
Because the service user must have write permission to the binary, automatic
updates work for matching user or root installs and log a permission error if a
user service runs a root-owned binary. Set `auto_update: false` in `agent.yaml`
to disable automatic updates.

Manual commands:

- `karakuri-agent update`: download and install the latest release now (then
  restart the service).
- `karakuri-agent update --check`: check for a newer release without
  installing.

Containerized agents do not self-update; pull a newer image instead.

### Access control and sharing

The user who minted the enrollment token owns the agent. Other users cannot see
the agent or its nodes until the owner shares it via **Share** on its card:

- `use`: run the agent's nodes in flows.
- `edit`: also rename, describe, enable, and disable the agent.
- `admin`: also share, revoke, and delete the agent.

Users with `api:agents:manage` have admin access to all agents. If a user loses
access to an agent, flows they deployed stop executing nodes on that agent.
Pending enrollment tokens are visible only to the user who created them.

### Agent settings

`karakuri-agent` reads `agent.yaml` from the first path that exists: `etc/`
next to the binary, `~/.config/karakuri/`, or `/etc/karakuri/`. YAML keys match
CLI flag names with underscores in place of hyphens, and CLI flags override the
file:

| Key | Default | Description |
| --- | --- | --- |
| `dir` | Derived from config location | Directory storing the agent's private key, certificate, and identity. |
| `server` | unset | Server `host:port` to connect to (required for enroll; overrides enrolled address on run). |
| `timeout` | `60` | Default per-node execution timeout in seconds. |
| `max_output` | `262144` | Byte cap for file, clipboard, and log-line reads (256 KiB). |
| `disable` | unset | List of node type IDs to omit from this agent. An unknown type name prevents startup. |
| `log_level` | `info` | `debug`, `info`, `warn`, or `error`. |
| `log_format` | `json` | `json` or `console`. |
| `auto_update` | `true` | Automatically install newer releases when running as a service. |
| `update_prerelease` | `false` | Include pre-release versions during updates. |

```yaml
server: karakuri.example:9443
disable:
  - power
  - clipboard-write
```

When `dir` is unset, identity files are stored under `/var/lib/karakuri/agent`
(for `/etc/karakuri/agent.yaml`), `var/agent` beside the binary (for
`etc/agent.yaml`), `agent` beside a custom config file, or
`~/.config/karakuri/agent` when no config file is present. Installing a service
records the active `dir` and `server`.

Because agents are unsandboxed, pick the OS account deliberately. To restrict
an agent to `/srv`, run it under an account that can write only to `/srv`. To
give multiple users separate desktop nodes on one host, run a user agent for
each user.

## Enrollment and certificate renewal

Enrollment refuses any `dir` that already contains `agent.json`. Partial files
from a failed attempt are overwritten on retry, but join tokens are single-use
and consumed as soon as the server validates them, so an interrupted enrollment
may require minting a fresh token.

The agent checks for certificate renewal on startup and every six hours,
keeping its private key and previous certificate intact if a check fails. After
renewal, the new certificate takes effect on the next connection; when a
session's certificate expires, the server closes it so the agent reconnects
with the renewed certificate.

During an agent CA rollover (triggered automatically or early via **Rotate CA**
under **Settings > Agents**), connected agents pick up certificates signed by
the new CA on their next renewal check. Any agent that stays offline until the
old CA's final 30 days must re-enroll.

Server backups include the agent CA and server identity, so enrolled agents
reconnect automatically after a restore as long as the restored server is
reachable at the same address.

## Running in a container

The `grmrgecko/karakuri-agent` image supports `amd64` and `arm64`. Mint a join
token under **Settings > Agents** and run:

```sh
docker run -d --name karakuri-agent \
  -e KARAKURI_SERVER=karakuri.example:9443 \
  -e KARAKURI_JOIN_TOKEN=<join token> \
  -v karakuri-agent:/var/lib/karakuri \
  grmrgecko/karakuri-agent
```

The first startup enrolls and writes identity files to `/var/lib/karakuri`;
subsequent starts (including recreated containers on the same volume) reconnect
automatically and ignore `KARAKURI_JOIN_TOKEN`. Set `KARAKURI_AGENT_NAME` to
override the default container hostname.

Nodes run inside the container as its `karakuri` user and see only the
container's filesystem, processes, network, and mounted volumes. Desktop and
GUI nodes fail with a missing-session error inside a container; to hide them
from the palette, mount a custom `/etc/karakuri/agent.yaml` listing them under
`disable` while keeping `dir: /var/lib/karakuri/agent`. To add extra CLI tools,
extend the image:

```dockerfile
FROM grmrgecko/karakuri-agent
USER root
RUN apt-get update && apt-get install -y --no-install-recommends curl jq && rm -rf /var/lib/apt/lists/*
USER karakuri
```

## Execution and files

### Commands and scripts

The agent **Script** node passes the incoming message as JSON on stdin and in
`PAYLOAD`, `TOPIC`, `META`, `VARS`, and `INPUT` environment variables. To stay
under OS environment limits (128 KiB per entry on Linux, 32,767 characters on
Windows), any variable longer than 32,000 bytes is omitted from the environment
and written to a temporary file whose path is exposed in `PAYLOAD_FILE`,
`META_FILE`, etc.

**Script** chooses its interpreter from the first-line shebang: either an
explicit path (`#!/usr/bin/env python3`, `#!C:\Python311\python.exe`) or a bare
executable name (`#!python3`, `#!node`, `#!powershell`) resolved via the
agent account's `PATH` (and `PATHEXT` on Windows). PowerShell and `cmd`
automatically receive `-File` (`.ps1`) or `/c` (`.bat`) regardless of path or
casing.

**Run Command** and **Open Application** pass arguments verbatim after `{{ }}`
rendering, preserving leading and trailing spaces (same for environment values
on Command and Script).

Command and Script never retry automatically. By default, stdout and stderr are
buffered to disk while running and returned up to 32 MiB each (`stdout_path`
and `stderr_path` can mirror streams to files in return mode). Switching a
stream to `file` mode writes directly to disk with no 32 MiB cap, and `discard`
drops the stream completely. Watch disk space when mirroring or buffering large
outputs.

Canceling Command or Script kills its process tree:

- `termination_grace` defaults to `0s` (immediate kill). On Unix, set a
  duration up to `1m` (such as `500ms` or `5s`) to send `SIGTERM` to the
  process and its descendants (including processes that called `setsid` or whose
  parent exited) before escalating to `SIGKILL` after the grace window. Already
  orphaned processes under init cannot be tracked, and unreaped zombie children
  can consume the full grace window.
- On Windows, positive `termination_grace` values are rejected before launch;
  use `0s`, which terminates the entire job tree immediately.
- Cancellation and timeout remain failures even if the process exits with code
  0 during cleanup. Normal completion does not wait for grace, and background
  processes left behind after normal exit keep running (if a child keeps stdout
  or stdin open after a zero exit, the node waits up to 5 seconds before
  returning captured output).

Accepted exit codes take a non-empty JSON integer array (default `[0]`),
overriding Run Command's **Ignore the exit code** flag. Launch errors,
timeouts, and cancellations always fail. Setting a result destination writes
decoded stdout into a `payload` or `meta` path (parent values must be objects)
while preserving the rest of the message; `file` and `discard` modes skip
decoding and leave `payload` untouched.

Every execution node has an overall deadline equal to its timeout (or the
agent's 60-second default) plus 10 seconds for cleanup (Command/Script add
`termination_grace`, Service Control adds confirmation timeout). If a node
blocks inside an uninterruptible OS call past its deadline, the agent abandons
waiting for it. Triggers have no execution deadline.

### Files

- **Write File** (replace mode) and **Copy / Move** (with overwrite) write a
  staging file beside the target and swap it in, restoring the previous target
  if the swap fails (a power loss mid-swap can still leave an intermediate
  state). Replace mode follows symlinks to replace their target while keeping
  the symlink (broken symlinks are replaced by the file), and refuses to
  replace directories, FIFOs, sockets, or device nodes.
- **Create-only** mode fails if anything exists at the destination (requires
  hard-link support on the filesystem). **Append** writes directly to the
  target (including FIFOs). **Delete** removes regular files and symlinks only
  and refuses directories.
- **Copy** and **Move** resolve symlinked parent directories when checking
  whether source and destination match, and Copy refuses FIFOs, sockets, and
  device nodes.
- **Permissions and ownership**: replace mode preserves file permissions by
  default (disabling `preserve_permissions` uses `0644`). On Unix, root agents
  also preserve owner/group, while non-root agents preserve group if they
  belong to it. Copy and Move copy source permission bits regardless of umask
  under the agent's account.
- **Optimistic concurrency (`expected_sha256`)**: requires an existing regular
  file (not a symlink) matching the 64-character hex digest, verified before
  staging and again before swapping. This catches stale reads but is not an
  atomic compare-and-swap against a concurrent writer.
- **List Files** and recursive **Watch Files** follow a top-level directory
  symlink (reporting paths under the configured name) without following
  symlinks inside the tree.
- **Read File**, **Command**, **Script**, and **HTTP request** return an empty
  array `[]` when reading lines from empty text.
- **File Details** reports existence, type, size, modification time, mode, and
  permissions; SHA-256 is optional because it hashes the entire file.

## Triggers

- **Tail Log** handles both truncation and rename-based log rotation, saving a
  server-side checkpoint (file identity, path, last complete-line offset, and
  timestamp) every 15 seconds (inactive checkpoints expire after 14 days).
  After an agent or server restart, it resumes from the checkpoint (at most one
  checkpoint interval can replay, and an incomplete trailing line is re-read).
  If a file is replaced while offline or created after arming, it reads from
  byte 0. In-place truncation or rewrite is detected even if the file grew past
  the old offset while stopped. During rename rotation, Tail Log drains the old
  file (emitting any unterminated last line) before switching to the new file;
  lines appended later to the old file (or remaining when restarting mid-drain)
  are not read. Oversized lines emit a prefix truncated at `max_output` and
  skip through the next newline. `max_lines_per_poll` (default `1000`) bounds
  each poll.
- **Watch Processes** emits process start and stop events using `(PID, creation
  time)` as identity so reused PIDs count as new processes.
- **Agent Connection** is a server-side trigger emitting connect and disconnect
  events with `agent_id`, `name`, `state`, and timestamp, optionally filtered
  by exact ID or name.

## System and network

- **Network Probe** tests TCP or HTTP endpoints from the agent host.
  Unreachable targets normally emit `reachable: false, healthy: false`. HTTP
  probes support `GET` and `HEAD`, custom headers, expected status codes or
  ranges (such as `200-299,304`), redirect policies, and case-sensitive
  `body_contains` (requires `GET` and body within `max_output`). Unexpected
  status or body reports `reachable: true, healthy: false` (without status or
  body rules, any HTTP response including 500 counts as healthy). Set
  `fail_if_unreachable` to fail the node on unmet health checks.
- **HTTP request** (under each agent's **System** folder) sends `GET`, `HEAD`,
  `OPTIONS`, `POST`, `PUT`, `PATCH`, or `DELETE` directly from the agent host,
  ignoring proxy environment variables. URLs and headers support `{{ }}`
  interpolation. `body_property` picks text, JSON, or base64-decoded binary
  bytes (defaulting to text for strings and JSON for objects/arrays; setting a
  `Host` header overrides the virtual host even when dialing an IP). Responses
  decode as `auto`, `json`, `text`, `lines`, or `binary` (empty `HEAD`, `204`,
  and `205` decode as `null` in auto/JSON modes) and add status, headers, and
  `duration_ms` to metadata. Defaults: accepted status `200-299` (use `100-599`
  for all), 30s timeout, up to 10 redirects (dropping configured headers on
  cross-origin redirects), and `max_output` (or smaller `max_response_bytes`)
  strict cap (overflow fails instead of truncating). Never retries
  automatically. Transport errors omit request URLs and headers, though
  response headers and bodies appear in run history.
- **Service Status** and **Service Control** wrap systemd (Linux), launchd
  (macOS), and Service Control Manager (Windows). Service Control supports
  `start`, `stop`, `restart`, `enable`, and `disable`, never retries
  automatically, and offers optional `confirm` polling (default 30s timeout,
  250 ms interval) to wait for the target state (`running`, `stopped`, or
  matching startup mode; on Windows, any non-disabled startup type counts as
  enabled). Confirmation adds `confirmed: true` and `service_status` to
  metadata, though it does not guarantee app-level readiness or a new PID on
  restart. On Windows, Service Status populates `state` and `running` without
  raw `details` text.
- **Host Info** reports network interfaces (addresses, CIDRs, scope, MAC, MTU,
  link/loopback state), default gateway when available, and active desktop
  automation backends (or initialization errors).

## Desktop and GUI

- **Media Status** reads playback metadata from MPRIS players on Linux/FreeBSD
  (matching `playerctl`) and from Music/Spotify on macOS. On Windows it reports
  unavailable while **Media Control** sends system media keys. **Media
  Control**'s Set volume defaults to `50` when omitted (`0` mutes).
- **Window List** includes window geometry where supported; **Screenshot** can
  capture the active window; **Mouse** can move before clicking and accept
  window-relative coordinates.
- **Read Clipboard** caps output at `max_output` and reports returned size,
  original size, and truncation in metadata.
- **Dialogs** do not offer password/secret input because node outputs are
  persisted in run history.

### GUI flow nodes

All GUI execution nodes accept a message input, have an `error` port, and never
retry mutating actions automatically. Read nodes replace `payload`; **Click
Control** and **Invoke Menu** keep `payload` and add result metadata.

| Node | Behavior |
| --- | --- |
| UI Snapshot | Captures timestamp, window metadata, backend names, and accessible/native elements. |
| Click Control | Clicks a unique native label or invokes an accessible element ID. |
| Wait for Window | Waits for a single matching window to appear, or for all matching windows to disappear. |
| Wait for UI State | Waits for element text, role, ID, enabled state, absence, or pixel stability. |
| Menu List | Reads the native or accessible menu tree, IDs, paths, and states. |
| Invoke Menu | Invokes an enabled menu path or command ID. |
| Display List | Reads display geometry and supported modes. |
| Set Display Mode | Temporarily sets primary display width, height, and color depth. |
| Dialog List | Lists application dialogs and their controls, plus per-window `inspection_errors`. |
| Screenshot Now | Captures fresh pixels when triggered (use instead of value-source Screenshot after actions). |
| Window List Now | Reads fresh window metadata when triggered (use instead of value-source Window List after actions). |
| Drag and drop | Drags pointer along a timed path and always releases the button. |
| Window placement | Restores, moves, resizes, or sets window bounds and returns observed geometry. |
| Image match | Searches for a same-scale opaque reference image and reports RGB match percentages. |

Key details for GUI nodes:

- **Screenshots**: support full screen, region (display-relative by default or
  desktop coordinates with negative origins), active window, and selected
  window. Window capture requests native window pixels first (working even for
  covered windows) and falls back to the visible desktop rectangle if
  unavailable (Wayland always captures the visible rectangle).
- **Keyboard**: types text verbatim after `{{ }}` rendering (preserving
  whitespace; newlines send Return and tabs send Tab). When targeting a window,
  focus is required: enable **Activate Target Window** to focus it and wait up
  to 2 seconds, otherwise an unfocused target fails immediately.
- **Window selectors**: an explicit Window ID overrides all other filters.
  Match mode supports regex (default, Go syntax), literal contains, or exact
  case-sensitive matching, combinable with title, class, PID, and executable
  path/name. Actions reject ambiguous multi-window matches; Window List returns
  all matches. Selectors, labels, menu targets, and evidence paths support
  `{{ }}` interpolation.
- **UI Snapshot**: returns visible elements by default (optional **Include
  Hidden Elements** and **Only Enabled Elements**), from accessibility
  (default), native Windows controls (HWND IDs and class names), or both,
  filterable by role and text substring with optional **Maximum Results**
  (`truncated_sources` flags capped results). Protected password fields are
  omitted from snapshots (screenshots can still show visible screen content).
- **Click Control**: matches by Element ID (re-looked up before clicking) or
  label (exact-first default, exact, or contains; optional role and immediate
  parent ID constraints). Windows native labels strip accelerator ampersands
  and shortcut suffixes.
- **Wait nodes**: default 30s timeout (up to 24h, fractional seconds allowed),
  optional **Check Once** (returns `matched: false` without polling; not valid
  for pixel stability), and **On Timeout** (`fail` default or return
  `matched: false`). **Wait for UI State** pins one existing window; element
  conditions match case-insensitive text substring, exact case-insensitive
  role, and enabled state (`either`, `enabled`, `disabled`), requiring a unique
  positive match (inspection errors never satisfy absence checks). Pixel
  stability is a separate mode on window-relative regions. Failed waits save
  `snapshot.json` and `screenshot.png` under `karakuri-agent/captures` in the
  agent's config directory (or the configured evidence parent) with an 8-second
  capture budget, skipped on run cancellation.
- **Dialog List**: detects Win32 `#32770` dialogs, macOS accessibility dialogs
  and sheets, and Unix accessibility dialog/alert roles. Check
  `inspection_errors` before assuming an empty `dialogs` list means no dialogs
  exist.
- **Set Display Mode**: targets the primary display only; on Unix, pass the
  color depth reported by Display List.

### Drag, placement, and image matching

- **Drag and drop**: supports left, middle, or right button over `0`–`30` s
  (default `0.5` s) in desktop or window-relative coordinates. Serialized with
  other input actions on the same agent (separate agent processes do not
  coordinate), with a 2-second guaranteed button-release cleanup.
- **Window placement**: restores by default before setting bounds (or performs
  Move, Resize, or Restore individually), returning `requested`, observed
  `window`, and `bounds_matched` (which can be `false` due to window-manager or
  minimum-size limits). X11 reports client bounds; Windows and macOS report
  native bounds. Hyprland and Sway require floating windows; other Wayland
  compositors support Restore only; accessibility-only windows cannot be
  placed.
- **Image match**: matches an opaque same-scale PNG/JPEG reference (from host
  path with `{{ }}` support or Binary value socket) against a fresh capture or
  Binary image socket. Score is `100 * (1 - mean absolute RGB difference /
  255)` (default minimum `98%`, range `(0, 100]`; source alpha ignored; no OCR
  or ML models; never clicks automatically). Overlapping hits merge at
  IoU > 0.3; scanning runs top-to-bottom, left-to-right up to **Maximum
  results** (default `10`, range `1`–`100`) and sorts returned hits by score.
  Results report `coordinate_space: "image_pixels"` plus `desktop_bounds` and
  `desktop_center` when `capture.mapping_known` is true (screen/region captures
  on Windows, X11, and macOS). Limits: 32 MiB encoded input, 16 Mpx source, 1
  Mpx reference, 100 million pixel comparisons (exceeding the budget errors
  instead of returning empty matches).

### Automation command files in flows

**Automation Script** (in the **Exec** folder) executes a command file or
literal inline commands (no `{{ }}` interpolation on inline commands) via
`karakuri-auto` on the agent host (default executable `karakuri-auto` in
`PATH`). Command File and Command Log paths support `{{ }}` interpolation.
Working directory, environment, output mirroring, 32 MiB stream cap, timeout,
and process-tree cancellation work identically to **Run Command**, and the node
never retries automatically. See the `karakuri-auto` README or run
`karakuri-auto help` for command syntax.

### Desktop session access

A user-installed agent attaches to its own graphical session; a root/system
agent attaches to whichever user is logged in at the console. Sessions are
discovered dynamically on demand, so an agent started at boot works once
someone signs in and follows logouts and new logins. Desktop nodes report a
missing-session error when nobody is logged in while session-management nodes
keep working.

- **Linux / FreeBSD**: discovers the session directly without extra helpers and
  ignores stale or SSH-forwarded `DISPLAY`.
- **macOS**: reaches the window server via a short-lived launchd job using the
  same binary. Grant Accessibility and Screen Recording permissions under
  **System Settings > Privacy & Security**.
- **Windows**: user logon tasks run inside the interactive session directly;
  LocalSystem services launch a temporary helper as the console user on demand
  for desktop nodes while running session nodes (list/lock/switch/unlock) as
  SYSTEM.

When a delegated helper loses contact mid-call, the agent retries once (so an
action that already succeeded before disconnect can run twice). Canceling a
node stops waiting, though an already-dispatched action may finish.

## Browser questions

The server's **Browser prompt** node uses an agent's **Open URL** capability to
present Markdown instructions, attachments, and custom response buttons in the
agent user's browser while waiting on the server (so waiting does not count
against agent execution timeouts). See [Browser prompts](browser-prompts.md).
