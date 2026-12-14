# Native monitoring — ops, capacity, backup (M7)

Lab-oriented hardening. **Do not enable production flags** or touch `:8090`.
Numeric RPO/RTO stay **operator-supplied placeholders** until an explicit
production flag-on (RFC §17.1).

## HA posture (MVP)

**Supervised single `factum2-monitor`.** systemd `Restart=on-failure` is the
availability model. Multiple monitor processes without leadership/fencing
do **not** claim HA — they can double-poll and double-notify. Distributed
leadership is deferred. Remote collectors are independent perspectives
(heartbeat + lease); loss marks state **stale**, not down.

External watchdog (what pages when the stack is dark) remains a named
requirement before production flag-on, not shipped here.

## Self-metrics endpoints

Both binaries accept `--listen ADDR`:

| Path | Meaning |
|---|---|
| `GET /health` | Process up (JSON: component, version, collector_id) |
| `GET /ready` | DB reachable; native flag on; VictoriaMetrics URL set |
| `GET /metrics` | Prometheus text exposition |

Examples:

```sh
go run ./cmd/monitor start -f <lab.yaml> --listen 127.0.0.1:9101
go run ./cmd/collector start -f <lab.yaml> --collector-id site-a --listen 127.0.0.1:9102
curl -s http://127.0.0.1:9101/metrics | head
```

Scraped / process gauges include `factum_monitor_up`, `factum_monitor_info`,
`factum_monitor_stale_checks`, `factum_monitor_collectors`,
`factum_monitor_collectors_silent`, `factum_monitor_outbox_pending`,
`factum_monitor_outbox_dead`, `factum_monitor_incidents_open`,
`factum_monitor_series_budget`.

Per-poll samples still land in VictoriaMetrics:
`factum_monitor_poll_duration_seconds`, `factum_monitor_poll_errors_total`,
`factum_monitor_series_dropped_total` (series-budget enforcement).

## Series budget

Settings **Native monitor series budget** (`native_monitor_series_budget`,
default 500 per device) caps IF-MIB series written per poll. Overflow
increments `factum_monitor_series_dropped_total` and is visible on
`/metrics` as `factum_monitor_series_budget`. Raise the budget or trim
interfaces before production load.

## Retention and purge (lab defaults)

| Store | Lab default | Notes |
|---|---|---|
| VictoriaMetrics | `--retentionPeriod=30d` in compose | Prod proposal 90d (RFC); set before enable |
| `monitor_*` incidents / outbox / intervals | Keep until operator purge | Add scheduled DELETE only with a written retention |
| Map / dashboard revisions | Append-only revisions | Prune old revisions only after backup |
| Collector spool | N/A in Postgres lab slice | Durable spool arrives with remote transport |

Purge is **operator-owned**. Do not auto-vacuum production history without a
checklist.

## Remote collector rollout

1. Install binaries via primary `install.py` (copies `factum2-collector` +
   unit to workers; unit **not** enabled).
2. On the site host: set `--collector-id` (unique), point `-f` at a yaml that
   can reach lab/prod Postgres **or** wait for ConfigSnapshot transport.
3. Assign checks to that id (`ReconcileActiveChecks` multi-id, or
   `monitor_assignments` rows).
4. `systemctl enable --now factum2-collector` (or `go run` in lab).
5. Confirm `GET /api/monitoring/collectors` shows `last_seen` + version.

### Upgrade / drain / reassign

```sh
# 1. Drain leases so the old process cannot keep writing
factum2-monitor drain --collector-id site-a -f <lab.yaml>

# 2. Stop unit / process; install new binary

# 3a. Same id: start collector again (leases renew on heartbeat)
# 3b. Or move work:
factum2-monitor reassign --from site-a --to site-b -f <lab.yaml>
```

Drain bumps assignment `epoch` and expires `lease_until`. Reassign clears
lease on the destination so it must heartbeat before polling. If the
destination already owns the check (multi-perspective), the source row is
removed and counted as skipped.

### Version compatibility window

`internal/monitor.ProtocolVersion` (currently **1**) is written into
`monitor_collectors.capabilities` as `protocol=N` on heartbeat, with
`version` = build stamp. Keep monitor and collectors on the same major
during rolling upgrades. Mixing outside
`[MinCompatibleProtocol, ProtocolVersion]` is unsupported — upgrade both
before relying on new assignment/lease semantics. Binary stamps may differ
within a release train; protocol major must not.

## Runbooks

### No data in weathermap / graphs

1. Flag `native_monitor_enabled`? VictoriaMetrics URL reachable?
2. `curl` VM `/api/v1/query?query=factum_interface_oper_up`
3. Collector `/ready` and recent `last_seen`
4. Series budget drops? (`factum_monitor_series_dropped_total`)
5. Fall back: maps still read Prometheus when native missing

### Missed polls

1. `factum_monitor_poll_errors_total` / poll duration spikes
2. SNMP community / mgmt address on device
3. Collector CPU / interval too aggressive for device count
4. Lease expired → perspective **stale** (not down)

### Stale maps

1. Provider health on map live payload (`providers.*.ok`)
2. Icinga/Prometheus adapters vs native preference
3. Clock skew (all storage UTC)

### Failed alerts / notifications

1. `native_alerts_enabled` vs `native_notifications_enabled`
2. Cutover sites list — unintended owner?
3. `GET /api/monitoring/outbox` dead letters; fix sink; reset or re-queue
4. Silences / MaintenanceWindow suppress **notify only**

### Restore

Follow [monitoring-backup.md](monitoring-backup.md). After Postgres restore,
restart monitor/collector; after VM restore, confirm query API before
re-enabling notifications.

## Lab compose profile

VictoriaMetrics is always in lab compose. Optional containers:

```sh
# after binaries exist in build/
docker compose -f dev/compose.yml --profile native-monitor up -d factum-monitor factum-collector
# self-metrics: :19101 (monitor), :19102 (collector)
```

Prefer host `go run` for day-to-day lab iteration.

## Goose / upgrades

`factum2-web migrate` owns schema (expand/contract). Monitor/collector do
not migrate on start. Rolling rule: expand migrations first, deploy
binaries that tolerate both shapes, then contract. Protocol major bumps
require coordinated collector rollout (drain → upgrade → start).
