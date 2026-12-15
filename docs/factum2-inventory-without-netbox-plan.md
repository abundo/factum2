# Factum inventory without a required NetBox

Scope: run Factum with NetBox disabled, and keep NetBox edits flowing into Factum when NetBox stays enabled. This is a coding plan, not an implemented change.

Recheck the checkout before adding a migration or choosing filenames. The next goose file is `internal/dbmigrate/sql/00072_*.sql`. Schema changes are goose SQL, applied with `factum2-web migrate`. Do not use runtime AutoMigrate.

## 1. Two modes

`Settings.NetboxEnabled` already exists. Jobs skip the `netbox` target when it is off. That flag does not make the writers optional. `factum2-device-sync` and `internal/becs` construct a NetBox client and write there. Factum learns the result only from `factum2-netbox sync`, the changelog delta, or the webhook.

| Mode | Who is edited | What updates Factum |
|---|---|---|
| NetBox enabled | NetBox, for every linked object (`netbox_id != 0`) | Unchanged: full sync, delta sync, and the webhook. Device sync and BECS also write the Factum row in the same run, so discovery does not wait for the pull. The next sync overwrites that row from NetBox. |
| NetBox disabled | Factum | Device sync, BECS, and the GUI write Factum directly. Nothing pulls from NetBox. |

DNS, DHCP, Icinga, LibreNMS, Oxidized, and Prometheus already read Factum. They do not change in either mode.

A NetBox edit of a linked object still reaches Factum:

- The webhook, after its quiet period, runs a delta sync.
- **Netbox changes** reads the changelog since the stored cursor.
- **Netbox** walks the full inventory.

Delta covers devices, virtual machines, interfaces, addresses, cables, sites, regions, locations, racks, VRFs, prefixes, ASN ranges, ASNs, route targets, L2VPNs and their terminations, device types, device roles, and virtual chassis. A full sync also refreshes interface types and alarm timeperiods. `syncDevice` upserts on `(netbox_id, vm)` and rewrites the Factum row from NetBox.

Customers and contacts stay Factum → NetBox when those options are on. Editing the tenant or contact in NetBox does not update the Factum customer or contact.

## 2. Ownership

Keep the current split. Do not invent a third source.

| Row | Identity | Sync behavior |
|---|---|---|
| Linked | `netbox_id != 0` and `cf_source = netbox` | Full sync, delta, and the webhook upsert by NetBox id. `DeleteDeviceByNetboxID` and `deleteMissingDevices` remove the row only when `cf_source = netbox`. |
| Local | `netbox_id = 0` and `cf_source = factum` | Sync does not match the row and does not delete it. |

A device, interface, address, cable, site, rack, or prefix that was created with "Also create in NetBox" is linked. It keeps `cf_source = netbox` and its NetBox id. Stamping it `factum` while leaving `netbox_id` set would make a NetBox delete leave the Factum row behind: the upsert key is the NetBox id, but the delete guard requires `cf_source = netbox`.

`source = factum` is only for rows that were never sent to NetBox.

Device sync owns the live read: interface name, description, type, enabled, VRF, parent, bridge, and LAG; addresses; VRFs and prefixes it ensures; LLDP cables. The next device-sync run rewrites those from the device, in Factum and, when NetBox is enabled, in NetBox. A NetBox edit of those fields lasts until that run. That is already how it works, because device sync writes NetBox today and sync copies the result back.

Device sync must not save the whole device row. Site, role, status, comments, monitoring and backup flags, alarm fields, SNMP community, NETCONF port, config context, coordinates, and rack placement stay as NetBox last wrote them, and the next sync copies a NetBox edit of those fields into Factum.

Floor-plan geometry and graph node positions stay local in both modes. A NetBox edit does not move them.

## 3. What already works with NetBox off

These create `source = factum` rows with `netbox_id = 0`, and a later sync leaves them alone:

