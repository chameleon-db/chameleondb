#!/usr/bin/env bash
# ADR-0019(d). Rust test modules have an unindented closing brace after rustfmt.
set -euo pipefail
cd "$(dirname "$0")/.."
git ls-files -co --exclude-standard -- '*.go' '*.rs' | while IFS= read -r file; do
    case "$file" in
        *_test.go|*/tests/*|chameleon-core/src/canonical/tests.rs|chameleon-core/src/query/test_helper.rs|chameleon-core/src/typechecker/relational_tests.rs) continue ;;
    esac
    if [[ -f "$file" ]]; then
        awk '
            FILENAME ~ /\.rs$/ && /^#\[cfg\(test\)\]$/ { test_attr=1; next }
            test_attr && /^mod [[:alnum:]_]+ \{$/ { in_test=1 }
            { test_attr=0 }
            in_test && /^}$/ { in_test=0; next }
            in_test { next }
            FILENAME == "chameleon/pkg/engine/key.go" && /^func legacyPrimaryKey\(\) string \{ return "id" \}$/ { next }
            /"id"/ { print FILENAME ":" FNR ": use the schema primary key (ADR-0019)"; failed=1 }
            END { exit failed }
        ' "$file"
    fi
done
