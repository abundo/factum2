---
title: Peering
order: 42
---

# Peering

**Provisioning → Peering** stores external BGP sessions for a device that
is already in Factum. An internet exchange and a private link are
separate rows. Saving a session stores it here. The router is updated
only by a later apply, and this page has no Apply button.

## Sessions and filters

The page has tabs for sessions, internet exchanges, private links, prefix
lists, route maps, relationship defaults, pending changes, and PeeringDB
candidates. A session uses its own value when one is set, and otherwise
takes the value from its group, then from the exchange, then from the
relationship default.

A prefix list is typed by hand or built from an IRR AS-SET. **Fetch**
asks the enabled registries and stores a pending change. Accept on the
**Changes** tab copies that change onto the list. Reject leaves the list
as it is. The mail notice goes to the addresses under Admin → Settings →
Peering. When that list is empty, or mail is not configured, the change
says the notice was skipped. That row is the alert.

**Check drift** compares the stored prefixes with the prefixes RIPEstat
sees announced for an AS. It leaves the list unchanged.

## Registries and PeeringDB

**Admin → Settings → Peering** chooses which IRR registries a fetch
queries. RIPE and RADB start enabled. APNIC, ARIN, AFRINIC, and LACNIC
stay off until you enable them. The address of each registry is fixed.
The same page holds the PeeringDB API key and the mail recipients. After
you save a key, the page shows that a key is stored and a blank field
keeps it. A separate checkbox clears the key. Settings → Factum does not
change these values.

A PeeringDB refresh writes candidates. Accepting one creates a disabled
session when the exchange is already attached to a device and an
interface. It does not copy prefixes onto a list and it does not
configure the router. The suggested maximum is a hint you can edit on
the session.

## Removing config from a router

Removing the peering rows from the database leaves neighbors and prefix
lists that are already on a router in place. Take them off the router
first.

**Withdraw** on a prefix list removes that list from each router that has
a copy, and leaves the list stored here. Withdraw is refused while a
session, a route map, or an exchange still refers to the list.

Deleting a session that has already been pushed asks you to remove the
neighbor from the router as well. That removal is the neighbor only. A
prefix list that another session still uses stays on the router. A
session that has not been pushed is deleted here only.

An Arista change is one commit, so a failed push leaves the previous
configuration. Other platforms have no shipped template until you add
one under Config.
