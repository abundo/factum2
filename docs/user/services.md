---
title: Services
order: 30
---

# Services

**Services** is the commercial inventory: a service ID, a customer, delivery points, bandwidth, and, when realized, a catalog definition with endpoints on devices.

- Capacity rows also appear as **service objects** on the [Config](config.md) tree once they have a **definition**.
- The tree node is the same row.
- Factum ships no built-in products.
- Definitions live in Config → Catalog → Service types.

## List and edit

- Filter by customer when you arrived from the customer page.
- Open a service to change details, endpoints, and, when the type supports it, push config to devices.
- The Config tree inspector edits type and endpoints the same way.

Rows synced from Lime cannot be edited or deleted here. Lime owns:

- Company
- Delivery points
- Product
- Service
- Comment
- Service ID
- Agreement status

The next Lime sync overwrites those fields.

- **Realize** a Lime-sourced row to set a definition and endpoints.
- **Unrealize** drops device and NetBox state and keeps the CN.
- Lime delete is refused. Unrealize is allowed.
- A Lime sync **removes** Factum rows for deliveries that Lime no longer returns.
- On a full sync with no company filter, it also removes companies Lime no longer returns.
- Inactive Lime persons stay as contact rows but are unlinked, so they are not mailed.
- When that run adds, updates, or removes any of those rows, and Admin → Sources → Lime lists report recipients, Factum emails the changes.
- A run that only refreshes unchanged rows does not send mail.

## Create

**New** opens a two-step wizard:

1. **Product** — Capacity (CN/CI), Wavelength, or Fiber. Capacity here is a commercial row. It does not require a config definition.
2. **Details** — customer, delivery points, product text.

You can also create from the Config tree (right-click a folder):

1. Pick a definition.
2. Fill that definition’s form.

That creates the inventory row and the tree node together. Lime create is not offered from the tree. Use **Realize** on an existing CN to attach a definition without a second row.

Service ID prefixes:

- Capacity: **CN** (external) or **CI** (internal)
- Wavelength: **VL** or **VI**
- Fiber: **LF** or **LI**

If you leave service ID blank, Factum assigns the next `<type><5-digit>` value, for example `CN00042`.

- Wavelength and fiber have no config definition. They are inventory rows and are not offered in the config tree.
- Realized capacity services get endpoints and can be pushed.

## Endpoints and push

On a realized capacity service, each **interface** is a port plus the fields the definition asks for (VLAN, ServiceID, and similar). There are no named A/B roles.

1. Save endpoints on the service (dialog or Config inspector).
2. **Push** renders the CLI object for each device's NOS and applies it.
3. Drag a tree ref to another port to rebind. Factum removes the old CLI when a previous push snapshot exists.
4. Rebind, unrealize-from-device, and push all log in with **Admin → Device sync** credentials.

**Show configuration** on the edit dialog:

- Renders that CLI for the devices and interfaces currently selected, including unsaved picks.
- Does not contact the devices.
- Push still needs write permission.

Login uses **Admin → Device sync** (a per-device row, or `default`). The recorded operator is:

- Arista EOS: the configure-session description
- Nokia SR OS and Cisco IOS-XR: the commit comment, for example `factum push CN00042 by Alice Andersson`

Preview from the [Config](config.md) page before you rely on a new CLI object.

NetBox L2VPN import fills endpoints on matching Factum services after device-sync and `factum2-netbox sync`. It does not create service rows. Lime, the wizard, or tree create still owns creation.

## Maintenance

When optical modeling is on, **Maintenance** windows compute impact from wavelength and fiber paths. Packet-only deployments do not show that menu.
