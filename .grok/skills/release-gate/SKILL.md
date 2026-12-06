---
name: release-gate
description: >
  Run the factum2 release test gate and, only when asked, tag and publish.
  Use when the user says release, tag, cut a release, run the gate, run all
  release tests, or /release-gate.
---

# Release gate

Read [DEV.md](../../../DEV.md) Testing and Release before running anything.
This skill is the host procedure and the order. It does not replace those
sections.

Do not tag, push, or publish unless the user asked for that. A green gate
is not permission to tag.

## Where

Run the gate on `172.25.33.12` (`devfactum`), in a clean checkout of the
commit under test. Do not compile on that host while its compose lab is
up (about 7 GiB RAM). The laptop is the fallback when that host has no
route. Do not use a stale dirty checkout on another machine.

```sh
export GOWORK=off
export GOMAXPROCS=2
export GOFLAGS=-p=2
export GOMEMLIMIT=2500MiB
```

Raise the cap only when the host has the memory. `GOWORK=off` matches CI
(`go.work` also includes `./dnsmgr2`).

GoReleaser is `~/go/bin/goreleaser` and is not on the default `PATH`.

## What to run

`make test-all` does not start labs and stops at the first failure. Bring
labs up first, or run the suites yourself and record a suite you could
not start.

On `172.25.33.12`, skip containerlab (`make test-integration`). Run that
suite on the machine that already has the cEOS lab. Nokia SR OS and Open
ROADM skip unless `FACTUM_TEST_SROS_*` / `FACTUM_TEST_OPENROADM_*` are set.
Say that they skipped.

Order:

1. `go vet ./...` (exclude `node_modules`, as CI does).
2. `make test`
3. `make test-install` from the repo root.
4. `cd dev && python3 -m unittest netbox_seed_test.py`
5. `go test -tags release -count=1 ./docs/`
6. `cd web/frontend && node --test src/utils/*.test.js` (there is no npm
   test script).
7. `mkdocs build --strict`. If the system mkdocs is broken, use a venv and
   `--site-dir` outside the repo so `site/` stays clean.
8. `make test-integration-web`. `make itest-up` calls Docker. On a Podman
   host, start `testdata/itest` with `podman compose` instead. With SELinux
   enforcing, label `testdata/itest/ldap` `container_file_t` before start.
   Stop with `podman compose -f testdata/itest/docker-compose.yml down -v`.
9. `make test-integration` where the cEOS lab is already up. Do not deploy
   containerlab unless the user asked.

The release workflow (`.github/workflows/release.yml`) runs only `go vet`
and `make test`. The local gate is the wider check.

## Tag

Only after the user asked to tag, and only when the gate they asked for
passed:

- `CHANGELOG.md` has a `## vX.Y.Z` section (New, Changed, Fixed, Upgrading)
  before the tag. `dev/release-notes.sh` is what GitHub publishes. A tag
  with no matching section fails the workflow.
- Annotated tag, message equal to the version:
  `git tag -a vX.Y.Z -m "vX.Y.Z"`.
- Pushing that tag to origin publishes the release. Do not push it in the
  same step as creating it unless the user said to publish.
