#!/usr/bin/env bash
# Local v1.5 release checks. Use the same disposable database as make sanity-full.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

if [[ -n ${SKIP_INTEGRATION:-} || ${CHAMELEON_UPDATE_GOLDEN:-} == 1 ]]; then
    echo "Acceptance requires integration tests and read-only golden checks." >&2
    exit 2
fi

# Match the corpus glob and recursive example discovery in the Go tests.
shopt -s nullglob
fixtures=(chameleon-core/tests/data/corpus/*.sql)
valid=$(find examples -path examples/test-errors -prune -o -type f -name '*.cham' -print | wc -l)
invalid=$(find examples/test-errors -type f -name '*.cham' -print | wc -l)

# One full run covers the CLI, catalog and DDL tests. Check positive evidence
# because sanity-full can skip optional tools and Go can skip individual tests.
# Stream only progress and results. Verbose tests can print row values.
echo "Running make sanity-full for v1.5 (disposable PostgreSQL 16 database)"
SANITY_VERBOSE=1 REQUIRE_CORPUS_DB=1 make sanity-full 2>&1 | awk \
    -v wantCorpus="${#fixtures[@]}" -v wantValid="$valid" -v wantInvalid="$invalid" '
function checkCount(label, actual, expected) {
    if (!expected || actual != expected) {
        printf "%s: expected %d, observed %d\n", label, expected, actual
        failed = 1
    }
}
BEGIN {
    split("TestCorpusFixtures TestCorpusLoad TestExamplesMigrate TestExamplesInvalid TestCLIApplyJSON TestDDLPreviewAndApply TestDDLPrintedScriptInPSQL TestCLIUpgradeCHM1", tests)
    for (i in tests) required[tests[i]] = 1
}
/^→ / || /^(passed|failed|skipped):/ || /^  [✓✗] / { print; fflush() }
/^skipped:[[:space:]]+0$/ { complete = 1 }
/Corpus PostgreSQL major: [0-9]+$/ { pg = $NF }
/^[[:space:]]*--- (PASS|SKIP|FAIL): Test/ {
    name = $3
    split(name, path, "/")
    if (!(path[1] in required)) next
    if ($2 != "PASS:") {
        print "Required test did not pass:", name
        failed = 1
    } else if (!(name in passed)) {
        passed[name] = 1
        if (name ~ /^TestCorpusLoad\/.*\.sql\/roundtrip$/) corpus++
        if (name ~ /^TestExamplesMigrate\/.*\.cham$/) examples++
        if (name ~ /^TestExamplesInvalid\/test-errors\/.*\.cham$/) invalid++
    }
}
END {
    for (i in tests) {
        if (!(tests[i] in passed)) {
            print "Missing successful test:", tests[i]
            failed = 1
        }
    }
    if (pg != 16) { print "PostgreSQL 16 was not confirmed"; failed = 1 }
    if (!complete) { print "Incomplete sanity run or skipped steps"; failed = 1 }
    checkCount("Corpus round trips", corpus, wantCorpus)
    checkCount("Valid examples", examples, wantValid)
    checkCount("Invalid examples", invalid, wantInvalid)
    if (failed) exit 1
    printf "PostgreSQL %d: %d corpus round trips, %d examples applied twice, %d invalid examples rejected.\n", pg, corpus, examples, invalid
}' || {
    echo "Acceptance failed. Run make sanity-full to diagnose the failing step." >&2
    exit 1
}
echo "Local acceptance passed. Check hosted Codecov and review release claims separately."
