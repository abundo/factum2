---
title: RADIUS
order: 57
---

# RADIUS

**Admin → Services → RADIUS** lets routers and switches log in with a username and password.

- The password check and the group check run on the RADIUS worker.
- By default the worker tries each enabled OpenLDAP or Active Directory server under **Admin → Directory**, in order.
- A server that fails is skipped. If none accepts the password, the client is denied.
- **Directory** can publish local users and roles, and RADIUS on the same worker can use that directory.
- Factum stores the policy and the login log. It is not in the login path. A Factum outage does not lock operators out.

## What is allowed

A login succeeds only when all of these are true:

- The switch source address is an enabled RADIUS client.
- The packet has a valid Message-Authenticator.
- A directory bind accepts the password (PAP). The worker never reads the password hash.
- The switch address belongs to a device synced from NetBox.
- The device is active.
- The user's `memberOf` groups include a group mapped to that device's NetBox role, or a group marked **All devices**.

Examples:

- A WDM group can log in to devices whose role is WDM.
- An all-devices group can log in to every role.
- A correct password in the wrong group is rejected.
- An address Factum does not know is rejected.

Role names match the device role from NetBox, ignoring case. The Groups tab lists roles synced from NetBox, including a role no device uses yet, and any role still stored on a device.

## Worker

1. Add a `radius` command to `worker.commands` on the host that should answer the switches.
2. The command line is not executed. The name starts the UDP listener.
3. Register that host as a worker node.
4. Switches send Access-Request to UDP 1812, or to the listen address on the Service tab.

The worker copies clients, group rules, device addresses, and directory settings to `worker.radius_state` (default `/var/lib/factum2/radius/cache.json`). It refreshes that copy while the hub is up. While Factum is down it keeps using the last copy.

- Accept and reject lines go to the Log tab when the hub is up.
- Until then they stay on the worker.
- The directory bind account and the shared secrets are in that file. Restrict the directory to the factum user.

## Switch side

Cisco, Arista, Nokia, Huawei, and Smartoptics:

- Logins use PAP.
- Enable Message-Authenticator on the switch.
- Use the shared secret from that switch's RADIUS client row.
- The address the switch sends from must be that client address and an address on the device in NetBox (primary or any interface).

MikroTik (Winbox, SSH, WebFig, API):

- These send MS-CHAPv2.
- The check works only against Active Directory.
- Create a computer account. Fill **AD computer account**, its password, and the NetBIOS domain on the Service tab.
- The worker asks a domain controller to verify the response, then still requires the LDAP group for the device role.
- Built-in accept attributes include `MikroTik-Group = write`. Change `write` to the RouterOS group you want, such as `full` or `read`.
- OpenLDAP and the internal directory cannot check MS-CHAPv2. Those attempts are rejected.

## Internal directory

1. On **Admin → Directory**, enable the internal directory.
2. Turn on **RADIUS on the same worker uses this directory**.
3. Add an `ldap` command next to `radius` on that worker.

RADIUS then binds to `127.0.0.1` on the directory's plain listen port and reads `memberOf`, including nested roles. The group DN in a policy is the role's DN, for example `cn=wdm,ou=Roles,dc=factum,dc=local`. Renaming the role or moving its folder updates policies that stored the old DN. See [Directory](directory.md).

## Privilege attributes

An accepted login also returns **Accept attributes** from the Service tab. Until you save a change, the built-in set is sent:

- Smartoptics `Userrole1` = `admin`
- `Service-Type` = `NAS-Prompt-User`
- Cisco and Arista `shell:priv-lvl=15`, plus Arista `shell:roles=network-admin`
- Nokia SR OS access `both` and netconf (`4`), profile `administrative`, default action `permit-all`
- Huawei exec privilege `3`

A box ignores attributes from other vendors. Comment a line with `#` to stop sending it.
