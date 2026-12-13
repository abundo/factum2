# Native monitoring (lab)

M3–M7 vertical slice: SNMP IF-MIB counters into VictoriaMetrics, active
checks (ICMP/TCP/HTTP/DNS/plugins), optional weathermap preference for
native series, alert lifecycle (incidents / silences / outbox), dashboards /
SLA, and production-oriented hardening docs (collector rollout, backup,
self-metrics). Feature flags `native_monitor_enabled`,
`active_checks_enabled`, `native_alerts_enabled`,
`native_notifications_enabled`, and `native_dashboards_enabled` are **off**
by default. Do not enable on production or against `:8090`.

## Lab components

| Piece | Role |
|---|---|
| `factum2-monitor` | Reconcile inventory → `monitor_*`, embed collector for small sites, outbox workers; `drain` / `reassign` |
| `factum2-collector` | Dedicated collector binary (SNMP + active checks; ADR-08) |
| VictoriaMetrics OSS | Lab compose service `victoriametrics` on host port **18428** (always) |
| systemd units | `examples/factum2-monitor.service`, `factum2-collector.service` (copied by install.py, **not** enabled) |
| Settings | See M3–M6 flags below |

Related:

- Cutover / dual-run / rollback: [monitoring-cutover.md](monitoring-cutover.md)
- Ops, capacity, runbooks, HA MVP: [monitoring-ops.md](monitoring-ops.md)
- Backup / restore checklist (RPO/RTO placeholders): [monitoring-backup.md](monitoring-backup.md)

Worker hub `command` is **not** used for continuous collection.

**HA:** MVP is a supervised single monitor. Multiple processes alone are not HA.

## Bring-up (lab only)

1. Migrate the **lab** DB (never production):

   ```sh
   go run ./cmd/web migrate -f dev/factum2.yaml
   # or: go run ./cmd/monitor migrate -f <lab factum2.yaml>
   ```

2. Start lab compose (includes VictoriaMetrics):

   ```sh
   make -C . dev-up
   # VM UI/API: http://127.0.0.1:18428
   ```

3. Admin → Settings → Factum: enable **Native monitoring (lab)**, set
   VictoriaMetrics URL to `http://127.0.0.1:18428` (from the host) or
   `http://victoriametrics:8428` if the monitor runs inside compose.

4. Ensure lab devices have `snmp_community` and a management IPv4 or IPv6,
   and preferably `cf_monitor_grafana` (native cohort).

5. Run the monitor (host, against lab DB):

   ```sh
   go run ./cmd/monitor reconcile -f <lab factum2.yaml>
   go run ./cmd/monitor start -f <lab factum2.yaml> --interval 60s
   ```

   Or poll once with the collector binary:

   ```sh
   go run ./cmd/collector start -f <lab factum2.yaml> --once
   ```

6. Open a weathermap in View mode. Edge samples with native series show
   `provider: "native"`; missing native data falls back to Prometheus (M2).
   Node `native` status reflects active-check summaries when enabled.

## Active checks (M4)

Enable **Active checks (lab)** under the same Settings page. Reconcile then
creates ICMP checks (and optional TCP) for the native cohort. Each
`collector_id` is an independent **perspective**: results and series keep
`collector_id` / `perspective_id` and must not be collapsed.

| Type | `check_type` | Config sketch |
|---|---|---|
| ICMP | `icmp` | `{"host":"10.0.0.1","count":3}` |
| TCP | `tcp` | `{"host":"10.0.0.1","port":22}` |
| HTTP/TLS | `http` | `{"url":"https://…","expect_status":[200],"tls_verify":true}` |
| DNS | `dns` | `{"name":"example.com","qtype":"A","expect_rcode":"NOERROR"}` |
| Plugin | `plugin` | `{"path":"/usr/lib/nagios/plugins/check_http","args":["-H","…"]}` |

Plugins: absolute paths only, under colon-separated
`active_check_plugin_dirs`; argv only (no shell); stdout/stderr capped;
exit 0–3 → OK/WARNING/CRITICAL/UNKNOWN; timeout/crash → UNKNOWN.

Collector loss / expired lease marks perspective state **stale**, not
critical/down (`active_check_stale_after_seconds`, default 180).

APIs (lab):

