# Handoff 05 — govulncheck remediation

- **Date:** 2026-12-06
- **Issue:** #29 / E1-02
- **Branch:** `fix/govulncheck-e1-02`
- **Status:** Implemented locally and validated; not committed or pushed.
- **Related files:** [Go module](../../chameleon/go.mod), [lint workflow](../../.github/workflows/lint.yml), [coverage workflow](../../.github/workflows/coverage.yml), [release workflow](../../.github/workflows/release.yml).

## 1. TL;DR

The Go minimum is now 1.26.11, the first Go 1.26 release that fixes every standard-library finding from the baseline scan. `pgx/v5` and `x/text` were updated to their minimum fixed versions, and the CI scanner is pinned to `govulncheck@v1.10.0`.

The post-change scan reports **zero vulnerabilities affecting the code**. It still reports 18 findings in required modules that it does not identify as called by the code; these are listed below and were not upgraded just to silence the report. The dependency-audit job remains non-blocking as requested.

## 2. Changes

| File | Change |
|---|---|
| `chameleon/go.mod` | Minimum Go `1.25.6` → `1.26.11`; `github.com/jackc/pgx/v5` `v5.8.0` → `v5.9.2`; `golang.org/x/text` `v0.33.0` → `v0.41.0`; indirect `golang.org/x/sync` `v0.19.0` → `v0.22.0`, required by the upgraded pgx module graph. No other module versions changed. |
| `chameleon/go.sum` | Updated checksums for pgx, x/text and x/sync to match the tidied module graph. |
| `.github/workflows/lint.yml` | Pinned scanner changed from `govulncheck@v1.1.4` to `govulncheck@v1.10.0`. `Dependency audit (non-blocking)` remains `continue-on-error: true`. |
| `.github/workflows/coverage.yml` | No edit. Both Go jobs retain `go-version-file: chameleon/go.mod`, which now resolves to Go 1.26.11. |
| `.github/workflows/release.yml` | No edit. Linux, macOS and Windows build jobs retain `go-version-file: chameleon/go.mod`, so published binaries use Go 1.26.11. |
| `CHANGELOG.md` | Added the requested generic `[Unreleased]` note: “Updated dependencies and Go toolchain to versions without known reachable findings at 2026-12-06.” |
| `chameleon/pkg/engine/connector_test.go` | Extended the connection-string test to assert that `sslrootcert`, `sslcert` and `sslkey` survive parsing and parameter encoding. |
| `docs/agents-handoff/05-20261206-govulncheck-remediation.md` | Added this handoff. |

`go mod tidy` was run with Go 1.26.11. Keeping the `go` directive as the single version source allows the existing `setup-go@v5` `go-version-file` settings in lint, coverage and release workflows to select the exact patched version.

## 3. Findings table

Reachability is reported as **baseline → after** for findings originally reported as affecting the code. For standard-library rows, fixed versions are from the Go vulnerability database records for both requested release series.

