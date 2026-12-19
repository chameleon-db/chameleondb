# Developer guide

How to build, test and change ChameleonDB. For the project's direction see [the vision](docs/vision-and-foundations.md) and the [ADR index](docs/adr/README.md). For contribution rules see [CONTRIBUTING.md](CONTRIBUTING.md).

> The project is alpha. Commands below were verified on Linux. Windows and macOS contributor setups are not yet documented here.

## Repository layout

```
chameleon-core/     Rust core: parser, AST, type checker, SQL / mutation / migration generators, C ABI
chameleon/          Go runtime and CLI (cobra), vault, journal, PostgreSQL connector, introspection
  cmd/chameleon/      CLI commands
  pkg/engine/         query and mutation engine (public Go API)
  pkg/vault/          schema vault and integrity modes
  internal/           config, state, journal, FFI bridge, admin directory, init wizard
  tests/integration/  integration tests (need PostgreSQL)
examples/           sample schemas
dist/               install and uninstall scripts
docs/               documentation (English); ADRs in docs/adr
.agents/skills/     task playbooks for coding agents
```

The Go code calls the Rust core through cgo. The Rust library must be built before the Go binary. How long this split stays is under review in [ADR-0011](docs/adr/0011-language-runtime-and-distribution.md).

## Prerequisites

| Tool | Version | Notes |
|---|---|---|
| Rust | stable toolchain | `cargo`, `clippy`. The README badge says 1.75+; the exact minimum is not verified. |
| Go | 1.26.12 or newer | taken from `chameleon/go.mod` |
| C toolchain | any | needed by cgo |
| Docker with Compose | recent | integration tests start PostgreSQL 16 through `docker compose`; not needed if you point them at an existing PostgreSQL (below) |
| make | any | |

Optional quality tools: `cargo audit`, `govulncheck` (`go install golang.org/x/vuln/cmd/govulncheck@latest`).

Podman: the Makefile calls `docker compose` (the command is the `COMPOSE` variable). Podman is not verified by the project. You can try `make test-integration COMPOSE="podman compose"`, or avoid containers with an existing PostgreSQL (below).

## Build

All common tasks run from the repository root. `make help` lists them.

```bash
make build            # builds the Rust core, then chameleon/bin/chameleon
```

The root `Makefile` only delegates: the Go recipes are in `chameleon/Makefile` and the Rust ones are plain `cargo` commands in `chameleon-core`. You can still run those directly.

## Releases

Release notes first, tag last. A release is made from `main`, in this order:

1. In a pull request, add the `## [vX.Y.Z]` section to `CHANGELOG.md` and update `RELEASE.md` (current release, platforms, limits). Merge it.
2. From an up-to-date `main`, run:

   ```bash
   make tag                  # proposes the next patch version; press Enter to accept it
   make tag VERSION=1.2.0    # or choose the version
   ```

The script (`scripts/tag-release.sh`) refuses to continue when:

- the working tree has uncommitted changes, the current branch is not `main`, or `main` is not the same commit as `origin/main`;
- the version is invalid, equal to the current one, or one of its tags already exists;
- `CHANGELOG.md` has no `## [vX.Y.Z]` section (`vX.Y.Z-alpha` is also accepted) or `RELEASE.md` does not mention `[vX.Y.Z-alpha]`.

Otherwise it updates the version in `chameleon-core/Cargo.toml`, runs `cargo check`, and shows the diff. After confirmation it creates the commit `chore: release vX.Y.Z` and two tags: `vX.Y.Z` (used by CI) and `chameleon/vX.Y.Z` (identifies the component). It asks separately before pushing; it pushes the branch first, then both tags, and verifies the three remote references. If you decline the push, it prints the commands to finish by hand. If preparing the release fails, `Cargo.toml` is restored.

The release workflow runs only when a `vX.Y.Z` tag is pushed; commits and pull requests do not start it. It refuses to build when the tag and the Cargo manifest version differ.

### Licenses in release archives