- Devices and basic VMs. The wizard copies interface templates from the device type.
- Manufacturers, device types (U height, full depth), platforms, roles, and interface types.
- Sites as one parented tree, racks, placements, floor plans, and the network map. Saving a Factum site copies its coordinates onto devices that inherit them.
- Direct cables between Factum-owned ports (`connections.netbox_id = 0`).
- IPAM namespaces, VRFs, prefixes, ASNs, and route targets, including picking a free address at device create, and per-prefix DHCP.
- Customers, contacts, services, config push, and RADIUS roles.
- Alarm timeperiods. The list is editable while NetBox is disabled. Synced rows stay read-only.
- Manual interface refresh on a local device. It calls NetBox only when the interface already has a NetBox id.

An LLDP neighbor that is not already a Factum device is ignored. Register the device in the wizard first. That matches device sync today.

## 4. What fails with NetBox off

**Device sync writes NetBox and does not write Factum.** `internal/device-sync` loads devices from Factum, then creates and deletes interfaces, addresses, VRFs, prefixes, and LLDP cables through `NetboxMgr`. Optical inventory is the exception: `ApplyOpticalInventory` already persists Factum rows. With NetBox off, a live read changes nothing else.

**BECS stages through NetBox.** `internal/becs` reconciles elements into NetBox, then calls `netbox.Sync`. iBOS is the same shape: BECS owns the device, and device sync only adds LLDP cables in NetBox.

**Parent, bridge, LAG, and cable ids are NetBox ids.** `interfaces.parent_id`, `bridge_id`, `lag_id`, and `cable_id` store NetBox's ids (`00053_interface_bridge_lag.sql` added the bridge and LAG columns for that). A local subinterface or LAG member has no Factum foreign key to its parent. Device sync treats "already cabled" as `cable_id != 0` plus a NetBox cable fetch. `connections` is a second record of the same link, keyed by Factum interface ids.

**Destination fields are imported.** `cf_monitor_grafana`, `cf_monitor_icinga`, `cf_monitor_librenms`, `cf_backup_oxidized`, the alarm columns, `snmp_community`, `netconf_port`, and `config_context` are filled from NetBox custom fields and the rendered config context. Destinations and Jet templates read them. A Factum-owned device has no editor for them, and Factum does not merge site, role, platform, and device context.

**Services round-trip through NetBox.** Device sync writes on-device ELINE, ELAN, and L3VPN as NetBox L2VPNs or VRFs. A full sync copies terminations onto an existing Factum service and does not create the service. Provisioning creates the NetBox subinterface and the L2VPN termination, keyed by `Service.L2VPNNetboxID`. With NetBox disabled that write is skipped. The CLI push can still run. The inventory link does not.

**Imported rows stay read-only.** Turning the flag off does not clear `netbox_id`. A database filled by sync cannot be edited until those rows are detached.

## 5. Gaps that remain, compared with NetBox

These are out of scope for the first cut. The first group is what operators will feel. The second is DCIM this product does not need in order to publish DNS and monitoring.

Felt while operating:

| Area | Factum | Missing relative to NetBox |
|---|---|---|
| VLANs | VID, name map, and access, trunk, or Q-in-Q on the interface. VLAN creation inside device sync is already disabled, because one global VLAN group cannot hold the same VID on many devices. | VLAN objects, groups, site scope, roles, status, and a next-free VID. |
| Addresses | An address exists on an interface. Prefix allocation and DNS name are local. | Unassigned addresses, ranges, NAT, and FHRP. |
| Cables | One interface-to-interface row and a label. | Type, color, length, status, and tenant. Front and rear ports, and a path through a patch panel. |
| Sites | Name, parent, slug, GPS. Regions, sites, and locations are one row type. | Status, facility, time zone, address, ASN, tenant, and comments. |
| Context | Per-device flags and one JSON blob, once those are editable. | Config context merged from region, site, role, platform, device type, and tags. A site SNMP community is copied per device until scoped context exists. |
| Custom data | A migration per new flag. | Custom fields and choice sets added in the UI. |
| Audit | Job logs for sync runs. | An object changelog and outbound webhooks. |
| Devices | Name, role, status string, platform, site. Comments are `varchar(255)`. | Serial, asset tag, interface MAC, MTU, speed, and duplex. Those columns do not exist. |
| VMs | A device with `VM = true` and size fields. | Cluster, cluster type, and a link to the hypervisor. |
| ASNs | Stored ASN rows. Ranges are a mirror. | Allocating the next ASN from a range. |
| Tenancy | Customers, and a customer on a prefix. | Tenant on a rack, address, or VLAN. Authorization is read, write, or admin. |

