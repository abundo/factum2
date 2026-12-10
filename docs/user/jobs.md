---
title: Jobs
order: 50
---

# Jobs

A job is one trigger. It has one task per target.

- The primary sends each task to a connected worker that handles that target.
- Housekeeping runs on the primary.
- NetBox changes reuse the `netbox` command and add `--delta`. List `--delta` in that command's `allow_args`.
- A `worker.commands` entry named `netbox-delta` is ignored.

## Overview

**Jobs → Overview** has three tabs.

### Overview

- **Sources** — BECS, Lime, NetBox, device sync, Peering IRR. Peering IRR runs on the primary. It does not push a router.
- **Destinations** — DNS, certificates, Icinga, LibreNMS, Oxidized, Prometheus
- **Maintenance** — housekeeping (trim old job history)

**Sync** queues that target.

**Sync all**:

1. Runs every enabled sync target.
2. Sources run before destinations, one at a time.
3. Housekeeping and Peering IRR are not included. Run them from their tiles or a schedule.

If no connected worker handles a target, the job is marked failed at once. It still shows in history.

### Status

Open a job to see each task, the exit code, and the info, warning, and error lines.

### Workers

Shows which nodes are configured, which are connected, the roles each one handles, and the last error.

## Scheduler

Each row has a name, one or more jobs, and an enabled flag.

- Jobs run one at a time, sources before destinations.
- **All jobs** stands alone. It is every enabled sync. It does not include housekeeping.
- Presets cover common intervals.
- **Custom** is five fields: minute, hour, day of month, month, day of week.

Housekeeping does not start by itself. Schedule it, or click **Run** on its tile.

## Device deletions

LibreNMS delayed delete is a separate queue.

- The list shows devices LibreNMS still has that Factum no longer wants monitored.
- The reason is no matching device, disabled, or not monitored.
- Wait for the grace period, or delete on the next sync.
- Turn the delay on under Admin → Destinations → LibreNMS.