Every archive contains `LICENSE`, `NOTICE` and `THIRD_PARTY_LICENSES`. The last one is generated per platform by `scripts/third_party_licenses.py`: it lists what is compiled into the binaries (the Go packages of `cmd/chameleon` and the Go standard library; the normal, non-proc-macro dependencies of the Rust core and the Rust standard library) with their full license texts.

The script fails, naming the package, when a license is not in its allowlist (permissive licenses such as MIT, BSD, Apache-2.0, ISC) or a package has no license file. It also runs in the coverage workflow, so a new dependency with another license fails the pull request, not the release. To run it locally after building both parts:

```bash
python3 scripts/third_party_licenses.py /tmp/THIRD_PARTY_LICENSES
```

Adding a license to the allowlist is a decision: record it in the pull request.

## Test

```bash
make test               # Rust unit and FFI tests, then Go unit tests
make test-core          # Rust only
make test-go            # Go unit tests (builds the Rust library first)
make test-integration   # Go integration tests against PostgreSQL 16 (starts and stops a container on 127.0.0.1:5433, or uses TEST_DB_EXTERNAL=1)
make test-all           # Rust tests plus every Go test
```

### Integration tests

`make test-integration` starts PostgreSQL 16 in a container, bound to `127.0.0.1:5433` only, runs the tests and removes the container. It generates a random password for each managed container run; there is no fixed local default.

Settings come from environment variables (or `make` arguments such as `TEST_DB_PORT=5434`, which win over the environment):

| Variable | Default |
|---|---|
| `CHAMELEON_TEST_DB_HOST` | `localhost` |
| `CHAMELEON_TEST_DB_PORT` | `5433` |
| `CHAMELEON_TEST_DB_NAME` | `chameleon_test` |
| `CHAMELEON_TEST_DB_USER` | `postgres` |
| `CHAMELEON_TEST_DB_PASS` | none: generated by `make test-integration`; required in every other case |

**With an existing PostgreSQL** (no container, for example on a machine without Docker, or Podman):

```bash
export CHAMELEON_TEST_DB_HOST=localhost CHAMELEON_TEST_DB_PORT=5432
export CHAMELEON_TEST_DB_NAME=chameleon_test CHAMELEON_TEST_DB_USER=postgres
export CHAMELEON_TEST_DB_PASS='...'      # a password you choose; never commit it
make test-integration TEST_DB_EXTERNAL=1
```

**The tests drop and recreate the `public` schema of that database.** Use an empty, disposable database. For that reason they refuse to run unless the database name ends in `_test` (`CHAMELEON_TEST_DB_ALLOW_DESTRUCTIVE=1` overrides the check; do not use it on data you care about). Running `go test ./tests/integration` by hand needs the same variables; without a password it fails with a message that says so.

CI uses a throwaway PostgreSQL service container on the runner and sets its own password in [`.github/workflows/coverage.yml`](.github/workflows/coverage.yml).

### Example schemas

`examples/` is tested by `chameleon/tests/integration/examples_test.go`, so it runs with `make test-integration` and in CI:

- Every `.cham` outside `examples/test-errors/` must validate, plan and apply on a clean PostgreSQL 16, and be up to date afterwards. Use only what migrates on stock PostgreSQL (no extensions).
- Every `.cham` in `examples/test-errors/` must fail validation with `schema_invalid` (exit 3). Its first line declares the expected error: `// expect-error: <text in the message or the hint>`.

New files are picked up automatically. The example schema that `chameleon init` writes is tested the same way.

To run one Go test: `cd chameleon && CGO_LDFLAGS="-L$PWD/../chameleon-core/target/release -lchameleon" CGO_CFLAGS="-I$PWD/../chameleon-core/include" LD_LIBRARY_PATH=$PWD/../chameleon-core/target/release go test ./pkg/engine -run TestName -count=1`.

## Quality gates

Before opening a pull request, run:

```bash
make sanity        # offline, no Docker, about a minute the first time
make sanity-full   # also integration tests (Docker) and dependency audits
make coverage-go   # Go unit and integration coverage profiles (Docker)
```

