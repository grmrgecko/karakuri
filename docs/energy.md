# Energy

Karakuri aggregates energy and power readings from smart plugs, meters, and
Home Assistant sensors into hourly usage, calculates costs from your tariffs,
and exposes the results to dashboard charts and flow nodes. Hourly rollups are
stored in Karakuri's own database, so no external time-series database is
required. If a source is a Home Assistant entity or forwards its history to
Prometheus or InfluxDB, Karakuri can also backfill hours missed while the
server was offline.

Manage energy tracking under **Settings > Energy**, or use the REST endpoints
and MCP tools listed at the end of this guide.

## Sources

Each energy source tracks a single reading:

| Field | Description |
| --- | --- |
| Reads | A Karakuri device (one state attribute, default `value`), a control, or a Home Assistant entity (state or attribute). |
| Measures | **Energy** for cumulative meters (`Wh`, `kWh`, or `MWh`) or **Power** for instantaneous draw (`W`, `kW`, or `MW`). Matching is case-insensitive, except `mW` and `mWh` (milliwatts) are rejected so they are never misread as megawatts. |
| Role | **Consumer** (plug, circuit, or appliance), **Whole house**, **Grid import**, **Grid export**, or **Solar production**. At most one source can be **Whole house**. |
| Gap limit | Longest silence Karakuri bridges before treating it as a gap, from 60 seconds to 7 days (defaults: 15 minutes for power, 6 hours for energy). |
| Plausible maximum | Upper bound on draw used to filter meter glitches (default `25 kW`). |

Click **Suggest sources** to discover devices, number controls, and Home
Assistant sensors with energy or power units, plus Zigbee2MQTT-style devices
whose state contains `energy` or `power`.

### How readings become usage

For a cumulative energy meter, Karakuri takes the delta between consecutive
readings and apportions it by elapsed time across the spanned hours:

- A drop smaller than 1% of the reading or smaller than 0.01 kWh is ignored as
  noise.
- A larger drop is treated as a meter reset (for example, a plug losing power).
  Karakuri counts the new reading from zero and marks the source state `reset`.
- An implied power draw above the plausible maximum is rejected as a glitch
  (state `rejected`). After three consecutive rejected readings, Karakuri
  accepts the new baseline in case the meter was physically replaced.
- When a silence exceeds the gap limit, Karakuri tries to backfill the silent
  hours from history once those hours close (including the boundary hours). If
  no history is available, the total delta lands in the hour of the next
  reading and is marked carried.

For an instantaneous power sensor, usage is computed from the average of each
consecutive pair of readings multiplied by the elapsed time. Silences longer
than the gap limit contribute nothing. Readings that are `unavailable` or
non-numeric contribute nothing and mark the source `unavailable`.

Karakuri flushes hourly rollups and each meter's last reading every 30 seconds,
preserving cumulative usage across restarts. Readings with future timestamps or
timestamps older than 24 hours are ignored.

### Whole-house calculations

The house total comes from the **Whole house** source if one is configured;
otherwise from `grid import + solar production - grid export` if those exist;
otherwise from the sum of all **Consumer** sources. **Untracked** usage is
`house total - sum of consumers` (clamped at zero). **Solar used at home**
(self-consumption) is `production - export`, and **solar share** is
self-consumption divided by the house total.

## Groups

Groups sum a set of sources (such as a room or breaker circuit). Changing a
group's members takes effect going forward; previously recorded hours retain
the grouping they had when recorded.

## Tariffs

A tariff defines a currency, an effective start date, and an electricity rate
per kWh. The rate can be a flat rate, time-of-use periods, or a number control
updated by a flow. Time-of-use periods specify ISO weekdays (Monday = 1) and
local start/end times that cover every hour of the week exactly once (`00:00`
as an end time means midnight; periods crossing midnight are split into two). A
tariff can also define a daily fixed charge and an export credit per exported
kWh. Negative rates are supported.

Each recorded hour stores the rate active during that hour. Meter usage
spanning server downtime is distributed across the missed hours and priced at
each hour's rate (except under a rate control, where historical control
averages are unavailable). Creating, editing, or deleting a tariff reprices all
recorded hours it covers without altering recorded kWh usage.

With a rate-control tariff, each hour is priced at the control's average value
during that hour. Because future control values are unknown, cheapest-window
queries are unavailable under a rate-control tariff.

Source and group cost equals usage multiplied by the active rate. House energy
cost uses grid import when an import source exists, and house usage otherwise.
House total cost subtracts export credit and adds the daily fixed charge.

## Time zone and week start

