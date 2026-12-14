# Native notification cutover and rollback (M5)

Lab only. Do **not** enable on production or against `:8090`.

## Dual-run rule (ADR-06)

Exactly **one** notification owner per fingerprint:

- Icinga / `factum2-icinga-notifications`, **or**
- Native PostgreSQL outbox (`monitor_outbox`)

Never both for the same rule/resource/perspective.

## Cutover unit

Cutover by **Factum site name** or **Icinga hostgroup** (Settings
`notification_cutover_sites`, comma/newline list).

| Setting | Meaning |
|---|---|
| `native_alerts_enabled` | Soft/hard → incidents; Incidents UI menu |
| `native_notifications_enabled` | Outbox workers may deliver |
| `notification_owner` | Global default when cutover list empty: `icinga` \| `native` \| `none` |
| `notification_cutover_sites` | When non-empty, native owns **only** matching sites/hostgroups |

## Lab cutover drill

1. Migrate lab DB; enable native monitor + active checks; run collector.
2. Enable **Native alerts**. Confirm incidents appear; leave notifications off.
3. Point `notification_email_to` / webhook at a lab sink (Mailpit / requestbin).
4. Set `notification_cutover_sites` to one lab site (e.g. `lab-a`).
5. Enable **Native notifications**. Confirm PROBLEM/RECOVERY only for that site.
6. Ensure Icinga notifications for that site/hostgroup are filtered **off**
   (or hosts removed from the Icinga notify path) so dual-fire cannot happen.
7. Ack via UI/API; confirm audit `acked_by` / reason; silences suppress notify
   without changing check history.

## Rollback drill

1. Remove the site from `notification_cutover_sites` (or set
   `native_notifications_enabled` off).
2. Re-enable Icinga notifications for that site/hostgroup.
3. Native incidents may remain for operator view; they must **not** notify.
4. Optional: disable `native_alerts_enabled` to hide the Incidents page again.

## Possible duplicates

Outbox delivery is **at-least-once**. A crash after a successful send but
before marking `sent` can redeliver. Receivers should dedupe on
`delivery_key` / header `X-Factum-Delivery-Key`.

## Historical SLA

No import of legacy history and no in-product links to Grafana/LibreNMS/Icinga
history. Native history starts at cutover.