| Advisory ID | Module / package | Reachable (before → after) | Fixed in | Action |
|---|---|---|---|---|
| GO-2026-6859 | Go stdlib `net/http` | yes → no | Go 1.25: none listed; Go 1.26: 1.26.11 | toolchain: Go 1.26.11 |
| GO-2026-6809 | Go stdlib `crypto/x509` | yes → no | Go 1.25: none listed; Go 1.26: 1.26.10 | toolchain: Go 1.26.11 |
| GO-2026-6617 | Go stdlib `net/http` | yes → no | Go 1.25: none listed; Go 1.26: 1.26.9 | toolchain: Go 1.26.11 |
| GO-2026-6613 | Go stdlib `net/http` | yes → no | Go 1.25: none listed; Go 1.26: 1.26.9 | toolchain: Go 1.26.11 |
| GO-2026-6612 | Go stdlib `net/http` | yes → no | Go 1.25: none listed; Go 1.26: 1.26.9 | toolchain: Go 1.26.11 |
| GO-2026-6611 | Go stdlib `net/http` | yes → no | Go 1.25: none listed; Go 1.26: 1.26.9 | toolchain: Go 1.26.11 |
| GO-2026-6608 | Go stdlib `net/textproto` | yes → no | Go 1.25: none listed; Go 1.26: 1.26.9 | toolchain: Go 1.26.11 |
| GO-2026-6607 | Go stdlib `crypto/tls` | yes → no | Go 1.25: none listed; Go 1.26: 1.26.9 | toolchain: Go 1.26.11 |
| GO-2026-6603 | Go stdlib `net/http` | yes → no | Go 1.25: none listed; Go 1.26: 1.26.9 | toolchain: Go 1.26.11 |
| GO-2026-6090 | Go stdlib `crypto/tls` | yes → no | Go 1.25: 1.25.13; Go 1.26: 1.26.6 | toolchain: Go 1.26.11 |
| GO-2026-6089 | Go stdlib `net/http` | yes → no | Go 1.25: 1.25.13; Go 1.26: 1.26.6 | toolchain: Go 1.26.11 |
| GO-2026-6088 | Go stdlib `encoding/xml` | yes → no | Go 1.25: 1.25.13; Go 1.26: 1.26.6 | toolchain: Go 1.26.11 |
| GO-2026-5972 | Go stdlib `encoding/asn1` | yes → no | Go 1.25: 1.25.13; Go 1.26: 1.26.6 | toolchain: Go 1.26.11 |
| GO-2026-5856 | Go stdlib `crypto/tls` | yes → no | Go 1.25: 1.25.12; Go 1.26: 1.26.5 | toolchain: Go 1.26.11 |
| GO-2026-5039 | Go stdlib `net/textproto` | yes → no | Go 1.25: 1.25.11; Go 1.26: 1.26.4 | toolchain: Go 1.26.11 |
| GO-2026-5037 | Go stdlib `crypto/x509` | yes → no | Go 1.25: 1.25.11; Go 1.26: 1.26.4 | toolchain: Go 1.26.11 |
| GO-2026-4971 | Go stdlib `net` | yes → no | Go 1.25: 1.25.10; Go 1.26: 1.26.3 | toolchain: Go 1.26.11 |
| GO-2026-4947 | Go stdlib `crypto/x509` | yes → no | Go 1.25: 1.25.9; Go 1.26: 1.26.2 | toolchain: Go 1.26.11 |
| GO-2026-4946 | Go stdlib `crypto/x509` | yes → no | Go 1.25: 1.25.9; Go 1.26: 1.26.2 | toolchain: Go 1.26.11 |
| GO-2026-4870 | Go stdlib `crypto/tls` | yes → no | Go 1.25: 1.25.9; Go 1.26: 1.26.2 | toolchain: Go 1.26.11 |
| GO-2026-4601 | Go stdlib `net/url` | yes → no | Go 1.25: 1.25.8; Go 1.26: 1.26.1 | toolchain: Go 1.26.11 |
| GO-2026-4337 | Go stdlib `crypto/tls` | yes → no | Go 1.25: 1.25.7; Go 1.26: 1.26.0-rc.3 (fixed before stable 1.26.0) | toolchain: Go 1.26.11 |
| GO-2026-6629 | `golang.org/x/text` `v0.33.0` → `v0.41.0` | yes → no | `golang.org/x/text@v0.41.0` | upgraded |
| GO-2026-5970 | `golang.org/x/text` `v0.33.0` → `v0.41.0` | yes → no | `golang.org/x/text@v0.39.0` | upgraded to `v0.41.0` |
| GO-2026-5004 | `github.com/jackc/pgx/v5` `v5.8.0` → `v5.9.2` | yes → no | `github.com/jackc/pgx/v5@v5.9.2` | upgraded |
| GO-2026-6355 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.56.0` | triaged, not upgraded |
| GO-2026-6354 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.56.0` | triaged, not upgraded |
| GO-2026-6303 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.55.0` | triaged, not upgraded |
| GO-2026-5932 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.58.1-0.20261009181718-2f1f834330b2` | triaged, not upgraded |
| GO-2026-5033 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5024 | `golang.org/x/sys` `v0.41.0` | no | `golang.org/x/sys@v0.44.0` | triaged, not upgraded |
| GO-2026-5023 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5021 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5020 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5019 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5018 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5017 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5016 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5015 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5014 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5013 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5006 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |
| GO-2026-5005 | `golang.org/x/crypto` `v0.47.0` | no | `golang.org/x/crypto@v0.52.0` | triaged, not upgraded |

## 4. Evidence

### Before: pinned scan on `main`

At commit `387f8ddd7930c7cac4c9b1d4192143d044dfdf1c`, from `chameleon/`:

```bash
GOTOOLCHAIN=go1.25.6 go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 ./...
```

- Go: `go1.25.6`
- Scanner: `govulncheck@v1.1.4`
- Scanner-reported exit status: 3 (`go run` returned shell exit status 1)
- Findings affecting code: 25 (22 standard-library advisories, two x/text advisories, one pgx advisory)
- Additional findings: 14 in imported packages and 29 in required modules not identified as called

### After: pinned scan on this branch

