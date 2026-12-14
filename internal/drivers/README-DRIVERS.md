# internal/drivers

Device drivers talk to network devices directly (NETCONF, vendor JSON-RPC,
or classic SSH CLI screen-scraping) to read/write interface state, fetch
running config, and provision ELINE services. Each platform lives in its
own `driver_<platform>.go` (+ `driver_<platform>_eline.go` where ELINE is
supported) and registers itself with `registerDriver` in an `init()`, so
`NewDriver`/`SupportedPlatforms` (`driver.go`) never need to change when a
platform is added. Netbox platform names currently registered:

| Platform key(s)   | Driver                              |
| ----------------- | ----------------------------------- |
| `eos`             | Arista EOS                          |
| `ios-xr`          | Cisco IOS-XR                        |
| `ciscosmb`        | Cisco SMB (SG300/SG350/C1200/C1300) |
| `sros`, `sros-md` | Nokia SR OS (same factory)          |
| `vrp`             | Huawei VRP                          |
| `ibos`            | Waystream iBOS (LLDP cables only)   |
| `linux`           | Linux (read-only, SSH)              |
| `fortios`         | Fortinet FortiOS (read-only, SSH)   |
| `openroadm`       | Open ROADM MSA (read-only)          |

This file is the single place that documents _how each driver works_ and
_how they differ from one another_. Per-driver Go files should only carry
comments about that file's own local implementation details - if a comment
starts comparing platforms, it belongs here instead. This is what keeps
adding a fourth, fifth, ... platform from requiring edits to every existing
driver's comments just to keep a comparison table up to date.

## Transport summary

| Platform       | Interface read/write                                                  | Exec / running-config text | Config save                                        |
| -------------- | --------------------------------------------------------------------- | -------------------------- | -------------------------------------------------- |
| Arista EOS     | NETCONF/OpenConfig, falls back to eAPI                                | eAPI JSON-RPC              | eAPI `copy running-config startup-config`          |
| Cisco IOS-XR   | NETCONF/OpenConfig (candidate+commit)                                 | SSH CLI                    | not supported (commit already persists)            |
| Nokia SR OS    | NETCONF/OpenConfig read; native `nokia-conf` write (candidate+commit) | SSH CLI (MD-CLI)           | not supported (commit already persists)            |
| Huawei VRP     | SSH CLI only                                                          | SSH CLI                    | SSH CLI `save` + `y` confirmation                  |
| Cisco SMB      | SSH CLI only                                                          | SSH CLI                    | SSH CLI `copy running-config startup-config` + `y` |
| Waystream iBOS | not supported (BECS owns the element)                                 | not supported              | not supported                                      |
| Linux          | SSH exec `ip -json` (read-only)                                       | SSH exec                   | not supported                                      |
| FortiOS        | SSH exec `show` / `diagnose` (read-only)                              | SSH exec                   | not supported                                      |
| Open ROADM     | NETCONF `org-openroadm-device` (read-only)                            | NETCONF YANG XML           | not supported (read-only)                          |

## LLDP neighbors

`GetNeighbors` feeds device-sync's cable pass.

| Platform                            | How neighbors are read                                                                                                                                              |
| ----------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Arista EOS                          | eAPI `show lldp neighbors` (JSON). No SNMP.                                                                                                                         |
| Open ROADM                          | NETCONF `external-link` list. Not LLDP.                                                                                                                             |
| Linux                               | SSH `lldpcli show neighbors -f json`. SNMPv2c LLDP-MIB only when that command fails and a community is set.                                                         |
| FortiOS                             | SSH `diagnose lldprx neighbor details` (FortiOS 7.6.3+: `diagnose lldp rx neighbor details`). No SNMP.                                                              |
| IOS-XR, SR OS, VRP, Cisco SMB, iBOS | SNMPv2c walk of IEEE 802.1AB **LLDP-MIB** `lldpRemTable` (`1.0.8802.1.1.2`). **LLDP-V2-MIB** (`1.3.111.2.802.1.1.13`) is used only when the original MIB is absent. |

The community is `DriverParam.SNMPCommunities`, filled from the device-sync credential's SNMP community (`device_sync_auths.snmp_community`, the per-device row or `default`). An empty community makes `GetNeighbors` fail on the SNMP platforms; interface sync still runs on every platform except iBOS, which never syncs interfaces. Linux does not need a community when `lldpcli` succeeds. FortiOS does not use the community.

Installing `lldpd` does not answer SNMP by itself. `lldpd` implements LLDP-MIB only as an AgentX subagent, enabled with `lldpd -x` (or `lldpcli configure system agentx`), and only while `snmpd` is running as the AgentX master (`master agentx`). The package leaves that flag commented out. The SSH user also has to be allowed to read lldpd's socket (on Debian that is group `_lldpd`, mode 660). `ip -json` needs iproute2. A port id whose subtype is a MAC, a network address, or an agent circuit id is dropped. `interfaceAlias`, `interfaceName`, and `local` are kept, still short names when the box advertises them (`gi9`, `gi3`), so `ExpandInterfaceName` still applies.