Hours, days, and tariff periods use the configured energy time zone (defaulting
to the server's time zone). Weeks begin on the configured first day of the
week. Daylight saving transitions produce 23-hour or 25-hour days.

## Charts

Dashboard Chart widgets read energy data from the built-in **Energy**
connection (`connectionId: "energy"`) with language `energy`:

```json
{"refId":"A","connectionId":"energy","language":"energy",
 "energy":{"targets":["house","group:<id>","source:<id>","untracked","solar"],
           "measure":"usage","period":"day"},"format":"time_series"}
```

- `measure`: `usage`, `cost`, `total_cost`, `export_credit`, `daily_charge`,
  `import`, `export`, `production`, `self_consumption`, or `solar_share`.
- `period`: `hour`, `day`, `week`, `month`, or `auto` (derived from the chart's
  range).

Calendar-aligned ranges such as `now/d` round in the energy time zone, and
`now/w` aligns to the configured week start. Each target becomes one series;
format `table` returns one row per target with its total for pie and bar
charts. Returned field units are `kwatth`, `currency<CODE>` (such as
`currencyUSD`), or `percent`. Placed charts grant dashboard viewers access to
their queries automatically, without requiring direct permissions on the
underlying sources.

Click **Create energy dashboard** (or call `create_energy_dashboard` over MCP)
to generate a standard dashboard containing:

- Today, this week, and this month usage and total cost.
- 30 days of daily usage.
- A breakdown by group (or by source when no groups exist) including untracked
  usage.
- A table of all sources.
- Hourly production, import, export, and self-consumption charts when a solar
  source is configured.

## Flows

Energy flow nodes are in the **Energy** folder:

- **Energy Usage** (`energy-usage`) returns kWh and cost for a target over
  today, yesterday, this week, this month, the past N hours, or a custom range.
  House cost includes fixed charges and export credits. Power sources also
  report current draw as `power_w`. Enable **Compare with usual** to include
  `usual_kwh` (the average over the same span on the four previous matching
  weekdays) and `ratio` for anomaly alerts.
- **Energy Price** (`energy-price`) returns the active rate and period now or
  at a given timestamp, along with `ends_at` for the next rate change. It can
  also find the cheapest contiguous window of a given duration within a range,
  returning `{start, end, average_rate, currency}` (for example, to schedule an
  appliance to finish before 07:00).
- **Energy Price Period** (`energy-price-period`) triggers at each tariff
  period boundary with `{period, rate, currency, starts_at, ends_at,
  previous_period}` (plus `export_rate` when the tariff defines an export
  credit). Boundaries missed while the server was offline can catch up up to
  one week back according to the node's missed-deadline settings, and no
  boundary fires twice.

## Filling and importing history

Home Assistant entity sources backfill from Home Assistant's hourly long-term
statistics (using cumulative deltas for energy meters and hourly means for
power sensors). Because Home Assistant does not store statistics for entity
attributes, attribute-based sources cannot backfill and carry usage across
silences instead. Because Home Assistant statistics align to UTC hours, time
zones with 30-minute or 45-minute offsets split each UTC hour proportionally
across the two overlapping local hours.

Controls and Karakuri devices backfill by replaying their forwarded Prometheus
or InfluxDB series through the same meter rules. Backfilling never overwrites
hours recorded live, except the two partial boundary hours where a silence
started and ended.

Click **Import history** on a source (or call `import_energy_history`) to
import up to 400 days of past data in the background, one day at a time, with
progress displayed on the source.

## REST and MCP

Reading energy data requires `api:connections:read`, editing requires
`api:connections:write`, and generating the preset dashboard requires
`api:dashboards:write`.

| REST | MCP |
| --- | --- |
| `GET, POST /api/energy/sources`, `PUT, DELETE /api/energy/sources/{id}` | `list_energy_sources`, `save_energy_source`, `delete_energy_source` |
| `GET /api/energy/candidates` | `list_energy_candidates` |
| `POST /api/energy/sources/{id}/import` | `import_energy_history` |
| `GET, POST /api/energy/groups`, `PUT, DELETE /api/energy/groups/{id}` | `list_energy_groups`, `save_energy_group`, `delete_energy_group` |
| `GET, POST /api/energy/tariffs`, `PUT, DELETE /api/energy/tariffs/{id}` | `list_energy_tariffs`, `save_energy_tariff`, `delete_energy_tariff` |
| `GET, PUT /api/energy/settings` | |
| `GET /api/energy/rollups?target=&measures=&from=&to=&period=` | `get_energy_rollups` |
| `GET /api/energy/price?at=`, `GET /api/energy/price/cheapest?hours=&from=&to=` | `get_energy_price`, `find_cheapest_energy_window` |
| `POST /api/energy/preset` | `create_energy_dashboard` |
| `POST /api/connections/energy/timeseries/query` | `query_timeseries` with `connection_id: "energy"` |

Deleted sources retain their historical rollups for 30 days before permanent
removal.

## Limits

| Limit | Value |
| --- | --- |
| Sources | 200 |
| Groups | 50 |
| Flush interval | Every 30 seconds |
| History import | Up to 400 days |
| Cheapest window | 15 minutes to 48 hours over REST/MCP (1 minute to 7 days in the flow node), within a 7-day search window |
| Rollup query | 10,000 periods |

Energy tracking covers electricity only (not gas or water). Karakuri does not
fetch utility price feeds directly; use a flow to write dynamic supplier rates
into a rate control.
