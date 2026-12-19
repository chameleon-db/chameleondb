#!/usr/bin/env bash
# Local sanity check: runs what pull-request CI runs, so you can find out
# before you push. Every step runs; the summary at the end lists what failed.
#
#   make sanity        offline, no Docker: runtime identity, clippy, rustfmt, Rust tests, gofmt, go vet, Go unit tests
#   make sanity-full   the same plus Go integration tests (Docker + PostgreSQL 16)
#                      and the dependency audits (cargo audit, govulncheck)
#
# SANITY_VERBOSE=1 streams the output of every step instead of keeping it for failures.
# Keep this list in step with .github/workflows/lint.yml and coverage.yml.
set -u

FULL=0
[ "${1:-}" = "--full" ] && FULL=1

# Same version as .github/workflows/lint.yml.
GOVULNCHECK_VERSION="v1.10.0"

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
LOGDIR="$(mktemp -d)"
trap 'rm -rf "$LOGDIR"' EXIT

PASSED=(); FAILED=(); SKIPPED=()

run_step() { # name, directory, command...
    local name="$1" dir="$2"; shift 2
    local log="$LOGDIR/${#PASSED[@]}-${#FAILED[@]}.log" start=$SECONDS
    printf '→ %s\n' "$name"
    if [ "${SANITY_VERBOSE:-0}" = "1" ]; then
        (cd "$ROOT/$dir" && "$@"); local status=$?
    else
        (cd "$ROOT/$dir" && "$@") >"$log" 2>&1; local status=$?
    fi
    if [ $status -eq 0 ]; then
        PASSED+=("$name"); printf '  ✓ %s (%ss)\n' "$name" $((SECONDS - start))
    else
        FAILED+=("$name"); printf '  ✗ %s (exit %s, %ss)\n' "$name" "$status" $((SECONDS - start))
        [ "${SANITY_VERBOSE:-0}" = "1" ] || tail -n 40 "$log" | sed 's/^/    | /'
    fi
}

skip_step() { SKIPPED+=("$1: $2"); printf '→ %s\n  - skipped: %s\n' "$1" "$2"; }

need() { command -v "$1" >/dev/null 2>&1; }

for tool in cargo go; do
    need "$tool" || { echo "missing required tool: $tool (see DEVELOPERS.md, Prerequisites)"; exit 2; }
done

run_step "Runtime identity"       .              make check-runtime-identity
run_step "Rust clippy"            chameleon-core cargo clippy --all-targets
run_step "Rust format"            chameleon-core cargo fmt --check
run_step "Rust tests"             chameleon-core cargo test
run_step "Go gofmt"               chameleon      make fmt-check
run_step "Go vet"                 chameleon      make vet
run_step "Go unit tests"          chameleon      make test

if [ $FULL -eq 1 ]; then
    if need docker; then
        run_step "Go integration tests" chameleon make test-integration
    else
        skip_step "Go integration tests" "docker not found"
    fi

    if need cargo-audit; then
        run_step "cargo audit" chameleon-core cargo audit
    else
        skip_step "cargo audit" "install it with: cargo install cargo-audit --locked"
    fi

    # Needs network access to fetch the scanner and the vulnerability database.
    run_step "govulncheck" chameleon go run "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}" ./...
fi

echo
echo "── sanity summary ──"
printf 'passed:  %s\n' "${#PASSED[@]}"
printf 'failed:  %s\n' "${#FAILED[@]}"
printf 'skipped: %s\n' "${#SKIPPED[@]}"
for s in "${SKIPPED[@]:-}"; do [ -n "$s" ] && printf '  - skipped %s\n' "$s"; done
if [ ${#FAILED[@]} -gt 0 ]; then
    for f in "${FAILED[@]}"; do printf '  ✗ %s\n' "$f"; done
    echo "Not ready for a pull request."
    exit 1
fi
if [ $FULL -eq 0 ]; then
    echo "Ready. Before a release or a dependency change also run: make sanity-full"
else
    echo "Ready."
fi
