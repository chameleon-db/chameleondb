# Handoff 02 — E1-12 canonical schema digest spike

- **Date:** 2026-12-04
- **Branch:** `spike/canonical-digest` (from `main` at `cf4ed46`)
- **Spike commit:** `e99def1` — `spike: canonical schema digest (E1-12)` (this handoff is committed after it)
- **Push / PR:** not pushed by the agent. The maintainer validates locally and opens the PR `spike: canonical schema digest (E1-12)`.
- **Issue / backlog:** `docs/planning/backlog.md`, `[E1-12]`; next is `[E1-13]`.

## TL;DR

- A prototype canonical model and versioned digest (`chm1:sha256:<64 hex>`) exists in `chameleon-core/src/canonical/`. **Nothing uses it** (not the CLI, the vault or the FFI). Do not describe it as a feature (ADR-0002).
- For declared `.cham` schemas it works: formatting, comments and declaration order do not change the digest; the 14 semantic changes tried all change it.
- Comparison with a live database works **at the model level**, but the current introspection path (`introspect` → `.cham` → parser) loses information and has a bug: it **never returns foreign keys**. Do not build drift on that path.
- ADR-0005 is now **Accepted (revised)** for declared schemas; database comparison stays **Proposed** until a catalog front-end exists.
- Full evidence: [docs/spikes/e1-12-canonical-digest.md](../spikes/e1-12-canonical-digest.md). Read it before E1-13 or E2-02.

## Read first (in this order)

1. [docs/spikes/e1-12-canonical-digest.md](../spikes/e1-12-canonical-digest.md): findings, differences, effort estimates, follow-up issues.
2. [docs/adr/0005-canonical-schema-digest.md](../adr/0005-canonical-schema-digest.md): decisions 1–6 and the answers to the open questions.
3. `chameleon-core/src/canonical/mod.rs`: public API and pipeline.
4. [chameleon-core/tests/data/canonical/README.md](../../chameleon-core/tests/data/canonical/README.md): vector layout and how to update golden files.

## File map

| Path | What it is |
|---|---|
| `chameleon-core/src/canonical/mod.rs` | `canonicalize_source`, `CanonicalSchema::{to_canonical_json, digest}`, `SchemaDigest`, `classify_digest`, `CanonicalError`, constants `FORMAT = "chm1"`, `ALGORITHM = "sha256"` |
| `chameleon-core/src/canonical/model.rs` | Structs. Fields are declared **alphabetically** on purpose (see invariants). |
| `chameleon-core/src/canonical/from_ast.rs` | `canonicalize(&Schema)`: the DSL front-end. Expects a type-checked schema. |
| `chameleon-core/src/canonical/vocabulary.rs` | **The only place** for table and column names, types and defaults. E1-19 type changes go here. |
| `chameleon-core/src/canonical/diff.rs` | `diff_storage`: structural diff of the `storage` sections, sorted output. |
| `chameleon-core/src/canonical/tests.rs` | 32 unit tests (equivalence, semantic changes, unsupported, errors, encoding, digest, diff). |
| `chameleon-core/tests/canonical_vectors.rs` | 8 golden tests (vectors, CRLF, equivalent, different, rejected, round trip, foreign table, vault migration). |
| `chameleon-core/tests/data/canonical/` | Vectors and round-trip evidence. |
| `chameleon/tests/integration/canonical_roundtrip_test.go` | `TestCanonicalRoundTrip` and `TestCanonicalForeignTable` (need PostgreSQL 16). |
| `chameleon-core/Cargo.toml` | New dependency `sha2 = "0.10"` (MIT OR Apache-2.0; its dependency tree passes the Rust part of `third_party_licenses.py`). |
| `docs/adr/0005-…`, `docs/adr/README.md`, `docs/architecture/overview.md` | ADR revised, index status, one line saying the prototype exists but is unused. |

## Design in one paragraph

`canonicalize` produces `{format, logical, storage, unsupported}`:

- `storage` holds tables, columns, engine-neutral types, nullability, `{kind, value}` defaults, primary key, unique keys and foreign keys. Foreign keys come from has-many `via`, as in the migration generator.
- `logical` holds entity → table names and relations (name, kind, target, resolved key).
- `unsupported` lists backend annotations, relation kinds without grammar, `through` and composite primary keys, as `{construct, detail, path}`.

