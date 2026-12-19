#!/usr/bin/env bash
# Exercise acceptance failure modes without Docker or network access.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
unset SKIP_INTEGRATION CHAMELEON_UPDATE_GOLDEN

# Limit the stub to this test process and its child Bash script.
make() {
    [[ $1 == sanity-full && $REQUIRE_CORPUS_DB == 1 && $SANITY_VERBOSE == 1 ]] || return 1
    echo "Corpus PostgreSQL major: ${major:-16}"
    for test in TestCorpusFixtures TestCorpusLoad TestExamplesMigrate TestExamplesInvalid \
        TestCLIApplyJSON TestDDLPreviewAndApply TestDDLPrintedScriptInPSQL TestCLIUpgradeCHM1; do
        if [[ $test != "${omit:-}" ]]; then
            echo "--- PASS: $test (0.01s)"
        fi
    done
    local file suite missing=${omit_case:-}
    for file in chameleon-core/tests/data/corpus/*.sql; do
        if [[ $missing == corpus ]]; then
            missing=
            continue
        fi
        echo "    --- ${result:-PASS}: TestCorpusLoad/${file##*/}/roundtrip (0.01s)"
    done
    while IFS= read -r -d '' file; do
        suite=TestExamplesMigrate
        if [[ $file == examples/test-errors/* ]]; then
            suite=TestExamplesInvalid
        fi
        if [[ $missing == "$suite" ]]; then
            missing=
            continue
        fi
        echo "    --- PASS: $suite/${file#examples/} (0.01s)"
    done < <(find examples -type f -name '*.cham' -print0)
    if [[ -n ${extra_case:-} ]]; then
        echo "    --- PASS: TestExamplesMigrate/extra.cham (0.01s)"
    fi
    echo "skipped: ${skipped:-0}"
    return "${status:-0}"
}
export -f make

check_exit() {
    local expected=$1 actual=0
    shift
    env "$@" bash scripts/v1.5-acceptance.sh >/dev/null 2>&1 || actual=$?
    if [[ $expected != "$actual" ]]; then
        echo "Expected $expected, got $actual for $*" >&2
        exit 1
    fi
}

check_exit 0
check_exit 1 major=15
check_exit 1 result=SKIP
check_exit 1 skipped=1
check_exit 1 omit=TestDDLPreviewAndApply
check_exit 1 omit_case=corpus
check_exit 1 omit_case=TestExamplesMigrate
check_exit 1 omit_case=TestExamplesInvalid
check_exit 1 extra_case=1
check_exit 1 status=2
check_exit 2 SKIP_INTEGRATION=1
check_exit 2 CHAMELEON_UPDATE_GOLDEN=1
echo "Acceptance script checks passed."