Three of the six platforms (EOS, IOS-XR, SR OS) expose the standard
`openconfig-interfaces`/`openconfig-platform` YANG models over NETCONF, so
they share one filter/reply shape and one set of dial/edit helpers
(`openconfig.go`) instead of each parsing its own XML. Open ROADM also
speaks NETCONF but against the native `org-openroadm-device` tree, not
OpenConfig - it reuses `netconfDial`/`netconfGet` and has its own XML
types (`driver_openroadm_xml.go`). VRP and Cisco SMB have no NETCONF/JSON-RPC
management API at all, so every one of their operations goes over plain SSH
CLI - the same SSH/idle-detection transport (`sshRunCLI`/`sshRunCLIPipeline`
in `openconfig.go`) that IOS-XR and SR OS fall back to for the handful of
things NETCONF can't do (arbitrary CLI commands, CLI-text running-config,
in SR OS's case also config _writes_ outside interface descriptions - see
below).

## Arista EOS (`driver_arista_eos.go`, `driver_arista_eos_eline.go`)

EOS speaks two management interfaces, and this driver uses both:

- **NETCONF** (`openconfig.go`, same OpenConfig models/helpers as SR OS and
  IOS-XR) for reading interface state and editing interface descriptions.
- **eAPI** (`eapi.go`, EOS's JSON-RPC "command-api") for everything
  CLI-shaped - `Exec`, `Version`, `RunningConfigGet`, `RunningConfigSave` -
  since NETCONF has no RPC for arbitrary CLI commands, `show running-config`
  as text, or a config save, and there's no confirmed
  `openconfig-platform` chassis support on EOS the way SR OS has.

EOS's OpenConfig/NETCONF agent isn't on by default, so the two
NETCONF-backed methods (`GetInterfacesStatus`, `SetInterfaceDescriptions`)
fall back to the equivalent eAPI CLI commands when the NETCONF session
can't be established (`eapiFallback`). Whichever transport answers, the
returned values have the same shape - notably interface status, which eAPI
reports in its own camelCase vocabulary that `eapiOperStatus`/
`eapiAdminStatus` map onto the OpenConfig values the NETCONF path produces.
Both list subinterfaces (`Ethernet2.210` and friends): `show interfaces
description` naturally, the NETCONF read because the shared OpenConfig
filter selects the nested subinterfaces list too - so both transports
return the same set of names in the same order.

VLAN/switchport config (`SetInterfaceVLANs`) has no NETCONF path at all
(`openconfig-vlan` is unverified/unused in this codebase) - it always goes
over an eAPI config-mode CLI session, ensuring every referenced VLAN ID
exists in EOS's own VLAN database first (EOS rejects `switchport ...vlan`
for an undeclared VID).

`GetDeviceConfig` parses eAPI's `show running-config` JSON tree
(`eapiConfigLines`/`eapiDescend` walk it the way a hierarchical parser
would walk indented CLI text) into interfaces/VLANs/ELINE/ELAN/VRF/L3VPN.

Tools → Device config reads EOS as CLI text (`RunningConfigGet(false)`)
and parses every indented block into a context (`running_config.go`).
eAPI can also return that tree as JSON — each command line is a key
whose `cmds` object is the context under it — but the page keeps the
CLI text, because that is what the editor commits and because a banner
is not an indented `cmds` block. root is the top-level commands that do
not open a block. interfaces groups each interface. radius-server,
management api, router bgp, router isis, and every nested block
(address-family, vrf, and the rest) are their own nodes. A node's
editor text is that context plus the contexts under it, indented three
spaces per level. A `banner` block, which EOS prints up to a line `EOF`
rather than by indent, is a node too, and a commit of it rewrites the
banner. `CommitRunningContext` applies one context's line diff inside a
configure session (`configure session`, the enter path, the commands,
`commit`). A rejected command aborts the session. The session
description carries the operator comment; EOS configure sessions have
no `commit comment`.

### EOS ELINE