The digest is SHA-256 over compact JSON with sorted keys and **no JSON numbers**. That is the RFC 8785 (JCS) form for this document shape. All four sections are hashed, so nothing is dropped silently. Comparison with a database uses `diff_storage`, not digest equality, because a database cannot hold logical names.

## Invariants: do not break these

1. **No numbers in the canonical document.** Numeric defaults and vector dimensions are strings. A test (`encoding_is_compact_sorted_and_float_free`) fails if a number appears; this is what keeps the output JCS-equivalent without a JCS library.
2. **Keys sorted.** `serde_json::Value` uses a `BTreeMap` because the `preserve_order` feature is off. Struct fields are also declared alphabetically in case that feature ever gets enabled by feature unification. Keep new fields in alphabetical order.
3. **No `Debug` formatting in canonical values.** `detail` strings are written out explicitly (`"@cache"`, `"has_one"`) so that renaming a Rust identifier cannot change a digest. An earlier draft used `{:?}`; it was removed.
4. **Every collection is sorted and deduplicated** before encoding. `fields` and `relations` are `HashMap`s, so their order changes on every run.
5. **A changed golden digest means the format changed.** Do not regenerate goldens just to make a test pass. If the encoding or the meaning of a canonical value changes incompatibly, bump `chm1` → `chm2`. Mapping changes caused by a change of DSL meaning (E1-19: `int` → `int64`) change digests **without** a new format id; that is by design (ADR-0005, decision 5).
6. **No panics.** The builder returns `CanonicalError`; there is no `unwrap` or `expect` on input-dependent paths. Keep it that way before anything crosses the FFI.
7. **Wording.** Do not write "secure", "tamper-proof", "audit", "backup" or "rollback". A digest identifies content; it is not a signature.

## How to run

```bash
# Rust (unit + vectors)
cd chameleon-core && cargo test
cargo test --lib canonical            # module only
cargo test --test canonical_vectors   # golden files only

# Go integration (PostgreSQL 16 on port 5433)
make test-integration                 # from the repo root; starts and stops the container
```

Regenerate golden files only on purpose, then review `git diff chameleon-core/tests/data/canonical`:

```bash
cd chameleon-core && CHAMELEON_UPDATE_GOLDEN=1 cargo test --test canonical_vectors
cd chameleon && CHAMELEON_UPDATE_GOLDEN=1 go test ./tests/integration -run TestCanonical -count=1   # needs the DB and the CGO env vars
```

Order matters: the Go test writes `roundtrip/introspected.cham` and `roundtrip/foreign-introspected.cham`; the Rust test reads them. After regenerating the Go side, run the Rust update as well.

## Environment gotchas (Fedora workstation)

- **The repo path has spaces** (`01 - chameleondb`). Passing `CGO_CFLAGS="-I$PWD/../chameleon-core/include"` breaks cgo (`linker input file not found`). Workaround used during the spike: `ln -sfn "<repo>" /tmp/chmrepo` and run from `/tmp/chmrepo/chameleon` with paths under the symlink. `make test-integration` was not used during the spike, so it was not checked whether the Makefile has the same problem.
- **`scripts/third_party_licenses.py` fails locally** because Fedora's Go has no `/usr/lib/golang/LICENSE`. This is unrelated to the spike. The Rust half was checked by importing the script and calling `rust_entries()`; it reported no errors. CI runs the full script.
- The PostgreSQL test container was started with `docker compose -f chameleon/docker-compose.test.yml up -d` and stopped at the end.
- `Cargo.lock` is gitignored; do not commit it.

## Verified vs not verified

Verified on Linux x86-64:

- `cargo test`: all suites pass (183 lib tests, including 32 canonical; 8 vector tests).
- `go test ./...`: unit tests and the full integration package pass against PostgreSQL 16.
- `clippy` reports nothing for the new module; the 28 repo-wide findings existed before the spike. `rustfmt` was applied to the new files.
- `gofmt` and `go vet` are clean.
- One digest value was checked independently with `sha256sum`.

Not verified:

- Windows and macOS: PR CI runs only on Linux.
- Equivalence with an independent RFC 8785 implementation.
- Coverage percentage (`cargo llvm-cov` was not run; Codecov will report it).
- Whether old vault snapshots written with older grammars still parse.

