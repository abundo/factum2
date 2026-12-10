---
title: DNS
order: 55
---

# DNS zone editor

Turn it on under **Admin → Settings → Factum**. Off by default.

- Turning it off hides the menu. SOA templates, DNS templates, DNSSEC policies, and zones stay.
- This is separate from **Admin → Destinations → DNS**, which writes device records.

## What you edit

| Tab                 | What it holds                                                                   |
| ------------------- | ------------------------------------------------------------------------------- |
| **Zones**           | Name, type (`forward`, `reverse4`, `reverse6`), DNS template, records           |
| **DNS templates**   | SOA, default TTL, NS hostnames with an optional address, optional DNSSEC policy |
| **SOA templates**   | MNAME, RNAME, refresh, retry, expire, minimum. Serial is assigned on sync       |
| **DNSSEC policies** | BIND `dnssec-policy` name and timings                                           |

A zone's SOA and apex NS come from its DNS template.

- Each nameserver row is a hostname and an optional address.
- Add another row with the same hostname for another address.
- On sync, factum2-dns writes the SOA template, the DNS template, and every DNSSEC policy into the zone include.
- An A or AAAA is added to the records file only when that hostname is inside the zone.
- An address on a nameserver outside the zone stays on the template.
- The record editor is for everything else. Leave TTL empty to use the template default.

## DHCP

Turn it on under **Admin → Destinations → DHCP**. Off by default.

Turning it off hides the IPAM DHCP fields and the zone-editor MAC column. Stored values stay.

When it is on:

- Each allocated prefix can enable DHCP, with a dynamic range inside the prefix, a gateway (empty = first usable address), and DNS servers (empty = Destinations → DHCP).
- A and AAAA records gain a **MAC** column. That is a DHCP reservation, not a DNS comment.
- The list button on MAC shows current Kea leases. Picking a row copies that MAC.
- The DNS worker reads leases from the Kea control socket (`lease_cmds`). If that hook is missing, it reads the memfile CSV.

Kea paths and `host_dhcp_template` stay in `dnsmgr2.yaml`. Include the generated subnet file from the main Kea config:

```
"subnet4": <?include "/etc/kea/kea-dhcp4.dnsmgr2.json"?>
```

When **Include file** names a `worker.paths` key (usually `dns_prefixes_file`), factum2-dns writes enabled prefixes to that path. List it from the main config after `host_dhcp_template`:

```yaml
dnsmgr2:
  - host_dhcp_template: isc_kea
  - include: /etc/dnsmgr2/factum2-prefixes.yaml
```

Reverse zones use a prefix as the name (`192.168.0.0/16`, `2001:db8::/32`).

## Include file for dnsmgr2

`/etc/dnsmgr2/dnsmgr2.yaml` is yours: BIND and Kea paths, the serial database, and host templates.

When the zone editor is on and **Include file** names a key (usually `dns_zones_file`), factum2-dns writes `soa_templates`, `zone_templates`, `dnssec_policies`, and `zones` to that path.

```yaml
dnsmgr2:
  - host_dns_template: isc_bind
  - include: /etc/dnsmgr2/factum2-zones.yaml
```

A template in the include replaces a template of the same name in the main file.

**Destination file** is the key for the JSON records file (usually `dns_dest_file`). The path is only in the worker YAML.

An empty include-file field with the zone editor off means do not write a zone list.

## Sync

A DNS job:

1. Writes the JSON records file (devices plus zone-editor records).
2. Writes the zone include.
3. Writes the prefix include when DHCP is on.
4. Applies `dnsmgr2.yaml` on the worker. No separate dnsmgr2 binary is required.

- dnsmgr2 writes each DNSSEC policy at the top of the BIND include and references it from the zone.
- A policy named `default` is BIND's built-in policy and is not written as a block.
- Zone-editor records for the **default domain** are merged with the device records for that domain.
- The DNS host still needs BIND (`named-checkzone`, `rndc`) and, if DHCP is on, Kea.
