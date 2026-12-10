# Development

Factum is a Go monorepo (module `github.com/abundo/factum2`) that produces
several CLI binaries plus a web GUI. The web GUI's frontend is a Vue 3 SPA
that's either served from disk (dev) or embedded into the `factum2-web`
binary (release build).

Operator Markdown lives in `docs/user/` (GUI `/doc`, via `docs.List` /
`docs.Get`) and `docs/install/` (GitHub Pages only). Developer notes stay
out of those pages. Preview the public site with
`pip install -r requirements-docs.txt && mkdocs serve` (`mkdocs.yml`).

Design notes, not operator docs:

- [AGENTS.md](AGENTS.md) — standing rules for agents
- [docs/architecture.md](docs/architecture.md)
- [docs/cfgmgmt-service-design.md](docs/cfgmgmt-service-design.md)
- [docs/cfgmgmt-service-definitions.md](docs/cfgmgmt-service-definitions.md)
- [docs/cfgmgmt-tree-objects.md](docs/cfgmgmt-tree-objects.md)
- [docs/ssh-session-service.md](docs/ssh-session-service.md)
- [docs/factum2-datacenter-implementation-plan.md](docs/factum2-datacenter-implementation-plan.md)
- [docs/wdm-roadm-optical-model.md](docs/wdm-roadm-optical-model.md)

The laptop lab is [dev/README.md](dev/README.md).

## Prerequisites

- Go 1.25+
- Node.js `^22.18.0` or `>=24.12.0` (see `web/frontend/package.json`)
- PostgreSQL (app data, via GORM)

