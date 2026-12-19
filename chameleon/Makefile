# The test recipe uses `set -o pipefail`, which dash (/bin/sh on Debian and Ubuntu) does not have.
SHELL := /bin/bash

.PHONY: corpus build test vet fmt-check clean run-parse run-validate test-integration test-all docker-up docker-down wait-db db-up db-down check-external-db build-rust

# Connection settings for the integration tests.
# Precedence: make argument (TEST_DB_PORT=...) > environment (CHAMELEON_TEST_DB_PORT) > default.
# There is no default password: for the managed container a random one is generated for each
# run. To use an existing PostgreSQL instead, see "Integration tests" in DEVELOPERS.md
# (TEST_DB_EXTERNAL=1).
TEST_DB_HOST := $(or $(TEST_DB_HOST),$(CHAMELEON_TEST_DB_HOST),localhost)
TEST_DB_PORT := $(or $(TEST_DB_PORT),$(CHAMELEON_TEST_DB_PORT),5433)
TEST_DB_NAME := $(or $(TEST_DB_NAME),$(CHAMELEON_TEST_DB_NAME),chameleon_test)
TEST_DB_USER := $(or $(TEST_DB_USER),$(CHAMELEON_TEST_DB_USER),postgres)
TEST_DB_PASS := $(or $(TEST_DB_PASS),$(CHAMELEON_TEST_DB_PASS))
ifeq ($(TEST_DB_PASS),)
ifneq ($(TEST_DB_EXTERNAL),1)
TEST_DB_PASS := $(shell od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
endif
endif

# Compose command. Podman is not verified: `make test-integration COMPOSE="podman compose"` may work.
COMPOSE ?= docker compose

export CHAMELEON_TEST_DB_HOST=$(TEST_DB_HOST)
export CHAMELEON_TEST_DB_PORT=$(TEST_DB_PORT)
export CHAMELEON_TEST_DB_NAME=$(TEST_DB_NAME)
export CHAMELEON_TEST_DB_USER=$(TEST_DB_USER)
export CHAMELEON_TEST_DB_PASS=$(TEST_DB_PASS)

# Paths
RUST_LIB_DIR := ../chameleon-core/target/release
RUST_INCLUDE_DIR := ../chameleon-core/include
RUST_LIB_DIR_ABS := $(shell pwd)/$(RUST_LIB_DIR)
CGO_TEST_LDFLAGS := -L$(RUST_LIB_DIR) -lchameleon
CGO_TEST_CFLAGS := -I$(RUST_INCLUDE_DIR)
UNIT_TEST_PACKAGES := $(shell go list ./... | grep -v '/tests/integration')

# Build Rust core first
build-rust:
	cd ../chameleon-core && cargo build --release

# Run Go tests, preserving their exit status and summarizing failures.
define run-go-tests
	@set -o pipefail; \
	log=$$(mktemp); \
	trap 'rm -f "$$log"' EXIT; \
	$(1) 2>&1 | tee "$$log"; \
	status=$${PIPESTATUS[0]}; \
	if [ $$status -ne 0 ]; then \
		echo ""; \
		echo "Test command failed (exit $$status). Failure summary:"; \
		grep -E '^(# |FAIL|--- FAIL:)' "$$log" || true; \
	fi; \
	exit $$status
endef

# Build Go binary with explicit library path
build: build-rust
	CGO_LDFLAGS="-L$(RUST_LIB_DIR) -lchameleon -Wl,-rpath,$(RUST_LIB_DIR)" \
	CGO_CFLAGS="-I$(RUST_INCLUDE_DIR)" \
	go build -o bin/chameleon ./cmd/chameleon

# gofmt: fail and list the files that are not formatted
fmt-check:
	@unformatted="$$(gofmt -l .)"; \
	if [ -n "$$unformatted" ]; then echo "Not gofmt-formatted:"; echo "$$unformatted"; exit 1; fi

# go vet needs the cgo header and the Rust library, like the tests
vet: build-rust
	CGO_LDFLAGS="$(CGO_TEST_LDFLAGS)" \
	CGO_CFLAGS="$(CGO_TEST_CFLAGS)" \
	LD_LIBRARY_PATH="$(RUST_LIB_DIR_ABS)" \
	go vet ./...

# Run tests
test: build-rust
	$(call run-go-tests,CGO_LDFLAGS="$(CGO_TEST_LDFLAGS)" \
	CGO_CFLAGS="$(CGO_TEST_CFLAGS)" \
	LD_LIBRARY_PATH="$(RUST_LIB_DIR_ABS)" \
	go test -v $(UNIT_TEST_PACKAGES) -count=1)

# CI provides the library and database. The local entry point prepares both.
.PHONY: coverage-go coverage-unit coverage-integration
coverage-go: export CGO_ENABLED := 1
coverage-go: export CGO_LDFLAGS := $(CGO_TEST_LDFLAGS)
coverage-go: export CGO_CFLAGS := $(CGO_TEST_CFLAGS)
coverage-go: export LD_LIBRARY_PATH := $(RUST_LIB_DIR_ABS)
coverage-go: build-rust
	$(MAKE) coverage-unit
	$(MAKE) db-up
	$(MAKE) coverage-integration || ($(MAKE) db-down && exit 1)
	$(MAKE) db-down

# Instrument dependencies within the module, including the engine and FFI
# when tests in another package exercise them.
COVER_FLAGS := -covermode=atomic -coverpkg=./... -count=1

coverage-unit:
	go test $(COVER_FLAGS) -coverprofile=coverage-go-unit.out $(UNIT_TEST_PACKAGES)

coverage-integration: check-external-db
	go test $(COVER_FLAGS) -coverprofile=coverage-go-integration.out -v -timeout 180s ./tests/integration/...

corpus: export REQUIRE_CORPUS_DB = 1
corpus: integration_filter = -run ^TestCorpus
corpus: test-integration

test-integration:
	@echo "Building Rust library..."
	cd ../chameleon-core && cargo build --release

	@echo "Preparing the test database..."
	$(MAKE) db-up

	@echo "Running integration tests..."
	CGO_LDFLAGS="$(CGO_TEST_LDFLAGS)" \
	CGO_CFLAGS="$(CGO_TEST_CFLAGS)" \
	LD_LIBRARY_PATH="$(RUST_LIB_DIR_ABS)" \
	go test -v ./tests/integration/... $(integration_filter) -timeout 180s -count=1 || \
	($(MAKE) db-down && exit 1)

	$(MAKE) db-down


test-all:
	@echo "Building Rust library..."
	cd ../chameleon-core && cargo build --release

	@echo "Preparing the test database..."
	$(MAKE) db-up

	@echo "Running all tests (unit + integration)..."
	CGO_LDFLAGS="$(CGO_TEST_LDFLAGS)" \
	CGO_CFLAGS="$(CGO_TEST_CFLAGS)" \
	LD_LIBRARY_PATH="$(RUST_LIB_DIR_ABS)" \
	go test -v ./... -timeout 60s -count=1 || \
	($(MAKE) db-down && exit 1)

	$(MAKE) db-down

# The managed container, or an existing PostgreSQL when TEST_DB_EXTERNAL=1.
db-up:
ifeq ($(TEST_DB_EXTERNAL),1)
	@$(MAKE) --no-print-directory check-external-db
else
	@$(MAKE) --no-print-directory docker-up wait-db
endif

db-down:
ifeq ($(TEST_DB_EXTERNAL),1)
	@echo "External database: nothing to stop."
else
	@$(MAKE) --no-print-directory docker-down
endif

# The integration tests run DROP SCHEMA public CASCADE, so an external database must be disposable.
check-external-db:
	@[ -n "$(TEST_DB_PASS)" ] || { echo "TEST_DB_EXTERNAL=1 needs the password: set CHAMELEON_TEST_DB_PASS."; exit 1; }
	@case "$(TEST_DB_NAME)" in \
		*_test) ;; \
		*) echo "Refusing to run: the tests drop and recreate the public schema, so the database name must end in _test (got '$(TEST_DB_NAME)')."; exit 1;; \
	esac
	@echo "Using the existing PostgreSQL at $(TEST_DB_HOST):$(TEST_DB_PORT)/$(TEST_DB_NAME). The tests drop and recreate its public schema."

