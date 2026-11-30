#!/usr/bin/env python3
"""Write THIRD_PARTY_LICENSES for a release archive and check the licenses.

Lists what is compiled into the shipped binaries, for the platform of the
current build:
  - Go: the non-standard packages of ./cmd/chameleon (go list -deps), grouped
    by module, plus the Go standard library and runtime;
  - Rust: the normal (not build, not dev) dependencies of the chameleon crate
    for the host target, without proc-macro crates and their dependencies
    (they run at compile time and are not shipped).

Each entry gets its license files copied in full. The script fails, naming the
package, when a license is outside ALLOWED or a package has no license file.

Usage: python3 scripts/third_party_licenses.py OUTPUT_FILE
Run from the repository root, after the Go and Rust builds (it needs the Go
module cache and the cargo registry, and works offline).
"""

import json
import os
import re
import subprocess
import sys

ALLOWED = {
    "MIT",
    "MIT-0",
    "Apache-2.0",
    "BSD-2-Clause",
    "BSD-3-Clause",
    "ISC",
    "Unicode-3.0",
    "Unicode-DFS-2016",
    "Unlicense",
    "Zlib",
    "0BSD",
}

LICENSE_FILE = re.compile(r"^(LICEN[CS]E|COPYING|UNLICENSE|NOTICE)([-._].*)?$", re.IGNORECASE)

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))


class CommandError(Exception):
    pass


def run(args, cwd):
    # go and cargo print UTF-8. Decode it as such: text=True alone uses the
    # locale encoding, which is cp1252 on Windows runners and fails on
    # non-ASCII metadata (crate authors' names, for example).
    proc = subprocess.run(
        args, cwd=cwd, capture_output=True, text=True, encoding="utf-8", errors="strict"
    )
    if proc.returncode != 0:
        raise CommandError(f"{' '.join(args[:3])} ... failed (exit {proc.returncode}):\n{proc.stderr.strip()}")
    return proc.stdout


def license_files(directory):
    try:
        names = sorted(os.listdir(directory))
    except OSError:
        return []
    return [
        os.path.join(directory, n)
        for n in names
        if LICENSE_FILE.match(n) and os.path.isfile(os.path.join(directory, n))
    ]


def read(path):
    with open(path, encoding="utf-8", errors="replace") as f:
        return f.read()


# --- license detection for Go modules (no SPDX metadata) -------------------

COPYLEFT_MARKERS = (
    "GNU GENERAL PUBLIC LICENSE",
    "GNU LESSER GENERAL PUBLIC LICENSE",
    "GNU AFFERO GENERAL PUBLIC LICENSE",
    "Mozilla Public License",
    "Eclipse Public License",
    "Business Source License",
    "Server Side Public License",
)


def detect(text):
    """Return the set of SPDX ids recognized in a license text."""
    t = " ".join(text.split())
    found = set()
    if "Permission is hereby granted, free of charge" in t:
        found.add("MIT")
    if "Apache License" in t and "Version 2.0" in t:
        found.add("Apache-2.0")
    if "Redistribution and use in source and binary forms" in t:
        found.add("BSD-3-Clause" if "Neither the name" in t or "names of its contributors" in t else "BSD-2-Clause")
    if "Permission to use, copy, modify, and/or distribute this software" in t:
        found.add("ISC")
    return found


def check_text(name, texts):
    joined = "\n".join(texts)
    for marker in COPYLEFT_MARKERS:
        if marker.lower() in joined.lower():
            return f"{name}: license text mentions '{marker}', not in the allowlist"
    if not detect(joined):
        return f"{name}: license not recognized; check it and extend the allowlist if it is permissive"
    return None


# --- SPDX expressions (Rust crates) ----------------------------------------

def spdx_allowed(expr):
    """Evaluate a simple SPDX expression (AND, OR, parentheses, '/' as OR)."""
    tokens = re.findall(r"\(|\)|[^\s()]+", expr.replace("/", " OR "))
    pos = 0

    def parse_or():
        nonlocal pos
        value = parse_and()
        while pos < len(tokens) and tokens[pos].upper() == "OR":
            pos += 1
            rhs = parse_and()
            value = value or rhs
        return value

    def parse_and():
        nonlocal pos
        value = parse_atom()
        while pos < len(tokens) and tokens[pos].upper() == "AND":
            pos += 1
            rhs = parse_atom()
            value = value and rhs
        return value

    def parse_atom():
        nonlocal pos
        if pos >= len(tokens):
            raise ValueError(f"bad SPDX expression: {expr!r}")
        tok = tokens[pos]
        pos += 1
        if tok == "(":
            value = parse_or()
            if pos >= len(tokens) or tokens[pos] != ")":
                raise ValueError(f"bad SPDX expression: {expr!r}")
            pos += 1
            return value
        return tok in ALLOWED

    result = parse_or()
    if pos != len(tokens):
        raise ValueError(f"bad SPDX expression: {expr!r}")
    return result


# --- collectors --------------------------------------------------------------