`ApplyELINE`/`RemoveELINE` provision an `mpls-ldp` pseudowire (for a
cross-device ELINE) plus a patch-panel entry cross-connecting this device's
subinterface to it, or directly to another local subinterface for a
same-device ELINE. The whole change runs inside an EOS "configure session"
(`eosELINESession`) so it commits atomically - either everything lands, or
the session aborts and nothing changes. GUI service push
(`web.ApiServicePush`) records the operator on the device when the
platform supports it: EOS as `configure session NAME description "..."`,
SR OS as `commit comment "..."`, IOS-XR as unquoted `commit comment ...`.
Stale pseudowire/patch/subinterface
config from a previous apply of the same service is deleted first via the
`cleanup` define in `templates/eos_eline.tmpl` (ApplyELINE renders the full
template; RemoveELINE renders only `cleanup`), keyed deterministically by
service name; deleting something that was never configured is a
confirmed-benign no-op inside a configure session (unlike re-entering an
already-completed _session_ by that name, which errors - hence the
best-effort pre-cleanup in `eosELINESession` that clears any leftover
session before the real apply). Verified end-to-end against real EOS
hardware, including cross-vendor apply/parse/remove against a live SR OS
peer (`driver_eline_integration_test.go`, gated on
`FACTUM_TEST_EOS_*`/`FACTUM_TEST_SROS_*` - see DEV.md's Testing section).

## Cisco IOS-XR (`driver_iosxr.go`, `driver_iosxr_eline.go`)

IOS-XR has supported NETCONF against OpenConfig-modeled YANG paths since
well before the 6.6 train this codebase targets, so - like SR OS and EOS -
interface state/description edits go over NETCONF, reusing
`openconfig.go`'s dial/get helpers and OpenConfig XML shapes. Unlike those
two, though, XR's `<edit-config>` only accepts the candidate datastore:
edits must be locked+committed via `netconfEditConfigCandidate` rather than
applied to running directly (RFC 6241 §8.3) - `GetInterfacesStatus`/
`SetInterfaceDescription(s)` are the only methods shared as-is with the
OpenConfig plumbing; the edit path needs XR's own candidate+commit variant.

NETCONF has no RPC for arbitrary CLI commands or CLI-text running-config,
so `Exec` and `RunningConfigGet` fall back to plain SSH CLI.
`RunningConfigSave` has no XR equivalent: a NETCONF `<commit>` already
applies straight to the running datastore and persists across reload,
so there's no separate "copy running-config startup-config"-style save
step the way EOS needs.

`SetInterfaceVLANs` is unsupported: XR has no per-interface global-VLAN
concept, only bridge-domain/EVI-scoped L2 (see `Interface.SwitchportMode`'s
doc comment in `models.go`).

`GetDeviceConfig` parses `show running-config` via the shared hierarchical
CLI parser (`config_context.go`) and `tagparse.go`'s declarative
`cfg:"..."`-tagged-struct engine, rather than a hand-written regexp+switch
walk.

Tools → Device config uses that same CLI text. IOS-XR has no JSON
running-config. The tree is the indented blocks (one space per level),
with each interface under an `interfaces` folder. `CommitRunningContext`
enters the context in a `configure` candidate, sends the line diff
(`no` for a removed line), `commit comment` (unquoted), and always
`abort` afterwards so a rejected command is not left uncommitted.

### IOS-XR ELINE

`ApplyELINE`/`RemoveELINE` provision an l2transport subinterface plus an
`l2vpn / xconnect group default / p2p` entry cross-connecting it to a
pseudowire toward the remote device (or directly to another local
subinterface for a same-device ELINE) - the same shape as EOS's
pseudowire+patch and SR OS's epipe+SAP. Since XR has no NETCONF RPC for
arbitrary CLI text, this goes over the classic SSH CLI
(`sshRunCLIPipeline`) inside a "configure" candidate session: commands are
pasted as one block, then `commit`, then an unconditional `abort` to leave
config mode without risking the interactive "Uncommitted changes found,
commit them?" prompt a scripted session can't answer (mirrors SR OS's
commit-then-discard shape below; XR's `abort` is the equivalent of MD-CLI's
`discard`).

`templates/iosxr_eline.tmpl` hardcodes subinterface MTU `9118` and
references a pre-existing `pw-class cw` (analogous to SR OS's
apply-groups - assumed already provisioned on the device, not created by
this driver). Cross-device p2p entries also set a human-readable
`description PEER=<name> interface=<iface>.<vlan>` from
`ELINERemotePeer.DeviceName`/`RemoteIface`/`RemoteVLAN` - the same
convention SR OS uses on its spoke-sdp, unused by EOS.

Coverage today is network-free command construction only
(`iosxrELINECommands` in `driver_iosxr_eline_test.go`): no containerlab
image and no live-device integration test for XR (unlike EOS and SR OS -
see below). **Not confirmed against real hardware** - the `pw-class cw`
assumption and `iosxrCLIErrorMarkers`'s `"% ..."` pattern are best-effort
guesses at XR's commit-failure text, not something scanned from a real
commit error.

## Nokia SR OS (`driver_nokia_sros.go`, `driver_nokia_sros_eline.go`)

SR OS has no REST/JSON-RPC management API (that's EOS's eAPI). This driver
talks NETCONF (RFC 6241, XML RPCs framed over an SSH subsystem per RFC 6242) for everything except `RunningConfigGet` and `Exec`, which shell out
over classic SSH to run CLI commands directly.

