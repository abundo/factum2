# Build directory
BUILD_DIR := build

# Install directory
INSTALL_DIR := /opt/factum2

VERSION := $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT := $(shell git rev-parse HEAD 2>/dev/null || echo none)
DATE := $(shell git log -1 --format=%cI 2>/dev/null || echo unknown)
GO_BUILD_FLAGS := -ldflags="-s -w -X github.com/abundo/factum2/internal/buildinfo.Version=$(VERSION) -X github.com/abundo/factum2/internal/buildinfo.Commit=$(COMMIT) -X github.com/abundo/factum2/internal/buildinfo.Date=$(DATE)"

.PHONY: build test test-all test-install frontend wiregasm release install snapshot dev-up dev-down dev-reset docs sbom

build: factum2 factum2-becs factum2-certs factum2-collector factum2-device-sync factum2-dns factum2-driver factum2-icinga factum2-icinga-notifications factum2-lime factum2-librenms factum2-monitor factum2-netbox factum2-oxidized factum2-prometheus factum2-storage factum2-web factum2-worker

# JS deps can ship stray .go files (e.g. flatted); they are not this module.
GO_PACKAGES := $(shell go list ./... | grep -v /node_modules/)

test:
	@output=$$(go test $(GO_PACKAGES) 2>&1); status=$$?; printf '%s\n' "$$output" | grep -v '\[no test files\]'; exit $$status

test-install:
	python3 -m unittest install_test.py

# Every suite in the tree, in order, stopping at the first failure.
# Integration tiers are unchanged: bring labs up first (lab-up, itest-up).
# SR OS and Open ROADM still skip unless FACTUM_TEST_SROS_* /
# FACTUM_TEST_OPENROADM_* point at a device. docs/sbom_release_test.go
# is behind the release build tag, so plain `make test` never runs it.
test-all:
	$(MAKE) test
	$(MAKE) test-install
	cd $(DEV_DIR) && python3 -m unittest netbox_seed_test.py
	go test -tags release -count=1 ./docs/
	$(MAKE) test-integration
	$(MAKE) test-integration-web

# Operator docs (docs/user + docs/install) → site/. Needs mkdocs-material
# (pip install -r requirements-docs.txt). Same files the GUI embeds.
docs:
	mkdocs build --strict

# Device-driver tests against the containerlab lab (see LAB_TOPOLOGY's header
# for the cEOS image it needs). Build-tagged, so plain `make test` never runs
# them; they skip themselves if FACTUM_TEST_EOS_HOST isn't reachable.
LAB_DIR := internal/drivers/testdata/clab
LAB_TOPOLOGY := $(LAB_DIR)/eos.clab.yml

# A setuid containerlab keeps the caller's HOME. Its cEOS post-deploy runs
# `podman exec` as root, Podman rejects ~/.config because that directory is
# not owned by root, and the retry loop never finishes. Use /root only then.
CLAB_BIN := $(shell command -v containerlab)
CLAB_HOME := $(shell if [ -u "$(CLAB_BIN)" ]; then printf /root; else printf %s "$$HOME"; fi)
# Docker when that daemon answers (lab-dev1). Otherwise Podman (the laptop).
# CLAB_RUNTIME=docker or podman overrides the choice. lab-up and lab-down
# must use the same runtime or destroy will not see the lab.
CLAB_RUNTIME ?= $(shell if command -v docker >/dev/null 2>&1 && docker info >/dev/null 2>&1; then printf docker; else printf podman; fi)

lab-up:
	HOME=$(CLAB_HOME) containerlab deploy --runtime $(CLAB_RUNTIME) --topo $(LAB_TOPOLOGY)

lab-down:
	HOME=$(CLAB_HOME) containerlab destroy --runtime $(CLAB_RUNTIME) --topo $(LAB_TOPOLOGY) --cleanup

test-integration:
	FACTUM_TEST_EOS_HOST=$${FACTUM_TEST_EOS_HOST:-clab-factum-eos-sw1} \
	go test -tags integration -count=1 -v ./internal/drivers/

# web/LDAP/mail integration tests against a real Postgres+OpenLDAP+mailpit
# stack (see testdata/itest and DEV.md's Testing section), instead of the
# sqlite-only fakes web/*_test.go otherwise uses. Build-tagged, so plain
# `make test` never runs them.
ITEST_DIR := testdata/itest

itest-up:
	docker compose -f $(ITEST_DIR)/docker-compose.yml up -d --wait

