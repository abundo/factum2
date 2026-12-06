---
title: Admin settings
order: 60
---

# Admin settings

Administrators configure Factum from **Admin**. Most runtime settings live
in the database (this UI), not in `/etc/factum2/factum2.yaml`. The YAML
file is process config: database URL, bind address, JWT secret, worker
TLS. After install, you almost never edit YAML to turn NetBox or DNS on.

## Directory

**Directory** is the internal LDAP tree (people, roles, and folders) and
each OpenLDAP or Active Directory server. Workers with an `ldap` command
serve the internal directory. Server connection settings are edited on
the selected server. Login tries enabled servers in order and denies the
client when none accepts. OpenLDAP entries can be added and changed when
`ldap_writeback` is set in the config file. Active Directory is
browse-only. The last account with the admin role cannot be deleted. The
**Authorization** tab maps LDAP group DNs to Factum roles, and sets a
default role for users who match no group. See [Directory](directory.md).

## Settings → Factum

Feature switches (all off by default except as noted):

- **Organization** — customers, contacts, and hierarchical sites
- **Optical / WDM modeling** — ROADM/transponder inventory, paths,
  maintenance impact
- **IP address management** — namespaces, VRFs, prefixes, ASN ranges, ASNs, and route targets
- **DNS zone editor** — zones, DNS templates, SOA templates, DNSSEC
  policies. Distinct from Admin → Destinations → DNS (device-record sync).
- **Software repository** — NOS images for routers and switches
  ([Software](software.md)). The repository field is the `worker.paths`
  key `storage_root`. The directory is only in the storage host's
  `factum2-worker.yaml`.

Also set the **API token** (service-to-service, not a user password),
**default domain** (used when matching short device names to FQDNs),
**public URL** (absolute links in email — set this to the HTTPS origin
when `factum2-web` sits behind a reverse proxy), optional **header
branding** (logo and text shown to the right of the Factum wordmark;
AbundoPortal can show the same values), and how many finished jobs
housekeeping keeps. Unfinished jobs are never deleted.

The **Email** tab is SMTP for password reset and similar. Send a test
message from that tab after filling the host.

## Settings → Peering

The PeeringDB API key, the addresses that receive IRR change mail, and
which IRR registries a prefix-list fetch queries. RIPE and RADB start
enabled. APNIC, ARIN, AFRINIC, and LACNIC stay off until you enable
them. The key is write-only: the page shows whether a key is stored, and
a blank field keeps it. Clearing the key is a separate checkbox. Saving
Factum settings does not change the key, the mail list, or the
registries. See [Peering](peering.md).

**Dashboard** (under Settings) is the shortcut links on the home page:
name, URL, group, optional icon.

## Sources

Enable and credential **BECS**, **NetBox**, and **Lime** under **Admin →
Sources**. Lime has a **change report** list: after a sync that adds,
updates, or removes customers, services, or contacts, Factum emails that
list. A sync with no changes does not send mail. The message uses the
SMTP settings on Settings → Factum → Email.

NetBox also has a webhook secret. Paste the same secret on the NetBox
webhook that posts to Factum, and subscribe create, update, and delete
for devices, device roles, virtual chassis, interfaces, cables, sites,
regions, locations, virtual machines and their interfaces, IP addresses,
prefixes, ASN ranges, ASNs, and route targets. A change then shows up
here after a short quiet period. Customers and contacts are pushed to
NetBox tenants and contacts when those options are on (a contact is
assigned to the matching tenant when that tenant exists). The customer
and contact copy is part of the full sync.

When NetBox is enabled, jobs show two NetBox targets. **Netbox** is the
full inventory sync; schedule it a few times a day. **Netbox changes**
reads the NetBox changelog since the last sync and is the one to run
more often (and the one a webhook starts after a short quiet period).
**Sync all** runs the full NetBox sync only.

A source that is disabled is skipped by [jobs](jobs.md). Credentials are
used by the corresponding sync tool, which may run on the primary
(NetBox/Lime/BECS talk to Postgres) rather than a remote worker.

## Destinations