Reads (`Version`, `GetInterfacesStatus`) use the same OpenConfig-modeled
YANG paths as EOS/IOS-XR (`openconfig.go`'s dial/get helpers and OC XML
shapes), since SR OS's NETCONF agent does mirror live interface/platform
state into `openconfig-platform`/`-interfaces` "state" containers. Writes
(`SetInterfaceDescription(s)`) do **not** use OpenConfig, unlike EOS/IOS-XR:
confirmed against a real 7250 IXR (TiMOS-C-24.10.R4) that editing
`openconfig-interfaces`' "config" container commits without error but is a
disconnected shadow node never applied to the actual port - `show port
description` (and `openconfig-interfaces`' own "state" container, which
does mirror real config) stayed unchanged after the edit. The writable path
is Nokia's native YANG model instead (`urn:nokia.com:sros:ns:yang:sr:conf`,
module `nokia-conf` - the same tree the classic/MD-CLI "configure" command
walks), built by `newNokiaEditPortDescriptions`. One consequence of that
split: `GetInterfacesStatus` lists subinterfaces (the shared OpenConfig
filter selects them), but `SetInterfaceDescription(s)` can only write
ports - a subinterface name reaches the device as a `nokia-conf` port-id
that doesn't exist and is rejected, rather than being routed to a nested
OpenConfig subinterface path the way EOS's/IOS-XR's
`newOcEditInterfaces` does it.

SR OS also does not support the `:writable-running` capability (confirmed
via the device's advertised NETCONF capabilities - candidate/
confirmed-commit/rollback-on-error/validate/startup/url, no
writable-running): `edit-config` against the running datastore is rejected
outright. So, like IOS-XR, this driver needs the candidate+lock+commit
workflow (`netconfEditConfigCandidate`), not `openconfig.go`'s
direct-running `netconfEditConfig`.

`RunningConfigGet`/`Exec` disable paging (`//environment no more`) and run
the requested command over SSH; `RunningConfigSave` is unsupported for the
same reason as IOS-XR - SR OS's `<commit>` lands directly in the running
datastore, with persistence across reboot a distinct, unrelated MD-CLI step
("admin save") this driver doesn't implement. `SetInterfaceVLANs` is
unsupported: SR OS has no per-interface global-VLAN concept at all - every
VLAN-tagged construct is a SAP scoped inside a service (epipe/vpls/vprn),
not a standalone interface property.

Tools → Device config for SROS-MD reads `admin show configuration json`
(`RunningConfigGet(true)`). The configure object is the context tree:
a JSON object is a context, a list is a folder of contexts (one per
element, labeled by its key), and scalar leaves stay in the parent
body. The editor shows that context as MD-CLI. `CommitRunningContext`
applies the MD-CLI diff (`delete` for a removed leaf or block) inside
`edit-config exclusive`, then `commit comment`, `discard`, `exit all`,
and `quit-config`. Classic `sros` is not on this page.

`GetDeviceConfig` fetches `show configuration json` over SSH and walks the
resulting `map[string]any` tree with best-effort accessors
(`srosMap`/`srosSlice`/`srosStr`/`srosInt`) rather than a fixed struct,
since every field is optional depending on what's actually configured. SAP
IDs (e.g. `"1/1/1:3704.*"`) are registered as `Interface`s in their own
right (`srosAddSapInterface`, `Type: "virtual"`, `Label: "SAP"`, `Parent`
the underlying physical port) since SR OS has no real subinterfaces - the
Netbox-side interface an admin creates as a SAP's stand-in is otherwise
invisible to `InterfacesByName` and gets deleted by device-sync's
orphan-cleanup.

### SR OS ELINE

Config is pushed as MD-CLI block-paste text over the same SSH transport as
`RunningConfigGet`/`Exec` (`sshRunCLIPipeline`, one write plus one idle
wait for the whole batch - not one write-and-wait per line, which used to
make an apply take on the order of a minute and a half), inside an
`edit-config exclusive` candidate session so a failed apply can be
discarded rather than half-committed - MD-CLI's equivalent of EOS's
"configure session". See `templates/sros_eline.tmpl` for the actual command
shape, confirmed against a real device's "info inheritance" output.

Three structural differences from EOS's ELINE path worth knowing:

- **Almost nothing is set explicitly.** Both the epipe (`eline-defaults`)
  and the sdp (`sdp-default`) lean on an apply-group already provisioned on
  every device for customer/service-mtu/control-word/vc-type/
  delivery-type/ldp and every nested object's own admin-state. EOS has no
  equivalent (its pseudowire sets MTU/control-word directly via
  `ELINERemotePeer.MTU`/`ControlWord`), so those two fields are simply
  unused on this platform. Overriding one of these values today requires
  changing the apply-group or adding a per-service override leaf - there's
  no field for it on `ELINEIntent`.
- **A SAP lives entirely nested inside its owning epipe** - there's no
  separate subinterface object the way EOS's dot1q subinterface is. A
  wholesale `delete <epipe>` therefore already removes every SAP/spoke-sdp
  under it in one shot, so `ELINEIntent.StaleSubinterfaces`/
  `ELINERemoval.StaleSubinterfaces` (which exist for EOS's separate-
  subinterface cleanup) are unused by this driver.