## Known problems found (not fixed, out of scope)

| # | Problem | Where | Suggested issue |
|---|---|---|---|
| 1 | Foreign keys are never introspected. A nested `conn.Query` while `rows` is open returns `conn busy`, and the error is ignored. | `chameleon/pkg/engine/introspect/postgres.go` (`InspectTable`) | Bug, small: read all columns first, or fetch foreign keys in one query. |
| 2 | A composite `UNIQUE (a, b)` is reported as two single-column UNIQUE keys, which is a different (stricter) constraint. | same file, `is_unique` `EXISTS` per column | Bug. |
| 3 | Introspection drops defaults, array element types (`ARRAY` → `string`), `varchar(n)` / `numeric(p,s)` parameters, identity, CHECK constraints and indexes; collapses `bigint`/`smallint` → `int` and `timestamptz`/`date` → `timestamp`. Type warnings end up in comments that the parser discards. | `introspect/generator.go` | Superseded if a catalog front-end (E2-02) replaces the `.cham` path for drift. |
| 4 | The vault hash does two jobs: identity (a new version or not) and byte integrity of the stored snapshot (`verifyVersion`). The canonical digest can only take over the first. | `chameleon/pkg/vault/integrity.go`, `version.go` | Part of E1-13. |
| 5 | The CLI prints `Hash[:12]`; with a `chm1:sha256:` prefix that shows no information. | `cmd/chameleon/migrate.go`, `status.go` | E1-13. **`migrate.go` is being edited in parallel (pure `--dry-run`, ADR-0015); coordinate.** |
| 6 | DSL string literals have no escape semantics: `"a\"b"` keeps the backslash in the database. | `parser/schema.lalrpop` `StringLit` | Decide before E1-13 freezes the format. |
| 7 | The type checker accepts entity names that collide after case folding (`User` / `USER` → `users`) and table names longer than 63 bytes, which PostgreSQL would truncate. The canonical builder rejects both. | `typechecker` | Relates to E1-18 (naming). |
| 8 | Foreign-key derivation now exists twice (migration generator and canonical builder). | `migration/generator.rs`, `canonical/from_ast.rs` | When E1-13 lands, make the generator read the canonical model. |
| 9 | A belongs-to relation without a matching has-many creates no foreign key. | migration generator | Product decision. |
| 10 | No Windows `cargo test` in PR CI. | `.github/workflows/coverage.yml` | Infra; release workflows must not be touched without an issue. |

## Suggested next steps

1. Maintainer review of the PR. The main decision to confirm or reject is the ADR-0005 status ("Accepted (revised)").
2. Open the follow-up issues above (`.agents/skills/write-issue`). #1 and #2 are cheap and independent of E1-13.
3. **E1-13** (estimate 6–8 days):
   - stabilise the module and remove the "spike prototype" wording;
   - add a null-safe FFI function and a Go binding (`.agents/skills/security-change`, because it crosses the FFI);
   - add `schema_digest` to the vault with the migration in the report (re-hash only snapshots that pass their content hash, keep the old value, record a reason when a snapshot does not parse);
   - change the CLI hash display;
   - add a Windows test run if possible.
4. **E2-02 / catalog front-end** (estimate 5–7 days): build the canonical model from `pg_catalog`, map engine types to the canonical vocabulary (`bigint` → `int64`, etc.; the vocabulary may hold types the DSL cannot declare), normalise defaults (evidence of raw values in `roundtrip/catalog.json` and `foreign-catalog.json`), and list checks, indexes and identity columns under `unsupported`. Rule 4 of AGENTS.md (one implementation per behaviour) means deciding which language owns it; see ADR-0011 / E1-14.

## Open questions for the maintainers

- Should a **storage-only digest** exist alongside the full one (for example, for drift dashboards)? The spike chose not to add it, to avoid two digest kinds sharing a prefix; `diff_storage` covers comparison.
- Are relation names part of schema identity? The spike says **yes** (they change the runtime API), which means a relation rename creates a new vault version once E1-13 lands.
- Is `local_datetime` the right canonical name for today's `timestamp`, given E1-19 may make `timestamp` an instant?
