# Native monitoring (lab)

M3 vertical slice: SNMP IF-MIB counters into VictoriaMetrics, optional
weathermap preference for native series. Feature flag
`native_monitor_enabled` is **off** by default. Do not enable on production
or against `:8090`.

## Lab components

| Piece | Role |
|---|---|
| `factum2-monitor` | Reconcile inventory → `monitor_*`, embed collector for small sites |
| `factum2-collector` | Dedicated collector binary (same IF-MIB poll path; ADR-08) |
| VictoriaMetrics OSS | Lab compose service `victoriametrics` on host port **18428** |
| Settings | `native_monitor_enabled`, `victoria_metrics_url`, `native_monitor_series_budget` |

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

## Series contract

Labels use Factum `uint` IDs at the Prometheus boundary, e.g.
`resource_id="123"`. Counters:

- `factum_interface_receive_bytes_total`
- `factum_interface_transmit_bytes_total`
- `factum_interface_speed_bits_per_second`
- `factum_interface_oper_up`

Interface identity survives ifIndex changes via Factum interface ID + ifName
match (`monitor_iface_maps` caches last ifIndex only).

## Self-metrics

Cheap process samples: `factum_monitor_poll_duration_seconds`,
`factum_monitor_poll_errors_total`, `factum_monitor_series_dropped_total`.