- **A cross-device ELINE rides an MPLS SDP shared by every ELINE service**
  toward that neighbor, unlike EOS's pseudowire (one per service, owned
  outright by it) - deleting/recreating it per service would tear down
  every other customer's traffic riding the same tunnel. `srosSDPID`
  derives the SDP ID deterministically from the neighbor's last IPv4 octet
  (matching the convention already in use on real devices), and
  `ApplyELINE` only ever creates/merges the SDP, never deletes it - only
  this service's own epipe/spoke-sdp is owned and torn down by its own
  apply/remove. Because the ID is derived rather than looked up,
  `srosCheckSDPConflict` refuses to proceed if the derived ID already
  exists with a different far-end - two unrelated neighbors can share a
  last octet, and an early manual test against a real device hit exactly
  this before the check existed.

The rendered command shape has been applied and committed cleanly against
a real device (lu17-lab-r4); the one prerequisite it surfaced is that a
SAP's port needs `ethernet encap-type qinq` set first (the `"port:vlan.*"`
SAP ID format is QinQ, not plain dot1q). That's deliberately not something
`ApplyELINE` configures itself - like a physical port's admin-state/mode
generally, a customer-facing port's encapsulation is base turn-up
provisioning that should already be done before any service automation
touches it.

Testing has three tiers:

- **Network-free unit tests** (`driver_nokia_sros_eline_test.go`) pin
  command construction and helpers
  (`srosELINECommands`, `srosSDPID`, `srosSDPFarEnd`, `srosFindCLIError`)
  without dialing anything. SR OS has no containerlab image (see DEV.md's
  Testing section), so there is still no fake-SSH-server tier the way EOS
  has for eAPI.
- **Live-device integration tests** (`driver_eline_integration_test.go`,
  `//go:build integration`, gated on `FACTUM_TEST_SROS_*` - and for
  cross-vendor cases also `FACTUM_TEST_EOS_*`):
  `TestIntegrationNokiaELINERoundTrip` applies/reads back/removes against
  a real box with a fake neighbor (so `srosSDPID` can't collide with a
  pre-existing SDP); `TestIntegrationELINECrossVendor` and
  `TestIntegrationELINEReprovision` push a real EOS↔SR OS pseudowire and
  exercise re-provision cleanup. These skip when the env vars are unset.
- **`srosCLIErrorMarkers`** remains a best-effort guess at MD-CLI
  commit-failure text - candidate-mode lines don't validate until commit,
  so a syntax/semantic error (like the encap-type one above) only surfaces
  on a real apply, not a discard-before-commit dry run.

## Huawei VRP (`driver_vrp.go`)

VRP has no NETCONF/eAPI-equivalent management API available in this
environment, so every operation goes over classic SSH CLI via the shared
`sshRunCLI` transport (the same fallback transport IOS-XR and SR OS use for
the operations their platforms have no structured RPC for - VRP just uses
it for everything, having no structured RPC at all).

`Version` scrapes fields out of `display version` text - there's no
structured equivalent to ask instead. `SetInterfaceDescription(s)` and
`SetInterfaceVLANs` both build a config-mode CLI command list
(`system-view` ... `quit`), the same session shape; VLAN IDs referenced by
any target interface are declared via `vlan batch <ids>` first, since VRP
rejects `port default vlan`/`port trunk allow-pass vlan` for an undeclared
VID. VRP's read side has no dot1q-tunnel/Q-in-Q support, so neither does
the write side - callers must not pass `VLANConfig.SwitchportMode ==
"dot1q-tunnel"` for this driver.

`ApplyCLISession` is the cfgmgmt/service-push path: already-rendered CLI
lines are pasted inside a `system-view` session via `sshRunCLIPipeline`
(one idle wait for the whole batch, same as XR/SR OS ELINE apply) and
always followed by `return` so nested views don't leave the shell in
config mode. VRP applies each line to running immediately - there is no
candidate/commit, and this path does not `save` (persistence stays
`RunningConfigSave`). CLI errors (`Error: ...`) are scanned out of the
combined output because the classic CLI keeps accepting lines after a
rejected one. `sessionName` is ignored; VRP has no named configure
sessions. Two-stage/candidate configuration (where `return` would prompt
to discard uncommitted changes) is not supported, matching the existing
`SetInterfaceDescription(s)` write path.

