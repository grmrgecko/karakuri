<p align="center">
  <img src="frontend/public/favicon.svg" alt="Karakuri icon" width="160" height="160">
</p>

# Karakuri

[Website](https://karakuri.moe) · [Documentation](https://karakuri.moe/docs.html) ·
[Releases](https://github.com/grmrgecko/karakuri/releases)

Karakuri is a home automation flow engine and dashboard built around explicit
error handling. Flows connect triggers, logic, and actions on a Svelte Flow
node-graph canvas, where retryable nodes carry per-node retry policies with
attempts, delay, and backoff. Exhausted retries can route messages down an
error branch, and flows can designate a separate error-handler flow for
unhandled failures.

Karakuri integrates with Home Assistant, openHAB, ESPHome, MQTT and
Zigbee2MQTT devices, and Frigate cameras. Remote agents bring your other
machines (Linux, macOS, Windows, FreeBSD, or Raspberry Pi) into the same flows,
exposing commands, scripts, files, services, network probes, and desktop
automation alongside your home devices. Built-in dashboards provide live state
and control for browsers and wall tablets, and headless rendering turns any
dashboard into an image for e-ink displays and photo frames.

## Features

- **Flow editor.** Build flows on a visual canvas with live validation, typed
  ports, config forms, and per-node execution states during runs.
- **Retries and failure routing.** Configure max attempts, delay, exponential
  backoff, delay caps, and jitter per node. Route failures down a node's
  `error` branch to recover inline, or attach an error-handler flow for
  unhandled failures.
- **Remote machine agents.** Enroll a host once with a single-use join token
  to expose its capabilities as flow nodes:
  - Commands and scripts using local interpreters (Bash, Python, Node,
    PowerShell, `cmd`), returning captured output and terminating the process
    tree on cancellation.
  - File operations: read, write, list, watch directories, and tail logs across
    rotation and restarts.
  - Services and processes: systemd, launchd, and Windows services with state
    confirmation, process listings, and process start/stop triggers.
  - Network probes and HTTP requests executed from that host's network.
  - Desktop and GUI automation: keyboard, mouse, screenshots, window
    management, clipboard, notifications, dialogs, media controls, screen lock,
    accessibility tree inspection, and on-screen image matching.
  - Interactive browser prompts asking a person on that host a question and
    continuing the flow based on their choice.

  Agents run on Linux, macOS, Windows, and FreeBSD (`amd64`, `arm64`, and
  32-bit `armv7`), or in Docker. They authenticate over mutual TLS, support
  per-agent sharing and disabling specific node types, and update themselves
  when running as a service. Agents run unsandboxed under their OS account.
- **Drafts and deployed versions.** Edits save to a draft while live triggers
  run against an immutable numbered deployed version. Restore any prior version
  into the draft with one click.
- **Test runs.** Test drafts directly from the editor, test individual nodes
  in isolation, cancel active runs, and inspect per-node run history.
- **Subflows.** Group nodes into local subgraphs or promote them into shared
  library subflows with typed interface ports.
- **Export and import.** Export any flow as self-contained JSON (with shared
  subflows embedded and connection secrets cleared) to import on another
  instance.
- **Sandboxed scripts.** Run JavaScript, Python (CPython 3.12 on WASI), or
  Bash in embedded interpreters with no host filesystem, process, or
  environment access. Outbound HTTP follows a three-level network policy
  (`full`, `bogons`, `none`). Server flow scripts can also call eligible flow
  nodes through a generated SDK with editor completion, hover docs, and static
  checks. Synchronous webhooks let flows compute HTTP responses directly.
- **Integrations.** Home Assistant entities, services, events, areas, and
  Assist conversations; openHAB items; ESPHome native API nodes; MQTT topics
  and devices (with one-step Zigbee2MQTT and Home Assistant MQTT discovery
  import); Frigate NVR cameras, events, and reviews; Prometheus, InfluxDB, and
  PostgreSQL time-series history; ICS, CalDAV, and Google calendars; 35+
  notification services (many with two-way bot messaging); AI providers; and
  MCP servers. Connection credentials are encrypted at rest.
- **Device auto import.** Automatically import devices reported by MQTT,
  ESPHome, Frigate, Home Assistant, or openHAB connections as they appear, and
  optionally remove devices that stop reporting.
- **Dashboards.** Grid and region-based editor for wall panels using
  web-component widgets (clocks, media players, cameras, charts, buttons, and
  entity cards) across 31 bundled CSS themes, with per-user, group, public, and
  Home Assistant sidebar sharing.
- **Dashboard renders.** Render any dashboard to PNG, JPEG, PDF, GIF, BMP, or
  TIFF at arbitrary dimensions for e-ink screens, photo frames, and chat
  embeds, on demand or on a schedule. Renders are read-only and never operate
  controls.
- **MCP server.** Operate Karakuri from AI assistants over the Model Context
  Protocol at `/mcp` (authoring flows, inspecting run failures, managing
  controls, connections, devices, and dashboards) under standard API
  permissions plus `api:mcp:use`.
- **Operations.** Prometheus `/metrics`, structured JSON/console logging,
  encrypted age/zstd backups, role-based access control, scoped API keys, and
  live WebSocket event streams.

## Getting started

See [docs/getting-started.md](docs/getting-started.md) for complete setup
instructions and database configuration. Quick starts follow.

### Install a release

Download the archive for your platform (`linux` or `darwin` on `amd64`/`arm64`,
or `windows` on `amd64`) from
[Releases](https://github.com/grmrgecko/karakuri/releases).

On **Linux** (system install):

```sh
tar xzf karakuri-<version>.linux-amd64.tar.gz
cd karakuri-<version>.linux-amd64
sudo ./install.sh
sudo karakuri service install
sudo karakuri service start
sudo -u karakuri karakuri user create admin admin@example.com <password> --admin
```

Open `http://localhost:8080` and sign in. `install.sh` puts the binary in
`/usr/local/bin`, plugins and themes in `/usr/share/karakuri`, a generated
config with random secrets in `/etc/karakuri`, and the database in
`/var/lib/karakuri`. A daily root timer updates system installs automatically;
run `sudo karakuri update` to update immediately.

On **macOS** (or for a non-root user install on Linux), run `install.sh`
without `sudo` because macOS keeps `/usr/share` on the read-only system volume:

```sh
tar xzf karakuri-<version>.darwin-arm64.tar.gz
cd karakuri-<version>.darwin-arm64
./install.sh
karakuri service install
karakuri service start
karakuri user create admin admin@example.com <password> --admin
```

If you downloaded an unsigned macOS build from a browser and macOS blocks it,
clear the quarantine attribute on the unpacked directory:

```sh
xattr -dr com.apple.quarantine karakuri-<version>.darwin-arm64
```

On **Windows**, or to run unpacked from any directory without installing:

```sh
mkdir etc
./karakuri config gen --env=prod > etc/config.yaml
./karakuri user create admin admin@example.com <password> --admin
./karakuri serve
```

Before exposing a hand-generated config on a network, replace the placeholder
`security.jwt_secret` and `security.encryption_key` values in `etc/config.yaml`
with separate runs of `openssl rand -hex 32`. (`install.sh` and Docker generate
fresh secrets automatically.)

### Run with Docker

Save [compose.yaml](compose.yaml) into an empty directory, start it, and
create an admin user:

```sh
docker compose up -d
docker compose exec karakuri karakuri user create admin admin@example.com <password> --admin
```

To use PostgreSQL instead of SQLite, save
[compose.postgres.yaml](compose.postgres.yaml) as `compose.yaml` and create a
`.env` file beside it first:

```sh
echo "KARAKURI_DB_PASSWORD=$(openssl rand -hex 24)" > .env
```

Update Docker installs with `docker compose pull && docker compose up -d`.

Without Compose:

```sh
docker run -d --name karakuri --restart unless-stopped -p 8080:8080 -p 9443:9443 \
  -v karakuri-data:/var/lib/karakuri -v karakuri-config:/etc/karakuri \
  grmrgecko/karakuri
docker exec -it karakuri karakuri user create admin admin@example.com <password> --admin
```

The `grmrgecko/karakuri` image supports `amd64` and `arm64`, generates fresh
secrets on first start, and includes Chromium for dashboard renders.

### Add a remote agent

Download the `karakuri-agent` archive for your host from
[Releases](https://github.com/grmrgecko/karakuri/releases), install it for the
user account it should run as, mint a join token under **Settings > Agents**,
and enroll without `sudo`:

```sh
mkdir -p ~/.local/bin
tar xzf karakuri-agent-<version>.linux-amd64.tar.gz
install karakuri-agent-<version>.linux-amd64/karakuri-agent ~/.local/bin/
karakuri-agent enroll --server karakuri.example:9443 --token <join token> --service
```

Running as a user service gives the agent access to that user's desktop and
lets it update itself. See [docs/agent-nodes.md](docs/agent-nodes.md) for
root/system installs.

To run an agent in Docker (operating inside the container environment):

```sh
docker run -d --name karakuri-agent \
  -e KARAKURI_SERVER=karakuri.example:9443 \
  -e KARAKURI_JOIN_TOKEN=<join token> \
  -v karakuri-agent:/var/lib/karakuri \
  grmrgecko/karakuri-agent
```

## Documentation

The guides in [docs/](docs/) are also published at
[karakuri.moe/docs.html](https://karakuri.moe/docs.html) and bundled inside
the server under **Help**.

### Getting started

- [Installing Karakuri](docs/getting-started.md): Installing with Docker Compose, a release archive, or from source, and using SQLite, PostgreSQL, or MySQL.
- [Home and overview](docs/home.md): The start page, the overview of what needs attention, and pinned dashboards.

### Flows

- [Authoring flow graphs](docs/flow-authoring.md): The flow graph format, port typing, the draft, deploy, and enable lifecycle, triggers, failure handling, and sharing.
- [Scripting](docs/scripts.md): The script node sandbox: what a script reads and returns, what it may reach, and calling nodes from JavaScript, Python, and Bash.
- [AI nodes](docs/ai.md): AI provider connections, the model and agent nodes, tools, memory, and editing flows and dashboards with AI.
- [Agent nodes](docs/agent-nodes.md): Remote agents: enrollment, commands, files, services, and desktop and GUI automation on agent hosts.
- [Browser prompts](docs/browser-prompts.md): Asking a person a question in a browser from a flow and acting on the answer.
- [Network socket nodes](docs/network-sockets.md): TCP, UDP, and WebSocket connections, framing, replies, and limits.

### Dashboards

- [Authoring dashboards](docs/dashboard-authoring.md): Dashboard layout, sections, pages, themes, variables, commands, and widget configuration.
- [What a dashboard exposes](docs/dashboard-security.md): What viewers of a shared or public dashboard can read and operate, renders, and render keys.

### Devices and integrations

- [Home Assistant](docs/homeassistant.md): Areas, floors, devices, and labels from Home Assistant, targeting rooms from flows, and its entities as devices.
- [openHAB](docs/openhab.md): The openHAB connection, items as devices, and the item trigger, command, and read nodes.
- [ESPHome](docs/esphome.md): Connecting ESPHome nodes, their entities as devices, node actions, and limits.
- [Frigate NVR](docs/frigate.md): Frigate cameras on dashboards, detection and review triggers, images, and camera switches.
- [Device auto import](docs/device-auto-import.md): Adding the devices a connection reports automatically, Home Assistant MQTT discovery, filters, and removing devices no longer reported.
- [The state script](docs/mqtt-device-state-script.md): The MQTT device state script: reading one message into the values it carries.
- [The payload script](docs/mqtt-device-payload-script.md): The MQTT device payload script: turning one control change into a topic and payload.
- [Notification services](docs/notifications.md): Notification providers, endpoints, sending from flows, and delivery behavior.
- [Time-series connections and history](docs/timeseries.md): Prometheus, InfluxDB, PostgreSQL, and Home Assistant history queries, history forwarding, and chart data.
- [Energy](docs/energy.md): Energy sources, groups, tariffs and costs, solar, charts, flow nodes, and history import.

### Administration

- [Server configuration](docs/configuration.md): Where the server reads its settings, environment overrides, secrets, and every key.
- [Backup](docs/backup.md): What a backup holds, the schedule, restoring, moving between databases, and permissions.
- [Event log](docs/events.md): What the event log records, actors, retention, permissions, and the event nodes.
- [MCP](docs/mcp.md): Connecting MCP clients, API keys and their limits, the tools, and editor chat.
- [Plugins](docs/plugins.md): Writing plugins: the manifest, nodes, connections, widgets and their scope, and securing plugin routes.

## Operational notes

- **Configuration.** Karakuri searches `etc/config.yaml` beside the binary,
  then `~/.config/karakuri/config.yaml` (`%AppData%\karakuri\config.yaml` on
  Windows), then `/etc/karakuri/config.yaml`. Any key can be overridden via
  `KARAKURI_<SECTION>_<KEY>` environment variables (such as
  `KARAKURI_SERVER_PORT=9090`). See [docs/configuration.md](docs/configuration.md).
- **Ports.** `8080` serves the web UI and API; `9443` accepts remote agents.
- **Automatic updates.** Servers and agents running as services check for new
  releases daily and roll back if the new binary fails to start. System server
  installs update via a root systemd timer so the `karakuri` service account
  never needs write access to root-owned binaries. Run `karakuri update` or
  `karakuri-agent update` to update manually.
- **Unsandboxed agents.** Agent nodes run with all privileges of the OS account
  running `karakuri-agent`.
- **Dashboard renders.** Require Chrome or Chromium on the server (bundled in
  the Docker image).
- **Server file nodes.** Restricted to `storage.roots`, defaulting to
  `<data directory>/files`.
- **Observability.** `/metrics` exposes Prometheus metrics, `/health` serves
  liveness checks, and `/api/docs` serves interactive OpenAPI documentation.
- **Home Assistant Assist.** Install the custom integration from
  [karakuri-assist](https://github.com/grmrgecko/karakuri-assist) (or from the
  `karakuri-assist-<version>.zip` attached to each release) to expose flows as
  Home Assistant Assist conversation agents.
- **Desktop CLI.** `karakuri-auto` is a standalone CLI for local keyboard,
  mouse, screen, window, and clipboard automation, released in its own archive.
  Run `karakuri-auto describe` to inspect detected desktop backends.

## Building from source

Requires Go (see `go.mod` for minimum version) and Node.js with npm. All builds
and tests run through the Makefile.

### Development

`make dev` produces an unoptimized development build with Svelte runtime checks
and source maps, linking `build/etc/config.yaml` to `build/etc/config.dev.yaml`
(debug console logging and permissive CORS; editor traces remain disabled
unless you set `mcp.assistant_trace_dir`).

```sh
make dev                          # everything
make dev TARGET=server            # server only
make dev TARGET=frontend          # frontend, and the server that embeds it
make dev TARGET=agent             # agent only; GOOS and GOARCH cross-compile it
make dev TARGET=auto              # karakuri-auto only
./build/karakuri user create admin admin@example.com <password> --admin
```

On Linux, a full or server build installs the user unit `karakuri-dev.service`.
Restart it with `systemctl --user restart karakuri-dev.service`. Elsewhere, run
`./build/karakuri serve`. Because the frontend is embedded into the server
binary, frontend changes require a rebuild and restart.

### Production

```sh
make                                # optimized build of everything into build/
sudo make install                   # runs install.sh on build/, same as a release
sudo karakuri service install
sudo karakuri service start
```

`karakuri service` supports `install`, `start`, `stop`, `restart`, `status`,
and `uninstall` across systemd, OpenRC, SysV, launchd, and Windows Service
Control Manager (`--scope` and `--user` override defaults).

### Tests

```sh
make test                        # all unit-test groups
make test TARGET=server          # server, shared packages, plugins, and Home Assistant
make test TARGET=frontend        # Svelte type and consistency checks
make test TARGET=agent           # agent command and node packages
make test TARGET=automation      # automation command and standalone module
make test-integration            # boots the server and runs a flow over HTTP
```

`make test` requires no running services or installed files.

### Docker images

```sh
make docker                # server image from local checkout (host arch)
make docker-agent          # agent image from local checkout (host arch)
make docker-release        # multi-arch grmrgecko/karakuri from dist/ archives
make docker-agent-release  # multi-arch grmrgecko/karakuri-agent from dist/ archives
make docker-push           # push the server image
make docker-agent-push     # push the agent image
```

Release images bundle `linux/amd64` and `linux/arm64` under one tag (requires
`docker buildx`, the containerd image store, and binfmt emulation for the
non-host arch; pass `DOCKER_PLATFORMS=linux/amd64` to build a single platform).
Set `DASHBOARD_RENDERS=0` to omit Chromium from the server image (shrinking it
from about 1.5 GB to 450 MB). Set `PYTHON_SCRIPTS=0` on any `make` target to
omit the 26 MB CPython WASI module (JavaScript and Bash scripts still work).

### Website

`website/` contains the plain HTML/CSS/JS site for `karakuri.moe`. Run
`make website` before publishing to render `docs/` into `website/docs.html`
using `tools/website-docs/`. Run `make website-og` to regenerate
`website/assets/og-image.png` from `tools/website-og/card.html` via Chromium.

### Releases

[Karakuri Assist](https://github.com/grmrgecko/karakuri-assist) is pinned as a
git submodule at `homeassistant/`. Run
`git submodule update --init -- homeassistant` after cloning before running
full server tests or building a release. For a new release, update the
integration's manifest version in its own repository and commit the matching
submodule revision here.

```sh
make snapshot   # build all release archives into dist/ without publishing
make release    # publish tagged release (requires .release-env with GITHUB_TOKEN)
```

Both targets cross-compile in a container, so Go, Node.js, and Docker are the
only required tools. `make release` requires a clean working tree and a tag on
`HEAD` matching `VERSION`.

macOS release binaries are signed with a Developer ID and notarized during the
Linux build when `.signing/` (git- and Docker-ignored) contains:

| File | Contents |
| --- | --- |
| `developer-id.p12` | Developer ID Application certificate and private key |
| `developer-id.p12.password` | Password used to export the `.p12` |
| `notary-api-key.json` | App Store Connect API key for notarization |

Export the certificate and key from Keychain Access (if creating the `.p12`
with OpenSSL 3, pass `-legacy`). Create an App Store Connect API key with the
Developer role under **Users and Access > Integrations** and encode it:

```sh
docker run --rm -v "$PWD:/src" -w /src --entrypoint rcodesign karakuri-cross:v1.26.5 \
    encode-app-store-connect-api-key -o .signing/notary-api-key.json \
    <issuer ID> <key ID> AuthKey_<key ID>.p8
```

Without the certificate, macOS binaries are left unsigned; without the API key,
they are signed without notarization. Pass `MACOS_NOTARIZE=0` to skip Apple
notarization during snapshots.

## Specifications

Product specifications and design plans are indexed in
[specs/README.md](specs/README.md). The standalone automation library keeps its
own in [automation/specs/README.md](automation/specs/README.md). See
[specs/spec-kit.md](specs/spec-kit.md) for the Spec Kit workflow.
