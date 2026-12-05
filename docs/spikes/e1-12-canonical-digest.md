# Spike report: canonical schema digest (E1-12)

- **Date:** 2026-12-04
- **ADR:** [ADR-0005](../adr/0005-canonical-schema-digest.md) (updated with this evidence)
- **Code:** `chameleon-core/src/canonical/` (prototype, not used by the CLI, the vault or the FFI)
- **Test data:** `chameleon-core/tests/data/canonical/` ([README](../../chameleon-core/tests/data/canonical/README.md))

## Question

Can ChameleonDB compute a canonical, versioned identity of a schema that ignores formatting, comments and the order of independent declarations, changes when the meaning changes, and can be compared with a live database for a supported subset?

## Short answer

- **For declared schemas: yes.** The prototype gives one digest per meaning on every vector tried, and different digests for every semantic change tried. No change to the DSL or the AST was needed.
- **Against a live database: yes for the model, not with today's introspection.** The canonical model can represent what the database holds for the subset; the comparison of S with its own database finds 9 differences, and all 9 come from the introspection front-end (`introspect` → `.cham`), not from the model. That front-end also gives wrong answers for tables ChameleonDB did not create. Comparison with a database needs a catalog front-end that builds the canonical model directly (E2-02).
- **The type vocabulary does not need to change first.** Canonical types name meanings (`int32`, `local_datetime`), so they can describe database columns that the DSL cannot declare (`int64`, a zoned timestamp) and report them as differences instead of hiding them.

## What was built

| Part | Where |
|---|---|
| Canonical model: `storage` (tables, columns, types, nullability, defaults, primary key, unique keys, foreign keys), `logical` (entity and relation names), `unsupported` | `canonical/model.rs` |
| Front-end from the parsed and type-checked DSL | `canonical/from_ast.rs` |
| The only place for names, types and defaults (the provisional vocabulary) | `canonical/vocabulary.rs` |
| Deterministic encoding and `chm1:sha256:<hex>` digest; `classify_digest` tells it apart from a current vault hash | `canonical/mod.rs` |
| Structural comparison of storage sections | `canonical/diff.rs` |
| Unit tests (32) | `canonical/tests.rs`, `canonical/vocabulary.rs` |
| Golden vectors and round-trip checks (8 tests) | `tests/canonical_vectors.rs`, `tests/data/canonical/` |
| Round trip against PostgreSQL 16 (2 tests) | `chameleon/tests/integration/canonical_roundtrip_test.go` |

New dependency: `sha2` 0.10 (RustCrypto; MIT OR Apache-2.0) with `digest`, `block-buffer`, `crypto-common`, `generic-array` (MIT), `typenum`, `cpufeatures`, `cfg-if`; all are in the allowlist of `scripts/third_party_licenses.py` (its Rust check passes). Writing SHA-256 by hand was rejected: a hash implementation is not where the project should spend review effort.

### The canonical document

```json
{"format":"chm1",
 "logical":{"entities":[{"name":"User","table":"users"}],"relations":[...]},
 "storage":{"tables":[{"columns":[{"default":null,"name":"email","nullable":false,"type":"string"}, ...],
                       "foreign_keys":[],"name":"users","primary_key":["id"],"unique":[["email"]]}]},
 "unsupported":[]}
```

(Wrapped here for reading; the hashed bytes have no whitespace. See `vectors/*.json`.)

- `storage` is what a database created from the schema holds. It is the only section compared with a database.
- `logical` holds names that exist only in ChameleonDB: entity names and relations (name, kind, target, resolved key column). A relation rename changes no table but changes the runtime API, so it must change the identity.
- `unsupported` lists everything in the input the subset does not represent (backend annotations, relation kinds without grammar, `through`, composite primary keys built by hand).
- The digest covers the whole document. Nothing from the input is dropped silently: it is either in the model or listed in `unsupported`, and both are hashed.

