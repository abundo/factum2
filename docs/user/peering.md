---
title: Peering
order: 42
---

# Peering

**Provisioning → Peering** stores external BGP neighbors for a device
that is already in Factum. The device and its interfaces come from
**Devices**. Saving a row stores it here. This page has no button that
pushes the router. A neighbor that is already on the router stays there
until you remove it, as described at the end.

One session can hold an IPv4 neighbor, an IPv6 neighbor, or both.
The same is true of a private link. An exchange attachment already
has both local addresses.

## Before the first neighbor

On **Sessions**:

1. **Local AS → New**. This is your ASN, the number in `router bgp`.
   Give it a name.
2. **Routing tables → New**. Pick the router. **Process ASN** is that
   same ASN. There is one process per device, so a second table on the
   same router does not start a second BGP process. Leave **VRF** empty
   for the global table. A name is the VRF those neighbors sit in. The
   shipped Arista template does not enter a VRF, so a named VRF is stored
   and is not configured by that template.

**Groups** on the same tab are optional. A group holds the knobs that
several neighbors on that table share: remote AS, **Local AS**, import,
export, MD5, relationship. **Local AS** is `neighbor local-as` toward
those peers. It is not a second BGP process. A value set on the session
wins. Otherwise the neighbor takes the group, then the exchange (for an
exchange neighbor), then the matching row on **Policies**. A prefix
list on a group or a policy applies only to its own family. A route map
applies to both.

## Filters

Build these before the neighbor if you want import and export set when
you save it. A later push needs one inbound object and one outbound
object. Each is a prefix list or a route map, not both in the same
direction.

**Prefix lists → New**. One list is one family. **Manual** and **RPKI
(manual)** take one prefix per line, with optional `ge` and `le`. An
**IRR** list needs an **AS-SET**. Leave **Max length** empty to use 24
for IPv4 and 48 for IPv6. **Fetch** asks the registries enabled under
**Admin → Settings → Peering** and leaves a pending change. It does not
change the list. On **Changes**, **Accept** copies the change onto the
list and **Reject** leaves the list as it is. Mail goes to the addresses
on that settings page. An empty list, or no mail server, shows the
notice as skipped.

**Check drift** on a prefix list compares the stored prefixes with what
RIPEstat sees announced for an AS. It does not change the list. For a
named AS-SET, type the ASN. `AS65001` is read from the AS-SET.

`bogon-v4` and `bogon-v6` are built in. They are not attached to a
neighbor.

**Route maps** are ordered permit and deny clauses. The map itself has
no address family. A clause matches one prefix list, and that list is
IPv4 or IPv6. A clause can also set local preference, prepend, or a
community.

**Policies** is the default import and export for **Customer**, **Peer**,
and **Transit**, inbound and outbound. **Peer** means settlement-free.
Transit inbound expects a route map that ends in permit all. A prefix
list there shows **Use this prefix list for transit inbound**, and the
list's implicit deny is what that checkbox accepts.

## Private link

A private link is one port. It can carry IPv4, IPv6, or both.

1. **PNIs → New**. Name it. Pick the device and the interface. Set
   **Local IPv4** and **Peer IPv4**, **Local IPv6** and **Peer IPv6**,
   or both pairs, and **Remote AS**. A family you set needs both
   addresses. Save.
2. Open it again to add an **Edge ACL** for each family the link has.
   That is the source filter for this port: an **ACL name** and a
   **Source prefix list** of that family. **Save ACL**. An exchange
   port does not get this ACL.
3. **Sessions → New**. **Table** is the routing table from the first
   section, and its device must be the PNI's device. **Kind** is **PNI**.
   Pick the PNI. **Peer IPv4** and **Peer IPv6** must match the PNI
   when they are set. A session can use one family of a dual-stack
   PNI. Set **Relationship**, **Local AS**, and the import and export
   for each family you peer, or leave them to the group or the policy
   default. **Max prefix** is one limit for both neighbors, and the
   action is **Warning** or **Shutdown**. **Multihop** can be stored.
   A push refuses a neighbor whose effective multihop is on.

## Internet exchange

The exchange is the fabric. Each of your routers attaches to a LAN.
Each neighbor on that LAN is its own session.

1. **Internet exchanges → New**. Set **Name** and **Slug**. Import and
   export here apply to neighbors on this exchange when the neighbor and
   its group leave them empty. Save, then open the exchange again.
2. **Add LAN**. The prefixes are the peering LAN, for example
   `192.0.2.0/24` and `2001:db8::/64`. A neighbor address has to fall
   inside the prefix for its family. Those LAN prefixes are not accepted
   as routes from the neighbors.
3. **Add attachment**. Pick the LAN, your device, and the interface that
   faces the exchange. **Local IPv4** and **Local IPv6** are your
   addresses on that LAN.
4. **Sessions → New**. **Table** must be a routing table on the same
   device as the attachment. **Kind** is **Internet exchange**. Pick the
   attachment. Set **Peer IPv4**, **Peer IPv6**, or both. Each address
   has to fall inside the LAN prefix for that family. Set **Remote AS**,
   **Relationship**, **Local AS**, and the import and export for each
   family the same way as on a private link. Repeat for each neighbor.

**Candidates** can fill in exchange neighbors from PeeringDB. Set the
API key under **Admin → Settings → Peering**, then **Refresh**.
**Accept** asks for the device, the interface, and the routing table.
An attachment for that device and interface must already exist. Accept
creates one disabled session with both addresses and does not copy
prefixes. The max-prefix figure is a PeeringDB suggestion, not a filter.
**Dismiss** drops the suggestion. Enable the session on **Sessions**
when the filters are in place.

## Registries

**Admin → Settings → Peering** chooses which IRR registries a fetch
queries. RIPE and RADB start enabled. APNIC, ARIN, AFRINIC, and LACNIC
stay off until you enable them. The address of each registry is fixed.
The same page holds the PeeringDB API key and the mail recipients. After
you save a key, the page shows that a key is stored and a blank field
keeps it. A separate checkbox clears the key. Settings → Factum does not
change these values.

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
