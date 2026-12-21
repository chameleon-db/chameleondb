# Changelog
All notable changes to this project will be documented in this file.

The format is based on Keep a Changelog,
and this project adheres to Semantic Versioning (pre-1.0).

---

## [Unreleased]

### Changed

- `chameleon init` writes an example schema that declares its relations
  (`Post.author`, `Comment.post`, `Comment.user` and the matching has-many
  sides), so the first `migrate --dry-run` shows the foreign keys and the
  dependency order. Projects that already have a schema are not touched.
- `migrate --apply` without a database connection string (the default
  `${DATABASE_URL}` is not set in the shell) now stops with
  `no database connection string` and a hint, before it records a schema
  version or a failed migration. Previews do not need a connection.
- When `migrate --apply` retries a version that was registered but never
  applied, the message says so instead of "Registering new schema version".
- A validation error for a foreign key declared on both sides now says which
  actions differ (`on delete` or `on update`) and where, instead of only
  `conflicting foreign keys`.

---

## [v1.5.1] - 2026-12-21

A small follow-up to v1.5.0 that makes the first run clearer. No schema, vault or generated-SQL changes for existing projects, and no migration is needed.

### Changed

- `chameleon init` writes an example schema that declares its relations
  (`Post.author`, `Comment.post`, `Comment.user` and the matching has-many
  sides), so the first `migrate --dry-run` shows the foreign keys and the
  dependency order. Projects that already have a schema are not touched.
- `migrate --apply` without a database connection string (the default
  `${DATABASE_URL}` is not set in the shell) now stops with
  `no database connection string` and a hint, before it records a schema
  version or a failed migration. Previews do not need a connection.
- When `migrate --apply` retries a version that was registered but never
  applied, the message says so instead of "Registering new schema version".
- A validation error for a foreign key declared on both sides now says which
  actions differ (`on delete` or `on update`) and where, instead of only
  `conflicting foreign keys`.

---

## [v1.5.0] - 2026-12-19

The relational-model release: exact storage names, relations as constraints and row identity from the primary key ([ADR-0017](docs/adr/0017-storage-names-and-naming-policy.md), [ADR-0018](docs/adr/0018-relations-and-referential-constraints.md), [ADR-0019](docs/adr/0019-row-identity-in-the-runtime.md)). **It is breaking for projects that already applied a schema.** Read the migration notes first.

### Breaking

- Declared schema digests move from `chm1` to `chm2`. The new format includes
  naming policy, physical mappings, relation names and referential actions.
  Consumers that parse the digest prefix must recognize the new format.
- PostgreSQL identifiers are quoted with their case preserved. A v1.4 field
  `displayName` could be stored as `displayname`. A query for `"displayName"`
  now fails there. Lowercase snake_case columns are unaffected.
