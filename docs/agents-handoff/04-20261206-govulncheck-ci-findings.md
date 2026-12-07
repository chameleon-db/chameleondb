# Handoff 04 — govulncheck CI findings

- **Date:** 2026-12-06
- **Scope:** Diagnose the failing `govulncheck` step and outline options for team review.
- **Status:** Investigation only. No source, workflow, toolchain, or dependency changes were made.
- **Related files:** [lint workflow](../../.github/workflows/lint.yml), [Go module](../../chameleon/go.mod).

## TL;DR

The CI command runs from the correct Go module directory and exits non-zero because the scan reports vulnerabilities; this is not a formatting failure. The workflow currently marks the entire dependency-audit job `continue-on-error`, so the step can be red without making the workflow fail.

There are two distinct local/CI observations:

- With the CI Go version (`go1.25.6`) and the workflow's pinned scanner (`govulncheck@v1.1.4`), the scan completed and reported 25 vulnerabilities affecting the code, including findings in the Go standard library.
- With the workstation's Go version (`go1.27.4`), `govulncheck@v1.1.4` panicked inside its `x/tools/go/ssa` dependency. Running `govulncheck@latest` avoided that scanner panic, but still reported reachable dependency findings.

## Reproduction and evidence

Commands were run from `chameleon/`, matching the workflow's `working-directory`.

| Command / environment | Result |
|---|---|
| `GOTOOLCHAIN=go1.25.6 go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 ./...` | Exit status 3. Reported 25 vulnerabilities affecting the code across two modules and the standard library. Also reported 14 findings in imported packages and 29 in required modules that it did not identify as called by the code. |
| `go run golang.org/x/vuln/cmd/govulncheck@v1.1.4 ./...` with local Go 1.27.4 | Scanner panic: `unexpected expr: *ast.KeyValueExpr`, in `golang.org/x/tools/go/ssa` v0.29.0. This is distinct from the scan result under CI's Go version. |
| `go run golang.org/x/vuln/cmd/govulncheck@latest ./...` with local Go 1.27.4 | Scanner ran and exited 3 after reporting three reachable findings across `golang.org/x/text` and `github.com/jackc/pgx/v5`. The report lists fixed versions `golang.org/x/text@v0.41.0` and `github.com/jackc/pgx/v5@v5.9.2`. |

Running the scanner from the repository root instead of `chameleon/` gives a separate `no go.mod file` error. That does not match CI: the workflow correctly sets `working-directory: chameleon`.

## Suggestions for team review

1. **Review the standard-library findings against the Go support policy.** The module currently declares `go 1.25.6`. The pinned-version report includes standard-library findings with fixes listed in later Go releases, including fixes listed at Go 1.26.10 and 1.26.11. Decide whether to move the CI/runtime Go baseline to a release that fixes all applicable findings, while preserving the project's intended minimum supported Go version.
2. **Update the two dependencies with reachable findings.** Evaluate upgrading `golang.org/x/text` to at least `v0.41.0` and `github.com/jackc/pgx/v5` to at least `v5.9.2`. Check compatibility and run the Go tests after any update.
3. **Choose and pin a scanner version compatible with the supported Go toolchain.** Do not replace the pinned version with `@latest` in CI: that would make the check's tooling move over time. The `v1.1.4` panic was observed with local Go 1.27.4, while the CI-pinned Go 1.25.6 run completed; retest the selected scanner/toolchain pair explicitly.
4. **Decide whether dependency audit should remain non-blocking.** Today the job is explicitly `continue-on-error`; a red step is a report, not a blocking required check. If the team wants findings to block merges, change that policy separately and intentionally.

## Suggested validation after approval

After deciding the toolchain and dependency versions:

1. Run the pinned `govulncheck` command from `chameleon/` with the selected Go version.
2. Run `go test ./...` from `chameleon/` (with the Rust shared library and cgo environment prepared as required by the repository).
3. Run `go vet ./...` and `gofmt -l .` as CI does.
4. Review the final `govulncheck` report, including findings in dependencies that are required but not identified as reachable.

No dependency updates, workflow edits, or broader security claims are proposed by this handoff. Findings should be rechecked when implementation begins because the vulnerability database and tool versions change over time.
