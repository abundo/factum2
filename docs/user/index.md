---
title: Overview
order: 10
---

# Overview

Factum is a hub, not a source of truth for everything. Upstream systems
(NetBox, Lime CRM, BECS) sync **into** Factum's database. Downstream
systems (DNS, Icinga, LibreNMS, Oxidized, Prometheus) are generated
**from** Factum.

These pages describe the web GUI. They ship inside the `factum2-web`
binary, so they match the version you are logged into — not whatever is
currently on GitHub.

## What you will see

| Area                                                             | Menu           | Typical use                                                                                               |
| ---------------------------------------------------------------- | -------------- | --------------------------------------------------------------------------------------------------------- |
| Dashboard                                                        | Home           | Welcome plus admin-configured shortcut links                                                              |
| Customers / Contacts / Sites                                     | Organization   | Only if **Organization** is enabled under Admin → Settings → Factum                                       |
| Services                                                         | Provisioning   | Capacity services. Config, Peering, and Maintenance are administrators only                                |
| Network map / Racks / Floor plans / Connections                  | Infrastructure | Topology, room drawings, rack elevations, direct cables                                                   |
| Devices / Interfaces / Interface types / Device roles / Oxidized | DCIM           | Inventory and config backups                                                                              |
| Device config / Packet capture / Software                        | Tools          | Live device configuration, port mirror, and NOS images                                                    |
| Prefixes / IP addresses / ASNs / Route targets                   | IPAM           | Only if **IP address management** is enabled. ASNs has tabs for ranges and numbers                        |
| DNS                                                              | Services       | Administrators only. Zones, templates, SOA templates, and DNSSEC policies, as tabs. Only if **DNS zone editor** is enabled |
| Certificates                                                     | Services       | Administrators only. Certificates, accounts, and challenges, as tabs. Only if **Certificates** is enabled |
| Overview / scheduler                                             | Jobs           | Administrators only. Trigger and watch syncs. Overview, Status, and Workers are tabs                      |
| Directory / Settings / Sources / Destinations / Services         | Admin          | Administrators only. Directory is the first entry                                                         |

Some entries appear only when the matching feature is on (Oxidized,
Software, optical, IPAM, organization, DNS zone editor, DHCP). Turning a
feature off hides the UI; it does not delete stored data.

## Roles

A user with no role only sees the dashboard, their profile, and this
documentation. **Viewer** can read; **operator** can write; **admin** can
change settings, users, and workers.

**Profile** has a sort language for lists ordered in the browser. Leave
it on **Browser language** and the browser's language is used, so a
Swedish browser orders å, ä, ö after z. Pick Swedish, English, or
another Nordic language to override that. This does not change the
database.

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
