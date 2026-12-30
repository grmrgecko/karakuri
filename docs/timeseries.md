# Time-series connections and history

Karakuri does not maintain its own general-purpose time-series store. Instead,
it queries and writes to Prometheus, InfluxDB, or PostgreSQL instances you
already run, and reads history from Home Assistant's recorder. For plotting
these queries on dashboards, see [Charts](dashboard-authoring.md#charts).

## Connections

Configure time-series connections under **Settings > Connections**. Writing is
disabled by default on all writable connection kinds and must be turned on per
connection:

| Kind | Reads | Writes | Notes |
| --- | --- | --- | --- |
| `prometheus` | PromQL | Remote write (enable **Write history**) | Also works with Thanos, Mimir, Cortex, and VictoriaMetrics. Prometheus requires `--web.enable-remote-write-receiver`. Custom headers (such as `X-Scope-OrgID`) apply to every request. |
| `influxdb` | InfluxQL (v1, v2, v3), Flux (v2), SQL (v3) | Line protocol (enable **Allow writing**) | InfluxQL on v2 uses the bucket's DBRP mapping. VictoriaMetrics, QuestDB, and Telegraf accept v1 line-protocol writes. |
| `postgres` | SQL in a read-only transaction | Inserts into one table, default `karakuri_history` (enable **Write history**) | The first write creates the table, converting it into a TimescaleDB hypertable if the extension is installed. |
| `homeassistant` | Recorder history and long-term statistics | None | Uses your existing Home Assistant connection. History queries cover up to 31 days and 50 entities per query. |
| `energy` | Energy rollups (`energy` query language) | None | Built-in connection with no configuration. Reads hourly usage, cost, and solar data from energy tracking. See [Energy charts](energy.md#charts). |

Every query accepts a time range (`now-6h`, `now-1d/d`, RFC 3339, or Unix
milliseconds) and a maximum number of data points, which determines
`$__interval`. Supported query macros:

| Macro | Languages | Expands to |
| --- | --- | --- |
| `$__from`, `$__to` | All | Range start and end in Unix milliseconds |
| `$__interval`, `$__interval_ms` | All | Step size (`range / maxDataPoints`, rounded) |
| `$__range`, `$__range_s`, `$__range_ms` | All | Total length of the range |
| `$__rate_interval` | All | `max(interval + scrape, 4 * scrape)` using the Prometheus connection's scrape interval (default `15s`) |
| `$__timeFilter(col)`, `$__timeGroup(col, 5m)`, `$__timeGroupAlias(col, 5m)`, `$__timeFrom()`, `$__timeTo()`, `$__unixEpochFilter(col)`, `$__unixEpochFrom()`, `$__unixEpochTo()` | SQL | PostgreSQL time filter and grouping expressions |
| `$timeFilter` | InfluxQL | `time >= ...ms and time <= ...ms` |
| `v.timeRangeStart`, `v.timeRangeStop`, `v.windowPeriod` | Flux | RFC 3339 timestamps and window duration |

Queries return a list of series with typed fields and Unix millisecond
timestamps. Results are capped at 100,000 values (marked `truncated: true` if
cut off) and time out after the connection's configured timeout (default 30
seconds).

## Flow nodes

- **Time series query** executes a query and outputs `{series, value,
  truncated, interval_ms}`. When a reduction (`last`, `first`, `min`, `max`,
  `mean`, `sum`, `count`, or `delta`) is configured, `value` holds the first
  series reduced to a single number. Network or unreachable-database errors are
  retryable; rejected queries fail without retrying.
- **Time series write** writes either one point (metric, labels, value, and
  optional timestamp) or an array under `payload.points`. By default, the node
  succeeds once points are queued. Enable **Wait for delivery** to wait until
  the database accepts the write, failing retryably without buffering on error.

Both nodes are also callable from scripts through the script SDK.

## History forwarding

Configure **Settings > History forwarding** to record values automatically
without building flows. Each forward selects its sources and one or more
writable destinations:

- Specific controls or all controls.
- Specific MQTT devices or all devices.
- Home Assistant entities on a connection matching include globs and not
  matching exclude globs (`*` matches any sequence of characters), recording
  entity state along with either specified or all numeric attributes.

The control and MQTT device editors also include a **Record history** shortcut
that creates a forward for that single item.

Default metric and label layout:

| Source | Metric | Labels |
| --- | --- | --- |
| Control | `karakuri_control` | `id`, `name`, `attribute` |
| MQTT device | `karakuri_mqtt_device` | `id`, `name`, `attribute` |
| Home Assistant | `karakuri_ha_entity` | `entity_id`, `domain`, `friendly_name`, `connection`, `attribute` (`state` for main state), `unit` |

Forwards can override the metric name and attach extra labels. Each attribute
of a composite control or device message is written as its own series. Numbers
are stored numerically, booleans as `1`/`0`, and datetimes as Unix seconds (or
seconds since midnight for time-only controls). InfluxDB and PostgreSQL store
text and dropdown values as a string `state`. Because Prometheus stores numeric
samples only, dropdown values become one series per option labeled `state` (`1`
for the active option, `0` for the rest) and plain text values are skipped.
Home Assistant `unavailable` and `unknown` states are skipped.

Because Prometheus marks series stale after five minutes without a sample,
Karakuri re-sends each series' latest value to Prometheus destinations every 60
seconds (configurable via the connection's **Heartbeat**). InfluxDB and
PostgreSQL receive points only on change unless a heartbeat is configured. If a
destination starts after forwards have already loaded, or has a heartbeat added
later, Karakuri sends the current value of every selected series within 30
seconds.

## Buffering

History forwards and **Time series write** nodes share one batch queue per
writable connection, flushed once per second. When a destination is
unreachable, Karakuri spools pending points to disk under
`<data directory>/history-spool/<connection>` and retries with backoff from 1
to 60 seconds. Spool files survive restarts and drain oldest first. The default
spool cap is 64 MiB; past that limit, the oldest points are dropped and counted
as discarded.

If a database rejects a batch as malformed, Karakuri drops that batch and
increments the rejected counter. Errors caused by destination state stay
buffered and retry, including HTTP 401, 403, or 404 (such as a revoked token,
missing bucket, or disabled remote-write receiver) and PostgreSQL permission
errors. Disabled connections or connections with writing turned off receive and
buffer nothing; deleting a connection deletes its spool.

Delivery metrics (buffered points and bytes, written, discarded, rejected, and
skipped counts, plus last error and last success) appear on the connection
status, on the History forwarding page, via MCP `get_history_status`, and as
`karakuri_history_*` Prometheus metrics. Delivery is at-least-once: PostgreSQL
ignores duplicate rows, and InfluxDB and Prometheus overwrite identical
samples.

## REST and MCP

| Purpose | REST | MCP |
| --- | --- | --- |
| Query | `POST /api/connections/{id}/timeseries/query` | `query_timeseries` |
| Metadata | `GET /api/connections/{id}/timeseries/metadata?kind=` | `list_timeseries_metadata` |
| Forwards | `GET/POST /api/history/forwards`, `PUT/DELETE /api/history/forwards/{id}` | `list_history_forwards`, `save_history_forward`, `delete_history_forward` |
| Writer status | `GET /api/history/status` | `get_history_status` |
| Chart data | `POST /api/dashboards/{id}/widgets/{widgetId}/chart` | `get_chart_data` |

Queries and metadata lookups require `api:connections:read`; managing forwards
requires `api:connections:write`.
