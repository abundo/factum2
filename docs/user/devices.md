---
title: Devices
order: 20
---

# Devices

Devices come from NetBox, or you create them here. A device that stays in Factum is not pushed to NetBox, and a NetBox sync does not overwrite or delete it.

## New device

**Devices → New** and **Provisioning → Config → New device** open the same wizard.

1. Pick a manufacturer and a device type. When NetBox is configured, choose whether to create the device there too.
2. Fill the device fields. Name is required. Site and role are required when the device is also created in NetBox.
3. Fill the interface templates for that type.

- The role list is **DCIM → Device roles**.
- The device type's platform is filled in. Change it before creating if this device uses another platform.
- On each interface, **Assign IP** opens the same prefix tree as **IPAM → Prefixes**.
- Search matches the prefix, its description, and the VRF or namespace.
- Pick a prefix, then a free address. Mark one address as the primary.
- Creating a device with no primary asks whether to continue.

**Also create in NetBox**:

- Creates the device, its interfaces, and those addresses in NetBox, and links the Factum row.
- NetBox already creates the device type's interfaces. Factum uses those.
- Leave it off to keep the device in Factum only.
- A Factum-only device type, or a site that is not a NetBox site, cannot be created in NetBox. A virtual machine can.
- The role must already exist in NetBox. A platform, when filled in, must too.
- If NetBox rejects the create, the Factum device is not saved.

Manufacturers, device types, platforms, and interface types are one catalog.

- NetBox sync fills the same tables (source `netbox`).
- You can also create rows locally (source `factum`).
- Platform is optional. Its slug should match a driver such as `eos` or `sros` if you want interface refresh.

**VM** on the first step means the new device is a virtual machine.

- A virtual machine has no manufacturer or device type.
- The second step has **Start on boot**, **vCPUs**, **Memory (MB)**, and **Disk (MB)**.
- A physical device shows a **Device** section with its device type.
- After the device exists, it stays a virtual machine or a physical device.

## Roles, types, and interfaces

**DCIM → Device roles**

- Lists roles from NetBox and roles that exist only in Factum.
- Leave **NetBox** off to keep a role local. Turn it on to create or publish the role in NetBox.
- A NetBox role can be renamed and deleted here. The change is written to NetBox.
- A role still assigned to a device cannot be deleted.
- A full sync does not overwrite or remove a Factum-only role.

**DCIM → Interface types**

- Used by the Type picker on interfaces and device-type templates.
- A full NetBox sync loads NetBox's port types.
- You can add Factum-only types. NetBox-synced rows are read-only.
- Deleting a type that is still used on a port is refused.

**DCIM → Alarm timeperiods**

- SLA list for a device-type interface template.
- While NetBox is enabled, add or change a choice in NetBox.
- While it is disabled, add choices here. NetBox-synced rows stay read-only.
- A choice still used on a template, an interface, or a device cannot be deleted.

**DCIM → Interfaces**

- Lists every interface, from NetBox or created in Factum.
- Add ports on a local device from that page or from the device dialog.
- `Ethernet[1-48]` adds Ethernet1 through Ethernet48. `Ethernet1/[1-4]` and `Ethernet[1,3,5]` work the same way.
- NetBox-synced interfaces are read-only here.

**DCIM → Device types**

- Same tabs as a device: Overview and Interfaces.
- Mark a type **VM** when devices of that type are virtual machines.
- VLAN and Oxidized tabs are device-only.
- Range names such as `Ethernet[1-48]` create one template per name.
- **Alarm timeperiod** on a template is copied onto the port when the interface is created. It can be set on a NetBox-synced template.
- Creating a local device copies those templates onto it.
- Adding a template also adds the port to existing local devices of that type that do not already have that name.

Local devices can be edited and deleted from the device dialog. A writer can also edit a NetBox device; the save is pushed to NetBox.

The device dialog shows the fields that apply to that row. A physical device shows serial, asset tag, airflow, rack, and images. A virtual machine shows cluster, host, vCPUs, memory, and disk. Shared fields such as description, tenant, serial, and comments stay on every row.

Journals are notes on the device. Image attachments and device-type elevation pictures are served through Factum.

## Device list

**Devices** lists name, site, role, status, manufacturer, model, and primary IPv4.

The detail shows **In NetBox** or **Not in NetBox**, and **Type** **Device** or **VM**.

Open a row to:

- Inspect interfaces and addresses. **Pick** opens the prefix tree. NetBox addresses stay read-only.
- Refresh interfaces from the device (write permission). Missing interfaces are removed. Ports from the device-type template are kept.
- Edit VLANs on an interface.
- Attach or open a [service](services.md).
- Open the Oxidized backup, when Oxidized is enabled.

Device login uses **Admin → Device sync** credentials: a per-device row, or `default`.

## Network map

**Infrastructure → Network map** draws sites and links from cables.

- Sites without GPS are omitted.
- Zoomed out, devices in the same site are one marker.
- Zoom in, or click the site, and each device is drawn on its own.
- A device with no site, or only the site Default, stays its own marker.

**Racks**, **Floor plans**, and **Connections** are the room drawings. See [Datacenter](datacenter.md).

**Organization → Sites** is the site tree, when Organization is on. NetBox regions, sites, and locations import as nested sites, with status, facility, time zone, addresses, tenant, ASNs, and comments. Factum sites you add are not pushed to NetBox unless you ask.

**Assign locations** pins a device and writes the coordinates to NetBox.

- Leave the site blank to set GPS on that device only.
- Fill in a site when several devices share the place. Factum creates or updates the NetBox site and assigns the device to it.

## Device config

**Tools → Device config** opens the running configuration.

- Platforms: Arista EOS, Cisco IOS-XR, and Nokia SR OS MD. Classic SR OS is not edited here.
- EOS and IOS-XR are read with `show running-config`.
- SR OS MD is read as configuration JSON and shown as MD-CLI.

The tree on the left is every context in the running configuration.

- **root** is the commands that do not open a block.
- **interfaces** lists each interface.
- Every other indented block is its own node.
- Selecting a context shows that context and everything under it.
- Changed lines are marked.
- **Commit** enters the context and applies the edit in a configure session.
- A rejected command aborts the session and is shown on the page.
- After a successful commit the configuration is read again.

Login uses the same device-sync credentials. Commit needs write permission.

## NETCONF port

The port is a NetBox config context, not a Factum setting. Put it on the device type when every chassis of that model listens on the same port. A context on one device, a role, or a platform works the same way.

```json
{ "netconf": { "port": 2022 } }
```

NetBox sync stores the whole rendered context on the device, and reads `netconf.port` out of it. Open ROADM, EOS, IOS-XR, and SR OS dial that port. A device with no `netconf.port` stays on 830. A shelf controller that listens on 2022 needs the context on its device type. The Open ROADM platform stays shared. A context on the device itself replaces the type.

A Jet template reads the same object as `.Device.ConfigContext`. `{{ .Device.ConfigContext.netconf.port }}` is 2022. A missing key is empty.

## Oxidized

When Oxidized is enabled:

- **DCIM → Oxidized** lists nodes, last backup time, and status.
- Open a node for the current config, older versions, and diffs.
- Deleted devices are not in that list. The page is the current source list.
- `router.db` is written by the Oxidized [job](jobs.md), not by this page.
- The page talks to oxidized-web using **Oxidized API URL**. That URL must be reachable from the primary.

## Optical devices

When **Optical / WDM modeling** is on, device detail also shows optical ports, cross-connects, and impact. Wavelength and dark-fiber services get a path on the service. Packet-only sites can leave optical off.
