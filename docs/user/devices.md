---
title: Devices
order: 20
---

# Devices

Devices can be synced from NetBox (and, when enabled, BECS via NetBox) or
created in Factum. A device that stays in Factum is independent of NetBox:
it is not pushed there, and a NetBox sync will not overwrite or delete it.

**Devices → New** and **Provisioning → Config → New device** open the same
wizard. It asks for a manufacturer and a device type, and, when NetBox
is configured, whether to create the device there too. Then it asks for
the device fields, then the interface templates for that type. Name is
required. Site and role are required when the device is also created in
NetBox. The role is a choice from **DCIM → Device roles** (the same list
when editing a Factum device).
The device type's platform is filled in on the new device; change it
before creating if this device uses another platform. On each interface,
**Assign IP** opens the same prefix tree as **IPAM → Prefixes** (IP address management must be on): namespaces, VRFs, and prefixes, with a kind column.
Search matches the prefix, its description, and the VRF or namespace
around it — `172.25.250` and `loopback` both narrow the tree. Pick a
prefix, then a free address. Mark one address as the primary. Creating
the device with no primary asks whether to continue or go back and assign
one. Saving an address on an existing device asks the same question when
that device would still have no primary IP.

When NetBox is configured, **Also create in NetBox** on the first step
creates the device, its interfaces, and those addresses in NetBox and
links the Factum row to that device. NetBox already creates the device
type's interfaces, and Factum uses those instead of adding them again.
Leave it off to keep the device in Factum only. A device type that
exists only in Factum, or a site that is not a NetBox site, cannot be
created in NetBox. A virtual machine can. The role must already exist in
NetBox,
and a platform, when filled in, must too. If NetBox rejects the create,
the Factum device is not saved. A device created this way is a NetBox
device afterwards, so the detail dialog treats it as synced.

Manufacturers, device types, platforms, and interface types are a shared
catalog: NetBox sync fills the same tables (source `netbox`) that you can
also create locally (source `factum`). Pick an existing type from either
source. Platform is optional; its slug should match a driver such as
`eos` or `sros` if you want interface refresh. On the first step, turn
**VM** on when the new device is a virtual machine. A virtual machine
has no manufacturer or device type. The second step has a **Virtual
machine** section with **Start on boot** (on, off, or last state),
**vCPUs**, **Memory (MB)**, and **Disk (MB)**. A physical device shows
a **Device** section there with its device type. After the device
exists, it stays a virtual machine or a physical device.
NetBox sync sets the same flag: virtual machines are VMs, physical
devices are not.

**DCIM → Device roles** lists roles from NetBox and roles that exist only
in Factum. Leave **NetBox** off to keep a role local. Turn it on to create
the role in NetBox, or to publish a Factum role there. A NetBox role can
be renamed and deleted here; the change is written to NetBox, and devices
that use it take the new name. A role still assigned to a device cannot
be deleted. A full sync does not overwrite or remove a Factum-only role.
A renamed NetBox role updates devices that still use that role.

**DCIM → Interface types** is the list used by the Type picker on
interfaces and device-type templates. A full NetBox sync loads NetBox's
port types (1000BASE-T, SFP+, virtual, …). You can add Factum-only types
here; NetBox-synced rows are read-only. Deleting a type that is still
used on a port is refused. Renaming a Factum type's value updates
existing ports and templates.

**DCIM → Alarm timeperiods** is the SLA list for a device-type interface
template. A full NetBox sync loads the choices of the NetBox
`alarm_timeperiod` custom field. While NetBox integration is enabled,
add or change a choice in NetBox. While it is disabled, add choices
here. NetBox-synced rows stay read-only. A choice still used on a
template, an interface, or a device cannot be deleted.

**DCIM → Interfaces** lists every device interface, whether it came from
NetBox or was created in Factum. Add ports on a local device from that
page or from the device's Interfaces dialog. When creating, a name like
`Ethernet[1-48]` adds Ethernet1 through Ethernet48 in one step
(`Ethernet1/[1-4]` and `Ethernet[1,3,5]` work the same way). NetBox-synced
interfaces are read-only here.

**DCIM → Device types** opens the same tabbed detail dialog as a device
(Overview and Interfaces). Mark a type **VM** when devices of that type
are virtual machines. NetBox sync sets that flag on the type from the
device it imports, and copies the device type's default platform onto
the Factum type. Clearing the default in NetBox clears it here.
VLAN and Oxidized tabs are device-only. The
Interfaces tab holds port templates for that type (synced from NetBox, or
created locally). Range names such as `Ethernet[1-48]` create one template
per expanded name. **Alarm timeperiod** on a template is the SLA copied
onto that port when Factum or device-sync creates the interface. It can be
set on a NetBox-synced template; NetBox itself has nowhere to store it.
The value is one of **DCIM → Alarm timeperiods**. Creating a
local device copies those templates onto it. Adding a template also adds
the port to existing local devices of that type that do not already have
that name.