Leave these out: power ports, feeds, and PDUs; console ports; modules, module bays, and inventory items; circuits and providers; wireless LANs; rack reservations; device bays beyond the ROADM virtual chassis; images and journals. Peering is already a Factum feature.

Factum already goes past NetBox on CLI provision, the config tree, DNS and DHCP publication, monitoring and backup destinations, RADIUS, the optical model, and floor plans. Do not rebuild those inside an inventory model.

## 6. Implementation

Do 6.1–6.4 before calling a NetBox-off install usable. Do 6.5 and 6.6 when BECS or service discovery is in use. Do 6.7 when an existing synced database must be edited after NetBox is turned off.

### 6.1 Honor the flag

`factum2-device-sync` and BECS start and do their Factum work when `NetboxEnabled` is false, instead of failing in `netbox.RemoteClient`. When the flag is true, keep constructing the NetBox client and keep the push.

The GUI checkbox "Also create in NetBox" stays, and it stays hidden while the flag is off.

One test, with NetBox disabled: create a local device, assign an address from a local prefix, add a cable, and render one destination payload from those rows.

### 6.2 Device sync writes Factum in the same run

Add a Factum writer beside `NetboxMgr`. It applies the same phases to Factum interface, address, VRF, prefix, and `Connection` rows:

1. Adopt the device's interface spelling.
2. Delete interfaces the device no longer has. Keep a port that the device-type template defines. Refuse to delete an interface that holds the primary address.
3. Create missing interfaces, then update description, type, enabled, and VRF.
4. Delete, create, and update addresses.
5. Ensure VRFs by name in the Factum IPAM namespace this install uses for discovery.
6. Create LLDP cables as `Connection` rows. Skip optical ports, matching `shouldSkipLLDPCabling`. An unknown neighbor stays ignored.
7. Ensure prefixes for the addresses just read. Skip host routes (`/32`, `/128`).

When NetBox is enabled, run the existing NetBox writes as well, then leave `cf_source = netbox` and the NetBox ids in place. The next full or delta sync remains free to overwrite the row. When NetBox is disabled, skip the NetBox client and leave `cf_source = factum` and `netbox_id = 0`.

The Factum writer updates only the columns in the list above. It does not call a full-device save.

The namespace named Netbox allows the same prefix in several VRFs. A Factum-native namespace refuses overlaps. Discovery that creates one prefix per VRF uses a namespace that allows the overlap, or it rejects a prefix NetBox would have stored.

Optical inventory stays on `ApplyOpticalInventory`.

### 6.3 Factum foreign keys for parent, bridge, and LAG

New columns on `interfaces`. Do not reuse `parent_id`, `bridge_id`, `lag_id`, or `cable_id`. Those keep storing NetBox ids so the existing sync and the NetBox push stay valid.

| Column | Meaning |
|---|---|
| `parent_interface_id` | Factum id of the parent interface. 0 if none. |
| `bridge_interface_id` | Factum id of the bridge. 0 if none. |
| `lag_interface_id` | Factum id of the LAG. 0 if none. |

Device sync and the interface refresh set the Factum id when the peer row is in Factum, and the NetBox id when the peer has one. "Already cabled" for a local port is a `connections` row on that interface id. `cable_id` remains the NetBox cable id for linked ports.