From `chameleon/`:

```bash
GOTOOLCHAIN=go1.26.11 go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
```

- Go: `go1.26.11`
- Scanner: `govulncheck@v1.10.0`
- Exit status: 0
- Findings affecting code: 0
- Findings in imported packages not identified as called: 0
- Findings in required modules not identified as called: 18; detailed output checked with `-show verbose` and listed above

### Tests and checks

| Command | Result |
|---|---|
| `GOTOOLCHAIN=go1.26.11 go mod tidy` from `chameleon/` | Passed, exit 0 |
| `GOTOOLCHAIN=go1.26.11 make test` | Passed, exit 0: Rust 228 unit, 8 canonical-vector, 5 determinism and 3 FFI integration tests; all 13 Go unit packages passed |
| `GOTOOLCHAIN=go1.26.11 make test-integration` | Passed, exit 0 against PostgreSQL 16; the test container was stopped afterward |
| Go 1.26.11 `gofmt -l .` from `chameleon/` | Passed, exit 0; no files listed |
| Go 1.26.11 `go vet ./...` with cgo configured | Passed, exit 0 |
| `cargo fmt --check` from `chameleon-core/` | Passed, exit 0 |
| `cargo clippy --all-targets` from `chameleon-core/` | Passed, exit 0; emitted existing warnings in unchanged Rust files (18 library warnings; 19 for the lib-test build, including duplicates) |
| `cargo audit` from `chameleon-core/` | Passed, exit 0; scanned 108 crate dependencies and reported no findings |

The first local `go vet` attempt used an absolute path containing spaces and failed during cgo flag parsing. It was rerun successfully via the documented `/tmp/chmrepo` symlink with the same cgo include/library settings CI uses. No Windows/macOS hosted workflow run was available locally.

## 5. pgx TLS check

The existing connection-string tests passed under pgx v5.9.2:

- `TestConnectionString` confirms the connector leaves `sslmode` absent when it should use pgx's default.
- `TestConnectionStringSSLModeAndParams` checks `verify-full`, TLS server-name verification and non-TLS connection parameters through `pgconn.ParseConfig`.
- `TestParseConnectionStringSSLMode`, `TestParseConnectionStringRejectsInvalidSSLMode` and `TestParseConnectionStringRoundTripKeepsSSLMode` cover URL parsing and validation. `TestParseConnectionStringSSLMode` now also checks pass-through of `sslrootcert`, `sslcert` and `sslkey`.
- Integration test `TestConnectorHonoursSSLMode` passed: `disable` remains plaintext, and `require` uses TLS when offered or fails rather than falling back when TLS is unavailable.

pgx v5.9.2 still documents and implements `sslmode=prefer` as the default. The integration test server does not offer TLS, so these tests do not perform a client-certificate handshake; they check mode handling and parameter preservation.

The pgx 5.9.0 changelog notes a changed default for an empty user (the operating-system user) and several error-message corrections. Chameleon's normal configuration paths supply `postgres` when the URL has no user, and the repository's tests/docs do not assert those pgx error strings. A caller constructing a zero-valued `ConnectorConfig` can observe the empty-user default change; no test or documentation contract for that case was found. No other pgx 5.9.x default/error-text change affecting the tested TLS contract was observed.

## 6. cargo audit

`cargo audit` passed with exit code 0 and scanned 108 crate dependencies. No Rust dependency changes were made.

## 7. Open decisions for the maintainer

1. The minimum Go version is now 1.26.11, as approved, so developers and downstream builds using the module need a matching Go toolchain or newer.
2. Keep the 18 module-only findings triaged and not upgraded per scope. Re-evaluate if the dependency graph or code starts using the affected packages.
3. `Dependency audit (non-blocking)` remains non-blocking. Decide separately whether and when it should become a required check.
4. The Go 1.27.4 panic with the former scanner was workstation-only; it was not addressed beyond this note because CI now pins Go 1.26.11 and scanner v1.10.0.

## 8. Branch and diff

`git diff --stat` (tracked files; untracked handoff files are not included):

```text
 .github/workflows/lint.yml             |  2 +-
 CHANGELOG.md                           |  1 +
 chameleon/go.mod                       |  8 ++++----
 chameleon/go.sum                       | 12 ++++++------
 chameleon/pkg/engine/connector_test.go |  4 ++--
 5 files changed, 14 insertions(+), 13 deletions(-)
```

- Branch: `fix/govulncheck-e1-02`
- HEAD: `387f8ddd7930c7cac4c9b1d4192143d044dfdf1c` (no commit created; branch remains local)
