---
title: Config
order: 40
---

# Config

**Config** is the tree for capacity services, parameter objects, resource pools, and device CLI.

It is not `/etc/factum2/factum2.yaml`. That file only has database, web, worker, and similar process settings.

## Tree

The page is a tree, an inspector, and a **Preview** dock.

- Right-click to add folders, sites, locations, parameter objects, resource objects, CLI objects, and services, or to attach a device.
- Drag to move a node. The API rejects an illegal parent.

| Kind                              | What it is                                                                                                                                                           |
| --------------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Folder / region / site / location | Organizational. Region, site, and location are folder variants. NetBox sync creates these under `global`.                                                            |
| Device                            | A DCIM device. NetBox sync places each device under its site, or under `global` when it has none. Detach does not delete inventory. Interfaces are managed children. |
| Parameter object                  | Named assignments (MTU, AS number, and similar). They apply to the parent and its descendants.                                                                       |
| Resource                          | Named CIDR list used by prefix fields on a service definition. Place on a site, device, or interface. Not under a service node.                                      |
| CLI object                        | Per-NOS command templates (features with add and remove). Baseline objects sit on the ancestor chain. Service translation is edited in Catalog, not in the tree.     |
| Service                           | A capacity service row. Create or attach a **definition**. Endpoints are interfaces of the same kind in the inspector. Virtual refs appear under the involved ports. |

Reserved folders:

- `global` and `_services` are system folders. They cannot be dragged.
- `_catalog` is hidden. It only parents translation CLI rows.
- Interfaces cannot be dragged. They follow the device.
- Add service-translation CLI from **Catalog → CLI objects** (one per service type and platform).
- Put global baseline CLI as a **direct child of `global`**.
- A baseline object applies when its parent is on the device’s ancestor chain.

**Matrix** is an audit view: one variable across interfaces under the selected folder or device, or the nearest such ancestor.

## CLI objects

A CLI object is one platform’s command templates.

- Each **feature** has an add blob and a remove blob (Jet template).
- Apply is always remove, then add. The update field is stored and hidden.

**Context** in the inspector is optional wrapping. It is not a free-form regex.

- Empty or `global` emits remove, then add, as-is. Use this for SR OS block-paste and for whole-service add and remove blobs.
- An `enter` set, for example `interface {{.LocalIface}}`, is one enter, then remove, then add, then exit.
- Tick **remove at root** when teardown must stay at configure root (`no` or `delete` of a service object).

Translation objects are edited in **Catalog → CLI objects** and looked up by service type and platform. `sros-md` falls back to `sros`. Huawei `vrp` uses `system-view` the same way as the other CLI platforms. The stored parent is still `_catalog/cli/<type>/<platform>`. That folder is not shown in the tree.

## Devices and services

**New device** (the page button, or **Create device** on a folder, site, or location) runs the same wizard as **Devices → New**.

- That includes interface addresses and the optional NetBox create.
- The device is attached under that node, or under `global` when the page button is used.
- A site on the folder is filled in on the device.
- **Attach** links a device that already exists.
- NetBox sync attaches every device and keeps it under its site.
- **Detach** removes the device from the tree and its config children (parameters, CLI, interfaces). The inventory row stays.
- The next sync places a NetBox device back under its site.

A **service** node is the same row as on the Services page.

1. Create from the tree. Pick a **definition** (Config → **Catalog** → Service definitions). Factum ships none.
2. Fill the form for that definition.
3. The row is written with **no endpoints** unless you fill the interface slots.
4. Save must meet the definition’s min and max.
5. Virtual refs show under each involved port. Two VLANs on one port are two refs.
6. Default delete on the tree **detaches** the node. The service row remains.
7. **Unrealize** (inspector or Services dialog) drops the type and the endpoints and keeps a Lime or commercial row.

## Catalog

**Catalog** (button on the Config page) holds definitions that are not tree nodes. It opens as a dialog that fills most of the page.

| Panel         | What it is                                                                                                        |
| ------------- | ----------------------------------------------------------------------------------------------------------------- |
| Variables     | Typed knobs. Assign values on a parameter object.                                                                 |
| Service types | Definitions you create: fields, interfaces (min and max), connection types, NetBox mapping. No built-in products. |
| CLI objects   | Service-translation command templates, one per definition and platform. Baseline CLI stays on the tree.           |
| Macros        | Reusable CLI fragments (`include "name"`).                                                                        |

Operators with write permission add variable definitions, types, translation CLI, and macros here. A new product is a catalog definition plus CLI objects.

## Export and import

**Export** and **Import** on the Config page move definitions as one JSON file (`factum2-config`).

Check a service definition, such as ELINE, and leave **Include related objects** on to take:

- Its translation CLI objects (`_catalog/cli/<type>/<platform>`, and any CLI object whose service type is that definition)
- Macros those templates `include`, including nested includes
- Variable definitions the templates read, and any variable assigned on an exported parameter object
- Parameter objects that assign those variables

You can also check CLI objects, macros, and parameter objects on their own.

Import matches by:

- Definition name
- Macro name
- Variable name
- CLI path, or service type plus platform
- Parameter path

It updates those objects.

- Features, connection types, and assignments **on the objects in the file** are replaced.
- Other definitions stay.
- Missing folders on a path are created.
- A device or service named in the path must already be attached in the tree.
- Secret values are left out unless **Include secret values** is checked.
- On import, an omitted secret keeps the value already stored.
- A new required secret with no value fails the import. The whole file is one transaction.

## How a push uses this

1. The [service](services.md) has a **service type** and endpoints (created or attached in the tree, or from the Services page).
2. Each endpoint's device has a platform. Factum picks the **CLI object** for that type and NOS (under `_catalog/cli`).
3. Feature blobs are rendered with the service, endpoints, macros, and resolved parameter values.
4. The driver applies the CLI. Login uses **Admin → Device sync** credentials (a per-device row, or `default`).
5. The same stored auth is used when the tree rebinds a pushed endpoint, or unrealizes with “remove from device”.

Use **Preview** on this page against a device before pushing a new CLI object from the service dialog. Push is still service-only. Baseline CLI is preview-only.

## Inheritance

- A parameter object applies to its parent and that parent's descendants.
- A variable set on a site-level object applies to devices under that site unless a closer object overrides it.
- Synced devices sit under their site, so they pick up those values.

A **resource** is a named CIDR list.

- Prefix fields on a definition that set `resource` pick a free prefix from the closest matching resource.
- The walk is interface, then device, then ancestors, then global.
- A pool under the service node is not used.
- Occupancy is last-write-wins.
