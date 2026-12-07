# The test recipe uses `set -o pipefail`, which dash (/bin/sh on Debian and Ubuntu) does not have.
SHELL := /bin/bash

.PHONY: build test vet fmt-check clean run-parse run-validate test-integration test-all docker-up docker-down wait-db build-rust

# Env variables for tests
TEST_DB_HOST ?= localhost
TEST_DB_PORT ?= 5433
TEST_DB_NAME ?= chameleon_test
TEST_DB_USER ?= postgres
TEST_DB_PASS ?= postgres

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

test-integration:
	@echo "Building Rust library..."
	cd ../chameleon-core && cargo build --release

	@echo "Starting test containers..."
	$(MAKE) docker-up

	@echo "Waiting for PostgreSQL..."
	$(MAKE) wait-db

	@echo "Running integration tests..."
	CGO_LDFLAGS="$(CGO_TEST_LDFLAGS)" \
	CGO_CFLAGS="$(CGO_TEST_CFLAGS)" \
	LD_LIBRARY_PATH="$(RUST_LIB_DIR_ABS)" \
	go test -v ./tests/integration/... -timeout 180s -count=1 || \
	($(MAKE) docker-down && exit 1)

	@echo "Stopping test containers..."
	$(MAKE) docker-down


test-all:
	@echo "Building Rust library..."
	cd ../chameleon-core && cargo build --release

	@echo "Starting test containers..."
	$(MAKE) docker-up

	@echo "Waiting for PostgreSQL..."
	$(MAKE) wait-db

	@echo "Running all tests (unit + integration)..."
	CGO_LDFLAGS="$(CGO_TEST_LDFLAGS)" \
	CGO_CFLAGS="$(CGO_TEST_CFLAGS)" \
	LD_LIBRARY_PATH="$(RUST_LIB_DIR_ABS)" \
	go test -v ./... -timeout 60s -count=1 || \
	($(MAKE) docker-down && exit 1)

	@echo "Stopping test containers..."
	$(MAKE) docker-down

docker-up:
	@docker info >/dev/null 2>&1 || { \
		echo "Docker no esta disponible para este usuario."; \
		echo "En Fedora, inicia el daemon y vuelve a abrir la sesion despues de agregar el usuario al grupo docker:"; \
		echo "  sudo systemctl enable --now docker"; \
		echo "  sudo usermod -aG docker $$USER"; \
		echo "  newgrp docker"; \
		exit 1; \
	}
	docker compose -f docker-compose.test.yml up -d

docker-down:
	docker compose -f docker-compose.test.yml down -v

wait-db:
	@for i in $$(seq 1 30); do \
		docker compose -f docker-compose.test.yml exec -T postgres \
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