def go_entries(errors):
    gomod = os.path.join(ROOT, "chameleon")
    fmt = (
        "{{if not .Standard}}{{with .Module}}{{if not .Main}}"
        "{{.Path}}\t{{.Version}}\t{{if .Replace}}{{.Replace.Dir}}{{else}}{{.Dir}}{{end}}"
        "{{end}}{{end}}{{end}}"
    )
    out = run(["go", "list", "-deps", "-f", fmt, "./cmd/chameleon"], cwd=gomod)
    modules = {}
    for line in out.splitlines():
        if line.strip():
            path, version, directory = line.split("\t")
            modules[path] = (version, directory)

    entries = []
    goroot = run(["go", "env", "GOROOT"], cwd=gomod).strip()
    goversion = run(["go", "env", "GOVERSION"], cwd=gomod).strip()
    entries.append((f"Go standard library and runtime ({goversion})", "BSD-3-Clause", [os.path.join(goroot, "LICENSE")]))

    for path in sorted(modules):
        version, directory = modules[path]
        files = license_files(directory)
        name = f"{path} {version}"
        if not files:
            errors.append(f"{name}: no license file in {directory}")
            continue
        texts = [read(f) for f in files]
        problem = check_text(name, texts)
        if problem:
            errors.append(problem)
            continue
        ids = sorted(detect("\n".join(texts)))
        entries.append((name, " AND ".join(ids), files))
    return entries


def rust_entries(errors):
    core = os.path.join(ROOT, "chameleon-core")
    host = next(
        line.split(":", 1)[1].strip()
        for line in run(["rustc", "-vV"], cwd=core).splitlines()
        if line.startswith("host:")
    )
    meta = json.loads(
        run(
            ["cargo", "metadata", "--format-version", "1", "--filter-platform", host],
            cwd=core,
        )
    )
    packages = {p["id"]: p for p in meta["packages"]}
    nodes = {n["id"]: n for n in meta["resolve"]["nodes"]}
    root = meta["resolve"]["root"]

    def is_proc_macro(pkg):
        return any("proc-macro" in t["kind"] for t in pkg["targets"])

    shipped, stack = set(), [root]
    while stack:
        pid = stack.pop()
        if pid in shipped:
            continue
        shipped.add(pid)
        for dep in nodes[pid]["deps"]:
            normal = any(k["kind"] is None for k in dep["dep_kinds"])
            if normal and not is_proc_macro(packages[dep["pkg"]]):
                stack.append(dep["pkg"])
    shipped.discard(root)

    entries = [(
        "Rust standard library",
        "MIT OR Apache-2.0",
        None,
    )]
    for pid in sorted(shipped, key=lambda i: (packages[i]["name"], packages[i]["version"])):
        pkg = packages[pid]
        name = f"{pkg['name']} {pkg['version']}"
        expr = pkg.get("license")
        files = license_files(os.path.dirname(pkg["manifest_path"]))
        if pkg.get("license_file"):
            lf = os.path.join(os.path.dirname(pkg["manifest_path"]), pkg["license_file"])
            if lf not in files and os.path.isfile(lf):
                files.append(lf)
        if not expr:
            errors.append(f"{name}: no SPDX license in Cargo.toml")
            continue
        try:
            ok = spdx_allowed(expr)
        except ValueError as e:
            errors.append(f"{name}: {e}")
            continue
        if not ok:
            errors.append(f"{name}: license {expr!r} is not in the allowlist")
            continue
        if not files:
            errors.append(f"{name}: no license file in the crate")
            continue
        entries.append((name, expr, files))
    return entries


RUST_STD_NOTE = (
    "The Rust standard library is linked into libchameleon. It is dual licensed\n"
    "under the MIT license and the Apache License 2.0. Copyright: the Rust\n"
    "project developers. See https://github.com/rust-lang/rust/blob/master/COPYRIGHT\n"
)


def write(output, sections):
    rule = "=" * 78
    lines = [
        "THIRD-PARTY SOFTWARE NOTICES",
        "",
        "ChameleonDB includes the third-party software listed below. Each entry",
        "names the software, its license and the full license text. ChameleonDB",
        "itself is licensed under the Apache License 2.0 (see LICENSE and NOTICE).",
        "",
    ]
    for title, entries in sections:
        lines += [rule, title, rule, ""]
        for name, expr, files in entries:
            lines += [f"--- {name}", f"License: {expr}", ""]
            if files is None:
                lines += [RUST_STD_NOTE]
                continue
            for f in files:
                lines += [f"[{os.path.basename(f)}]", read(f).rstrip(), ""]
    with open(output, "w", encoding="utf-8", newline="\n") as f:
        f.write("\n".join(lines).rstrip() + "\n")


def main():
    if len(sys.argv) != 2:
        print(__doc__.strip(), file=sys.stderr)
        return 2
    errors = []
    try:
        go = go_entries(errors)
        rust = rust_entries(errors)
    except CommandError as e:
        print(f"Third-party license check failed: {e}", file=sys.stderr)
        return 1
    if errors:
        print("Third-party license check failed:", file=sys.stderr)
        for e in errors:
            print(f"  - {e}", file=sys.stderr)
        return 1
    write(sys.argv[1], [("Go CLI (chameleon)", go), ("Rust core (libchameleon)", rust)])
    print(f"Wrote {sys.argv[1]}: {len(go)} Go entries, {len(rust)} Rust entries")
    return 0


if __name__ == "__main__":
    sys.exit(main())