`make coverage-go` is optional. It writes `chameleon/coverage-go-unit.out` and
`chameleon/coverage-go-integration.out` using the same test targets as CI.
Both use `-coverpkg=./...` so calls into other Go packages in the module count
toward coverage. Separately launched CLI binaries are outside these profiles.
Codecov combines the Go and Rust reports to measure coverage of the PR diff.

`make sanity` runs the ADR-0019 literal check (`make check-runtime-identity`), `cargo clippy --all-targets`, `cargo fmt --check`, `cargo test`, `gofmt`, `go vet` and the Go unit tests. It runs every step and lists the failures at the end; `SANITY_VERBOSE=1` streams the output of each step. `make sanity-full` adds `make test-integration` (needs Docker) and the audits (`cargo audit` if installed, and `govulncheck`, which needs network access). The list lives in `scripts/sanity.sh`; keep it in step with `.github/workflows/lint.yml` and `coverage.yml`.

CI (`.github/workflows/lint.yml`) runs these on every pull request:

| Check | Kind | Notes |
|---|---|---|
| `Rust clippy` (`make check-runtime-identity` and `cargo clippy --all-targets`) | required | Fails on any error (default-deny lints). Warnings are reported, not yet fatal. |
| `Go lint` (`gofmt -l`, `go vet ./...`) | required | |
| `Rust format (non-blocking)` | non-blocking | Runs `cargo fmt --check` and reports formatting differences. |
| `Dependency audit` | optional for branch protection | Findings from `cargo audit` or `govulncheck` fail the workflow. The audit also runs alone on Mondays at 06:17 UTC. |

Tests and coverage run in `coverage.yml`. A non-blocking check must not be added to branch protection. "Required" means that you mark the check as required in the repository's branch protection settings; the workflow alone does not enforce it.

### Local v1.5 release acceptance

Run `scripts/v1.5-acceptance.sh` from a checkout with Docker Compose,
`psql`, `cargo-audit` and the other `sanity-full` prerequisites. Use the
default disposable PostgreSQL 16 service. The integration suite recreates
the test database's public schema and creates separate corpus databases.
Do not point the tests at data you need.

The script runs `make sanity-full` once and checks that the required tests
actually ran, including the server major version, corpus round trips, repeated
DDL, CLI no-op applies, vault upgrade and example checks. Missing tools or
skipped acceptance cases fail the run. Run `scripts/test-v1.5-acceptance.sh`
for the script's offline failure cases. Verify hosted Codecov and the
claims review separately before tagging.

## Working on the Rust core

- Grammar: `chameleon-core/src/parser` (LALRPOP). Type checker: `src/typechecker`. SQL generation: `src/sql`.
- The C header in `chameleon-core/include` is generated by `build.rs` (cbindgen). Change the Rust FFI, not the header by hand.
- Anything crossing the FFI boundary must handle null pointers and invalid input without panicking.
- Generated SQL must be deterministic and must never embed user-supplied values as SQL text. If you touch query or mutation generation, read [SECURITY.md](SECURITY.md) first and use the `security-change` skill.

## Working on the Go runtime

- CLI commands live in `chameleon/cmd/chameleon`, one file per command with its tests.
- Database access goes through the engine and connector packages; do not build SQL strings in command code.
- Vault and integrity-mode changes need tests for the failure paths, not only the success paths.

## Documentation

- Documentation is written in **English**.
- Decisions are recorded as ADRs ([ADR-0001](docs/adr/0001-record-architecture-decisions.md)); use the template in `docs/adr/README.md`.
- Describe what the code does today separately from what is planned. Do not document a capability as available until it is implemented and tested ([ADR-0002](docs/adr/0002-honest-claims-policy.md)).

## Planning

Work is tracked in GitHub issues and the project board. The backlog is organised in epics, with milestones named after horizons (H0, H1, …) instead of dates. See [docs/planning/README.md](docs/planning/README.md).

## Agents

Coding agents should start with [AGENTS.md](AGENTS.md) and the playbooks in `.agents/skills/`.