DNS, DHCP, Icinga, LibreNMS, Oxidized, Prometheus, and Certificates each have an
enabled flag under **Admin → Destinations**. DNS, Icinga, LibreNMS, Oxidized,
and Prometheus also have a destination file or API URL, and ignore lists
(newline-separated).
**Destinations → Common**, directly after Certificates, holds the shared
lists: ignore devices, models, platforms, manufacturers, and interfaces, plus
roles enabled. DNS, Icinga, LibreNMS, Oxidized, and Prometheus each have the
same six fields. A destination uses its own list when that list names an
entry, and the matching Common list when its own is empty.
Ignore devices, models, platforms, and manufacturers are one name per line.
Ignore interfaces is one regular expression per line, matched against the
whole interface name. DNS omits that interface's records. Icinga omits its
interface check. Prometheus drops matching samples. LibreNMS turns alerting
off. Oxidized stores the list with the other fields.
Roles enabled is one regular expression per line. DNS, Icinga, Oxidized, and
Prometheus include a device when its role matches, and include every role
when the list is empty. LibreNMS turns alerting on for an interface whose
role matches. That LibreNMS list is not a device-role allowlist.
A destination **file** field stores a `worker.paths` key, such as
`icinga_hosts_file` or `dns_zones_file`, not a filesystem path. Each worker
maps that key to a path in `factum2-worker.yaml`. Workers can use different
paths for the same key. A blank field uses the key named for that field.
One field may name another key when two outputs should share a file.
**Destinations → DNS** also has the key of the **dnsmgr2 zone include**
written when the [zone editor](dns.md) is on. BIND paths, sqlite serial DB,
and host templates live in the administrator-managed `dnsmgr2.yaml`.
**Destinations → DHCP** is [DHCP server management](dns.md#dhcp):
per-prefix DHCP in IPAM, the MAC column on DNS zone records, default DNS
servers for DHCP clients, and the key of the **dnsmgr2 prefix include**
(`dns_prefixes_file`).
Kea paths and host templates live in the administrator-managed
`dnsmgr2.yaml`.
LibreNMS delayed delete lives under **Destinations → LibreNMS**. Oxidized
**API URL** is what the GUI Oxidized browser uses; it must be reachable
from `factum2-web`.

**Destinations → Certificates** is [ACME / lego](certs.md): `lego_yaml`,
`lego_env`, `lego_bin`, and `lego_storage` keys, plus default key type and
Common Name. Sync writes the files those keys name on the worker and runs
lego; it does not install certificates on hosts.

These tools normally run on the destination host, talking back through a
[worker](jobs.md) — not by opening Postgres from that host.

## Worker nodes

Who the primary dials for hub transport: name, `host:port`, shared token,
optional TLS CA (paste the worker's `hub.crt`), skip-verify, enabled.
Edits take effect within about ten seconds. Address SAN must match the
certificate; there is no `ws://` fallback. This page only registers who
to dial; the worker binary, TLS cert, and `worker.commands` allowlist are
configured on the worker host.

## Device sync

Credentials and options for `factum2-device-sync` (read on-device
services into NetBox/Factum). GUI device I/O uses the same credentials
(per-device override, or the `default` row): service push, delete-from-device,
unrealize, Config-tree rebind, interface refresh/update, and VLAN push.

Waystream iBOS (platform `ibos`) is the exception. BECS already manages
those switches, so device sync only reads LLDP and creates the NetBox
cables. Set the SNMP community on the credential those devices use.
Interface refresh, VLAN push, and service push do not apply to them.

Linux (platform `linux`) is read over SSH. Device sync collects links,
addresses, bridges, and bonds with `ip -json`, and LLDP neighbors with
`lldpcli`. The login has to be allowed to read lldpd's socket. If
`lldpcli` fails and the credential has an SNMP community, device sync
tries LLDP-MIB instead. That works only when lldpd's AgentX subagent is
enabled and snmpd is the AgentX master. Installing lldpd alone does not
answer SNMP.

FortiOS (platform `fortios`) is read over SSH. Device sync collects
interfaces and addresses, and LLDP neighbors. The SNMP community is not
used. Create a read-only administrator for it. On a VDOM-enabled
FortiGate, enter both blocks from `config global`. On a FortiGate
without VDOMs, skip `set scope global`.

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

Use that name and password on the device-sync credential. `cli-show`
covers `show system interface`, `cli-get` covers `get system status`,
and `cli-diagnose` covers `diagnose ip address list`, `diagnose ipv6
address list`, `diagnose netlink interface list`, and `diagnose
lldprx` (`diagnose lldp rx` on FortiOS 7.6.3+). Leave the GUI groups
at `none`. `cli-diagnose` can run every diagnose command, not only
those four. From FortiOS 7.4.2 the default for `cli-diagnose` is
disable except on `super_admin`, and an upgrade forces it off even
when the old `system-diagnostics` permission was on. Before 7.4.2 the
diagnose permission is `set system-diagnostics enable`, and the
`cli-*` lines are not in the CLI. `set scope global` is what makes
`show system interface` list every VDOM. The interface Factum connects
to needs SSH in `allowaccess` (`append allowaccess ssh`). `trusthost1`
limits which addresses may log in as this admin.

FortiOS keeps the CLI pager in `config system console` (`set output
more`, the default, or `set output standard`). That value is global
and saved, including on the serial console. The driver does not change
it. When a command on its SSH session stops at `--More--`, the driver
sends a space and drops the prompt. Leave paging at `more`.

## Services

- **RADIUS** — switch and router login. LDAP groups are mapped to NetBox
  device roles. See [RADIUS](radius.md)