- `GET /api/monitoring/checks?active=1`
- `GET /api/monitoring/resources/device/:id/status`
- `GET /api/monitoring/collectors` (admin)
- `GET /api/monitoring/incidents`, `GET /api/monitoring/incidents/:id`
- `POST /api/monitoring/incidents/:id/ack` (operator+)
- `GET|POST /api/monitoring/silences` (write for create)
- `GET /api/monitoring/outbox` (admin; dead-letter visibility)
- `GET|POST /api/monitoring/dashboards`, `GET|PUT /api/monitoring/dashboards/:id`
- `GET /api/monitoring/resources/:kind/:id/dashboard`
- `GET /api/monitoring/resources/:kind/:id/sla`
- `POST /api/metrics/range` (JSON or `format=csv`)

Multi-perspective lab tip: run a second collector with
`--collector-id site-b` after assigning the same checks to that id
(`ReconcileActiveChecks` with multiple collector IDs, or insert
`monitor_assignments` rows). States stay separate per perspective.

## Alert lifecycle (M5)

Enable **Native alerts (lab)** after active checks work. Soft→hard hysteresis
(`alert_hard_after`, default 3) opens one active incident per fingerprint
(`check + resource + perspective`). Recovery resolves; ack records actor/reason.
`monitor_silences` and overlapping `MaintenanceWindow` rows suppress
**notifications only** (not raw health history). Collector stale marks
perspective **stale**, never a down notify storm.

Enable **Native notifications** only for cutover sites (see
[monitoring-cutover.md](monitoring-cutover.md)). Outbox is transactional
Postgres with lease workers, retry/backoff, idempotency `delivery_key`, and
dead-letter status. Email uses Factum SMTP; webhook POSTs JSON. Delivery is
at-least-once — receivers should dedupe on `delivery_key`.

Incidents UI (`/monitoring/incidents`) appears only when
`native_alerts_enabled` is on.

## Dashboards and SLA (M6)

Enable **Native dashboards (lab)** for resource graphs, custom dashboards,
and availability. Charts use **Apache ECharts** (`vue-echarts`) — not Grafana
import parity.

- Built-ins: `/monitoring/resources/device|interface|service/:id`
- Custom dashboards: `/monitoring/dashboards` (versioned JSON in Postgres)
- Availability from durable `monitor_hard_state_intervals` (not sparse binary
  averages). Silences / maintenance excluded from eligible time; unknown and
  pre-cutover gaps are labeled.
- Set **SLA history starts at** (`sla_history_starts_at`, RFC3339 UTC) at
  cutover. Native history starts there; no legacy import and no in-product
  legacy history links.
- Historical weathermap replay is deferred (P1).

## Series contract

Labels use Factum `uint` IDs at the Prometheus boundary, e.g.
`resource_id="123"`. Counters:

- `factum_interface_receive_bytes_total`
- `factum_interface_transmit_bytes_total`
- `factum_interface_speed_bits_per_second`
- `factum_interface_oper_up`
- `factum_probe_duration_seconds` / `factum_probe_ok` (active checks; include `perspective_id`)

Interface identity survives ifIndex changes via Factum interface ID + ifName
match (`monitor_iface_maps` caches last ifIndex only).

## Self-metrics

Per-poll samples in VictoriaMetrics: `factum_monitor_poll_duration_seconds`,
`factum_monitor_poll_errors_total`, `factum_monitor_series_dropped_total`.

Process scrape endpoints (`--listen`, e.g. `127.0.0.1:9101`): `/metrics`,
`/health`, `/ready`. See [monitoring-ops.md](monitoring-ops.md).

## Collector rollout (M7)

`install.py` ships `factum2-collector` / `factum2-monitor` binaries and copies
opt-in systemd units (same pattern as `factum2-driver` / `factum2-storage`)
without enabling them. Distinct `--collector-id` per site; heartbeat renews
leases and records build `version` + `protocol=N`.

```sh
factum2-monitor drain --collector-id site-a -f <lab.yaml>
# stop + upgrade binary
factum2-monitor reassign --from site-a --to site-b -f <lab.yaml>   # optional
factum2-collector start -f <lab.yaml> --collector-id site-b --listen 127.0.0.1:9102
```

Protocol compatibility: `internal/monitor.ProtocolVersion` (major). Keep
monitor and collectors inside the documented window during upgrades.

Optional lab compose profile:

```sh
docker compose -f dev/compose.yml --profile native-monitor up -d
# monitor :19101, collector :19102 (lab-site-a)
```

## Packaging notes

- Prod VictoriaMetrics: single-node **optional** until native metrics ship;
  lab compose always includes VM.
- Goose: `factum2-web migrate` only; expand/contract for rolling upgrades.
- Backup checklist mandatory before production flag-on; numeric RPO/RTO
  deferred ([monitoring-backup.md](monitoring-backup.md)).