### 6.4 Edit the fields destinations already read

On the device dialog, for a Factum-owned device and for a linked device (a linked save still pushes to NetBox, as other device edits do):

- `cf_monitor_grafana`, `cf_monitor_icinga`, `cf_monitor_librenms`, `cf_backup_oxidized`
- alarm timeperiod, destination, and interface alarm
- `snmp_community`
- `netconf_port`
- `config_context`

Per device is enough to publish. Scoped context, merged from site, role, and platform, is a later replacement for NetBox's rendered context. Do not build it in this cut.

### 6.5 BECS writes Factum

Match a BECS element by the oid already stored on the device (`cf_source` / `cf_source_id`, the `becs:<oid>` value). Write the device, interfaces, and addresses in Factum.

When NetBox is enabled, keep the current NetBox reconcile and the following `netbox.Sync`, so a NetBox edit of a BECS device still arrives on the pull. The Factum write in the same run is what makes the inventory visible before that pull. When NetBox is disabled, skip the NetBox client.

iBOS then only needs the Factum LLDP cables from 6.2. Interface refresh, VLAN push, and service push stay inapplicable for `ibos`, as they are now.

### 6.6 Services without requiring an L2VPN id

Provisioning creates the subinterface in Factum and still pushes CLI. When NetBox is enabled, also create the NetBox subinterface, L2VPN, and termination, and keep `L2VPNNetboxID`. When it is disabled, leave that id 0.

Device sync attaches a discovered circuit to an existing service by service id and endpoints. It does not create service rows. Lime or an operator still creates them. The NetBox L2VPN reverse import in `syncServiceEndpointsFromL2VPNs` stays for linked services, so an L2VPN edit in NetBox still updates the Factum service on a full sync.

### 6.7 Detach

One admin action for a database that was filled by sync and will now be edited with NetBox off. For each selected device, and the interfaces, addresses, and cables that belong to it:

- set `cf_source = factum` (and the matching `source` on sites, racks, and prefixes that are being detached)
- set `netbox_id = 0`, and the interface NetBox id columns (`parent_id`, `bridge_id`, `lag_id`, `cable_id`) to 0
- keep the Factum foreign keys from 6.3

Until this exists, turning the integration off freezes imported rows. Do not detach as a side effect of disabling the flag.

## 7. Tests

Extend the device-sync fakes so a run can target Factum without a NetBox client.

- Template ports are kept. An interface that holds the primary address is not deleted.
- A local LLDP cable is a `connections` row with `netbox_id = 0`. A second run does not duplicate it.
- An unknown neighbor creates nothing.
- With NetBox enabled, the same run still performs the NetBox writes, and the Factum device stays `cf_source = netbox` with its `netbox_id`.
- A following `syncDevice` of that NetBox id overwrites a Factum column the device sync does not own (site or a monitor flag) with the NetBox value.
- `DeleteDeviceByNetboxID` removes that linked row. It does not remove a `netbox_id = 0` device.
- Parent, bridge, and LAG on a local device use the new Factum id columns. `parent_id`, `bridge_id`, and `lag_id` stay 0.
- BECS with NetBox disabled upserts a device by BECS oid and does not open a NetBox client.
- Service provision with NetBox disabled creates the Factum subinterface and leaves `L2VPNNetboxID` at 0.

## 8. Risks

Two writers on one linked row is intentional. Device sync writes what the device reported. NetBox sync writes what an operator edited in NetBox. Device sync must touch only its own columns, or a NetBox edit of the site or a monitor flag disappears on the next discovery run, before the pull can put it back.

Reusing `parent_id` for a Factum interface id corrupts every synced row. The new columns sit beside the NetBox ids.

A Factum-native IPAM namespace rejects overlapping prefixes that the Netbox namespace accepts. Point discovery at a namespace with the overlap rule you want, and record which one in settings rather than hard-coding the name `Netbox`.