`GetDeviceConfig` parses `display current-config` via the same hierarchical
CLI parser (`config_context.go`) and `tagparse.go` engine IOS-XR uses (with
VRP's own comment character, `#`). The fetch is successful only when the
capture contains the lone trailing `return`. A prompt reprint or a multi-second
pause does not finish the read. The raw capture, complete or not, is written
to `/var/lib/factum2/retrieved-config/<host>.cfg` (mode 0600) by the process
that holds the SSH session, which is `factum2-driver` when device-sync is
using the session socket. That daemon has to be restarted with this binary
before the wait change applies. VRP has no ELINE/ELAN/VRF/L3VPN parsing

- only interfaces and global VLANs are populated; those maps stay empty.
  VRP also has no `ApplyELINE`/`RemoveELINE` (no `driver_vrp_eline.go`) -
  `ELINEApplier`/`ELINERemover` are deliberately separate interfaces from
  `DriverClient` for exactly this reason, so a platform without ELINE
  support never needs a stub method. Service push still works when a CLI
  object exists: that path type-asserts `CLISessionApplier`, which VRP
  now implements.

## Cisco SMB (`driver_ciscosmb.go`)

Cisco Small Business / Catalyst 1200 & 1300 switches (SG300, SG350, C1200,
C1300) have no NETCONF or JSON-RPC management API, so every operation goes
over classic SSH CLI via the shared `sshRunCLI` transport - the same shape
as VRP, against a Cisco-like CLI. Paging is disabled with `terminal
datadump` (the command that actually works on SG300/SG350; `terminal length
0` is unrecognized on some trains). Privilege 15 is assumed at login; this
driver does not send `enable`.

Reads:

- **`Version`** — `show version` (SG300's `SW version` or SG350/C1300's
  Active-image `Version:`), `show inventory` (PID/VID/SN), `show system`
  (MAC).
- **`GetInterfacesStatus`** — `show interfaces description` plus status
  and configuration tables. Also reads `show running-config` so an
  abbreviated table token (`gi1`, `po1`, `vlan 1`) is replaced with the
  stored interface name. A token with no running-config interface is left
  as printed, except an SVI, which is still stored as `vlanN`.
- **`GetDeviceConfig`** — `show running-config`. An interface keeps the
  name from that output (`interface gigabitethernet1` stays
  `gigabitethernet1`); nothing rewrites it to upper, lower, or camel case.
  The one exception is an SVI: `interface vlan 777` is stored as `vlan777`
  (the space running-config prints is dropped). CLI writes put the space
  back (`interface vlan 777`).
  Cisco SMB CLI is
  exit-delimited (and only sometimes indented), so this does **not** use
  `ParseConfigContext`; `smbParseExitConfig` builds the `ConfigNode` tree
  from `interface` / `vlan database` blocks, then tagparse.go fills
  interfaces and global VLANs. VLAN names live on `interface vlan N` /
  `name` as well as `vlan N name ...` inside `vlan database`. `interface
range ...` lines are skipped. No ELINE/ELAN/VRF/L3VPN parsing.
- **`GetNeighbors`** — SNMPv2c LLDP-MIB, same as VRP, IOS-XR, and SR OS.
  See [LLDP neighbors](#lldp-neighbors).

Writes:

- **`SetInterfaceDescription(s)`** — `configure` … `interface` …
  `description` / `no description` … `end`.
- **`SetInterfaceVLANs`** — global-VLAN platform. Referenced VIDs are
  declared first via `vlan database` / `vlan 10,20,30` (SMB rejects
  `switchport access vlan` for an undeclared VID). Access/trunk use the
  usual `switchport mode` / `access vlan` / `trunk native|allowed vlan`
  commands. Q-in-Q is `switchport mode customer` (SMB's name for the
  mode factum stores as `dot1q-tunnel`).
- **`RunningConfigSave`** — `copy running-config startup-config` plus `y`
  for the overwrite prompt.
- **`ApplyCLISession`** — already-rendered CLI inside `configure` …
  `end`. `sessionName` is ignored (no named configure sessions). CLI
  errors (`% Unrecognized command`, `% Incomplete command`, …) are scanned
  out of the combined pipeline output. Does not save; persistence stays
  `RunningConfigSave`.

No `ApplyELINE`/`RemoveELINE` — these are L2 access switches, not PE
routers. Service push still works when a CLI object exists, via
`CLISessionApplier`. Coverage today is network-free unit tests of command
construction and fixture parsing; there is no containerlab image.

## Waystream iBOS (`driver_ibos.go`)

iBOS access switches are managed by BECS. BECS writes the element,
interfaces, and addresses into NetBox (`source` `becs:<oid>`). This
driver does not read or write that inventory. `GetDeviceConfig` returns
an empty config, and the driver implements `ExternalInventory`, so
device-sync skips interface, address, VRF, prefix, and service writes
for the platform. The only device read is `GetNeighbors`.

`GetNeighbors` is the same SNMPv2c LLDP-MIB walk as VRP, IOS-XR, SR OS,
and Cisco SMB. SSH credentials are not used. An empty SNMP community
fails the neighbor read and creates no cables. Every other
`DriverClient` method returns an error.

LLDP port ids use the short show-command form (`gi3`, `te1`). NetBox
stores the BECS name (`gigabitethernet3`, `tengigabitethernet1`).
`ExpandInterfaceName` grows a physical port to that long form.
`gi3/vid511` is already the stored subinterface name and is left as-is.
Those prefixes match `ibosIfPrefixes` in `internal/becs`.

The GUI interface-refresh list does not include `ibos`. Refresh would
have nothing to read.

## Linux (`driver_linux.go`)

Read-only. The NetBox platform slug is `linux`. Commands run on an SSH
exec channel (the cached connection in `sshexec.go`), not the PTY CLI
pool: a Linux login has no switch prompt to wait for.

`ip -json -detail link` and `ip -json addr` supply the inventory.
Physical ports are type `other` (a device-type template still wins).
Bridges are type `bridge` and members set NetBox `bridge`. Bonds and
team devices are type `lag` and members set NetBox `lag`. VLAN,
macvlan, ipvlan, and vxlan interfaces set `parent` to the lower
device. An interface enslaved to a VRF device is stored in that VRF.
The kernel's unconfigured fallback tunnels (`sit0`, `gre0`, and the
same family) are skipped unless they have an address or a master.
Link-local and host-scope addresses, and temporary IPv6 addresses, are
skipped. `BridgeKnown` and `LagKnown` are set, so an interface that
left a bridge or bond is cleared in NetBox. Other platforms leave
those flags false.

`GetNeighbors` runs `lldpcli show neighbors -f json`. The SSH user must
be able to read lldpd's socket. Port id types `ifname`, `ifalias`, and
`local` are kept; `mac` and `ip` are dropped. If the command fails and
`SNMPCommunities` is non-empty, the shared LLDP-MIB walk is used.
Installing lldpd does not serve that MIB until AgentX is enabled.

`Exec` and `Version` work. Description, VLAN, and running-config writes
return an error. The GUI interface-refresh list does not include
`linux`, because that button also offers a description push.

## FortiOS (`driver_fortios.go`)

Read-only. The NetBox platform slug is `fortios`. Commands run on an SSH
exec channel (the cached connection in `sshexec.go`), not the PTY CLI
pool. The account needs `cli-show`, `cli-get`, and `cli-diagnose`, with
the profile scope set to global so `show system interface` includes
every VDOM. The operator recipe is in `docs/user/settings.md`. FortiOS
has no per-session pager command: `config system console` / `set output
standard` is global and saved, and the driver does not run it. A
`--More--` line on that exec channel is answered with a space and
removed before parsing. A prompt that still remains fails the read
instead of syncing a partial interface list. A description that
contains the same characters is kept.

`show system interface` is the inventory. Physical ports are type
`other` (a device-type template still wins). `aggregate` and
`redundant` interfaces are type `lag`, and each member sets NetBox
`lag`. `LagKnown` is set on every interface, so a port that left an
aggregate is cleared in NetBox. A VLAN interface (`set vlanid` / `set
interface`) is type `virtual` and sets `parent`. Loopback, tunnel, and
the other non-physical types are `virtual`. The description is `set
description`, or `set alias` when description is empty. The root VDOM
is the global table. Any other VDOM is the interface VRF. A non-zero
`set vrf` is `vrfN` in root and `<vdom>:vrfN` otherwise.

`0.0.0.0/0` and `::/0` are not addresses. When `diagnose ip address
list` prints address rows, those live IPv4 prefixes replace the ones
from `show` (DHCP and PPPoE included). `diagnose ipv6 address list`
does the same for IPv6. Link-local and loopback addresses are skipped.
A diagnose command that fails leaves the configured addresses in place.

`GetNeighbors` tries `diagnose lldprx neighbor details`, then
`diagnose lldp rx neighbor details` (the 7.6.3 rename), then the
matching `summary` commands. An empty success is no neighbors. Summary
lines that only print a port index are joined to `diagnose netlink
interface list`; a summary that prints the interface name is used as-is.
Port id subtypes interface-name, interface-alias, and local are kept.
MAC, network-address, and agent-circuit ids are dropped. The LLDP
aggregation port field is an ifIndex, not an interface name, so it is
not copied into the remote interface. When two or more local ports that
belong to the same aggregate learn the same remote system and the same
remote port, one neighbor is returned on the aggregate. A single member,
or members that learned different remote ports, stay on those members.

`diagnose netlink interface list` supplies admin (`flags` contains
`up`) and oper (`run`) for `GetInterfacesStatus`. `get system status`
fills model, version, and serial. `Exec` runs one CLI command.
Description, VLAN, and running-config writes return an error. The GUI
interface-refresh list does not include `fortios`, because that button
also offers a description push.

## Open ROADM (`driver_openroadm.go`, `driver_openroadm_xml.go`)

Open ROADM MSA devices speak NETCONF against the native
`org-openroadm-device` YANG model (`http://org/openroadm/device`), not
OpenConfig. The session is NETCONF-over-SSH. An empty port dials 830.
`netconf.port` in the device's rendered NetBox config context replaces
that for Open ROADM, EOS, IOS-XR, and SR OS. This driver is **read-only**:
`netconfGet`
(`<get>`, so config and state) of the whole device tree, decoded once per
driver instance and reused by every read method. Every write
(`SetInterfaceDescription(s)`, `SetInterfaceVLANs`, `Exec`,
`RunningConfigSave`) returns an error.

Reads:

- **`Version`** — `info` vendor/model/`serial-id`/`softwareVersion`/
  `macAddress`/`openroadm-version`.
- **`GetInterfacesStatus` / `GetDeviceConfig`** — physical
  `circuit-packs/ports` only, named `circuit-pack-name/port-name`. Logical
  NMC-CTP/OCH/OTSi interfaces are not invented as NetBox ports. Admin/oper
  `inService`/`degraded` map to OpenConfig `UP`; `outOfService`/`maintenance`
  to `DOWN`.
- **`GetNeighbors`** — `external-link` source/dest node-id + ports, not
  LLDP. The end whose `node-id` matches `info/node-id` is the local side.
- **`RunningConfigGet`** — the raw `<get>` XML. `jsonformat` is ignored.
- **`GetOpticalInventory`** — not on `DriverClient`. Callers type-assert
  `OpticalClient` (same pattern as `ELINEApplier`). Maps:
  - `node-type` `rdm`/`xpdr`/`ila`/`extplug` → Factum `roadm` / `wdm_shelf`
    / `ila`
  - degree `connection-ports`/`ots-port` → `roadm_degree`
  - SRG `port-list` (or `roadm-external` ports on an SRG circuit-pack that
    are not degree ports) → `roadm_adddrop`
  - `xpdr-client`/`switch-client` → `txp_client`; `xpdr-network` /
    `switch-network` / `xponder/xpdr-port` → `txp_line`
  - `ila-external` / line-amplifier line ports → `fiber_port`
  - `roadm-connections` (via supporting-port of `src-if`/`dst-if`) plus
    xpdr `connection-map` / `odu-connection` / `eth-connections` and
    `internal-link` → `OpticalXConnectView` (`roadm_adddrop` /
    `roadm_express` / `tributary` / `passthrough`)
  - center frequency in THz on NMC-CTP / OCH / OTSi augments → `FreqHz`
    (`internal/optical.HzFromTHz`)

`GetOpticalInventory` is persisted by `optical.ApplyInventory`:
`factum2-device-sync` (after interface create) and
`factum2-driver optical-inventory-apply` PUT `/api/optical/device/:id/inventory`.
That writes `Device.OpticalKind`, `OpticalPort` (role + frequency), and
driver-sourced `OpticalXConnect` rows (`source=openroadm`; operator xconnects
are not deleted). Ports must already exist in Factum (NetBox sync/webhook)
under matching names (`circuit-pack/port`, or a unique suffix). Physical
degree↔degree cables are still NetBox `Connection`s — this path does not
auto-cable. `factum2-driver optical-inventory` dumps the JSON without writing.

The namespace has been stable from MSA 1.2 through current device-model
revisions; 1.2/2.2 replies simply lack the later frequency containers.
Coverage today is fixture-parsed (`testdata/openroadm/*.xml`) plus a live
device test behind `FACTUM_TEST_OPENROADM_*` (`//go:build integration`).
There is no containerlab image.

## Shared infrastructure

- **`openconfig.go`** - NETCONF session/dial helpers
  (`netconfDial`/`netconfGet`/`netconfEditConfig`/
  `netconfEditConfigCandidate`) and the OpenConfig XML shapes
  (`ocInterfacesFilter`/`ocInterfacesData`/`ocComponentsFilter`/...) shared
  by EOS, IOS-XR and SR OS, since `openconfig-interfaces`/`-platform` are
  standard YANG models rather than vendor-specific ones. Open ROADM reuses
  the dial/get helpers against its own XML types. Also owns the SSH/
  classic-CLI fallback transport (`sshRunCLI`, `sshRunCLIBatch`,
  `sshRunCLIPipeline`) every driver's CLI-shaped operations go through.
- **`eapi.go`** - Arista eAPI (JSON-RPC "command-api") transport, used only
  by `driver_arista_eos.go`.
- **`config_context.go`** - hierarchical (indentation-based) config-text
  parser, for platforms whose running config is CLI text organized by
  indentation (IOS-XR, VRP). EOS and SR OS don't need this: both return
  running config as JSON, which already has the tree structure. Cisco SMB
  is exit-delimited rather than indented, so it builds the same
  `ConfigNode` tree itself (`smbParseExitConfig`) and then reuses
  tagparse.go.
- **`tagparse.go`** - a declarative `cfg:"..."`-tag-driven engine that fills
  a struct straight from a `ConfigNode` tree, replacing hand-written
  per-platform regexp+switch parsing. Used by IOS-XR, VRP and Cisco SMB.
- **`eline_intent.go`** - `ELINEIntent`/`ELINERemoval`, the vendor-neutral
  shapes each platform's `ApplyELINE`/`RemoveELINE` renders through its own
  template, plus the `ELINEApplier`/`ELINERemover` interfaces (deliberately
  separate from `DriverClient` so a platform without ELINE support, like
  VRP, needs no stub method).
- **`eline_template.go`** - `renderELINETemplate` /
  `renderELINETemplateDefine`, shared by every platform's ELINE file to
  turn a Jet template (e.g. `templates/eos_eline.tmpl`) plus intent
  data into a one-command-per-line slice. Platform templates own both
  cleanup (`{{block cleanup()}}`) and desired-state CLI so re-provision
  tear-down and full remove stay in one editable place.
- **`models.go`** - `DeviceConfig` and friends (`Interface`, `VLAN`, `VRF`,
  `ELINE`, `ELAN`, `L3VPN`, `Neighbor`), the shape every driver's
  `GetDeviceConfig`/`GetNeighbors` returns, for `internal/device-sync` to
  diff against Netbox.
