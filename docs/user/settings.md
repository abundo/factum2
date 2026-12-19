---
title: Admin settings
order: 60
---

# Admin settings

Most settings live in the database, edited under **Admin**.

`/etc/factum2/factum2.yaml` is process config only:

- database URL
- bind address
- JWT secret
- worker TLS

After install, you rarely edit YAML to turn NetBox or DNS on.

## Directory

**Directory** is the internal LDAP tree and each OpenLDAP or Active Directory server.

- Workers with an `ldap` command serve the internal directory.
- Login tries enabled servers in order. If none accepts, the client is denied.
- OpenLDAP entries can be changed when `ldap_writeback` is set in the config file.
- Active Directory is browse-only.
- The last account with the admin role cannot be deleted.
- **Authorization** maps LDAP group DNs to Factum roles, and sets a default role.

See [Directory](directory.md).

## Settings → Factum

Feature switches. All are off by default.

- **Organization** — customers, contacts, and sites
- **Optical / WDM modeling** — ROADM and transponder inventory, paths, maintenance impact
- **IP address management** — namespaces, VRFs, prefixes, ASN ranges, ASNs, route targets
- **DNS zone editor** — zones, templates, SOA templates, DNSSEC policies. Separate from Destinations → DNS
- **Native monitoring (lab)** — SNMP IF-MIB collection via `factum2-monitor` / `factum2-collector` into VictoriaMetrics. Off by default. When on, weathermaps prefer native `resource_id` series and fall back to Prometheus. Set **VictoriaMetrics URL** (lab compose `http://127.0.0.1:18428`) and optional per-device series budget. **Active checks**, **Native alerts**, **Native notifications**, and **Native dashboards** are separate lab flags (all off by default). Dashboards use Apache ECharts; set **SLA history starts at** at cutover. Dual-run cutover uses notification owner + cutover sites/hostgroups. Ops / backup / collector drain: [Native monitoring](../install/monitoring.md), [ops](../install/monitoring-ops.md), [backup](../install/monitoring-backup.md), [cutover](../install/monitoring-cutover.md).
- **Software repository** — NOS images. See [Software](software.md). The field is the `worker.paths` key `storage_root`. The directory is only in the storage host's worker YAML

Also set:

- **API token** — service-to-service. Not a user password
- **Default domain** — match short device names to FQDNs
- **Public URL** — absolute links in mail. Set the HTTPS address when the GUI is behind a proxy
- **Header branding** — logo and text to the right of the wordmark
- **Job history** — finished jobs housekeeping keeps. Unfinished jobs are never deleted

**Email** is SMTP for password reset and similar. Send a test message after filling the host.

## Settings → Peering

- PeeringDB API key
- Addresses that receive IRR change mail
- IRR registries a prefix-list fetch queries

RIPE and RADB start enabled. APNIC, ARIN, AFRINIC, and LACNIC stay off until you enable them.

The key is write-only.

- The page shows whether a key is stored.
- A blank field keeps it.
- A separate checkbox clears it.
- Saving Factum settings does not change the key, the mail list, or the registries.

See [Peering](peering.md).

**Dashboard** (under Settings) is the shortcut links on the home page: name, URL, group, optional icon.

## Sources

Enable **BECS**, **NetBox**, and **Lime** under **Admin → Sources**.

Lime **change report**:

- After a sync that adds, updates, or removes customers, services, or contacts, Factum emails that list.
- A sync with no changes does not send mail.
- Mail uses Settings → Factum → Email.

NetBox webhook:

1. Paste the same secret on the NetBox webhook that posts to Factum.
2. Subscribe create, update, and delete for devices, roles, virtual chassis, interfaces, cables, sites, regions, locations, virtual machines and their interfaces, IP addresses, IP ranges, prefixes, ASN ranges, ASNs, route targets, journal entries, and image attachments.
3. A change shows up here after a short quiet period.

Customers and contacts are pushed to NetBox tenants and contacts when those options are on. A contact is assigned to the matching tenant when that tenant exists. That copy is part of the full sync.

When NetBox is enabled, jobs show two targets:

- **Netbox** — full inventory. Schedule it a few times a day.
- **Netbox changes** — changelog since the last sync. Run this more often. A webhook starts it after a short quiet period.
- **Sync all** runs the full NetBox sync only.

A disabled source is skipped by [jobs](jobs.md). NetBox, Lime, and BECS talk to the database, so they run on the primary.

## Destinations

DNS, DHCP, Icinga, LibreNMS, Oxidized, Prometheus, and Certificates each have an enabled flag under **Admin → Destinations**.

**Destinations → Common** holds the shared lists:

- ignore devices, models, platforms, manufacturers: one name per line
- ignore interfaces: one regular expression per line, matched against the whole name
- roles enabled: one regular expression per line

A destination uses its own list when that list has an entry, and the Common list when its own is empty.

- DNS omits that interface's records.
- Icinga omits its interface check.
- Prometheus drops matching samples.
- LibreNMS turns alerting off.
- Roles include a device for DNS, Icinga, Oxidized, and Prometheus. An empty list includes every role.
- LibreNMS uses the role list to turn interface alerting on. It is not a device-role allowlist.

A destination **file** field stores a `worker.paths` key, such as `icinga_hosts_file`, not a filesystem path.

- Each worker maps that key to a path in `factum2-worker.yaml`.
- Workers can use different paths for the same key.
- A blank field uses the key named for that field.

**Destinations → DNS** also has the key of the dnsmgr2 zone include. BIND paths and host templates stay in `dnsmgr2.yaml`. See [DNS](dns.md).

**Destinations → DHCP** is per-prefix DHCP and the prefix include. See [DNS](dns.md#dhcp).

**Destinations → Certificates** is [ACME / lego](certs.md). Sync writes the files and runs lego. It does not install certificates on hosts.

These tools run on the destination host and talk back through a [worker](jobs.md). They do not open the database from that host.

LibreNMS delayed delete is under **Destinations → LibreNMS**.

Oxidized **API URL** is what the GUI browser uses. It must be reachable from `factum2-web`.

## Worker nodes

Who the primary dials:

- name
- `host:port`
- shared token
- optional TLS CA (paste the worker's `hub.crt`)
- skip-verify
- enabled

Edits take effect within about ten seconds. The address must be on the certificate. There is no `ws://` fallback.

This page only registers who to dial. The binary, certificate, and `worker.commands` allowlist are set on the worker host.

## Device sync

Credentials and options for reading devices into NetBox and Factum.

The GUI uses the same credentials (a per-device row, or `default`) for:

- service push, delete, and unrealize
- config-tree rebind
- interface refresh
- VLAN push

**Waystream iBOS** (`ibos`): BECS already manages those switches. Device sync only reads LLDP and creates the NetBox cables. Set the SNMP community on the credential those devices use. Interface refresh, VLAN push, and service push do not apply.

**Linux** (`linux`) is read over SSH.

- Links, addresses, bridges, and bonds come from `ip -json`.
- LLDP neighbors come from `lldpcli`. The login must be allowed to read lldpd's socket.
- If `lldpcli` fails and the credential has an SNMP community, device sync tries LLDP-MIB.
- That works when lldpd's AgentX subagent is enabled and snmpd is the AgentX master.

**FortiOS** (`fortios`) is read over SSH. Device sync collects interfaces, addresses, and LLDP neighbors. The SNMP community is not used.

1. Create a read-only administrator.
2. On a VDOM-enabled FortiGate, enter both blocks from `config global`.
3. On a FortiGate without VDOMs, skip `set scope global`.

```
config system accprofile
    edit "factum-sync"
        set scope global
        set cli-get enable
        set cli-show enable
        set cli-diagnose enable
        set cli-config disable
        set cli-exec disable
    next
end
config system admin
    edit "factum-sync"
        set accprofile "factum-sync"
        set password <password>
        set trusthost1 <factum-address> <mask>
    next
end
```

Use that name and password on the device-sync credential.

- `cli-show` covers `show system interface`.
- `cli-get` covers `get system status`.
- `cli-diagnose` covers `diagnose ip address list`, `diagnose ipv6 address list`, `diagnose netlink interface list`, and `diagnose lldprx` (`diagnose lldp rx` on FortiOS 7.6.3+).
- Leave the GUI groups at `none`.
- `cli-diagnose` can run every diagnose command, not only those four.
- From FortiOS 7.4.2 the default for `cli-diagnose` is disable except on `super_admin`. An upgrade forces it off.
- Before 7.4.2 the diagnose permission is `set system-diagnostics enable`. The `cli-*` lines are not in the CLI.
- `set scope global` is what makes `show system interface` list every VDOM.
- The interface Factum connects to needs SSH in `allowaccess`.
- `trusthost1` limits which addresses may log in as this admin.

FortiOS keeps the CLI pager in `config system console` (`set output more`, the default, or `set output standard`). That value is global and saved, including on the serial console. The driver does not change it. When a command stops at `--More--`, the driver sends a space. Leave paging at `more`.

## Services

- **RADIUS** — switch and router login. LDAP groups are mapped to NetBox device roles. See [RADIUS](radius.md)
