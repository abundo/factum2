# Factum

[![ci](https://github.com/abundo/factum2/actions/workflows/ci.yml/badge.svg)](https://github.com/abundo/factum2/actions/workflows/ci.yml)

Factum is the place you work on the network. Devices, customers, addresses,
and services live here. NetBox, Lime CRM, and BECS feed that picture in.
DNS, Icinga, LibreNMS, Oxidized, and Prometheus are produced from it, so a
change is made once and the downstream systems follow.

The same documentation is in the GUI under **Documentation**, and on
[the documentation site](https://abundo.github.io/factum2/).

## What you can do

- Keep one inventory of devices, virtual machines, roles, and chassis. A
  ROADM stays a shelf with its degrees, not a list of unrelated boxes.
- Draw the network: a map of sites and cables, racks, and floor plans.
- Plan addresses, prefixes, VRFs, ASNs, and route targets next to the
  devices that use them. A row that also lives in NetBox is updated there
  when you edit it here, so the two copies do not drift.
- Add a device in one pass, with its interfaces and addresses, and create
  the matching device in NetBox at the same time.
- Read switches, FortiGates, and Linux hosts. Interfaces, addresses, and
  neighbors become inventory and cables, instead of being typed in.
- Publish DNS, monitoring, and config backups from that inventory. One
  shared ignore list and one role list apply to every destination, so a
  filter is maintained in one place. A device can carry its own SNMP
  community when the site default is wrong for it.
- Sign operators in from the directory, and let switches and routers log
  in through RADIUS against the device's role.
- Open a live configuration, take a packet capture, and keep software
  images in one repository.
- Run and watch the syncs from Jobs. A full pass a few times a day, and a
  shorter pass when NetBox reports a change, keeps the copy current.

## Install

A published release installs on the server without a compiler. Create the
database, place the example config in `/etc/factum2`, and pick a release
in the installer. The steps, the reverse proxy, and worker nodes are in
the [production install guide](docs/install/index.md).

A worker runs the DNS, monitoring, and backup tools on the host that
owns those systems. Factum connects out to that host, so the worker
network only accepts the primary.
[Worker nodes](docs/install/workers.md).

Building from a checkout, and how a release is cut, is in
[DEV.md](DEV.md).

## License

[AGPL-3.0-or-later](LICENSE). Copyright (c) 2026 Anders Löwinger.