- Default English plurals change for endings x, z, ch and sh, including
  `Quiz` → `quizzes` and `Buzz` → `buzzes` (#117).
- A resolved belongs-to relation now creates a foreign key on a new table
  even without the inverse relation. Conflicting declarations fail validation.
- Building from source or using the Go library requires Go 1.26.12 or newer.

### Migration notes

- Read the [upgrade guide](docs/migration/v1.5.md) ([Español](docs/migration/v1.5.es.md)).
  Run `verify --json`, validate and preview. Check real names independently.
  An up-to-date vault can suppress SQL even if the physical names differ.
- `migrate` leaves existing tables alone. Rename a folded column manually or
  map it with `@column("displayname")`. If changed DDL runs with a new table
  name it creates a new empty table alongside the old one. Keep `@table("quizs")`
  or arrange the manual rename before applying.
- `verify` flags recorded `chm1` digests with `older_format`. Preview computes
  comparisons in memory. The first eligible apply records new digests or
  conversion errors and logs prior digests without rewriting snapshot bytes.

### Added

- `naming plural;`, `naming exact;`, `@table` and `@column`. The Go runtime
  and `playground-sql` resolve names through Rust.
- Ordered composite primary, unique and foreign keys, alternate unique
  targets, `on delete` and `on update`. Use `keyless;` explicitly for
  tables without a primary key.
- `engine.Key` for composite identity in `Get`, `FilterKey`, `Update` and
  `Delete`. Single-field keys still accept scalars. Incomplete identities
  fail before execution. Includes match ordered column pairs.
- JSON v1 adds `foreign_keys` and `unsupported` to introspection and optional
  `differences` to migration execution. See the [CLI contract](docs/cli-reference.md#json-output-and-exit-codes).
- [Upgrade guide](docs/migration/v1.5.md) ([Español](docs/migration/v1.5.es.md)) and [release notes](docs/releases/v1.5.0-alpha.md).
- `make corpus` validates and loads the PostgreSQL fixtures. `make check-runtime-identity`
  checks for hard-coded row identity. `scripts/v1.5-acceptance.sh` runs the
  full local checks and verifies PostgreSQL 16 and the corpus and example counts.

### Changed

- The Go minimum is 1.26.12 (was 1.26.11). `govulncheck` reported GO-2026-7052 (excessive CPU use in `net/http/httputil` when a reverse proxy forwards many trailers) in `net/http` of Go 1.26.11 as reachable from the code, fixed in Go 1.26.12. Release binaries are built with Go 1.26.12.
- The repository tracks `chameleon-core/Cargo.lock`. CI and release workflows
  run `cargo build --locked`.
- The dependency audit also runs weekly. Findings from `cargo audit` or
  `govulncheck` fail the workflow. The audit remains optional for branch protection.
- The managed integration database gets a random password per run. Docker
  publishes its port only on loopback. Set `TEST_DB_EXTERNAL=1` to use an
  existing test database.
- Self-references stay inline in `CREATE TABLE` and generate no `CH001`
  notice on existing tables. Without cycles between distinct tables, DDL
  uses ordered `CREATE TABLE IF NOT EXISTS` statements. Only cycles
  between two or more tables require a `DO` block. It only adds
  delayed constraints to tables created by that run. For an existing owner,
  a missing name produces `CH001`. An equivalent constraint under another
  name is also reported as missing.
- PostgreSQL introspection emits `naming exact;`, keeps plural suffixes and
  generates belongs-to relations, arrays and supported defaults. It reports
  partitioned roots, column mapping gaps and unsupported constraints and
  indexes. See [catalog coverage](docs/cli-reference.md#postgresql-object-coverage).
- FFI functions document pointer, ownership and error contracts.
- ADR-0017, ADR-0018 and ADR-0019 are accepted.
- Reference documentation moved to docs.chameleondb.dev. `docs/en` and
  `docs/es` keep the introduction, quick start and security model.
  `docs/sp` was renamed to `docs/es` and the security model was translated.

### Fixed

- Introspection now returns foreign keys and preserves each composite
  unique constraint as one ordered key.
- `chameleon_validate_schema` returns an error when `error_out` is null.

---

## [v1.4.1] - 2026-12-07

This release (v1.4.1-alpha) updates the Go toolchain and dependencies to versions without known reachable findings, hardens the FFI boundary and the local developer server, and adds checks to CI. **To build from source you now need Go 1.26.11 or newer.** No migration is needed; no schema, vault or generated SQL changes.

### Changed
- **Minimum Go version is now 1.26.11** (was 1.25.6) to build from source or use the Go library. The Go 1.25 series has no release that fixes every standard-library advisory reported by `govulncheck`; release binaries are built with Go 1.26.11.
- Updated dependencies and Go toolchain to versions without known reachable findings at 2026-12-06: `pgx/v5` is v5.9.2 and `golang.org/x/text` is v0.41.0. With pgx 5.9, a zero-valued `ConnectorConfig` with an empty user now uses the operating-system user; the CLI and configuration paths still default to `postgres`.
- `playground-sql serve` listens on `127.0.0.1:8090` by default (before: `:8090`, every interface), refuses a non-loopback address unless `--allow-non-loopback` is given, and requires a bearer token on `/compile` (`CHAMELEON_PLAYGROUND_TOKEN`, or a random token printed once at start). It also sets HTTP server timeouts (E1-06). A script that called it without a token or on `:8090` must be adapted.
- FFI hardening (E1-03): `set_schema_cache` and `generate_mutation_sql` are now `unsafe extern "C"` (same ABI), check for NULL and invalid UTF-8 and return `{"valid":false,...}` instead of dereferencing or panicking; `chameleon_generate_sql` catches panics, no longer unwraps and tolerates a NULL `error_out`; a poisoned schema-cache lock is recovered. `cargo clippy --all-targets` has no errors.
- Security model rewritten (`docs/en/SECURITY.md`): guarantees, threat model, exclusions and known gaps, each tied to tested behavior. `docs/en/architecture.md` and the README no longer claim an "audit trail", tamper-proof storage, vault-enforced loading or compliance. No behavior changes.
- CLI text: `init` lists `journal/` as "Operation journal" and `backups/` as reserved; `journal --help` no longer says "audit log".
- CI: new `lint.yml` with required `clippy`, `gofmt` and `go vet`, and non-blocking `cargo fmt --check`, `cargo audit` and `govulncheck` (E1-09). The `main` branch requires `Rust clippy` and `Go lint`.
- Repository hygiene (E0-01): coverage outputs, `test_sql_output.rs` and three duplicate diagram images are no longer tracked; `.gitignore` covers them.

### Added
- `make sanity` runs the pull-request checks offline (clippy, rustfmt, Rust tests, gofmt, `go vet`, Go unit tests); `make sanity-full` adds the integration tests (Docker) and the dependency audits. See DEVELOPERS.md.

### Fixed
- `make test` failed where `/bin/sh` is dash (Debian and Ubuntu) because the recipe uses `set -o pipefail`; the Go Makefile now uses bash.

## [v1.4.0] - 2026-12-05

This release (v1.4.0-alpha) changes what some schemas create in the database (table names, `int` and `timestamp` columns, string defaults with backslashes) and how the vault identifies a schema version (canonical digest); read the migration notes before upgrading a project that has already been applied.

### Breaking
- **Table names (E1-17).** Migrations, queries, mutations and `introspect` now derive table names with one rule, implemented once in the Rust core and called by Go through the FFI. Before, the Rust core (migrations, queries) and the Go runtime (mutations, introspection) used different rules, so a mutation could target a table the migration had not created. The rule is described in [docs/cli-reference.md](docs/cli-reference.md#table-names). Tables created by earlier versions keep their names; the generator never renames a table. Entity names whose table changes, compared with what `migrate` created before:

  | Entity | Before (migrations) | Now |
  |---|---|---|
  | An irregular plural: `Person`, `Child`, `Datum` | `persons`, `childs`, `datums` | `people`, `children`, `data` |
  | Consonant + `y`: `Category`, `Company` | `categorys`, `companys` | `categories`, `companies` |
  | Ending in `s`: `Address`, `Status`, `News` | `addresss`, `statuss`, `newss` | `addresses`, `statuses`, `news` |
  | Other dictionary words: `Box`, `Match`, `Tax` | `boxs`, `matchs`, `taxs` | `boxes`, `matches`, `taxes` |
  | An acronym followed by a word: `HTTPLog`, `UUIDKey` | `httplogs`, `uuidkeys` | `http_logs`, `uuid_keys` |
  | A digit followed by a capital: `V2Item` | `v2items` | `v2_items` |

  Names such as `User`, `OrderItem` or `TodoList` do not change.
- `check` and `migrate` reject schemas in which two entities map to the same table (`User` and `USER`; `Bus` and `Buses`), two fields of one entity differ only in case (`email` and `Email`), or a table or column name is longer than 63 bytes. Such schemas created broken or truncated tables before.
- **Types (E1-18, [ADR-0016](docs/adr/0016-semantic-dsl-types.md)).** DSL types are now contracts, listed with their PostgreSQL mapping in [docs/types.md](docs/types.md). Two types change meaning, so the same `.cham` creates different columns in **new** tables:
  - `int` is a signed 64-bit integer: `BIGINT` (was `INTEGER`, 32-bit). Integer literals in defaults cover the 64-bit range.
  - `timestamp` is an instant: `TIMESTAMPTZ` (was `TIMESTAMP` without time zone). The same instant written from sessions in different time zones now reads back as the same value.

  `migrate` never alters an existing table: tables created before keep `INTEGER` and `TIMESTAMP` columns. See the migration notes below.
- The canonical type names follow (`int` → `int64`, `timestamp` → `instant`). They were not stored anywhere before this version.
- **String literal escapes ([ADR-0005](docs/adr/0005-canonical-schema-digest.md), decision 7).** In a string default, `\"`, `\\`, `\n`, `\r` and `\t` are now decoded, and any other backslash sequence is a parse error. Before, the characters between the quotes were kept as written: `default "say \"hi\""` created `DEFAULT 'say \"hi\"'` with the backslashes, and now creates `DEFAULT 'say "hi"'`. A schema with an unknown escape, such as a Windows path `"C:\temp"` (now a tab) or `"C:\profiles"` (now an error), must double the backslash: `"C:\\profiles"`. Existing columns keep the default they were created with. Details in [docs/types.md](docs/types.md#string-literals).
- **Schema identity (E1-13, [ADR-0005](docs/adr/0005-canonical-schema-digest.md)).** The vault identifies a version by the canonical digest of its schema instead of the SHA-256 of the schema file. `migrate`, `status` and `verify` compare by it: a schema that differs from the current version only in comments, formatting, declaration order or line endings is no longer a new version, and renaming a relation now is one (the runtime API uses relation names). `manifest.json` gains `schema_digest` and `schema_digest_error` per version; `hash` keeps its value and its meaning (SHA-256 of the stored snapshot), and `verify` still checks every snapshot against it. See the migration notes below.
- Go API: `mutation.SingularizeName` is removed; use `introspect` or the FFI binding `ffi.TableToEntity` (internal). The irregular-plural dictionary now lives in `chameleon-core/src/sql/naming.rs` only.

### Migration notes (table names)
1. Before upgrading, list the table names the new version expects: with v1.4.0, run `chameleon migrate --dry-run` (it writes nothing) and compare the `CREATE TABLE` names with the tables in your database (`\dt` in `psql`).
2. For each entity whose table name changed, rename the table in a maintenance window:
   ```sql
   ALTER TABLE persons RENAME TO people;
   ALTER TABLE categorys RENAME TO categories;
   ```
   Foreign keys follow the renamed table. Constraint and index names keep their old text; this does not affect behavior.
3. If you do not rename: queries and mutations on those entities fail with "relation does not exist", and the next `migrate --apply` that includes a schema change creates new, empty tables with the new names next to the old ones (the generator uses `CREATE TABLE IF NOT EXISTS`).
4. To keep an old table name without renaming the table, there is no per-entity override yet. The only way today is to rename the entity so that the rule gives the old name (for example `entity Persons` gives `persons`), which also changes the entity name in your queries and code. A `@table("...")` override is proposed as a follow-up.

### Migration notes (types)
Existing tables are not altered. To bring a column created by an earlier version to the new contracts, alter it yourself, in a maintenance window: changing a column type rewrites the table and holds an exclusive lock while it runs.

```sql
-- int: INTEGER -> BIGINT. Every 32-bit value fits.
ALTER TABLE orders ALTER COLUMN quantity TYPE BIGINT;

-- timestamp: TIMESTAMP -> TIMESTAMPTZ. The old column holds wall-clock readings
-- without a zone; you decide in which zone they were written.
ALTER TABLE orders ALTER COLUMN created_at TYPE TIMESTAMPTZ
    USING created_at AT TIME ZONE 'UTC';   -- or 'America/Argentina/Buenos_Aires', ...
```

These statements are exercised by an integration test on a table created as v1.3.3 created it. Until you alter them, old `INTEGER` columns reject values beyond 32 bits, and old `TIMESTAMP` columns keep depending on the session time zone. An `INTEGER` foreign key that references a new `BIGINT` key (or the reverse) works, but compares across types; align them when you can. ChameleonDB does not yet report the difference between the schema and the database (a drift report is planned, E2-02).

### Migration notes (schema digest)
1. Nothing to do by hand. The first `migrate --apply` with v1.4.0 records the digests of the versions registered before (it does so after the integrity check passes, and before it compares the schema). Each one gets a `[DIGEST]` line in `.chameleon/vault/integrity.log` with the version's hash and its digest. Commit the changed `manifest.json` and `integrity.log` with the rest of `.chameleon/vault/`.
2. A version whose snapshot no longer parses (for example a string default with an escape that is now rejected) gets `schema_digest_error` with the reason instead of a digest. Comparisons with such a version fall back to the file hash, as before.
3. A version whose snapshot fails its hash is not touched; `migrate` stops at the integrity check as before, and `verify` reports it.
4. Until that first apply (and in a project that `readonly` mode blocks), `migrate` previews, `status` and `verify` compute the missing digests in memory and write nothing.
5. After the upgrade, a schema whose file changed only in comments or formatting since the last apply reports "up to date"; before, it registered a new version.

### Added
- `date` (a calendar date, `DATE`) and `json` (a JSON value, `JSONB`) field types, and lists of them (`[date]`, `[json]`). They take no default. `json` does not keep key order, duplicate keys or whitespace. In the Go runtime, `date` takes a `time.Time` (its year, month and day in its own location) and reads back as midnight UTC; `json` takes any value `encoding/json` can encode, or `json.RawMessage`, and reads back decoded. On a nullable `json` field, `nil` is SQL NULL and `json.RawMessage("null")` is the JSON value `null`; the two read back differently. Details in [docs/types.md](docs/types.md).
- Type keywords can be used as field and relation names (`date: date`, `timestamp: timestamp default now()`). Before, every type keyword was reserved, and a column called `timestamp` or `int` produced an `introspect` output that did not parse.
- `introspect` reports the columns that need review (ADR-0016, decision 6): a warning for `integer`, `smallint`, `real`, `json` and `timestamp without time zone` columns (they do not meet the contract of the suggested type), and the list of unmapped types. The report is printed after the schema is written and is in `--json` as two new fields of `data`, `warnings` and `unmapped` (arrays of `{table, column, sql_type, dsl_type, kind, message}`). The envelope's `schema_version` stays 1.

- `--json` fields for the schema digest (`chm1:sha256:<64 hex>`; the envelope's `schema_version` stays 1): `migrate` `data.schema_digest`; `status` `data.schema.schema_digest` and `data.schema.compared_by` (`schema_digest` or `hash`); `verify` `data.versions[].schema_digest`, `data.schema_file.compared_by` and `data.schema_file.content_matches_current` (whether the merged file has the same bytes as the current snapshot: what `matches_current` checked before).
- FFI: `chameleon_schema_digest(source, error_out)` returns the canonical digest of `.cham` text, or NULL with the reason (NULL input, invalid UTF-8, a schema that does not parse or has no canonical form). Free the result and the error with `chameleon_free_string`. Go binding (internal): `ffi.SchemaDigest`.
- `journal schema <version>` shows the version's digest, or why it has none.

### Changed
- Fields whose meaning changed with the schema digest (names unchanged): `migrate` `data.up_to_date` and `data.changed`, `status` `data.schema.state` and `verify` `data.schema_file.matches_current` now compare schema identity (by digest, or by file hash when either side has none) instead of file bytes. The questions they answer are the same, so the envelope's `schema_version` stays 1 (the rule is now spelled out in [docs/cli-reference.md](docs/cli-reference.md#envelope)); scripts that need byte equality can use `verify`'s new `content_matches_current`. `data.hash` and `data.schema.hash` are unchanged: the SHA-256 of the stored snapshot.
- Human output shows the first 12 hex digits of the digest without its prefix (`Current version: v003 (digest 3fa9c2e01b7d)`, `Digest:` in `status`, `journal schema` and the `migrate` summary). Versions without a digest still show their hash.
- The migration generator reads foreign keys from the canonical model, the same derivation as the digest. A foreign key now references the owner's primary key instead of a column always called `id`, so a has-many on an entity whose key is not `id` creates a valid constraint. A has-many on an entity without a primary key is rejected by `migrate` (it created a constraint that PostgreSQL refused). For entities whose key is `id`, the generated SQL does not change.
- `integrity.log` writes the `key=value` pairs of each line in sorted order (it depended on map order).
- `verify` no longer prints "No tampering detected" or calls the log an "audit trail": its checks detect a changed snapshot, not someone who can rewrite a snapshot and its hashes. It now prints "Every snapshot matches its recorded hash".
- `introspect` suggests `date` for `date` columns (was `timestamp`) and `json` for `json` and `jsonb` columns (was `string` with a warning).
- `now()` is accepted only on `timestamp`, as before; it is now documented as the current instant. `date` and `json` reject every default.
- `migrate` without `--apply` (the default, `--check`, `--dry-run`) is now a pure preview. It no longer creates `.chameleon/vault/` and no longer saves `.chameleon/state/schema.merged.cham`; only the journal is written. The first `migrate --apply` creates the vault, in `readonly` mode, as before. Consequences: `status` reports "no vault" and `verify` exits 7 until the first apply; `introspect` is no longer blocked by a vault that only a preview created; `--set-mode standard` still works on the first successful apply. The messages that said "run `chameleon migrate`" to create the vault now say `chameleon migrate --apply`.
- Without `sslmode` in the URL, the Go connector now uses the driver default, `prefer` (TLS when the server offers it, certificate not verified, plain text otherwise), instead of `disable`. Add `?sslmode=disable` to keep the old behavior, and use `verify-full` with `sslrootcert` for a database reached over a network you do not control.

### Fixed
- An integer literal at the bottom of the 64-bit range (`default -9223372036854775808`) crashed the parser in debug builds, a literal just above it (`9223372036854775808`) was silently stored as a negative number, and a literal of more than 20 digits (also in `vector(n)`) crashed the parser, including through the FFI. Out-of-range literals are now parse errors with their line and column, and so is a decimal literal too large for a 64-bit float.
- Parse errors reported a wrong line or column when non-ASCII text came before the error.
- Hardening of the FFI boundary: the functions that receive a schema (`chameleon_parse_schema`, `chameleon_validate_schema`, `chameleon_generate_migration`) turn an internal panic into an error instead of stopping the process, and `chameleon_generate_migration` no longer writes through a NULL `error_out` and reports generated SQL that contains a NUL character as an error.
- A schema with an unclosed entity followed by another `entity` got the hint "Did you mean 'entity'?". The hint is no longer given for the keyword itself.
- The Go connector (`engine.ConnectorConfig`, used by the data-access layer) ignored `sslmode` and every other query parameter of the connection URL, and always connected with `sslmode=disable`. A URL with `?sslmode=require` or `verify-full` was silently sent in plain text. `ParseConnectionString` now reads `sslmode` (validated) and keeps the other parameters (`sslrootcert`, `sslcert`, `sslkey`, `connect_timeout`, ...); `ConnectionString()` writes them back. The CLI (`migrate`, `introspect`) already passed the URL to the driver unchanged and is not affected.
- `ConnectorConfig.ConnectionString()` did not quote its values, so a password with a space, a quote or a backslash produced a connection string that failed or connected with a different password. Values are quoted when needed.

## [v1.3.3] - 2026-12-02

A fix for editor integrations. No migration is needed.

### Fixed
- `chameleon check --json` failed with `usage_error` (exit 2) since the global `--json` contract: the root hook rejected it. `check` keeps its own editor format (`{"valid", "errors"}`, exit 0 for invalid schemas too), not the envelope. Editor integrations that call it work again. A new integration test covers it.

## [v1.3.2] - 2026-11-29

Contribution and licensing terms, and license notices in the release archives. No change to the CLI or the libraries; no migration is needed.

### Added
- Contribution and licensing terms: `CLA.md` (individual Contributor License Agreement, collected by the CLA Assistant bot on the first pull request), `NOTICE`, `TRADEMARKS.md`, and [ADR-0014](docs/adr/0014-open-core-boundary.md) (open-core boundary and contribution terms). `CONTRIBUTING.md`, the pull request template and the README link them.
- `license = "Apache-2.0"` in `chameleon-core/Cargo.toml`.
- Release archives contain `LICENSE`, `NOTICE` and `THIRD_PARTY_LICENSES` (the license texts of the Go and Rust dependencies compiled into the binaries). `scripts/third_party_licenses.py` generates the file and fails the release, and the pull request checks, when a dependency has a license outside a permissive allowlist.

### Fixed
- Release workflow: `scripts/third_party_licenses.py` failed on Windows (`UnicodeDecodeError`), so the first v1.3.2-alpha tag did not build the Windows archive (the tag was moved after the fix). It decoded the output of `cargo metadata` with the system encoding (cp1252) instead of UTF-8.

## [v1.3.1] - 2026-11-29

Fixes for the first run of a new project, and CI checks for the example schemas. No migration is needed.

### Fixed
- A first `migrate --apply` that fails (unreachable database, or a migration the database rejects) no longer leaves the project stuck: `readonly` now locks the schema only after the first **successful** apply, so the retry is allowed. Once a version has been applied, `readonly` refuses changes as before, also in a fresh clone whose local state is empty (the check reads the versioned `.chameleon/vault/integrity.log`).
- `migrate --apply --set-mode standard` (and the password offer in a terminal) now runs on the first successful apply, even when an earlier `migrate --dry-run` or a failed apply created the vault. It used to do nothing, silently.
- `--set-mode` now prints a warning when it has no effect: without `--apply`, or after a version was already applied.
- `examples/basic_schema.cham` did not apply on a stock PostgreSQL: its `vector(384)` field needs the pgvector extension, which ChameleonDB does not install. The field was removed, and the comments no longer present the backend annotations as more than plain columns.
- CI: a failing Go unit test now fails the coverage workflow (failures were ignored), and the workflow uses the Go version from `chameleon/go.mod`.

### Added
- CI checks every schema in `examples/`: the working ones must validate and apply on PostgreSQL 16, and the ones in `examples/test-errors/` must fail with the error they declare (`// expect-error:` on their first line). The schema written by `chameleon init` is applied too.

### Removed
- `examples/test-error.cham`, a duplicate of `examples/test-errors/error-missing-colon.cham`.

### Known issues
- `vector(N)` validates, but `migrate --apply` fails on a PostgreSQL without the pgvector extension (`type "vector" does not exist`, exit 8). ChameleonDB does not install the extension; run `CREATE EXTENSION vector` first if you use the type.
- Some parser messages show internal token numbers (`Token(20, "entity")`), and an unclosed block can get the hint "Did you mean 'entity'?".
- `introspect` in a directory without a vault skips the mode check and prints a warning.

## [v1.3.0] - 2026-11-23

Machine-readable output and stable exit codes, rules for coding agents, and deterministic generated output. **Behavior change:** commands that failed with exit code 1 now use codes 2 to 8; see "Changed".

### Added
- `--json` for `validate`, `status`, `verify`, `migrate` and `introspect`: stdout holds one JSON document (`schema_version`, `command`, `ok`, `data`, `errors`) and the human output goes to stderr. Errors carry a stable `code` and, for schema errors, `file`, `line`, `column` and `snippet`. `--json` never asks questions: a step that would need a confirmation fails with `usage_error` and a hint. See "JSON output and exit codes" in `docs/cli-reference.md`.
- Stable exit codes, the same with and without `--json`: 2 usage, 3 invalid schema, 4 blocked by the mode, 5 integrity failure, 6 database unreachable, 7 not initialized, 8 migration rejected (1 for anything else).
- `chameleon init` writes a "For coding agents" section in `CHAMELEON.md`: command order, `--json`, exit codes, what not to touch. `chameleon init --agents` adds the same rules to `AGENTS.md` (created if missing; an existing file only gets a block starting with `# chameleon agents`, once). On a project that is already initialized, `init --agents` only touches `AGENTS.md`.
- Integration tests that run the CLI with `--json` against PostgreSQL: first apply, up to date, a second version, readonly refusal, unreachable database and retry, rejected migration, introspect.

### Changed
- **Exit codes:** failures used to exit 1. They now exit 2 to 8 as listed above. A script that tests `$? -ne 0` keeps working; one that tests `$? -eq 1` does not.
- Errors are printed once, to stderr, with passwords in connection strings redacted.
- Output that depended on hash-map order is now deterministic: the column list of `SELECT` queries and includes (primary key first, then alphabetical), the schema JSON that crosses the FFI boundary, the order of type-check errors, the field reported when several required fields are missing, and the list of duplicate entities. Migration DDL already used that column order. See "Output order" in `docs/cli-reference.md`.

### Fixed
- The install script no longer fails its final check when `CHAMELEON_LIB_DIR` is not `/usr/local/lib` (or `/opt/homebrew/lib` on macOS). The files were installed correctly but the binary could not find its library, so the script reported "Installation verification failed". It now retries the check with the library directory in `LD_LIBRARY_PATH` (`DYLD_LIBRARY_PATH` on macOS) and, on success, prints the `export` line to add to the shell profile and the error you will see without it. With the default directories nothing changes.
- The install script skips `ldconfig` for a custom library directory (it does not index it, and a non-root install should not ask for `sudo`), and a failing `ldconfig` is now a warning instead of aborting the install.
- The "Add ... to your PATH" hint printed `\$PATH` with a backslash; it now prints `$PATH` so the line can be pasted into a profile.

### Known issues
- In `readonly` mode, a retry after a first `migrate --apply` that could not reach the database is refused with `mode_blocked` (exit 4), even though the version is registered and pending. Set a password and `standard` mode to retry.
- `migrate --dry-run` creates the vault, so a later `migrate --apply --set-mode standard` does not switch the mode (that flow only runs when the apply creates the vault) and says nothing about it.
- `introspect` in a directory without a vault skips the mode check and prints a warning.

## [v1.2.0] - 2026-11-09

First-run experience, a safer mode password, and the removal of the dashboard. **Breaking:** `chameleon dashboard` is gone; see "Removed".

### Added
- At the end of a successful `migrate --apply`, when the project is in `readonly` mode, the output says so, says that another apply will be refused, and lists the two commands that unlock it (`chameleon config auth set-password`, `chameleon config set mode=standard`). Before, the user found out on the next apply.
- `chameleon init` can interactively select or detect a PostgreSQL connection, create a local PostgreSQL 16 compose file, and optionally create the example schema. Equivalent flags are available for non-interactive use.
- After the first `migrate --apply`, an interactive session can configure the mode password and switch to standard mode; scripts can use `--set-mode standard` with `CHAMELEON_MODE_PASSWORD`.
- A `Makefile` at the repository root that delegates to `chameleon/Makefile` and `cargo` (`make help` lists the targets).

### Changed
- `chameleon init` never overwrites existing project files: it writes `CHAMELEON.md` instead of replacing `README.md`, preserves existing Compose files, appends an environment block only when `.env.example` has no `DATABASE_URL`, and creates the example schema only when no `.cham` file exists.
- `make tag` moved to the root (`scripts/tag-release.sh`). It now refuses to tag unless the branch is `main` and equal to `origin/main`, and the CHANGELOG and RELEASE.md already describe the version; the version can be passed as `make tag VERSION=X.Y.Z`; output messages are in English; the release commit no longer carries a `Co-authored-by` trailer.
- `chameleon init` no longer writes `features.rollback_enabled`, `features.audit_logging`, `features.backup_on_migrate` or `safety.backup_before_apply`. None of them had any behavior behind it. Files that still set one of them to `true` keep loading, and every command prints one warning per key saying it is not implemented and has no effect.
- `migrate --apply` always prints that ChameleonDB creates no backup (before, it printed it only when `backup_on_migrate` was set).
- The key of a belongs-to relation is resolved from the `via` of the has-many on the other entity that points back, or from a field named `<relation>_id`. `chameleon validate` now reports a belongs-to relation whose key cannot be resolved (or is ambiguous, or has a type different from the target's `id`) instead of leaving the error to the first query.
- **Go runtime:** `engine.NewEngineAt(projectDir)` opens the project in a given directory, so a program no longer has to run from the project root. `engine.NewEngine()` does the same through `CHAMELEON_PROJECT_DIR` and keeps using the working directory when the variable is not set.
- The errors of `NewEngine`/`NewEngineAt` name the directory that was searched. A missing vault says to run `chameleon migrate --apply` or to point to the project, and a failed integrity check says which check failed (it said only "integrity check failed").

### Removed
- **Breaking:** removed the `chameleon dashboard` and `chameleon dashboard serve` commands. The dashboard's database write endpoints lacked session authentication and a Host check; a replacement requires a separate design.

### Fixed
- The generated example schema gives UUID primary keys a default value, and generated README text now documents PostgreSQL as the supported database.
- `Include` on a belongs-to relation (`author: User`) failed with a missing-foreign-key error. It now loads the referenced rows, once each, and skips NULL keys. A filter through a belongs-to relation (`author.name`) now joins on the local key.

### Security
- The mode password is stored with Argon2id (OWASP minimum parameters, PHC format) instead of one round of salted SHA-256. Existing passwords keep working and are upgraded the first time they are verified.
- `chameleon config auth set-password` no longer replaces an existing password: changing it requires the current one (`CHAMELEON_MODE_PASSWORD` for the current, `CHAMELEON_MODE_PASSWORD_NEW` for the new one when not interactive), and the interactive prompt asks twice.
- `verify`, `migrate` and the engine start-up now fail when `mode.json` disagrees with the last mode change recorded in the integrity log, which detects an edit made outside the CLI. This is detection, not prevention: see ADR-0013 for what modes and the password do and do not protect.
- New dependency: `golang.org/x/crypto` (Argon2). Run `go mod tidy` to refresh `go.sum`.

## [v1.1.3] - 2026-11-08

### Fixed
- The install script requested `chameleon-darwin-<arch>.tar.gz`, but releases published `chameleon-macos-universal.tar.gz`, so the install failed with a 404 on macOS. It now requests the archive that the release actually publishes.
- On an unsupported platform or a missing archive, the script says which archive it looked for.

### Changed
- **Release assets:** the macOS archive is now `chameleon-macos-arm64.tar.gz`. It was named `universal`, but it was built on an Apple Silicon runner and contains arm64 binaries only. Intel Macs have no prebuilt binary; the install script says so and points to the build from source.
- Linux archives are built on Ubuntu 22.04 to lower the glibc version they require.
- The macOS binary is linked with an rpath to `/usr/local/lib`, where the install script puts `libchameleon.dylib`.
- The Windows checksum file uses the same format as the others (`<hash>  <file>`).

### Added
- Linux arm64 archive (`chameleon-linux-arm64.tar.gz`).
- The `.sha256` file of each archive is now attached to the release. The install script verifies it and aborts on a mismatch; if the release has no checksum, or no `sha256sum`/`shasum` is available, it warns and continues.
- `CHAMELEON_RELEASE_URL` overrides the download location of the install script (mirrors, testing a release before announcing it).

## [v1.1.2] - 2026-11-06

### Fixed
- Deleting a record that still has children now returns `ForeignKeyConstraintError` (with the dependent table) instead of a misleading `ForeignKeyError` that said the referenced record did not exist.
- `DELETE` filters are emitted in a deterministic order, as in `UPDATE`.
- `SafetyError` suggestions no longer mention `ForceUpdateAll` and `ForceDeleteAll`, which do not exist. They now say to use `Filter()`.
- `chameleon status` looked only for `schema.cham` in the current directory, so projects created with `init` (schemas in `schemas/`) never showed whether the schema was up to date. It now reads `schema.paths` from `.chameleon.yml` and merges the files as `migrate` does.
- `chameleon validate` and `chameleon check` with no file validate `schema.cham` if it exists and otherwise the project schemas, instead of failing on projects that use `schema.paths`.
- `CHAMELEON_DEBUG` was defined but never read. The engine now honors it (`1`, `true` or `sql`; `trace`; `explain`), and so do mutations.
- `.Debug()` on a query with `Include()` now prints the eager queries too, not only the main one. At trace level it adds the duration and row count of each.
- The SQL of a query was generated twice per execution (two passes through the core library); it is now generated once.

### Changed
- **Behavior change:** in mutations, `like` and `ilike` filters now mean "contains", as in the query builder: `Filter("name", "like", "ana")` matches `%ana%`. `%`, `_` and `\` in the value are escaped and match literally. Code that passed its own `%` pattern must drop the wildcards.
- **Behavior change:** a `nil` filter value in a mutation becomes `IS NULL` (`eq`) or `IS NOT NULL` (`neq`, `ne`). Before, it produced `= NULL`, which never matches. Any other operator with `nil` returns an error.
- Debug output redacts the values of columns whose name contains `password`, `passwd`, `secret`, `token`, `api_key`, `apikey`, `private_key`, `credential`, `hash` or `salt`, for queries and mutations (`$1 = [REDACTED]`). Other values are still printed. A parameter whose column cannot be determined is redacted too.
- Mutation debug output goes through the engine's debug context (its writer and level) instead of printing directly to stdout.
- The default `.chameleon/.gitignore` also ignores `vault/mode_auth.json`, the verifier of the mode password. The rest of `vault/` stays versioned. `config auth set-password` adds the rule to `.gitignore` files created by earlier versions. A file that was already committed stays tracked until you run `git rm --cached .chameleon/vault/mode_auth.json`.
- `chameleon version` prints one line; `--verbose` no longer shows separate CLI and core versions, because both came from the same place.
- Debug traces of the FFI layer use `CHAMELEON_DEBUG` instead of `DEBUG=1`.

### Removed
- Dead duplicate error types in `pkg/engine/mutation/errors.go` (the engine's own definitions are the ones in use).

### Added
- Integration tests for `IS NULL` filters, `like`/`ilike` as "contains" with a literal `%`, and deleting a parent that still has children.
- More unit tests for the CLI commands and the debug output. `make test` now prints a summary of the failing packages and tests.

## [v1.1.1] - 2026-11-06

### Fixed
- The error for a `uuid()` default on a non-uuid field now names `uuid()` instead of `uuid_v4()`.
- Self-referential has-many relations (for example `children: [Category] via parent_id`) are no longer reported as a circular dependency. Cycles between two or more entities are still rejected.
- `introspect` recognizes `timestamp without time zone`, the type PostgreSQL reports for the `TIMESTAMP` columns ChameleonDB itself creates. Before, those columns were introspected as `string`.
- Journal: details and `duration_ms` are read back, so `journal migrations` shows the Version and Duration columns instead of empty ones.
- Journal: error messages are no longer cut at the first space in `journal errors` and `journal last`.
- Journal: entries are written deterministically (detail keys sorted) and every value that needs it is quoted, so an entry is always one line. A value with a newline can no longer forge a second entry or change the status.
- Journal: `Log` and `logEntry` were the same code twice; `Log` now delegates.
- `journal` output truncates by characters, not bytes, so a multi-byte character is never split.

### Changed
- `validate` now rejects, before `migrate` reaches PostgreSQL:
  - a field that is both `primary` and `nullable`;
  - `vector(0)` (also inside arrays);
  - a has-many foreign key whose type differs from the parent's primary key type;
  - a has-many whose parent primary key is not named `id`, since the generated foreign key and the query layer both reference `id`.
  Schemas that failed in PostgreSQL for these reasons now fail earlier with a clearer message.
- `introspect` adds a `// WARNING` comment to every column whose PostgreSQL type has no ChameleonDB equivalent (`jsonb`, arrays, `bytea`, `time`, ...) instead of silently using `string`.
- `journal last` reads back across days when today has fewer entries than requested. `journal migrations` and `journal errors` cover all days.
- `journal errors` lists every failed operation: status `error`, `failed`, `denied` or `aborted_readonly`, or any entry with an error message.
- `journal ... --format=json` includes the entry details.

### Added
- `chameleon journal search <text>`, advertised in the help but not implemented until now: case-insensitive match over the whole log line across all days, with `--limit` (default 50, 0 for all).
- Integration test that applies `default uuid()`, literal and `now()` defaults against PostgreSQL and checks the inserted record.

### Documentation
- README: `default uuid()` needs PostgreSQL 13 or newer (`gen_random_uuid()`), or `pgcrypto` on older versions.

---

## [1.1.0-alpha] - 2026-11

### Security
- Hardened query and mutation generation. See GHSA-2r6g-424r-6xmr.

### Fixed
- **Migrations are no longer destructive.** `chameleon migrate --apply` used to emit `DROP TABLE IF EXISTS ... CASCADE` for every entity before recreating it, which deleted all data in those tables. The generated script is now create-only: one `CREATE TABLE IF NOT EXISTS` per entity, in dependency order, with no `DROP`, `TRUNCATE` or `ALTER`.

### Changed
- **Behavior change:** because the script is create-only, tables that already exist are left untouched. Schema changes to existing tables (new columns, type changes) are not applied by `migrate` yet and must be applied manually. Applying differences is planned work.
- Generated DDL is deterministic: columns are ordered primary key first, then alphabetically, and constraints are sorted, so the same schema always produces the same SQL.
- `migrate` now says that `backup_on_migrate` is not implemented instead of printing "Creating backup...".
- Hardened the mutation path: table and column names in insert, update and delete are validated against the schema and quoted. Delete filters now reject unknown fields with `UnknownFieldError` before reaching the database.
- Float filter values are bound as `numeric`, so comparisons with integer columns keep their exact value.
- Added `engine.QuoteIdent` for validating and quoting identifiers.

## [1.1.0-alpha] - 2026-11

### Added
- Enforced vault-based schema loading model for the engine.
- New `status` and `verify` commands for runtime and schema health checks.
- Improved security model documentation aligned with vault-only execution.

### Changed
- Refactored documentation structure and clarified engine security guarantees.
- Hardened schema loading paths to prevent non-vault execution.
- Hardened query generation: values are bound as parameters (`$1..$n`) instead of being written into SQL text, and identifiers are validated against the schema and quoted.
- `GeneratedSQL` gained `main_params` and `eager_params` (optional in the JSON). `ToSQL`, `Debug` and `playground-sql` show placeholder SQL and parameters separately.
- Eager loading binds parent ids as one array parameter (`= ANY($1)`).
- `like` filters escape `%`, `_` and `\` in the value and declare `ESCAPE '\'`.
- Query generation now rejects the `in` operator, `like` on non-string values and relation paths deeper than `relation.field`; these did not produce working SQL before.
- Generated identifiers are quoted (and folded to lower case, as unquoted names are in PostgreSQL), so `FROM users` is now `FROM "users"`.

### Fixed
- Corrected `pkg-config` installation logic in install scripts.
- Normalized internal library naming conventions.

---

## [0.2.6-alpha] – 2026-02

### Added
- Updated installation and uninstallation scripts supporting:
  - New shared library layout
  - `pkg-config` integration
- Improved uninstall flow with user confirmation and verbose output.

### Fixed
- Corrected `pkg-config` file installation paths on Unix systems.

---

## [0.2.5-alpha] – 2026-01

### Added
- Enhanced entity name generation with singularization logic.
- Validation tests for entity naming consistency.
- Improved introspection logging and diagnostics.
- Additional vault-mode checks during introspection.

### Fixed
- Paranoid mode validation during `introspect`.
- Connection string resolution issues in introspection workflows.

---

## [0.2.4-alpha]

### Changed
- Minor internal version upgrade and stabilization.

---

## [0.2.3-alpha]

### Added
- `status` and `verify` commands for:
  - Schema integrity
  - Vault consistency
  - Engine readiness

---

## [0.2.2-alpha]

### Added
- Mutation execution layer with:
  - Full PostgreSQL error mapping
  - Structured error propagation across FFI
- IdentityMap-based row deduplication during query execution.
- Improved eager query path handling and relation mapping.

### Changed
- Refactored engine mutation handling and error contracts.
- Migration generation now includes safe FK `DROP` statements.

### Fixed
- Cyclical import issues in mutation factory initialization.
- Improved error diagnostics for constraint violations.

---

## [0.2.1-alpha]

### Changed
- Updated README roadmap and milestone descriptions.

---

## [0.2.0-alpha]

### Added
- Administrative structure (`.chameleon/`)
- Journaling system for schema and migration state.
- Multi-file schema support.
- Updated `init` and `migrate` commands aligned with admin layout.

### Changed
- Configuration loading via `.chameleon.yml`.

---

## [0.1.5-alpha]

### Added
- Administrative structure and journaling foundation.
- Schema lifecycle management.
- Migration command enhancements.

---

## [0.1.4-alpha]

### Added
- Windows support in release pipeline.
- Cross-platform installer updates.

---

## [0.1.3-alpha]

### Changed
- Release workflow simplification and artifact stabilization.

---

## [0.1.2-alpha]

### Changed
- Improved release artifacts with SHA verification.
- Simplified CI matrix.

---

## [0.1.1-alpha]

### Added
- Database introspection infrastructure (PostgreSQL).
- `DATABASE_URL` support for cloud-native deployments.
- Structured debug and query tracing infrastructure.

---

## [0.1.0-beta]

### Added
- `check --json` CLI command for editor and tooling integration.
- Structured JSON error model across:
  - Parser
  - Core
  - FFI
  - CLI
- Rich error output with position, context, and suggestions.

---

## [0.1.0]

### Added
- SQL generator and Go Query Builder.
- PostgreSQL connector and executor.
- End-to-end integration tests with Docker.
- Schema DSL with type checking and validation.
- Migration generation from validated schemas.
- Rust ↔ Go FFI bridge.
- CLI implemented with Cobra.
- Full parser implementation using LALRPOP.
- Documentation:
  - Architecture overview
  - Query reference
  - Project philosophy

---

## [0.0.1]

### Added
- Initial schema parser, AST, and runtime foundations.