### Encoding: RFC 8785 (JCS) or our own?

Chosen: **compact JSON with sorted keys and no numbers, produced with `serde_json`**. For this document shape the output is the RFC 8785 form, without a JCS library:

- JCS's hard parts are number formatting (ECMAScript rules for floats) and key order by UTF-16 code units. The document contains **no numbers** (defaults and vector dimensions are strings) and its keys are fixed ASCII names, for which UTF-16 order equals byte order.
- `serde_json::Value` keeps keys in a `BTreeMap`, so they come out sorted; struct fields are also declared in alphabetical order in case `preserve_order` is ever enabled. A test walks the encoded document and fails on unsorted keys or any number.
- String escaping in `serde_json` (short escapes for `\b \t \n \f \r`, `\u00xx` in lower case for other control characters, everything else literal) matches JCS.

Not verified: the output was not compared with an independent JCS implementation. Adding one such check to E1-13 is cheap.

### Digest string

`chm1:sha256:` followed by 64 lower-case hex digits. `chm1` names the canonical format (encoding and meaning of every value); `sha256` names the hash. The hashed document also contains `"format":"chm1"`. A current vault hash is 64 hex digits with no prefix, so the two can be told apart without a flag (`classify_digest`).

## What the vectors show

| Check | Result |
|---|---|
| Formatting, comments, line breaks, order of entities, fields and relations (`equivalent/shop`, 4 inputs) | one digest |
| Spellings with the same meaning: `uuid()` / `uuid_v4()`, `default (now())`, `1` / `1.0` on a float, modifier order | one digest |
| CRLF line endings for every vector | same digests |
| 50 repeated parses (fresh `HashMap` order each time) | same digest |
| 14 single semantic changes (`different/`): nullability, type, column name, unique, default value / added / removed, table name, foreign key, relation name, belongs-to relation, unsupported annotation, empty string default, float → decimal | 15 distinct digests |
| `User` and `USER` (both → `users`), `Email` and `email` in one entity, a 64-character table name | rejected with an error, no digest |
| Same digest on two runs | yes (Linux, x86-64) |
| Same digest on Windows | **not verified**: PR CI runs only on Linux; the release workflow builds Windows but does not run tests |

## Round trip with PostgreSQL 16

S (`roundtrip/schema.cham`: three tables, every scalar type that needs no extension, an array, each kind of default, a unique column, two foreign keys) was migrated with the current generator, introspected with `chameleon/pkg/engine/introspect`, turned into `.cham` and canonicalized. `diff_storage(canonical(S), canonical(introspected))`:

| Difference | Cause |
|---|---|
| `canon_authors.{active,created_at,id,nickname,rating,visits}.default`: expected a default, found none (6 lines) | The introspection reads `column_default` but `GenerateChameleonSchema` never writes defaults. The database has them all (`roundtrip/catalog.json`). |
| `canon_authors.tags.type`: expected `array<string>`, found `string` | `information_schema.columns.data_type` reports `ARRAY` with no element type; the generator maps it to `string` and writes a warning **comment**, which the parser then discards. |
| `canon_books.foreign_key(author_id)`, `canon_reviews.foreign_key(book_id)`: expected, found absent | **Bug**: the introspector runs the foreign-key query on the same `pgx.Conn` while the column rows are still open; pgx returns `conn busy` and the error is ignored, so no foreign key is ever reported. Confirmed with a probe (`conn busy`) and by counting the 2 constraints in `pg_constraint` (the Go test asserts it). Even when reported, foreign keys are written only as comments. |

What matched: table names (plural rule and its inverse agree for these names), column names, `int` ↔ `integer`, `timestamp` ↔ `timestamp without time zone`, `float` ↔ `double precision`, `decimal` ↔ `numeric`, `string` ↔ `character varying`, nullability, primary keys and the unique column.

### A table ChameleonDB did not create