itest-down:
	docker compose -f $(ITEST_DIR)/docker-compose.yml down -v
	@# osixia/openldap chowns its bind-mounted seed dir to its internal uid
	@# (911) on every start, which otherwise leaves testdata/itest/ldap
	@# unwritable by your own user afterward.
	docker run --rm -v $(CURDIR)/$(ITEST_DIR)/ldap:/fix alpine chown -R $(shell id -u):$(shell id -g) /fix

test-integration-web:
	FACTUM_TEST_LDAP_HOST=$${FACTUM_TEST_LDAP_HOST:-localhost} \
	FACTUM_TEST_LDAP_PORT=$${FACTUM_TEST_LDAP_PORT:-3389} \
	FACTUM_TEST_SMTP_HOST=$${FACTUM_TEST_SMTP_HOST:-localhost} \
	FACTUM_TEST_SMTP_PORT=$${FACTUM_TEST_SMTP_PORT:-11025} \
	FACTUM_TEST_MAILPIT_API=$${FACTUM_TEST_MAILPIT_API:-http://localhost:18025} \
	go test -tags integration -count=1 -v ./web/

# Laptop lab: shared Postgres + MariaDB + Redis, then NetBox / LibreNMS /
# Icinga / Icinga Web / Oxidized / Prometheus (Grafana, Alertmanager,
# snmp-exporter) / BIND. Isolated from the live
# instance and testdata/itest. See dev/README.md. Uses docker compose, or
# podman compose if FACTUM_COMPOSE is set / docker is missing.
DEV_DIR := dev
NPROC := $(shell nproc 2>/dev/null || echo 4)
# Core lab apps. Schema is applied before factum-web starts. Each dest
# (dns, icinga, librenms, oxidized, prometheus) runs its own factum2-worker.
# openldap is the lab directory (Settings.ldap_host = openldap).
# The dns worker also handles certs (lego) and Kea DHCPv4.
# icingadb / icingaweb need the extra MariaDB DBs (existing mysql volumes
# skip docker-entrypoint-initdb.d), so dev-up creates those then starts
# Icinga Web in parallel with NetBox/LibreNMS instead of after --wait.
LAB_DBS := postgres mysql redis icingadb-redis
# Services compose --wait blocks on. Sidecars that cannot become healthy
# until a parent is (netbox-worker, librenms-dispatcher) are started
# without --wait so they don't serialize extra healthchecks.
LAB_APPS := netbox librenms icinga oxidized prometheus snmp-exporter alertmanager grafana dns openldap portal
LAB_SIDECARS := netbox-worker librenms-dispatcher
LAB_ICINGA_WEB := icingadb icingaweb
LAB_CORE := $(LAB_DBS) $(LAB_APPS) $(LAB_SIDECARS)
export LAB_DBS LAB_APPS LAB_SIDECARS LAB_ICINGA_WEB LAB_CORE
# Optional: make dev-up SEED_ARGS=--demo  (netbox-community SQL dump)
SEED_ARGS ?=

# FACTUM_DEV_PREBUILT=1: install.py --compose --server already built and
# rsynced build/ and web/static. Skip compile on the lab host.
dev-up:
	@echo "==> prepare"
	$(DEV_DIR)/prepare.py $(SEED_ARGS)
	@if [ -n "$${FACTUM_DEV_PREBUILT:-}" ]; then \
		echo "==> binaries and frontend already built"; \
	else \
		echo "==> binaries"; \
		test -x $(BUILD_DIR)/factum2-web && test -x $(BUILD_DIR)/factum2-netbox && test -x $(BUILD_DIR)/factum2-dns && test -x $(BUILD_DIR)/factum2-worker || $(MAKE) -j$(NPROC) build; \
		echo "==> frontend"; \
		$(MAKE) frontend; \
	fi
	FACTUM_DEV_UP_START=$$(date +%s) $(DEV_DIR)/up.sh $(SEED_ARGS)

dev-down:
	$(DEV_DIR)/compose.sh down

dev-reset:
	$(DEV_DIR)/compose.sh down -v --remove-orphans
	$(DEV_DIR)/prepare.py --wipe

factum2:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2 cmd/factum2/factum2-cli.go
factum2-becs:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-becs cmd/becs/factum2-becs-cli.go
factum2-device-sync:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-device-sync cmd/device-sync/factum2-device-sync-cli.go
factum2-certs:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-certs cmd/certs/factum2-certs-cli.go
factum2-dns:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-dns cmd/dns/factum2-dns-cli.go
factum2-driver:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-driver cmd/driver/factum2-driver-cli.go
factum2-icinga:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-icinga cmd/icinga/factum2-icinga-cli.go
factum2-icinga-notifications:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-icinga-notifications cmd/icinga-notifications/factum2-icinga-notifications.go
factum2-lime:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-lime cmd/lime/factum2-lime-cli.go
factum2-librenms:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-librenms cmd/librenms/factum2-librenms-cli.go
factum2-netbox:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-netbox cmd/netbox/factum2-netbox-cli.go
factum2-oxidized:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-oxidized cmd/oxidized/factum2-oxidized-cli.go
factum2-prometheus:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-prometheus cmd/prometheus/factum2-prometheus-cli.go
factum2-monitor:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-monitor cmd/monitor/factum2-monitor-cli.go
factum2-collector:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-collector cmd/collector/factum2-collector-cli.go
factum2-storage:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-storage cmd/storage/factum2-storage-cli.go
factum2-web:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-web cmd/web/factum2-web-cli.go
factum2-worker:
	@mkdir -p $(BUILD_DIR)
	@go build $(GO_BUILD_FLAGS) -o $(BUILD_DIR)/factum2-worker cmd/worker/factum2-worker-cli.go

# Builds the Vue SPA into web/static/vue, which non-release factum2-web serves
# from disk. `make build` is Go-only; compose install / `make dev-up` run this.
frontend:
	cd web/frontend && npm ci && npm run build

# Wiregasm (Wireshark in WebAssembly, GPL-2.0) for Tools → Packet capture.
# A separate program, checked against the same integrity hash Portitor pins.
# factum2-web serves web/static/wiregasm (or /usr/share/factum2/wiregasm,
# or web.wiregasm_dir).
WIREGASM_VERSION := 1.9.1
WIREGASM_URL := https://registry.npmjs.org/@goodtools/wiregasm/-/wiregasm-$(WIREGASM_VERSION).tgz
WIREGASM_SHA512 := kV/mDapHD//S0QVqyPwVnOdm3NLSSwHYT6u/b+nenUxofWauZ2Y6LvgCxMMk5Jvw3+++EKIDpRRx9jfnt7lshw==
WIREGASM_DIR := web/static/wiregasm

wiregasm:
	@python3 scripts/install_wiregasm.py "$(WIREGASM_VERSION)" "$(WIREGASM_URL)" "$(WIREGASM_SHA512)" "$(WIREGASM_DIR)"

# Operator-facing SBOM markdown, overlaid onto docs/user/sbom.md in a
# -tags release factum2-web binary. The placeholder at
# docs/generated/sbom.md is restored afterwards so `make release` does not
# leave a dirty tree; GoReleaser's before hook generates in a throwaway
# workspace and does not restore.
sbom:
	go run ./internal/sbom/gensbom -o docs/generated/sbom.md -version "$(VERSION)" -commit "$(COMMIT)" -date "$(DATE)"

# Self-contained release binary. static/ (the built frontend in
# web/static/vue, and Wiregasm in web/static/wiregasm) is embedded via
# go:embed, so the binary needs no web/ directory alongside it. `wiregasm`
# downloads the pinned GPL build first; the release compile fails without
# web/static/wiregasm/VERSION. Also stamps the SBOM into the embedded docs.
factum2-web-release: frontend wiregasm
	@mkdir -p $(BUILD_DIR)
	@go run ./internal/sbom/gensbom -o docs/generated/sbom.md -version "$(VERSION)" -commit "$(COMMIT)" -date "$(DATE)"
	@go build $(GO_BUILD_FLAGS) -tags release -o $(BUILD_DIR)/factum2-web cmd/web/factum2-web-cli.go; \
	status=$$?; \
	git checkout -- docs/generated/sbom.md >/dev/null 2>&1 || true; \
	exit $$status

release: factum2 factum2-becs factum2-device-sync factum2-dns factum2-driver factum2-icinga factum2-icinga-notifications factum2-lime factum2-librenms factum2-netbox factum2-oxidized factum2-prometheus factum2-storage factum2-web-release factum2-worker

snapshot:
	goreleaser release --snapshot --clean --skip=publish

install: release
	install -m 755 $(BUILD_DIR)/* $(INSTALL_DIR)
	sudo -v
	sudo cp examples/factum2-web.service /etc/systemd/system
	sudo cp examples/factum2-worker.service /etc/systemd/system
	#sudo systemctl daemon-reload
	#sudo systemctl restart factum2-web.service
	#sudo systemctl restart factum2-worker.service
