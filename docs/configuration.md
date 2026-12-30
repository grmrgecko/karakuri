# Server configuration

Karakuri reads `config.yaml` from the first path that exists:

1. `etc/config.yaml` next to the `karakuri` binary
2. `~/.config/karakuri/config.yaml` (or `%AppData%\karakuri\config.yaml` on Windows)
3. `/etc/karakuri/config.yaml`

Both `install.sh` and the Docker image generate a config file with random
secrets on first run. Restart the server after editing `config.yaml`.

Every setting can also be passed as an environment variable named
`KARAKURI_<SECTION>_<KEY>` in uppercase. For example, `KARAKURI_SERVER_PORT=9090`
sets `server.port`. Environment variables override `config.yaml`.

## Writing a configuration by hand

Run `karakuri config gen --env=prod` to print a complete config file with
production defaults. The generated file contains placeholder values for
`security.jwt_secret` and `security.encryption_key`. Replace both before
exposing the server on a network:

```sh
openssl rand -hex 32   # run once for each secret
```

Set `security.encryption_key` before saving any connections. Stored credentials
are encrypted with this key, so changing it later makes them unreadable. To
switch keys on an existing installation, use `karakuri config rotate-key`.

## Keys

| Section | Key | Default | Description |
| --- | --- | --- | --- |
| server | host | `0.0.0.0` | Address the web interface and API bind to. |
| server | port | `8080` | Port for the web interface and API. |
| server | base_url | `http://localhost:8080` | External URL used for links and dashboard renders. |
| server | read_timeout / write_timeout | `30` | HTTP read and write timeouts in seconds. |
| server | shutdown_timeout | `15` | Graceful shutdown wait for in-flight HTTP requests in seconds. |
| server | cors_origins | `*` (`""` in generated production configs) | Comma-separated browser origins allowed to call the API. |
| server | trust_proxy | `false` | Trust proxy forwarding headers from peers listed in `trusted_proxies`. |
| server | trusted_proxies | `127.0.0.1/32,::1/128` | Comma-separated reverse proxy IP addresses or CIDRs. |
| database | type | `sqlite` | Database engine: `sqlite`, `postgres`, or `mysql`. |
| database | path | `<data directory>/karakuri.db` | SQLite database file path. |
| database | dsn | unset | Connection string for PostgreSQL or MySQL. |
| database | max_open_conns / max_idle_conns | `25` / `5` | Database connection pool limits. |
| database | conn_max_lifetime | `300` | Maximum lifetime of a pooled database connection in seconds. |
| security | jwt_secret | generated | Secret used to sign session tokens. |
| security | jwt_expiry | `3600` | Access token lifetime in seconds. |
| security | refresh_expiry | `86400` | Idle session lifetime in seconds. |
| security | bcrypt_cost | `12` | Password hashing cost factor. |
| security | frame_origins | empty | Origins allowed to embed Karakuri pages in an iframe (such as `https://ha.example.com`), as a YAML list or comma-separated `KARAKURI_SECURITY_FRAME_ORIGINS`. Running Home Assistant connections register their own origins automatically, so only add extra origins here. See [Home Assistant](homeassistant.md#pages-inside-home-assistant). |
| security | home_assistant_origin | empty | Legacy single-origin form of `frame_origins`; still accepted and merged into it. |
| security | encryption_key | generated | Key used to encrypt stored connection credentials and secrets. |
| security | max_upload_size | `1073741824` | Maximum upload size for a dashboard widget file in bytes (1 GiB). |
| logging | level | `info` | Log level: `debug`, `info`, `warn`, or `error`. |
| logging | format | `json` | Log output format: `json` or `console`. |
| engine | max_parallel_nodes | `4` | Maximum nodes a single run executes concurrently. Waiting nodes release their slot. |
| engine | max_concurrent_runs_per_flow | `10` | Maximum concurrent runs per flow (`0` for unlimited). |
| engine | default_run_timeout | `300` | Run timeout in seconds, excluding time spent parked in waits (`0` disables it). |
| script | network | `full` | Outbound HTTP policy for script helpers: `full`, `bogons` (public IPs only), or `none`. |
| script | timeout | `30` | Maximum execution time for one script in seconds. |
| script | max_output | `262144` | Maximum captured console output per script in bytes (256 KiB). |
| script | max_http_requests | `20` | Maximum HTTP requests per script execution. |
| script | max_http_response | `8388608` | Maximum bytes read from a single HTTP response (8 MiB). |
| script | memory_limit_mb | `256` | Memory cap per script in MiB where the runtime supports limiting memory. |
| script | python_enabled | `true` | Enable Python in the script node. |
| script | python_wasm | unset | Path to the CPython WebAssembly module when stored outside the default runtimes directory. |
| storage | roots | `<data directory>/files` | Directories accessible to server file nodes. Set to `[]` to disable file access, or `["/"]` to allow the entire filesystem. |
| storage | max_read_size | `8388608` | Maximum bytes a server Read File node will read (8 MiB). |
| location | latitude / longitude | `0` / `0` | Default coordinates for sunrise and sunset schedules. When left at `0` / `0`, each schedule node must set its own coordinates. |
| render | workers | `2` | Maximum concurrent dashboard renders. |
| render | timeout | `30` | Time limit for one render in seconds. |
| render | max_queue_size | `workers * 4` | Maximum queued render jobs; requests past this limit are rejected. |
| render | browser_path | unset | Explicit path to the Chrome or Chromium binary when it is not in a standard location. |
| render | storage_path | `<data directory>/renders` | Directory for rendered dashboard images. |
| render | retain | `3600` | How long one-off renders stay on disk in seconds. Scheduled renders remain until replaced by the next run. |
| theme | default | `catppuccin-mocha` | Default dashboard theme when neither the user nor the dashboard specifies one. |
| plugins | paths | unset | Directories scanned for plugins. When unset, Karakuri uses `plugins/` beside the binary if it exists, or else checks `~/.config/karakuri/plugins`, `~/.local/share/karakuri/plugins`, `/etc/karakuri/plugins`, and `/usr/share/karakuri/plugins`. Set to `[]` to disable external plugins. |
| plugins | health_interval | `30` | Interval in seconds between plugin process health checks. |
| plugins | shutdown_timeout | `10` | Seconds to wait for plugin processes to exit cleanly on shutdown. |
| agents | listen | `0.0.0.0:9443` | Listen address for remote agents. Leave empty to disable the agent hub. |
| agents | enroll_ttl | `900` | Join token lifetime in seconds. |
| agents | cert_ttl | `7776000` | Agent client certificate lifetime in seconds (90 days) before renewal. |
| mcp | enabled | `true` | Serve the Model Context Protocol endpoint at `/mcp`. |
| mcp | assistant_trace_dir | unset | Directory for editor chat debug traces. Traces contain prompts and tool data, so leave this unset during normal operation. |
| ai | model_catalog_url | `https://models.dev/api.json` | URL polled hourly for model context windows and output limits. Leave empty to use only the bundled catalog. |
| update | enabled | `true` in generated production configs, otherwise `false` | Install newer releases automatically when running as a service. |
| update | prerelease | `false` | Include pre-release versions when checking for updates. |
| update | notify | `true` | Report newer releases on the overview and in the event log when self-updates are off (such as in Docker). |
| update | allow_downgrade | `false` | Allow an older release to start against a database written by a newer release. |

Dashboard renders open the dashboard via `server.base_url`, so set it to an
address the Karakuri server itself can reach in addition to browsers.

## Automatic updates

When `update.enabled` is true and Karakuri runs as a service, it checks GitHub
releases once a day. If a newer release exists, it downloads the matching
archive, verifies the checksums, confirms the new binary starts, and replaces
the binary along with the adjacent plugins, themes, and Python runtime. It then
exits so the service manager launches the new version. If the new version fails
to stay up across three starts, the updater restores the previous files and
restarts the old version. Every update attempt and failure is recorded in the
event log.

User installs (under a home directory) and unpacked archives update themselves
directly. On Linux, a system install created with `sudo ./install.sh` is owned
by root while the service runs as `karakuri`, which cannot overwrite root-owned
files. To handle that, `sudo karakuri service install` creates a
`karakuri-update.timer` unit that runs `karakuri update --scheduled` as root
once a day. The timer exits without changing anything while `update.enabled` is
false, so `config.yaml` still controls whether updates run. After swapping the
files, the timer restarts the service and monitors it for 30 seconds; if it
fails to start or exits during that window, the previous files are restored and
the service restarts on them. Inspect past runs with
`journalctl -u karakuri-update`. On OpenRC or SysV systems without systemd, add
`karakuri update --scheduled` to root's crontab instead.

Manual update commands:

- `karakuri update`: check and install a newer release immediately.
- `karakuri update --check`: check whether a newer release is available without installing it.
- `karakuri update --prerelease`: include pre-releases for this run.
- `karakuri update --force`: download and reinstall the latest release even if it matches the running version, useful for repairing damaged binaries or plugins.

Run these commands as the user who owns the installation (`sudo karakuri update`
for a system install). When a service is installed, `karakuri update` restarts
it with the same 30-second health check and rollback behavior as the timer.
Development builds and Docker images never self-update.

### Every upgrade, however it arrives

The following rules apply to every upgrade, whether it came from the built-in
updater, a manual archive install, or a new container image:

- **Pre-upgrade database copy.** When a newer release starts against a database
  last used by an older release, it backs up the database before applying
  migrations. If scheduled backups have a stored passphrase, Karakuri writes a
  standard encrypted backup archive to the backup directory, restorable with
  `karakuri backup restore` on either release. Without a stored passphrase,
  SQLite databases are copied into `<data directory>/pre-update/` (keeping the
  three newest copies); to roll back, stop the server and copy one of those
  files over `karakuri.db`. PostgreSQL and MySQL databases are only backed up
  before upgrades when scheduled backups are configured. If a new release fails
  and restarts repeatedly, the pre-upgrade copy is taken only once.
- **Event log entry.** After the new release begins serving, Karakuri logs
  `Updated from X to Y` in the event log along with the backup path. If the
  pre-upgrade copy fails, Karakuri logs a warning and continues the upgrade.
- **Downgrade protection.** An older release refuses to start against a database
  modified by a newer release because the schema or stored data may be
  incompatible. Either return to the newer release or restore the pre-upgrade
  backup. Only enable `update.allow_downgrade` if you intentionally want to run
  an older binary against a newer database despite potential data mismatches.
- **Update notifications.** When `update.notify` is true on an installation that
  does not self-update, Karakuri checks daily and logs a notice in the event log
  and on the overview whenever a newer release is published.
