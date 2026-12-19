---
title: Datacenter
order: 25
---

# Datacenter

Factum draws racks, rooms, and direct cables.

- Inventory that came from NetBox stays owned by NetBox. Imported racks and mounts are visible here and cannot be moved.
- Factum-created racks and devices can be placed locally.
- Floor-plan drawings and graph node positions are always local. They survive a NetBox sync.

## Racks

**Infrastructure → Racks** lists every rack. Open a row for the elevation.

- Rails are numbered. Front and rear faces are both shown.
- A full-depth device occupies both faces.
- A device type with no height shows as unknown, not as 1U.
- Place a local device with the form. Offset is U from the bottom of the rack.
- Unmount removes the mount only. The device stays in inventory.
- Change an imported placement in NetBox, then sync.
- Zero-U accessories sit in a separate list.
- Virtual machines cannot be racked.

## Floor plans

**Infrastructure → Floor plans** are drawings of a site.

1. Create a plan, or rename one, from the list.
2. Edit, then drag racks onto the room.
3. Racks snap to the grid and rotate in 90° steps.
4. Save or Cancel keeps a draft. Undo is in-session.
5. A rejected or stale save keeps the draft so you can reload or reapply.

Dragging a rack on the plan does not change which site it belongs to. From a rack on the plan, open its elevation.

## Connections

**Infrastructure → Connections** shows **direct interface-to-interface cables**. A cable stores type, status, color, length, and description. **Trace** walks those cables and continues through optical cross-connects. Patch panels and power are not part of the walk.

**Between devices** is the editor. It opens on one device column.

- Connected physical interfaces are listed. Virtual ports, LAGs, and ports with no cable stay hidden.
- **Add device** appends another column. Each device sits in its own box.
- Cables between neighbouring columns are lines.
- Point at a port circle to see the device and interface it connects to.
- Click a circle to open that device in the next column.
- Drag from one device onto another to create a cable. Pick one free interface on each side.
- Click a cable line to change the label or the endpoints, or use the trash control to remove it.
- If both ports already exist in NetBox, Factum creates, changes, or removes the cable there too.
- Factum-only devices keep the cable local.
- A port that is already cabled cannot take a second cable.

**Graph** is the neighbourhood map.

- Filter by site or rack.
- Cables that leave the selected scope appear as labelled stubs.
- Rearranging nodes stores the layout only. It does not create or edit cables.

## Device types

Local device types can set:

- Height in U
- Whether the chassis is full depth
- Whether the type is a VM

Height and depth drive occupancy. Leave height blank when you do not know it. Factum does not assume 1U. A VM is not placed in a rack.