`roundtrip/foreign.sql` creates a table with features outside the subset. Through the same path (`foreign-introspected.cham`, `foreign-canonical.json`):

| In the database | Canonical result through `.cham` | Problem |
|---|---|---|
| `UNIQUE (code, day)` | `unique: [["code"],["day"]]` | **Wrong meaning**: two single-column keys are stricter than one composite key. The introspector tests uniqueness per column. |
| `BIGINT GENERATED ALWAYS AS IDENTITY` | `int32`, no default | Width and identity lost. |
| `SMALLINT DEFAULT 1` | `int32`, no default | Width and default lost. |
| `TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP`, `DATE` | `local_datetime` | Zone and date-only semantics lost. |
| `VARCHAR(50)`, `NUMERIC(10,2)` | `string`, `decimal` | Length, precision and scale lost (`data_type` omits them). |
| `JSONB` | `string` | Only a comment says so; the canonical model never sees it. |
| `CHECK (amount >= 0)`, an index | nothing | Not reported at all. |

Two different databases can therefore get the same canonical identity through this path. That is the failure the digest must avoid, so the `.cham` path must not be used for drift. A catalog front-end would map `bigint` to `int64`, `timestamptz` to a zoned type and so on (the canonical vocabulary can hold names the DSL cannot declare), and list checks, indexes and identity columns under `unsupported`.

## Answers to the open questions of ADR-0005

| Question | Answer in `chm1` | Why |
|---|---|---|
| Which orderings are semantic? | Not semantic: tables, columns, unique keys, foreign keys, relations, unsupported items (all sorted). Semantic: column order **inside** a key (kept as a list). | The parser keeps fields in a `HashMap`, so declaration order is already lost; the migration orders columns as primary key first, then alphabetically, and nothing in ChameleonDB depends on column position. |
| Identifier case and quoting | Storage names are ASCII lower case (`displayName` → `displayname`), because the generator emits unquoted names that PostgreSQL folds. Names that collide after folding, or exceed 63 bytes, are errors. Logical names keep their case. | The canonical name must be the name the database will hold. The 63-byte limit is PostgreSQL's and lives in the naming rule; with SQLite (ADR-0010) it becomes a capability of the adapter. |
| Normalisation of types | Types name the meaning, not the DSL keyword or the PostgreSQL type: `uuid`, `string`, `int32`, `decimal`, `bool`, `local_datetime`, `float64`, `vector(n)`, `array<T>`. One function (`canonical_type`). | When E1-19 makes `int` 64-bit, `int` will map to `int64` and the digests of schemas using `int` will change, which is correct because their meaning changed; the format id does not need to change. |
| Normalisation of defaults | `{kind, value}` with `kind` in `function`, `string`, `number`, `bool`; `value` always a string. `uuid()` ≡ `uuid_v4()`; numbers in shortest round-trip form without exponent (`1.0` → `1`, `-0` → `0`). | No floats in the hashed bytes; one spelling per value. A catalog front-end must map `now()`/`CURRENT_TIMESTAMP` to `now`, `gen_random_uuid()` to `uuid_v4`, strip casts (`'anon'::character varying`, `'-3'::integer`) and unquote strings (evidence in `catalog.json`). |
| How are unsupported features represented? | Listed in `unsupported` as `{construct, detail, path}`, sorted and hashed. Inputs that cannot be represented faithfully are errors. | "Listed and hashed" keeps the identity honest; an error is better than a digest that describes something the database will not hold. |

## Other findings

