# AGENTS.md

Standing rules for this repo. Loaded every session. Setup, build, and test
commands are in [DEV.md](DEV.md). Sync, hub, web, CLI, and driver notes are
in [docs/architecture.md](docs/architecture.md). Read that file before
changing those areas.

## Do not touch the live instance

Port `:8090` is `/opt/factum2/factum2-web` with `/etc/factum2/factum2.yaml`
and the real `factum2` database. Do not log in, seed, migrate, or point
Vite at it.

Verify UI in the `factum2-dev` lab (`dev/`, GUI `127.0.0.1:18091`). Use
`run-factum2-web` only for a throwaway GUI database on `127.0.0.1:18090`.

Postgres runs in a container. Use `docker exec -i` when piping SQL. The
database named `factum2` is the real one.

## Commands and flags

Config is `-f` (default `/etc/factum2/factum2.yaml`, worker
`/etc/factum2/factum2-worker.yaml`). The web subcommand is `start`. Schema
changes are `factum2-web migrate` (goose SQL in `internal/dbmigrate/sql/`).
`start`, `createadmin`, and sync do not migrate. The web bind defaults to
`:8090` and overrides YAML. Pass `-b` for any other instance.

```sh
go build ./...
go vet ./...
make test
cd web/frontend && npm run lint
```

GoReleaser is `~/go/bin/goreleaser` (not on `PATH`). A release or tag uses
the `release-gate` skill. A new `Settings` column uses the `settings-field`
skill.

## Go

Handle every error. Wrap with `%w` so `errors.Is` and `errors.As` keep
working. `panic` and `context.Background()` belong at process roots
(`main`, signal setup, `Must*` helpers, tests), not in library or request
code. `go vet` and `make test` are the checks. There is no `golangci-lint`
gate.

## Environment

The frontend is Vue 3, Vite, Vue Router, Pinia, Nuxt UI, Axios, and
Tailwind CSS 4. It is not PrimeVue and not Nuxt file routing. Vite's dev
proxy targets `:8090`. Do not use `npm run dev` to verify a change.

Device SSH reuses one connection per device for the process lifetime
(`internal/drivers` `memoryPool`, `InitSSHPool`). Do not open a new
connection per command. Kill switch: `driver.platforms: []` or `[none]`.

On Nokia SR OS and SR OS MD, a NetBox L2VPN termination interface is a
`SAP`, not a subinterface name.

Test coverage is partial. Driver integration tests use the `integration`
build tag. See DEV.md Testing before adding a suite.

## GUI

`CrudPage` already follows these rules. A custom page uses the same pieces.

- Edit is the first table column: `UButton` with `icon="i-lucide-pencil"`,
  `variant="outline"`, `size="sm"`, and no `color="neutral"`. Tables have
  no Delete.
- Search sits above every table (`SearchInput` and `useSearch`). Every
  typed word must match. The field clears with an X.
- Delete is in the edit form, via `useConfirm().confirmDelete`, and names
  the object. Yes / No.
- Dialogs use `inlineField` and `wideModal` (`utils/form.js`). Every
  `UModal` has `:dismissible="false"`. Cancel and X go through
  `useFormGuard`.
- A page form has one Save in `PageFormBar`, kept visible while the form
  scrolls. Dialog Save stays in the dialog. Register the form with
  `usePageForm` or `useUnsaved`.
- Long field copy is `help` (under the control). `hint` sits in the narrow
  label column and wraps one word per line.
- Page help is an `InfoPopover` beside the heading, not a paragraph under
  the title.
- Exceptions: `RulesTable`, `ZoneRecordsTable`, and `PacketList` (display
  filter instead of search). Their forms still follow the form and delete
  rules.
