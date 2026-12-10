---
title: Directory
order: 56
---

# Directory

**Admin → Directory** is people, roles, and folders. OpenLDAP and Active Directory are extra roots in the same tree. The form on the right is the selected server.

## Internal directory

- Select the base DN at the top of the internal tree.
- Enable the directory.
- Empty listen address uses `:389`.
- Bind DN is `cn=svc-factum,<base DN>`.
- NetBox, LibreNMS, and Icinga bind with that account, then search `(uid=%s)`.

Folders:

- **New folder** creates an organizational unit. Folders nest.
- Drag a person, a role, or a folder onto another folder to move it.
- Inside a folder: folders first, then name order.
- **Default** puts a person under `ou=People` and a role under `ou=Roles`.

Roles:

- A role can contain other roles (**Contains roles**).
- `member` lists people and roles placed directly in the role.
- `memberOf` lists every role above a person, including nested roles.
- A search can use `1.2.840.113556.1.4.1941` (`LDAP_MATCHING_RULE_IN_CHAIN`) on `member` and `memberOf`.

On the wire:

- Clients can bind and search. They cannot write.
- `userPassword` is never returned. A bind checks the local password.
- Accounts that sign in through an external directory are left out.
- Accounts without a local password hash are left out.
- Anonymous bind returns the root DSE and the subschema.
- `subschemaSubentry` is `cn=subschema`.
- Published classes: `inetOrgPerson`, `groupOfNames`, `organizationalUnit`, and the base DN domain classes.
- `group` is another name for `groupOfNames`.

LDAPS:

- Optional. Empty listen address keeps LDAPS off.
- The plain address and the LDAPS address must differ.
- **LDAPS certificate** is a row under Services → Certificates.
- The worker reads `<lego storage>/certificates/<domain>.crt` and the matching `.key`.
- `<domain>` is that certificate's first name, with `*` written as `_`.
- `worker.paths.lego_storage` must be the directory lego uses.
- **Worker hub certificate** uses the worker hub pair instead.

On each worker that should serve the directory:

1. Add an `ldap` command to `worker.commands`.
2. The command line is not executed. The name starts the listener.
3. The worker pulls the directory from the hub.
4. A copy is kept at `worker.ldap_state` (default `/var/lib/factum2/ldap/cache.json`).
5. While the hub is down, that copy is served.
6. The copy refreshes about every 30 seconds and contains password hashes. Restrict the directory to the factum user.

**RADIUS on the same worker uses this directory**:

- RADIUS binds to `127.0.0.1` on the plain listen port.
- The worker needs both `radius` and `ldap`.
- Renaming a role, or moving it, updates the group DN on RADIUS policies and on Authorization.
- MikroTik MS-CHAPv2 still needs Active Directory.

## External directory

- **OpenLDAP** and **Active Directory** add a server to the tree.
- Edit host, port, TLS, bind account, base DN, and search filter there.
- **Order** is the login sequence. Drag a server to change it.
- The local directory stays first and cannot be moved.
- Each enabled server is tried in that order.
- A server that is down, or that rejects the password, is skipped.
- If none accepts the client, access is denied.

Writes:

- Active Directory is browse-only.
- OpenLDAP can be changed when `ldap_writeback.bind_dn` and `ldap_writeback.bind_password` are set and the server is enabled.
- A person needs a username, a name, and a surname.
- A new group needs at least one member.