1. **The vault hash has two jobs.** `ComputeSchemaHash` decides whether a new version is needed (schema identity), and `verifyVersion` checks that the stored snapshot bytes were not modified (content integrity). The canonical digest can take the first job only: a comment change in a stored snapshot would not change it. Keep a byte hash for snapshots.
2. **CLI output truncates hashes** (`Hash[:12]` in `migrate.go` and `status.go`). With a prefix, the first 12 characters are `chm1:sha256:`. E1-13 must change the display; those files were not touched here.
3. **String defaults have no escape semantics.** `"a\"b"` keeps the backslash: the parser stores the characters between the quotes as written and the migration writes them as they are. `chm1` records exactly that; deciding escapes later will change digests of affected schemas. *(Resolved in E1-13: the escapes `\" \\ \n \r \t` are decoded and any other is a parse error; ADR-0005, decision 7.)*
4. **A belongs-to relation alone creates no foreign key.** Only `[Target] via key` on the parent does. The canonical model reflects the migration (the belongs-to is logical only), but users may expect a constraint.
5. **Entity names that collide after case folding and table names over 63 bytes are not rejected** by the type checker; PostgreSQL would fail or truncate. The canonical builder rejects them.
6. **Foreign-key logic is now in two places** (migration generator and canonical builder). A test checks they agree on the fixture; E1-13 should make the generator read the canonical model (ADR-0005 consequence "single source for SQL planning").

## Not verified

- Windows (and macOS): no test run. The format avoids floats, map order, paths and line endings (CRLF is tested), so no platform dependence is expected, but that is reasoning, not evidence.
- Equivalence with an independent RFC 8785 implementation.
- Older vault snapshots written with an older grammar: whether they still parse was not checked; the migration below handles failure explicitly.
- Coverage percentage: tests exercise every public function and error path of the module, but `cargo llvm-cov` was not run locally; Codecov will report it on the pull request.

## Migration path for existing vault hashes (proposal for E1-13)

Vault versions store the raw schema text (`versions/vNNN.json`) and SHA-256 of those bytes (`hash`, `hashes/vNNN.hash`).

1. Keep `hash` with its current meaning (bytes of the stored snapshot), renamed in documentation to *content hash*. `verify` keeps using it.
2. Add `schema_digest` to each version entry. For existing versions: verify the stored snapshot against `hash` first; if it matches and parses, store `chm1:sha256:...`; if it does not parse, store no digest and record the reason. Never compute a digest from a file that fails its content hash.
3. Record the migration in the integrity log with the old and new values per version.
4. Use `schema_digest` to decide whether a new version is needed; fall back to `hash` for versions without a digest. `classify_digest` tells the two forms apart if they ever share a field.

`legacy_vault_hashes_can_be_rehashed_and_told_apart` shows the idea on the equivalent group: four snapshots, four different current hashes, one canonical digest.

## Effort estimate

| Work | Estimate |
|---|---|
| E1-13: stabilise the module, FFI function (null-safe, no panics) and Go binding, vault `schema_digest` with the migration above, CLI display, tests and docs | 6–8 days |
| E2-02 (or a new story): catalog front-end to the canonical model for PostgreSQL, with the fixes below and `unsupported` reporting | 5–7 days |
| Make the migration generator consume the canonical model | 2–3 days |

## Recommended follow-up issues

1. **Bug: introspection never reports foreign keys** (`conn busy` ignored in `postgres.go`). Small fix: collect column rows first, or query foreign keys in one statement.
2. **Bug: introspection turns a composite UNIQUE into per-column UNIQUE.**
3. **Introspection drops defaults, array element types, type parameters, identity, checks and indexes, and hides type warnings in comments.** Superseded if the catalog front-end replaces the `.cham` path for drift.
4. **E1-13 scope** as above, including the content-hash / schema-digest split and the CLI display change (coordinate with the `migrate.go` / ADR-0015 work).
5. **Type checker: reject names that collide after case folding and storage names over the length limit** (relates to E1-18).
6. **Define string-literal escapes in the DSL** before E1-13 fixes the format. *(Done in E1-13.)*
7. **Run `cargo test` on Windows in pull-request CI** so the vectors are checked on both platforms.
8. **Decide whether a belongs-to without a matching has-many should create a foreign key** (product decision; changes digests and migrations).
