# Entry point for the whole repository. The recipes live next to the code
# (chameleon/Makefile for Go, cargo for the Rust core); this file only delegates.

.DEFAULT_GOAL := help
.PHONY: corpus help build test test-core test-go test-integration test-all sanity sanity-full clean tag

help: ## Show this help
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z_-]+:.*## / {printf "  make %-18s %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo
	@echo "Release: make tag [VERSION=X.Y.Z]   (see DEVELOPERS.md)"

build: ## Build the Rust core and the CLI (chameleon/bin/chameleon)
	$(MAKE) -C chameleon build

.PHONY: coverage-go
coverage-go: ## Generate Go unit and integration profiles as in CI (PostgreSQL 16)
	$(MAKE) -C chameleon coverage-go

test: test-core test-go ## Unit tests: Rust core and Go runtime

test-core: ## Rust core tests (cargo test)
	cd chameleon-core && cargo test

test-go: ## Go unit tests (builds the Rust library first)
	$(MAKE) -C chameleon test

corpus: ## Validate and load PostgreSQL reference databases
	$(MAKE) -C chameleon corpus

test-integration: ## Go integration tests (Docker Compose or TEST_DB_EXTERNAL=1)
	$(MAKE) -C chameleon test-integration

test-all: test-core ## Rust tests plus all Go tests, integration included
	$(MAKE) -C chameleon test-all

.PHONY: check-runtime-identity
check-runtime-identity: ## Check for hard-coded row identity (ADR-0019)
	bash scripts/check-runtime-identity.sh

sanity: ## Run what PR CI runs, offline: clippy, rustfmt, tests, gofmt, go vet (no Docker)
	./scripts/sanity.sh

sanity-full: ## sanity plus Go integration tests (Docker) and dependency audits
	./scripts/sanity.sh --full

clean: ## Remove build outputs
	$(MAKE) -C chameleon clean

tag: ## Bump the version, tag and push a release. Optional: VERSION=X.Y.Z
	./scripts/tag-release.sh $(VERSION)
