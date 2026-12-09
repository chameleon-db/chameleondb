# Test baseline

Public record of how the test suites were run, with the command, environment and result of each run. It contains no security findings.

Status of each result: **executed** means the command was run and its output read in the environment named in the entry. Anything not listed here has not been run for this document.

## Execution record: 2026-12-06

Commit `5798dc8` plus the E1-03 / E1-09 / E0-01 changes (the pull request that adds this file). Environment: Linux x86_64 container, no PostgreSQL available.

| Toolchain | Version |
|---|---|
| rustc / cargo | 1.97.0 |
| Go (local toolchain used for the run) | 1.24.7 |

`chameleon/go.mod` declares `go 1.25.6`; CI uses that version, this run used the local toolchain.

| Command | Result | Status |
|---|---|---|
| `cargo test` in `chameleon-core` | 244 tests pass (228 unit, 8 + 5 + 3 in integration test files), 0 failed | executed |
| `cargo clippy --all-targets` in `chameleon-core` | 0 errors, 18 warnings | executed |
| `cargo fmt --check` in `chameleon-core` | differences in 310 places | executed |
| `gofmt -l .` in `chameleon` | no files listed | executed |
| `go vet ./...` in `chameleon` | no findings | executed |
| `go test` on every package except `tests/integration` | all 13 packages pass | executed |
| Go integration tests (`make test-integration`) | not run in this environment (needs Docker and PostgreSQL 16) | not run |
| `cargo audit`, `govulncheck` | not run in this environment | not run |

## Original inspection

| Item | Value |
|---|---|
| Review date | 2026-10-23 |
| Commit reviewed | `3c052ea` (2026-03-13, "Add comprehensive tests for mutation errors and schema debug helpers") |
| Repositories reviewed | `chameleon-db/chameleondb` and `chameleon-db/chameleon-examples` |

The report itself is private. Its findings are not reproduced here, and this file does not say which ones were reproduced, fixed or are still open: that is tracked in the issues and, for security-relevant ones, privately. Its test results are reported by the developer and have no execution record in this repository. A result from that report is not a current result: anything in it that mentions an environment limit (for example a toolchain that could not build) is not a statement about the present state of the code.

The reviewed commit is about nine months older than the execution record below, and the code has changed a lot since (v1.4.0-alpha and v1.4.1-alpha). The two sections are separate on purpose: the execution record is the current baseline.

## Open

- The record above is the 2026-12-06 run. Later runs (the CI workflows and `make sanity-full`, which also runs the integration tests, `cargo audit` and `govulncheck`) are recorded by their workflow results, not in this file. Add a new dated entry here when a run is worth keeping.
