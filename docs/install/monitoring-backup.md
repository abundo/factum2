# Native monitoring — backup and restore checklist (M7)

**Mandatory before any production flag-on** (RFC §15.1 / §17.1).  
Numeric **RPO** / **RTO** are **not** invented here — fill the placeholders
with values Anders (or the on-call owner) accepts when enabling production.

| Target | Placeholder (fill at flag-on) |
|---|---|
| RPO (max acceptable data loss) | `_operator_: ______` (e.g. metrics vs Postgres separately) |
| RTO (max time to restore service) | `_operator_: ______` |
| Backup schedule | `_operator_: ______` |
| Offsite / second copy | `_operator_: ______` |
| Restore drill last run | `_operator_: ______` |

Lab drills use the lab DB and compose volumes only — never production
`:8090` / DB `factum2` on the live host.

## What to back up

| Component | Contents | Suggested method |
|---|---|---|
| PostgreSQL | Inventory + all `monitor_*` / `map_*` / dashboard tables, settings, secrets refs | `pg_dump` (custom or plain); PITR if you already run it for Factum |
| VictoriaMetrics | Native time-series | Official snapshot / `vmbackup` against the data path; lab volume `victoriametrics-data` |
| Map + dashboard revisions | Rows in Postgres (included in DB dump) | Verify revision tables present after restore |
| Config + secrets | `/etc/factum2/*.yaml`, TLS material, SNMP communities in DB/settings | File backup + secret store; **never** commit secrets |
| systemd units / binaries | `/opt/factum2`, unit files | Release tarball + `install.py` re-run recovers binaries |

## Checklist — backup

- [ ] Postgres dump completes; checksum / size recorded
- [ ] VictoriaMetrics snapshot or `vmbackup` completes; retention of snapshots defined
- [ ] Config + secrets copied to the same recovery set (or documented secret path)
- [ ] Map/dashboard revision counts spot-checked vs dump
- [ ] Backup age vs desired RPO placeholder reviewed
- [ ] One restore drill scheduled (lab first)

## Checklist — restore (lab order)

1. Stop `factum2-monitor` / `factum2-collector` (and web if needed).
2. Restore Postgres; run `factum2-web migrate` only if the dump is from an
   older schema (expand forward — do not invent downgrades).
3. Restore VictoriaMetrics data path / snapshot; start VM; `curl` `/health`.
4. Restore `/etc/factum2` configs and secrets; confirm permissions.
5. Start web → monitor → collectors; check `/ready` and
   `GET /api/monitoring/collectors`.
6. Keep **notifications off** until metrics and incidents look sane.
7. Record actual restore duration against the RTO placeholder.

## Failure notes

- Restoring Postgres without VM → graphs empty; maps fall back to Prometheus.
- Restoring VM without Postgres → series orphaned from inventory IDs.
- Dual-run notification cutover: restore must not enable native notify until
  Icinga ownership is confirmed ([monitoring-cutover.md](monitoring-cutover.md)).