Local devices can be edited and deleted from the device detail dialog.
Every field on that form is writable for a Factum-created device, including
addresses, location, comments, enabled, monitoring flags, and optical kind.
NetBox-synced catalog rows and devices are read-only here.

## Device list

**Devices** in the sidebar lists name, site, role, status, manufacturer,
model, and primary IPv4. The device detail shows **In NetBox** when that
device is linked to a NetBox device, and **Not in NetBox** when it exists
only in Factum. Next to that badge, **Type** is **Device** or **VM**. Both
stay in the dialog title on every tab. Open a
row to:

- Inspect interfaces and addresses. Add a Factum IP on any interface.
  **Pick** opens the same prefix tree as **IPAM → Prefixes**: namespaces,
  VRFs, and prefixes. NetBox-synced addresses stay read-only. The same
  inventory is under **IPAM → IP addresses** when IPAM is enabled.
- Refresh interfaces from the device (needs write permission): descriptions
  are reloaded, and interfaces that no longer exist on the device are
  removed from Factum and NetBox (ports defined by the device type's
  template are kept)
- Edit VLANs on an interface
- Attach or open a [service](services.md)
- Open the Oxidized backup for that node, when Oxidized is enabled

Device login uses the credentials under **Admin → Device sync** (a
per-device override, or the `default` row) — the same store as service
push and device-sync. `factum2-driver-cli` still takes `--username` /
`--password`.

## Network map

**Infrastructure → Network map** draws sites and links from Factum's topology (cables
synced from NetBox, plus cables created in Factum). Sites without GPS
are omitted.

Zoomed out, devices that belong to the same site are drawn as one marker
labeled with the site name, and the cables between them as one line
between sites. Zoom in, or click the site marker, and each device is
drawn on its own with its name, as before. A device with no site, or
only the placeholder site Default, stays its own marker at every zoom.

**Infrastructure → Racks**, **Floor plans**, and **Connections** are the room
and rack drawings. On **Connections → Between devices** you can create,
change, and remove cables. When both ports came from NetBox, the cable is
stored in NetBox as well. See [Datacenter](datacenter.md).

**Organization → Sites** (when Organization is enabled) is the hierarchical
site tree. NetBox regions, sites, and locations all import as sites, nested
the same way they nest in NetBox. You can add Factum sites under any node;
those stay in Factum and are not pushed to NetBox.

**Assign locations** pins a device on the map and writes the coordinates
back to NetBox. A site is optional: leave it blank to set GPS on that
device only (typical for a lone chassis). Fill in a site when several
devices share the same place — Factum creates or updates the NetBox site
and assigns the device to it.

## Device config

**Tools → Device config** opens the running configuration of one device.
The device list shows only platforms the page can edit: Arista EOS,
Cisco IOS-XR, and Nokia SR OS MD (classic SR OS is not edited here).
Pick a device and refresh. EOS and IOS-XR are read with
`show running-config`. SR OS MD is read as configuration JSON and shown
as MD-CLI.

The tree on the left is every context in the running configuration.
**root** is the commands that do not open a block, such as a one-line
aaa statement or the hostname. **interfaces** lists each interface.
Every other indented block is its own node: radius-server, management
api, router bgp, router isis, and the same again inside them
(address-family, vrf, and whatever else is indented). A banner is its
own node as well. Selecting a context shows that context and every
context under it, indented as on the device. Selecting a nested
context shows that smaller piece. Committing a banner rewrites the
whole banner.

Changed lines are marked. **Commit** enters the context for you
(`router bgp 6782`, then `address-family ipv4`) and applies the edit in
a configure session. A command the device rejects aborts the session and
is shown on the page. After a successful commit the configuration is
read again and the difference in that context is shown.

Device login uses the same **Admin → Device sync** credentials as
interface refresh. Commit needs write permission.

## Oxidized

When Oxidized is enabled under Admin → Destinations → Oxidized, an
**Oxidized** menu entry lists nodes, last backup time, and status. Open a
node to view the current config, older versions, and diffs.

Deleted devices are not in that list: `/oxidized` is the current source
list. Version and diff lookups require the node to still be present.

The destination file Oxidized reads (`router.db`) is the `worker.paths`
path for the key in **Destinations → Oxidized**, written by the Oxidized
[job](jobs.md), not by this page. This page talks to oxidized-web
using **Oxidized API URL** on the Destinations tab — that URL must be
reachable from the Factum primary.

## Optical devices

If **Optical / WDM modeling** is enabled, device detail also exposes
optical ports, cross-connects, and impact. Wavelength and dark-fiber
services get a path on the service itself; packet-only deployments can
leave optical off.