docker-up:
	@$(COMPOSE) version >/dev/null 2>&1 || { \
		echo "'$(COMPOSE)' is not available for this user."; \
		echo "Install Docker with Compose and start the daemon (on Linux: sudo systemctl enable --now docker;"; \
		echo "sudo usermod -aG docker $$USER, then open a new session), or use an existing PostgreSQL:"; \
		echo "  make test-integration TEST_DB_EXTERNAL=1   (see DEVELOPERS.md)"; \
		exit 1; \
	}
	$(COMPOSE) -f docker-compose.test.yml up -d

docker-down:
	$(COMPOSE) -f docker-compose.test.yml down -v

wait-db:
	@for i in $$(seq 1 30); do \
		$(COMPOSE) -f docker-compose.test.yml exec -T postgres \
			pg_isready -U $(TEST_DB_USER) -d $(TEST_DB_NAME) >/dev/null 2>&1 && break; \
		if [ $$i -eq 30 ]; then \
			echo "PostgreSQL did not become ready in time"; \
			$(MAKE) docker-down; \
			exit 1; \
		fi; \
		sleep 1; \
	done

# Clean builds
clean:
	rm -rf bin/
	cd ../chameleon-core && cargo clean

# Run examples (need LD_LIBRARY_PATH at runtime)
run-parse: build
	LD_LIBRARY_PATH=$(RUST_LIB_DIR) ./bin/chameleon parse ../examples/basic_schema.cham

run-validate: build
	LD_LIBRARY_PATH=$(RUST_LIB_DIR) ./bin/chameleon validate ../examples/basic_schema.cham

# Install locally
install: build
	cp bin/chameleon $(GOPATH)/bin/
