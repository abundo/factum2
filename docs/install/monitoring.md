# Native monitoring (lab)

M3–M4 vertical slice: SNMP IF-MIB counters into VictoriaMetrics, active
checks (ICMP/TCP/HTTP/DNS/plugins), optional weathermap preference for
native series. Feature flags `native_monitor_enabled` and
`active_checks_enabled` are **off** by default. Do not enable on production
or against `:8090`.

## Lab components

| Piece | Role |
|---|---|
| `factum2-monitor` | Reconcile inventory → `monitor_*`, embed collector for small sites |
| `factum2-collector` | Dedicated collector binary (SNMP + active checks; ADR-08) |
| VictoriaMetrics OSS | Lab compose service `victoriametrics` on host port **18428** |
| Settings | `native_monitor_enabled`, `victoria_metrics_url`, `native_monitor_series_budget`, `active_checks_enabled`, `active_check_plugin_dirs`, `active_check_stale_after_seconds` |

Worker hub `command` is **not** used for continuous collection.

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

Multi-perspective lab tip: run a second collector with
`--collector-id site-b` after assigning the same checks to that id
(`ReconcileActiveChecks` with multiple collector IDs, or insert
`monitor_assignments` rows). States stay separate per perspective.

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

Cheap process samples: `factum_monitor_poll_duration_seconds`,
`factum_monitor_poll_errors_total`, `factum_monitor_series_dropped_total`.
