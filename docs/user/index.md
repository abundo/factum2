---
title: Overview
order: 10
---

# Overview

Factum is the inventory you work from.

- NetBox, Lime, and BECS sync **into** Factum.
- DNS, Icinga, LibreNMS, Oxidized, and Prometheus are written **from** Factum.

These pages match this installation.

## Menu

- **Home** — dashboard shortcuts
- **Organization** — customers, contacts, sites. On under Admin → Settings → Factum
- **Provisioning** — services. Config, Peering, and Maintenance are administrators only
- **Infrastructure** — network map, racks, floor plans, connections
- **DCIM** — devices, interfaces, types, roles, Oxidized
- **Tools** — device config, packet capture, software
- **IPAM** — prefixes, addresses, IP ranges, ASNs, route targets. On with IP address management
- **Services** — DNS and certificates. Administrators only, and only when enabled
- **Jobs** — overview, status, workers, scheduler. Administrators only
- **Admin** — directory, settings, sources, destinations. Administrators only

Turning a feature off hides its menu. Stored data stays.

## Roles

- No role: dashboard, profile, and this documentation
- **Viewer**: read
- **Operator**: write
- **Admin**: settings, users, and workers

## Sort order

Profile → Sort language applies to lists in the browser.

- **Browser language** uses the browser. A Swedish browser sorts å, ä, ö after z.
- Pick Swedish, English, or another Nordic language to override that.
- This does not change the database.

## Related pages

- [Devices](devices.md)
- [Datacenter](datacenter.md)
- [Services](services.md)
- [Config](config.md)
- [Peering](peering.md)
- [Jobs](jobs.md)
- [DNS](dns.md)
- [Certificates](certs.md)
- [Software](software.md)
- [Admin settings](settings.md)
- [Directory](directory.md)
- [RADIUS](radius.md)
- [Software bill of materials](sbom.md)
