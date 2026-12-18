#!/usr/bin/env bash
# Run at the repository root, on a new branch from main.
# Versions Cargo.lock, makes CI and release builds use --locked, and turns the
# dependency audit into a real (failing) job that also runs weekly.
set -euo pipefail
[ -f chameleon-core/Cargo.toml ] || { echo "run from the repository root"; exit 1; }
[ -f chameleon-core/Cargo.lock ] || { echo "no chameleon-core/Cargo.lock: run 'cargo update' in chameleon-core first"; exit 1; }

python3 -I - <<'PY'
import re, pathlib, sys

# 1. stop ignoring the lock file
p = pathlib.Path("chameleon-core/.gitignore")
lines = p.read_text().splitlines()
if "Cargo.lock" not in lines:
    sys.exit("anchor not found: Cargo.lock in chameleon-core/.gitignore")
p.write_text("\n".join(l for l in lines if l != "Cargo.lock") + "\n")
print("gitignore: Cargo.lock removed")

# 2. --locked in every workflow cargo build/test/clippy
pat = re.compile(r"(?m)^(\s*(?:run:\s+)?)cargo (build --release|build|test|clippy --all-targets)[ \t]*$")
total = 0
for wf in sorted(pathlib.Path(".github/workflows").glob("*.yml")):
    s = wf.read_text()
    s2, n = pat.subn(lambda m: f"{m.group(1)}cargo {m.group(2)} --locked", s)
    if n:
        wf.write_text(s2); total += n
        print(f"{wf}: {n} command(s) now --locked")
if total == 0:
    sys.exit("no cargo commands found in workflows")

# 3. audit job: failing, weekly schedule
lint = pathlib.Path(".github/workflows/lint.yml")
s = lint.read_text()
m = re.search(r"(?ms)^  dependency-audit:\n.*?(?=^  [A-Za-z0-9_-]+:\n|\Z)", s)
if not m:
    sys.exit("anchor not found: dependency-audit job in lint.yml")
block = m.group(0)
if block.count("    continue-on-error: true\n") != 1 or block.count("    name: Dependency audit (non-blocking)\n") != 1:
    sys.exit("dependency-audit job does not look as expected")
block2 = block.replace("    continue-on-error: true\n", "").replace(
    "    name: Dependency audit (non-blocking)\n", "    name: Dependency audit\n")
s = s[:m.start()] + block2 + s[m.end():]
if s.count("  pull_request:\n") != 1:
    sys.exit("anchor not found exactly once in lint.yml: pull_request")
s = s.replace("  pull_request:\n", '  pull_request:\n  schedule:\n    - cron: "17 6 * * 1"\n')
old_c = ('# Non-blocking checks: "Rust format (non-blocking)" and "Dependency audit (non-blocking)".\n'
         '# They report, but never fail the run. Do not add them to branch protection.')
if old_c not in s:
    sys.exit("anchor not found: header comment in lint.yml")
s = s.replace(old_c,
    '# "Rust format (non-blocking)" reports but never fails the run.\n'
    '# "Dependency audit" (cargo audit and govulncheck) fails on a vulnerability. It also runs weekly,\n'
    '# because a new advisory can affect code that did not change. It is not a required check.')
lint.write_text(s)
print("lint.yml: audit job now fails on findings and runs weekly")
PY

echo
echo "Now: git add chameleon-core/Cargo.lock chameleon-core/.gitignore .github/workflows"
echo "Check:  git diff --stat   and   cd chameleon-core && cargo build --locked && cargo audit"