[limetool](https://github.com/abundo/limetool) and
[dnsmgr2](https://github.com/abundo/dnsmgr2) are ordinary tagged
modules (`go.mod` / `go.sum`). A clone builds without sibling checkouts.
The NetBox GraphQL/REST client lives in-tree at
[`internal/netboxtool`](internal/netboxtool/).

To edit a library and factum together, use a Go workspace (gitignored):

```sh
go work init . ../limetool ../dnsmgr2
```

That overrides module resolution on your machine only. CI and releases
keep using the tagged versions. Pin a new library release with
`GOWORK=off` so the workspace does not hide the tagged module's
transitives, then commit the `go.mod` / `go.sum` bump:

```sh
GOWORK=off go get github.com/abundo/dnsmgr2@v1.2.0
GOWORK=off go mod tidy
```

Same pattern for limetool. `factum2-dns` imports
`github.com/abundo/dnsmgr2/dnsmgr`.

## Database setup

```sh
sudo -u postgres psql
create database factum;
create user factum_user with encrypted password '<changeme>';
grant all privileges on database factum to factum_user;
alter database factum owner to factum_user;
```

Schema migrations are a dedicated command (`factum2-web migrate` or
`factum2 migrate`, both `cmdbase.Migrate` → `util.MigrateDatabase` →
goose SQL in `internal/dbmigrate/sql/`). GORM models are the application
mapping, not the source of schema. Runtime commands (`factum2-web start`,
`createadmin`, `factum2-netbox sync`, …) only `ConnectDatabase`. Stop
`factum2-web` first:

```sh
factum2-web migrate -f /etc/factum2/factum2.yaml
# or, against a local/dev config:
go run ./cmd/web migrate -f /etc/factum2/factum2.yaml
```

A database that already has factum tables from AutoMigrate is stamped at
goose version 1 (the committed `00001_baseline.sql` dump) and does not
re-run `CREATE TABLE`. Fresh databases apply that dump. Do not edit
`00001_baseline.sql` after it has been released — adopted production
databases are already stamped at version 1, so changes to the dump never
run there. Add later schema changes as
`internal/dbmigrate/sql/0000N_description.sql` (`-- +goose Up`,
idempotent `IF NOT EXISTS` when the objects also live in the baseline)
and keep GORM models in sync. Do not call AutoMigrate from production
code.

## Configuration

Most binaries embed `cmdbase.Params` (`cmd/cmd_base.go`), which loads a YAML
config file (`-f`, default `/etc/factum2/factum2.yaml`) into
`util.ConfigRoot` (`internal/util/config.go`). That struct is the source of
truth for available keys (`db`, `factum`, `web`, `worker`, `ldap_writeback`).
See `examples/factum2.yaml` / `examples/factum2-worker.yaml`.

`factum2-worker` (`cmd/worker`) is the exception: it embeds
`cmdbase.ParamsAgent` instead, loading the smaller `util.ConfigAgentRoot`
(just `factum` and `worker`) — a remote worker's config file only needs
those two sections, not `db`/`web`.

Netbox, Lime and DNS are exceptions: none has a YAML config key. Their
settings live in the `Settings` DB row instead (`util.GetOrCreateSettings`,
`internal/util/settings.go`), editable from the admin UI's Netbox/Lime/DNS
tabs — every place that needs one of these (`factum2-netbox`,
`internal/netbox`, `internal/librenms` for Netbox; `factum2-lime`,
`internal/lime` for Lime; `factum2-dns`, `internal/dns` for DNS) reads it
from there, so it needs a DB connection (hence `-f` still has to point at a
config with valid `db:` credentials, even for the read-only `factum2-netbox
get-*` commands).

LibreNMS/Icinga/DNS/Oxidized are DB-backed too, but their CLIs normally
run on a different host than the primary, so they can't reach the DB
directly — they fetch config from the primary's REST handlers
(`GET /api/<service>-config`) via `util.FactumHTTP`. Co-located with
`factum2-worker start`, that is the unix socket
(`/run/factum2-worker/api.sock`); otherwise HTTPS with `factum.token` (see
below). `factum2-device-sync` also fetches `/api/device-sync-config` that
way, but it runs on the primary and skips the unix socket
(`util.WithoutHubSocket`) so it talks to factum2-web over REST. Start-only
YAML may omit `factum.url`/`factum.token`. Keep them for Stat/Dial
fallback, for `factum2-worker run`, and for any CLI that cannot open the
socket. Plus `worker.*` if that host also runs `factum2-worker start`.
LibreNMS's own MySQL credentials are read from LibreNMS's `.env` on disk,
not from factum config.

`factum.token` is a shared secret (matched against the primary's
`Settings.FactumApiToken`, set from the admin UI's Factum tab) used on the
HTTPS fallback — `internal/factum`'s HTTP client, used by `factum2-dns` and
`factum2-librenms`. Unix-socket calls send no bearer (the socket ACL is
the auth). Set the token in both places (admin UI and the remote host's
`factum.token` config key) if anything on that host still uses HTTPS, or
those commands get 401s.

`--debug` / `--loglevel` control logging (`cmdbase.SetupLog`); debug level
also enables source locations in log output.

`web.jwtsecret` must be set to a random secret (`openssl rand -base64 48`).
`factum2-web start` refuses to start without it in every environment,
including `APP_ENV=development`. It signs the API auth cookie
(`web/auth.go`); anyone who knows it can forge a login for any user.

`ldap_writeback.bind_dn` / `ldap_writeback.bind_password` are optional.
They are required for two things: a Directory server's "Allow password
changes to be written back" switch, and Admin → Directory edits
of users and groups when the server type is OpenLDAP-compatible (generic).
Active Directory stays browse-only on that page. Unlike every other LDAP
setting, these live only here, never in the DB or the Settings API — same
reasoning as `web.jwtsecret` — because they need much stronger directory
permissions than the ordinary read-only `ldap_bind_dn`/`ldap_bind_password`
search account, which any admin can already see via `GET /api/admin/settings`.
Directory writes dial the primary host only.

## Binaries (`cmd/...`, built to `build/`)

| Binary                         | Source                     | Purpose                                                                                                            |
| ------------------------------ | -------------------------- | ------------------------------------------------------------------------------------------------------------------ |
| `factum2`                      | `cmd/factum2`              | Query the factum HTTP API (`get-device`, `get-devices`, `show-config`); also `migrate` (uses `factum2.yaml`)       |
| `factum2-driver`               | `cmd/driver`               | Run device-driver commands over the Factum API (`exec`, `version`, ...)                                            |
| `factum2-certs`                | `cmd/certs`                | Write lego `.lego.yaml` / `.env` and run lego (`sync`)                                                             |
| `factum2-dns`                  | `cmd/dns`                  | Push device data into DNS (`update`)                                                                               |
| `factum2-device-sync`          | `cmd/device-sync`          | Read on-device interfaces, addresses, and services into NetBox (`sync`)                                            |
| `factum2-icinga`               | `cmd/icinga`               | Sync Icinga with factum (`get-hosts-down`, `get-services-down`, `show-events`, `sync`)                             |
| `factum2-icinga-notifications` | `cmd/icinga-notifications` | Icinga2 `NotificationCommand` - builds and sends the HTML alert email for a host/service notification              |
| `factum2-lime`                 | `cmd/lime`                 | Sync customers from Lime CRM (`sync`)                                                                              |
| `factum2-librenms`             | `cmd/librenms`             | Sync/query LibreNMS with factum (`sync`, `get-devices`, `get-device`, `get-device-ports`, `get-locations`)         |
| `factum2-becs`                 | `cmd/becs`                 | Sync BECS elements into Netbox (then factum) (`get-element`, `sync`)                                               |
| `factum2-netbox`               | `cmd/netbox`               | Query/sync NetBox (`get-device`, `get-devices`, `get-device-type`, `sync`, `sync --delta` / `sync-delta`, `check`) |
| `factum2-oxidized`             | `cmd/oxidized`             | Sync Oxidized with factum (`sync`)                                                                                 |
| `factum2-prometheus`           | `cmd/prometheus`           | Sync Prometheus snmp_exporter targets with factum (`sync`)                                                         |
| `factum2-storage`              | `cmd/storage`              | Software image repository (`start`, `ls`/`mkdir`/`mv`/`rm`, `copy` to devices over HTTP/TFTP/SCP/SFTP)             |
| `factum2-web`                  | `cmd/web`                  | Web GUI + API server (`start`, `createadmin`, `migrate`)                                                           |
| `factum2-worker`               | `cmd/worker`               | Hub-transport task runner/agent (`start`, `run`, `show-config`)                                                    |

CLIs are built with `github.com/alecthomas/kong`.
`factum2-icinga-notifications` is the one exception: Icinga2 invokes it
with its own fixed flag shape (`-d`, `-l`, `-r`, `-t`, `--HOSTNAME`, a
bare `--SERVICE` sentinel, ...), which collides with the shared `-d`/`-l`
(Debug/Loglevel, present on every other `cmd/*` binary). It parses
`os.Args` directly with `github.com/jessevdk/go-flags` instead, using the
same short/long flag names as the Python script it replaced.

`factum2-oxidized sync` writes oxidized's `router.db` from factum devices
(filtered by enabled/`CfBackupOxidized`/`Settings.OxidizedIgnore*` plus a
primary IPv4) as `name:ip:model` per line and asks oxidized to reload only
if the file changed. Oxidized's CSV source must map those columns
(`name: 0`, `ip: 1`, `model: 2`).

`factum2-prometheus sync` writes a Prometheus file_sd JSON of SNMP targets
for snmp_exporter (filtered by enabled/`CfMonitorGrafana`/
`Settings.PrometheusIgnore*` plus a primary IPv4) and POSTs
`Settings.PrometheusReloadURL` only if the file changed and a URL is set.
`examples/prometheus/` is a compose stack and the getting-started notes for
that scrape.

## Building

```sh
make            # all Go binaries except the web-release variant, into build/
make factum2-web # just the web binary (frontend NOT embedded, served from disk)
make frontend   # npm ci && npm run build in web/frontend -> web/static/vue
make sbom       # write docs/generated/sbom.md (Go modules + GUI npm); used by release
make release    # all binaries + factum2-web-release (frontend + SBOM embedded)
make snapshot   # GoReleaser snapshot into dist/ (does not publish)
                # install that tarball on a host with no checkout:
                #   ./install.py --archive dist/factum2_*_linux_amd64.tar.gz
make install    # release build + install to /opt/factum2 (no restart)
```

`INSTALL_DIR` in the `Makefile` is `/opt/factum2`.

To push a build onto the primary and every enabled worker node (replaces
`install_prod.sh`):

```sh
./install.py --source                 # this host: make release, install, restart
./install.py --source lab-primary     # same, over ssh
./install.py --source --skip-build    # reuse existing build/
./install.py --source --dry-run
```

`--source` (and a production `/etc/factum2/install.py` run on the primary)
then SSHs to every enabled `worker_nodes` row from **this** machine — the
host part of `address` (`host:port` or `[ipv6]:port`; loopback is skipped).
`--primary-only` skips that hop. SSH is `ssh -o BatchMode=yes -o
ConnectTimeout=10` as `--ssh-user` / `$SSH_USER` (default `factum`).
BatchMode never prompts, so each of those hosts needs key-based login
already working. The login is not root (`--ssh-user root` is refused
when any remote worker is in the run). Privileged steps (`mkdir` under
`/opt/factum2` and `/etc`, `rsync`, `systemctl`, `groupadd`) run with
`sudo -n`. A remote `--source HOST` uses the same login on the primary.

On this machine (the host that runs `install.py`):

```sh
# once: ed25519 key (skip if you already have one)
ssh-keygen -t ed25519 -f ~/.ssh/id_ed25519

# once on each worker (and the primary, if you pass --source HOST)
ssh worker-host 'getent group factum >/dev/null || sudo groupadd --system factum'
ssh worker-host 'id factum >/dev/null 2>&1 || sudo useradd --create-home --home-dir /home/factum --gid factum --shell /bin/bash factum'
ssh-copy-id -i ~/.ssh/id_ed25519.pub factum@worker-host
scp examples/factum2-install.sudoers worker-host:/tmp/factum2-install.sudoers
ssh worker-host 'sudo install -m 440 /tmp/factum2-install.sudoers /etc/sudoers.d/factum2-install && sudo visudo -cf /etc/sudoers.d/factum2-install && rm /tmp/factum2-install.sudoers'
# accept the host key on first connect; BatchMode fails if it is unknown
ssh -o BatchMode=yes -o ConnectTimeout=10 factum@worker-host sudo -n true
```

Those first `ssh worker-host` lines need some login that can create the
user (a break-glass admin, not root SSH from then on). `sshd` can keep
`PermitRootLogin no`. `PubkeyAuthentication yes` must stay on. If the
private key has a passphrase, load it first (`ssh-add`); BatchMode
cannot prompt for it. When the installer runs on the primary itself
(production GitHub-release path below), the deploy key is the one that
process uses — often root's key on the primary — and that public key
belongs in `factum`'s `authorized_keys` on each worker.

On a production primary with no source tree, put the installer in
`/etc/factum2` and pick a published GitHub release (see
[Production install](docs/install/index.md)):

```sh
sudo mkdir -p /etc/factum2
sudo curl -fsSL -o /etc/factum2/install.py \
  https://raw.githubusercontent.com/abundo/factum2/main/install.py
sudo chmod +x /etc/factum2/install.py
sudo /etc/factum2/install.py              # TUI: select a release
sudo /etc/factum2/install.py --list
sudo /etc/factum2/install.py --install v1.0.0
```

That installs `factum2-web.service` and `factum2-worker.service` on the
primary, and `factum2-worker.service` on each enabled worker. If a unit
file on disk differs from the packaged one, the installer prints a diff
and asks before overwriting. `/etc/factum2/install.py` is a launcher: the
selected tag's `install.py` (shipped in the release tarball; older tags
are fetched from that git ref) performs copy/migrate/units so the CLI
matches those binaries. A standalone copy also checks the latest GitHub
**release** (not `main`) at startup for a newer launcher (`--self-update`
/ `--skip-self-update`).

## Testing

```sh
make test            # go test ./... - no device, no database, no network
make test-all        # every suite, in order, stop at the first failure
```

`make test-all` runs `make test`, `install_test.py`, `dev/netbox_seed_test.py`,
`go test -tags release ./docs/` (that tag is the only way
`docs/sbom_release_test.go` is compiled), then `make test-integration` and
`make test-integration-web`. It does not start the labs. Bring those up
first, or the EOS driver tests fail to connect and the LDAP/mail tests
skip. Nokia SR OS and Open ROADM integration tests still skip unless
`FACTUM_TEST_SROS_*` / `FACTUM_TEST_OPENROADM_*` point at a device.

GitHub Actions runs `go vet`, `make test`, `make`, and a GoReleaser snapshot
on every push to `main` and on pull requests
(`.github/workflows/ci.yml`).

Device drivers (`internal/drivers`) are tested at two levels. The default
tests run against `fakeEOS` (`driver_arista_eos_test.go`), an `httptest` TLS
server speaking eAPI's JSON-RPC - no refactoring was needed to make that
possible, since `eapiRunCmds` builds its URL from `DriverParam.Name` and
`eapiClient` already skips certificate verification. They cover request
shapes, reply decoding, the eAPI fallback and its error joining.

What a fake can't cover - the NETCONF/OpenConfig transport, real EOS reply
shapes, and whether the NETCONF and eAPI paths actually agree - is in
`driver_arista_eos_integration_test.go`, behind the `integration` build tag
and run against a [containerlab](https://containerlab.dev) cEOS lab:

```sh
make lab-up              # containerlab deploy (needs the cEOS image, see below)
make test-integration    # go test -tags integration ./internal/drivers/
make lab-down
```

The topology and the EOS startup config that enables eAPI and the NETCONF
agent (neither is on by default) are in `internal/drivers/testdata/clab/`.
cEOS-lab is distributed only to registered Arista accounts - download the
image, `docker import cEOS64-lab-<version>.tar.xz ceos:<version>`, and set
`CEOS_IMAGE` if it isn't the version the topology defaults to. Point the
tests at a real switch instead with `FACTUM_TEST_EOS_HOST`/`_USER`/`_PASS`;
they skip themselves when it's unset, and `FACTUM_TEST_EOS_IFACE` selects the
one interface the write test modifies (it restores what was there).

Containerlab has no image for Nokia SR OS (SR Linux is a different NOS with a
different management model) and none for IOS-XR that runs without a lot of
resources, so `driver_nokia_sros.go` and `driver_iosxr.go` can get the fake-
server treatment for their CLI/SSH transports but not the container-backed
tier. Open ROADM is the same: unit tests parse `testdata/openroadm/*.xml`;
live NETCONF is `driver_openroadm_integration_test.go` behind
`FACTUM_TEST_OPENROADM_*`.

### Web integration tests (LDAP, mail, Postgres)

`internal/ldapauth` and `internal/mail` have no coverage in the default
`web/*_test.go` tier (sqlite in-memory, no directory server or SMTP relay -
`web/auth_test.go`'s LDAP tests stub `ldapauth.Authenticate` at a sentinel
seam rather than hitting a real server). `web/ldap_mail_integration_test.go`
covers the real thing instead, against a small Postgres + OpenLDAP + mailpit
(SMTP catcher with a REST API to assert what arrived) stack:

```sh
make itest-up               # docker compose up, in testdata/itest
make test-integration-web   # go test -tags integration ./web/
make itest-down             # also fixes ownership of testdata/itest/ldap/ -
                             # openldap chowns that bind mount to its own
                             # uid on every start
```

Same build-tag convention as the driver tests above (`go test ./...` never
picks these up), and same skip-if-unreachable behavior instead of failing
outright - see the file's header comment for the `FACTUM_TEST_LDAP_*`/
`FACTUM_TEST_SMTP_*`/`FACTUM_TEST_MAILPIT_API` overrides. The seed user/group
(`uid=testuser`, `cn=admins`) are loaded from `testdata/itest/ldap/
bootstrap.ldif` on first boot - edit it and re-run `itest-up` (after
`itest-down`, so the container reseeds) to add more directory fixtures.

Postgres runs in this stack too (port 55432, throwaway).
`internal/util.TestMigrateDatabaseEmptyPostgres` (and the adopt test)
use `FACTUM2_TEST_PG_*` against a throwaway database — not the live
`factum2` DB and not these sqlite fakes.

### Local development stack (NetBox, DNS, Icinga, LibreNMS, Oxidized, Prometheus, Grafana, OpenLDAP)

A laptop compose project in `dev/` brings up the upstream/downstream apps
factum talks to, with **one Postgres** (factum2 + netbox) and **one MariaDB**
(librenms + icingadb + icingaweb). LibreNMS is started without syslog-ng or
snmptrapd. Factum-web stays on the host. See [dev/README.md](dev/README.md).

```sh
make dev-up            # docker or podman compose; first start pulls images (prints per-step elapsed time)
./install.py --compose          # rebuild build/ and restart factum-web / factum-worker / factum-storage
./install.py --compose --worker # also restart dest workers
make dev-down          # keep volumes
make dev-reset         # stop everything, wipe volumes and dest files (does not start again)
```

The lab index is http://127.0.0.1:18080. The GUI is http://127.0.0.1:18091
(`admin` / `admin`, a local account); NetBox `:18000`, Icinga Web `:18002`, and Grafana
`:18003` use the same user/pass; LibreNMS `:18001` is `admin` / `Admin-lab1!`.
OpenLDAP is published on `:10390` (`cn=admin` / `admin`). The internal
directory is `:10389`. Factum is seeded to
use the compose name `openldap`, so the same Settings row works on the laptop
and on a remote lab host. Directory users `ada`, `ops`, `guest`, and `nora`
use password `lab` (admin, operator, viewer, and the default viewer role).
Grafana sits with Prometheus, Alertmanager, and snmp-exporter and shows
devices and VMs like LibreNMS. NetBox starts empty; `make dev-up
SEED_ARGS=--demo` loads the
[netbox-demo-data](https://github.com/netbox-community/netbox-demo-data)
dump, or copy `dev/netbox-seed.example.yaml` to `dev/netbox-seed.yaml`
and let `seed.py` apply it via the API. Reach them from another machine via this host's address. `build/` is bind-mounted into the factum
containers and each dest worker; `install.py --compose` does not copy to `/opt/factum2` or
touch systemd.

Ports are published on all interfaces and chosen not to collide with the
live `:8090` instance, the `run-factum2-web` skill (`:18090`), or
`testdata/itest`. Lab credentials only — do not expose this on an untrusted
network. Do not point this stack at the real `factum2` database.

### NetBox and LibreNMS tests

Both are REST-ish clients configured with a plain base URL
(`internal/netboxtool.ConfigNetbox.URL`, `util.ConfigLibrenms.URL`) - the same shape
as the Arista eAPI client above - so the same two-tier pattern applies, and
is the intended next step for **tests** (the `dev/` stack is for running the
GUI against real apps, not a substitute for these tiers):

- **Default tier**: an `httptest` fake server per package (`internal/netbox`,
  `internal/librenms`), mirroring `fakeEOS` in
  `internal/drivers/driver_arista_eos_test.go` - fast, no containers, covers
  request/response shape. NetBox talks GraphQL (`internal/netboxtool`'s
  `graphqlPageSize`-driven paging), not plain REST, so its fake needs to
  decode a GraphQL POST body rather than match REST paths/verbs the way
  LibreNMS's or eAPI's fake can.
- **Opt-in real-container tier**: official images
  (`netboxcommunity/netbox`, `librenms/librenms`) are each a multi-container
  app in their own right (NetBox: Postgres+Redis; LibreNMS: MySQL+Redis, and
  `factum2-librenms` also reads LibreNMS's own MySQL directly for
  `PortsGet`/`PortsUpdateIgnore` - see docs/architecture.md, Sync model) - too heavy
  to fold into `testdata/itest` above without slowing down every LDAP/mail
  test run. For interactive use, `make dev-up` (`dev/`) is the shared lab
  (one Postgres, one MariaDB). Package-level integration tests can still
  point at those published ports (`FACTUM_TEST_NETBOX_*` /
  `FACTUM_TEST_LIBRENMS_*`) once those tests exist.

## Release

Releases are built with [GoReleaser](https://goreleaser.com/) (pure Go,
`CGO_ENABLED=0`; `factum2-web` with `-tags release` so the Vue SPA and
Wiregasm are embedded) and published to GitHub when a `v*` tag is pushed
(`.github/workflows/release.yml`). That workflow runs `go vet` and
`make test` before publishing. `make test-all` is the local pass over
every suite. The same
release compile stamps a software bill of materials into the GUI
Documentation page (`/doc/sbom`): `go list -m all` plus npm packages
from `web/frontend/package-lock.json` (`make sbom` /
`internal/sbom/gensbom`, overlaid by `docs/sbom_release.go`). Development
builds (`go run`, `make factum2-web`) serve the placeholder in
`docs/user/sbom.md`. A raw `go build -tags release` without generating
`docs/generated/sbom.md` first still compiles, but keeps that
placeholder. The same command fails until `make wiregasm` has written
`web/static/wiregasm/VERSION`.

Write the release's section in `CHANGELOG.md` before tagging (`## vX.Y.Z`:
New, Changed, Fixed, Upgrading). The notes on GitHub are that section
(`dev/release-notes.sh`), and the release workflow fails without one.

    git tag -a v0.1.0 -m "v0.1.0"
    git push origin v0.1.0

Each release is one linux/amd64 `tar.gz`, containing every `cmd/*`
binary plus `LICENSE`, `README.md`, `examples/`, and `install.py`.
GoReleaser runs `make wiregasm` before compiling `factum2-web`, so the
pinned Wiregasm files are inside that binary and packet capture works
after install. `install.py` installs the binaries to `/opt/factum2`,
the systemd units to `/lib/systemd/system`, and itself to
`/etc/factum2/install.py`.

Local dry-run (writes `dist/`, does not publish):

    goreleaser check
    make snapshot

Install a published release on the primary (and its worker nodes):

    /etc/factum2/install.py --list
    /etc/factum2/install.py --install v1.0.0

## Running the web GUI in dev

Backend (serves `/api`, reads `web/static/vue` off disk at runtime so a
frontend rebuild doesn't need a Go rebuild):

```sh
APP_ENV=development go run ./cmd/web start -f /etc/factum2/factum2.yaml -b 0.0.0.0:8090
```

`APP_ENV=development` disables the panic-recovery middleware — don't run
this mode against anything but a local/dev DB. `web.jwtsecret` is still
required.

Frontend (hot-reloading Vite dev server on `:5173`, proxies `/api/*` to
`localhost:8090` — see `web/frontend/vite.config.js`):

```sh
cd web/frontend
npm install
npm run dev
```

Create the first admin user with:

```sh
go run ./cmd/web createadmin -f /etc/factum2/factum2.yaml
```

### Frontend build output and routing

- `npm run build` outputs to `web/static/vue` (`base: '/'`).
- `factum2-web` serves the SPA at `/` and falls back to `index.html` for any
  unmatched path so client-side routes survive a hard refresh (see
  `web/web.go`); unmatched `/api/*` returns a JSON 404 instead of falling
  through to the SPA.
- Build-mode-specific static filesystem: `web/fs_dev.go` (`os.DirFS`,
  default) vs `web/fs_release.go` (`//go:embed all:static`, `-tags
release`).

### Frontend stack

Vue 3, Vite, Vue Router, Pinia, Nuxt UI, Axios, Tailwind CSS 4, MapLibre +
deck.gl. Linting via `oxlint` + `eslint`, formatting via `prettier`.

```sh
cd web/frontend
npm run lint    # oxlint --fix, then eslint --fix
npm run format  # prettier --write src/
```

Layout:

```
web/frontend/src/
  api/        axios wrapper (http.js, baseURL "/api", withCredentials) + one
              module per resource (customers, devices, users, roles, sync, ...)
  components/ shared components (DeviceInterfacePicker, ServiceEditDialog, ...)
  layout/     app chrome (AppLayout, AppTopbar, AppSidebar, AppMenu, ...)
  router/     vue-router routes
  stores/     pinia stores (auth.js)
  views/      route-level pages, grouped by domain (admin/, auth/, customer/,
              dcim/, device/, service/, sync/)
```

Rack occupancy, floor-plan geometry and the connection graph live in
`internal/dcim`. Handlers in `web/handle_dcim_racks.go` stay thin. Floor
plans lazy-load Konva; the connection view lazy-loads Vue Flow. Schema is
goose `00016_dcim_racks.sql`. NetBox racks/placements are imported over
REST in `internal/netbox/racks.go` (`internal/netboxtool` has no rack types).
`Device.SiteID` is a local `sites.id` for Factum devices and a NetBox site
id for imported devices — join through `sites.netbox_kind`/`netbox_id`,
not by treating the two sequences as interchangeable.

## Worker hub transport

- The primary (`factum2-web`) dials **out** to remote `factum2-worker` hosts
  over WSS (`internal/worker/hub.go`/`hub_agent.go`/`hub_tls.go`), not the
  other way round — see `docs/architecture.md`'s "Worker / hub transport" section for
  the wire protocol and why the dial direction is reversed. The admin UI's
  "Worker nodes" page (`models.WorkerNode`) is where you register a
  `factum2-worker start` instance's address/token/TLS CA so the primary can
  reach it; sync-trigger buttons (`handle_sync.go`) and `factum2-worker run`
  (`handle_worker.go`'s `ApiWorkerRun`) both dispatch predefined shell
  commands (`worker.Commands` in config) through the same path and stream
  logs back — see the comment on `util.ConfigWorkerCommand` for why the
  command line is never taken from the wire directly. `web.GUI()` attaches
  Echo with `SetAPIHandler` **before** `RemoteManager.Run`. Hub is WSS
  only: `worker.tls_cert`/`worker.tls_key` on the agent, `wss://` dial from
  the primary, verify against `WorkerNode.TLSCA` or the system pool
  (`TLSSkipVerify` is lab-only). No `ws://` fallback. Stamped primary and
  worker must run the same `buildinfo.Version`/`Commit`; a mismatch is
  rejected at handshake (HTTP 409 from the agent, or the primary refusing
  the hello) and shows as Last error on `/sync/status`. Unstamped `go run`
  / `go test` (`dev`/`none`) skip that check on either side.
- **Hub RPC**: co-located CLIs (`FetchRemoteConfig`, `FactumClient`) HTTP
  to the worker's unix socket; the agent forwards a `request` envelope and
  the primary runs the existing Echo handler in-process (hub auth = service
  token, anchored allowlist first). Probe (Stat missing / EACCES / EPERM /
  Dial fail) → HTTPS if `factum.url` is set. After a successful Dial, unix
  502 is **not** retried over HTTPS. Escape hatch:
  `FACTUM_WORKER_API_SOCKET=none`. `factum2-worker run` (`POST /api/worker/run`
  NDJSON) is not tunneled and still needs HTTPS.
- **Size and write deadline**: cap is 32 MiB of _marshaled envelope_
  (`hubMaxMessageSize`). Oversize returns 413 `{"error":"hub response too
large"}` without putting that body on the websocket (gorilla would close
  the conn). `EnvelopeResponse` uses `hubRPCWriteWait` (60s);
  hello/command/log/event/ping keep `hubWriteWait` (10s). `runWriter` is
  the only `WriteJSON`/`WriteMessage`; a large response occupies one outbox
  slot but blocks that node's writer, so command dispatch to _that_ node
  is delayed for the duration of the write (up to 60s). Prefer not to
  overlap a DNS `GET /api/device?include=interfaces` with `RunAndWait` on
  the same node.
- **Job history housekeeping**: `housekeeping` is an in-process job target
  (not a `worker.commands` entry) that trims old `jobs` / `job_tasks` /
  `job_task_events` rows, keeping the newest `Settings.JobHistoryKeep`
  finished jobs (default 50). It does not run by itself — create a
  schedule on `/sync/scheduler` (or trigger it from the Job overview
  Maintenance tile). Schema column: `factum2-web migrate`.
- **Sync job events**: add `--job` to a `worker.commands` entry's `args` to
  have that predefined command report structured info/warning/error events
  (persisted as `models.SyncJobEvent`, visible in `/sync/status`'s job
  history) instead of plain console output — it's per-entry opt-in, not
  automatic, since `worker.commands` can run arbitrary shell commands, not
  just the five sync tools that understand the flag:
  ```yaml
  worker:
    listen: ":8443"
    token: "<shared secret, matches this node's WorkerNode.Token>"
    tls_cert: /etc/factum2/hub.crt
    tls_key: /etc/factum2/hub.key
    commands:
      librenms:
        cmd: /path/to/factum2-librenms
        args: ["sync", "--job"]
  ```
  See `docs/architecture.md`'s "Jobs and job tasks" bullet for how the agent decides a stdout
  line is a structured event rather than plain text.

See [Worker nodes](docs/install/workers.md) for how to set up a
`factum2-worker` instance on a remote host (inbound `/hub` only, group
`factum`, when `:443` may close).
