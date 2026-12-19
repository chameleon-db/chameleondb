# CLI reference and disposition (proposal)

> **Status:** draft · **Date:** 2026-10-24
> The *Today* column describes the commands registered in `chameleon/cmd/chameleon` (descriptions come from the CLI's own help text). The *Proposed disposition* column is a proposal for discussion, not a commitment. Flags and subcommands are not listed yet.

Dispositions: **keep** (core to the vision), **rework** (keep the name, change behaviour), **freeze** (no new features until the related decision is made), **deprecate** (remove after a notice), **add** (new).

## Existing commands

| Command | Today | Proposed disposition | Notes |
|---|---|---|---|
| `init [name]` | Initialise a new project | keep | Should create the minimal structure for observe mode first |
| `check [file]` | Check a schema for errors (used by editor extensions) | keep | Stable machine-readable output is a contract; test it |
| `validate [file]` | Validate a schema | rework | Overlaps with `check`; merge or document the difference |
| `migrate` | Manage database migrations | rework | Becomes plan/apply with risk classification; destructive changes gated |
| `journal schema [version]` | Show schema version history (vault) | keep | Shows the schema digest of each version since v1.4.0 |
| `journal migrations` | Show migration history | keep | |
| `journal last [n]`, `journal errors` | Last journal entries; error entries | keep | Stays a local, editable operation log; not a compliance record |
| `introspect <database-url>` | Generate a schema from an existing database | keep | Core of observe/drift; define the supported subset first |
| `verify` | Verify vault integrity: each snapshot against its content hash; the merged schema against the current version (by schema digest) | rework | Extend to verify control level and drift; state the threat model |
| `status` | Show status | keep | |
| `config get`, `config set key=value` | Local configuration, including the integrity mode | keep | |
| `config auth set-password` | Set or rotate the admin password for mode upgrades | rework | Depends on [ADR-0006](adr/0006-levels-of-control-and-role-enforcement.md); password hashing to be reviewed |
| `query [entity]` | Interactive query execution (for testing) | freeze | Data-access scope: [ADR-0007](adr/0007-data-access-layer-scope.md) |
| `playground-sql`, `playground-sql serve` | Compile SQL from a JSON payload; minimal HTTP server for it | freeze | Developer tool. `serve` listens on `127.0.0.1:8090` by default, refuses a non-loopback address unless `--allow-non-loopback` is given, and requires a bearer token on `/compile` (`CHAMELEON_PLAYGROUND_TOKEN`, or one generated at start). No TLS |
| `uninstall` | Uninstall ChameleonDB | keep | |
| `version` | Show version | keep | |

## Candidate new commands

| Command | Purpose | Depends on |
|---|---|---|
| `digest` | Print the canonical digest of a schema (the core and the FFI compute it since v1.4.0; there is no command yet) | [ADR-0005](adr/0005-canonical-schema-digest.md) |
| `snapshot` | Store a baseline snapshot of a database (no data rows, no credentials) | introspection, canonical model |
| `drift` | Compare a reference (schema, snapshot or another database) with a live database and classify differences | introspection, canonical model, `snapshot` |
| `plan` | Produce a risk-classified change plan without applying it | diff and planning layer |
| `compat <revA> <revB>` | Compatibility verdict between two revisions | [ADR-0009](adr/0009-offline-first-and-distributed-data.md) |
| `doctor` | Check environment, versions and control level | [ADR-0006](adr/0006-levels-of-control-and-role-enforcement.md) |

## Conventions to adopt

- Machine-readable output (`--json`) for every command that reports state. Available today for `validate`, `status`, `verify`, `migrate` and `introspect`; see [JSON output and exit codes](#json-output-and-exit-codes).
- Stable exit codes, documented.
- No command prints a guarantee it did not verify.
- Commands that change a database support `--dry-run` and show the SQL.

## JSON output and exit codes

`validate`, `status`, `verify`, `migrate` and `introspect` accept `--json`. With it, **stdout holds exactly one JSON document** and nothing else; the human output (progress, warnings) goes to stderr. Any other command with `--json` fails with `usage_error`. `--json` also implies `--no-input`: nothing is ever asked, and a step that would need a confirmation fails with `usage_error` and a hint (for example `introspect` over an existing schema needs `--force`).

### Envelope

```json
{
  "schema_version": 1,
  "command": "chameleon validate",
  "ok": false,
  "data": { "source": "bad.cham", "valid": false },
  "errors": [
    {
      "code": "schema_invalid",
      "message": "Unexpected token: ...",
      "hint": "Entity definitions must have an opening brace.",
      "file": "bad.cham",
      "line": 1,
      "column": 8,
      "snippet": "  1 │ entity {\n    │        ^"
    }
  ]
}
```

- `schema_version` changes only when a field is removed, changes type, or changes meaning. A field's meaning is the question it answers (for example `matches_current`: "is the merged schema the current version?"); a better way of computing the same answer is not a change of meaning, and is listed in the CHANGELOG with a field that says how the answer was computed (such as `compared_by`) and, when useful, a new field that keeps the old computation. New fields can be added without a bump, so parse leniently.
- `ok` is `true` exactly when `errors` is empty. `data` is always an object and `errors` always an array, never `null`.
- `data` may be filled on failure too (for example `verify` lists the versions it checked).
- `errors[].code` is one of the codes below. `hint`, `file`, `line`, `column` and `snippet` appear only when known.
- Passwords in connection strings (`scheme://user:password@host`, `password=...`) are redacted in every output, with or without `--json`.

### Exit codes

The exit code is the same with and without `--json`.

| Exit | `errors[].code` | Meaning |
|---|---|---|
| 0 | | Success |
| 1 | `internal_error` | Unexpected failure with no more specific class |
| 2 | `usage_error` | Wrong flag, argument or command; also a prompt that `--json` cannot answer |
| 3 | `schema_invalid` | The schema does not parse or type-check |
| 4 | `mode_blocked` | The operation is refused by the paranoid mode |
| 5 | `integrity_failed` | Vault integrity check failed, or `mode.json` was edited outside the CLI |
| 6 | `connection_failed` | The database could not be reached |
| 7 | `not_initialized` | Not a ChameleonDB project (no configuration or no vault) |
| 8 | `apply_failed` | The database rejected the migration |

`status` is the diagnostic command: it exits 0 and reports a failed integrity check in `data.vault.integrity`. Use `verify` when you need a non-zero exit.

### `data` per command

| Command | `data` |
|---|---|
| `validate` | `valid` (bool), `source` (file or `project schemas`) |
| `status` | `schema` (`state`, `current_version`, `hash`, `schema_digest`, `compared_by`, `last_modified`, `error`), `vault` (`initialized`, `versions`, `integrity`, `issues`, `mode`, `error`) |
| `verify` | `valid`, `versions[]` (`version`, `ok`, `issue`, `schema_digest`, optional `older_format`), `issues[]`, `schema_file` (`exists`, `matches_current`, `compared_by`, `content_matches_current`) |
| `migrate` | `mode` (`check`, `dry_run`, `apply`), `up_to_date`, `changed`, `pending_unapplied`, `summary`, `sql` (the plan), `differences` (optional string array), `applied`, `version`, `hash`, `schema_digest`, `duration_ms` |
| `introspect` | `foreign_keys`, `unsupported` (v1.5), `output`, `tables`, `duration_ms`, `warnings`, `unmapped` (since v1.4.0; each item has `table`, `column`, `sql_type`, `dsl_type`, `kind`, `message`; see [types.md](types.md#introspection)) |

Without a database you can already use `validate`, `migrate --dry-run`, `status` and `verify`.

`hash` is the SHA-256 of a version's stored snapshot (its bytes). `schema_digest` (since v1.4.0) is the full canonical digest, `chm2:sha256:<64 hex>` on the v1.5 development branch; `compared_by` is `schema_digest` or `hash` (see [Schema identity](#schema-identity)). Since v1.4.0 `status.schema.state`, `migrate`'s `up_to_date`/`changed` and `verify`'s `schema_file.matches_current` compare schema identity by digest: a schema that differs from the current version only in comments, formatting or declaration order is up to date and matches. The field names and `schema_version` are unchanged (the questions they answer are the same). For the byte comparison these fields made before, `verify` has `schema_file.content_matches_current`.

## Schema identity

Upgrading from v1.4? Follow the [migration guide](migration/v1.5.md)
([Español](migration/v1.5.es.md)) before deploying the new runtime.
`up_to_date` compares the declaration with the recorded version and apply
state. It can be true while an old physical name remains in PostgreSQL.

Each vault version records two values ([ADR-0005](adr/0005-canonical-schema-digest.md)):

- **Schema digest** (`schema_digest`): the canonical digest of the schema, computed by the Rust core. Schemas that differ only in comments, formatting, declaration order or line endings share it; any change of meaning (a column, a type, a default, a key, an entity or relation name) changes it. It decides whether the project schema is a new version. People see its first 12 hex digits without the format and algorithm prefix (`Digest: 3fa9c2e01b7d`); `--json` has the full string.
- **Content hash** (`hash`): the SHA-256 of the stored snapshot's bytes. `verify` checks every snapshot against it to report a snapshot changed after registration.

A digest identifies content. It is not a signature: whoever can rewrite a schema and the vault files can also recompute both values.

Renaming a relation (`posts` → `articles`) changes the digest and creates a new version, although the database does not change, because code that uses the relation by name must change too.

**Vaults with chm1 digests.** On the v1.5 development branch, `verify` identifies older entries and includes `data.versions[].older_format` (boolean) only when true, alongside the recorded digest. This additive field keeps `schema_version` at 1. Comparisons use a digest computed in memory from the verified snapshot. On the first eligible `migrate --apply`, the vault records the new digest or the reason it could not compute one. The previous digest goes into the integrity log. Snapshot bytes and content hashes stay unchanged.

**Vaults written before v1.4.0** have no digests. `migrate --apply` records them, once, before it compares the schema: for each version whose snapshot passes its content hash it adds `schema_digest`, or `schema_digest_error` with the reason when the snapshot no longer parses with this version (for example a string default with an escape that is now rejected); `hash` is kept. Each recorded value is written to `.chameleon/vault/integrity.log` as a `[DIGEST]` line with the version's hash. A version whose snapshot fails its content hash is not touched (and `migrate` stops at the integrity check anyway). Previews (`migrate`, `--check`, `--dry-run`), `status` and `verify` compute missing digests in memory and write nothing. When either side of a comparison has no digest, it falls back to the content hash.

## Database connection and TLS

`DATABASE_URL` (or `database.connection_string` in `.chameleon.yml`) is a PostgreSQL URL. TLS is chosen with the standard `sslmode` parameter, and the other `ssl*` parameters go in the same URL:

```
postgresql://user:password@db.example.com:5432/app?sslmode=verify-full&sslrootcert=/etc/ssl/db-ca.pem
```

| `sslmode` | What it does |
|---|---|
| `disable` | Plain text. |
| `prefer` (default when `sslmode` is absent) | TLS if the server offers it, without verifying the certificate; plain text otherwise. |
| `require` | TLS is mandatory; the certificate is not verified. |
| `verify-ca` | TLS, and the certificate must be signed by the CA in `sslrootcert`. |
| `verify-full` | Like `verify-ca`, and the certificate must match the host name. |

The default does not protect against someone who can intercept the connection. For a database reached over a network you do not control, use `verify-full` with `sslrootcert`. Local development against a container can keep `sslmode=disable` (`chameleon init --compose` writes it).

Before the release that follows v1.3.3-alpha, the Go connector used by the data-access layer ignored the URL's `sslmode` and always used `disable`; the CLI honored it.

## Paranoid mode and the first apply

A new project starts in `readonly` mode. `readonly` locks the schema **after the first successful `migrate --apply`**: from then on, `migrate` (check or apply) is refused with `mode_blocked` until the mode is raised (`chameleon config auth set-password`, then `chameleon config set mode=standard`).

- `migrate` without `--apply` (the default, `--check`, `--dry-run`) is a preview: it prints the plan and leaves the project as it was, except for the journal. It does not create the Schema Vault; the first `migrate --apply` does. Until then `status` reports no vault and `verify` exits 7 (`not_initialized`), and `introspect` is not blocked.
- Until a version has been applied, `migrate` behaves as a first apply, also after a first apply that failed because the database was unreachable (`connection_failed`) or rejected the SQL (`apply_failed`). The retry applies the pending version.
- `--set-mode standard` (with the password in `CHAMELEON_MODE_PASSWORD`) and the password offer in a terminal run on that first successful apply. Elsewhere `--set-mode` changes nothing and prints a warning.
- "Applied" is read from the vault (`.chameleon/vault/integrity.log`, versioned) and from the local state (`.chameleon/state`, not versioned). A fresh clone of a project that was applied elsewhere is therefore locked too. These are plain files: someone who edits the log can change the answer, and the practical control is the review of `vault/` changes in a pull request ([ADR-0013](adr/0013-mode-and-password-threat-model.md)).

## Output order

For a fixed schema, the generator orders output deterministically.

- Generated column lists put a field-level primary key first, then sort by logical name. Explicit SELECT projections keep their requested order. A composite key retains its declared order in the constraint.
- Migration order follows foreign key dependencies. Among tables ready to create, the physical name breaks ties. Self-references stay inside `CREATE TABLE`. Only keys that close a cycle between distinct tables are added after creation.
- The canonical model sorts foreign keys and unique constraints by their ordered column lists.

The tests in `chameleon-core/tests/determinism.rs` parse a schema 100 times and compare the output.

## Types

The DSL types, their contracts, their PostgreSQL mapping, the allowed defaults and what `introspect` suggests for each PostgreSQL type are in [types.md](types.md).

## Table names

On the v1.5 development branch, `chameleon init` writes `naming plural;` in the example by default. In the interactive connection menu, accepting the example and indicating Spanish names lets you choose `naming exact;`. Put one declaration before the first entity in the combined schema. Omitting it selects the English plural rule.

`naming exact;` converts entity names to snake_case without pluralizing them. For instance, `HTTPServer` becomes `http_server`. An explicit `@table` or `@column` preserves spelling and case. Implicit column names preserve field spelling too. Physical names must be nonempty, at most 63 UTF-8 bytes, and contain neither NUL nor a double quote.

On the v1.5 branch, `migrate`, the Go runtime and `playground-sql` use the same physical names. Use logical names when specifying entities, fields, relations and keys. For example, `displayName` mapped to `@column("displayname")` is returned under `displayName`.

The default table naming rule in `chameleon-core/src/sql/naming.rs` has two steps.

1. **snake_case.** The name is split into words, lower-cased and joined with `_`. A run of capitals is an acronym; when a capital and a lower-case letter follow it, the split goes before that last capital. Digits stay with the word before them.
2. **Plural of the last word**, in this order: a word in the irregular-plural dictionary (`IRREGULAR_PLURALS` in the same file) takes its listed plural; a word ending in a consonant followed by `y` ends in `ies`; a word ending in `s` is kept. Endings `x`, `z`, `ch` and `sh` take `es`. All other words take `s`.

| Entity | Table |
|---|---|
| `User` | `users` |
| `OrderItem` | `order_items` |
| `Person`, `SalesPerson` | `people`, `sales_people` |
| `Category`, `Key` | `categories`, `keys` |
| `Address`, `Status`, `Box` | `addresses`, `statuses`, `boxes` (dictionary) |
| `News`, `Campus` | `news`, `campus` (end in `s`, not in the dictionary) |
| `HTTPServer`, `UUIDKey`, `UserID` | `http_servers`, `uuid_keys`, `user_ids` |
| `Wish`, `Watch`, `Prefix` | `wishes`, `watches`, `prefixes` |
| `Quiz`, `Buzz` | `quizzes`, `buzzes` (dictionary) |
| `Http2Server` | `http2_servers` |

`validate` and `migrate` reject a schema in which two entities map to the same table (`User` and `USER`, or `Bus` and `Buses`), two fields of an entity map to the same physical column (for example, `email` and `Email` with `@column("email")` on the latter), or a table or column name is longer than 63 bytes, which PostgreSQL would truncate.

## PostgreSQL introspection on the v1.5 development branch

`chameleon introspect` reads public tables in a read-only PostgreSQL catalog
snapshot. Tested on PostgreSQL 16. It reads column order and nullability,
supported types and defaults, ordered primary and unique constraints, and
foreign keys with their referenced columns and actions. A composite unique
constraint stays one key. The command does not recover logical names.

The generated file uses `naming exact;`. Table names become PascalCase
(`order_items` becomes `OrderItems`). An `@table` override preserves spelling
when exact naming would change it. Valid field identifiers stay unchanged.
Other columns get an ASCII alias and `@column`. Collisions get numbered
suffixes. A physical name containing a double quote fails generation.
Each supported foreign key generates a belongs-to relation. A single column
like `author_id` suggests `author` if available. Otherwise the name combines
the referenced table, `_by_` and the key columns. No inverse collection is
inferred. PostgreSQL cannot distinguish omitted actions from explicit
`NO ACTION`. Both appear as null in JSON and are omitted in the file.

The version 1 JSON envelope adds two arrays to `data`.
- `foreign_keys` contains `table`, `columns`, `referenced_table`,
  `referenced_columns`, `on_delete` and `on_update` for each supported key.
- `unsupported` lists `construct`, `detail` and `path` in path and construct
  order. It covers checks, exclusion constraints, partial indexes, deferrable
  foreign keys, `MATCH FULL` and column lists on `SET NULL` or `SET DEFAULT`.
  These objects are omitted from the generated constraints.

Introspection emits `keyless;` for a table without a primary key. For example,
`entity Reading { value: int nullable, keyless; }` creates a table without
a primary key. Declare exactly one primary key or explicitly use `keyless;`.
Unique constraints are still allowed on a keyless entity.
Type suggestions and unrepresentable defaults can also require manual edits.
`data.unsupported` also reports `unsupported_type` and `unsupported_default`
at `table.column`. The first means the observed type has no canonical mapping.
The second covers unrecognized defaults, identities and generated columns.
Both can occur at one path. Details omit the default expression. The file
can contain a type suggestion for review even when storage cannot represent
the type. See [Introspection](types.md#introspection) for the mapping.
An empty `primary_key` in the supported projection alone does not establish
that a table has no key. When a type is unsupported, the projection omits
that column and any primary, unique or foreign key that depends on it, even
on the referenced side. The `foreign_keys` JSON array follows that projection.
The `.cham` generator uses the original catalog. For `id varchar(12) PRIMARY KEY`
it keeps `id: string primary,` with a length warning and retains the dependent
keys. It does not emit `keyless;` in this case. For `serial` it preserves the
integer key and reports the sequence default as `unsupported_default`.

### PostgreSQL object coverage

The following behavior is exercised by `TestIntrospectObjectScope` on
PostgreSQL 16. No finding is emitted for a skipped object or attribute
unless indicated below.

| Object or feature | What introspection reads or skips |
|---|---|
| Partitioned root (`PARTITION BY`) | Keeps the supported columns and keys. Reports `partitioned_table` once at the physical table name. The generated entity omits the partition strategy, partition key and bounds. |
| Individual partitions | Skips the tables entirely, including subpartitioned children and their local objects. |
| Traditional inheritance (`INHERITS`) | Reads parent and child as separate tables, including inherited columns on the child. Skips the inheritance link. |
| `UNLOGGED` | Reads the table and skips its persistence setting. |
| Temporary tables | Skips them even in the creating session. Only the `public` schema is scanned. |
| Row-level security | Skips enablement, enforcement flags and policies. |
| Triggers | Skips trigger definitions and functions. |
| Secondary non-unique indexes | Skips ordinary indexes. A partial index is reported as `partial_index`. |
| Views | Skips them entirely. |
| Sequences | Skips sequence objects, ownership and settings. A column default using `nextval` is reported as `unsupported_default`. |
| Enum types | Skips type definitions and labels. A column using an enum is reported as `unsupported_type` and receives a `string` placeholder for review. |

For a partitioned root named `Event Log`, `introspect --json` includes the
following entry in `data.unsupported` even if the root has no partitions.

```json
{"construct":"partitioned_table","path":"Event Log","detail":"Partitioning is not represented in the generated schema"}
```

Using the generated schema in an empty database creates an ordinary table.
Review the original partition definition before applying that schema.

## Ordered keys and relations on the v1.5 development branch

This example creates a composite foreign key to a unique pair in a different order from the primary key.

```cham
naming exact;

@table("Order") entity Parent {
    z: int @column("Zed"),
    a: int,
    primary (z, a);
    unique (a, z);
}

entity HTTPServer {
    id: int primary,
    x: int,
    y: int @column("Código"),
    owner: Parent via (y, x) references (a, z) on delete cascade on update restrict,
}
```

Use field modifiers for single-column keys. An entity-level key lists at least two fields in order. A field-level primary key cannot coexist with an entity-level primary key. In this example, `y` references `a` and `x` references `z`. Omitting `references` selects the primary key. Explicit targets must match a primary or unique key in order, with matching types in each position.

A matching has-many declaration on the parent and belongs-to declaration on the child yield one foreign key. Actions may be `cascade`, `restrict`, `set null`, `set default` or `no action`. For `set null`, every local field must be nullable. For `set default`, each non-nullable field must declare a default. An explicit `no action` differs from omission in the declared digest.

Validation accepts self-references and cycles. With immediate, non-nullable foreign keys in both directions, inserting the first pair of rows can fail even when the schema is valid.

## Row identity on the v1.5 development branch

Use a scalar for a single primary field, even when it has a name other than `id`. For `primary (tenant, code);`, supply both logical fields. The order of entries in a Go map does not matter.

```go
key := engine.Key{"tenant": 7, "code": "A"}
row, err := db.Get(ctx, "Parent", key)
```

- Use `db.Query("Parent").FilterKey(key).Include("entries").Execute(ctx)` to load related rows. A relation follows its declared column pairs, which may reference a different unique key. The executor binds one value per placeholder. Selecting fewer fields keeps the extra fields used for matching out of the returned projection.
- Use `db.Update("Parent", key).Set("label", "new").Execute(ctx)` or `db.Delete("Parent", key).Execute(ctx)`. An equality filter on part of a composite primary key is rejected for writes. Ordinary filters on other fields can still affect multiple rows.
- `InsertResult.ID` contains the scalar or an `engine.Key` for a composite primary key. An existing table without a primary key can be queried using the runtime schema loader. It has no row identity for `Get`, `FilterKey` or keyed writes. Declare this explicitly with `keyless;`.
- In `playground-sql`, provide `query.key` or `mutation.key` (update or delete). A composite key is a JSON object such as `{"tenant":7,"code":"A"}`. Put insert values in `mutation.set`. The preview shows a single parent array parameter for a single primary field or a sample tuple for a composite parent. The runtime expands batches from the actual parent rows.

## Create-only migrations on the v1.5 development branch

Review `chameleon migrate --dry-run` before upgrading from v1.4. Migrations leave existing tables unchanged.

- v1.5 quotes identifiers and preserves their case. PostgreSQL folded an unquoted v1.4 column like `displayName` to `displayname`. A query for `"displayName"` now fails on that table. Lowercase snake_case columns are unaffected. Rename the column or map the field with `@column("displayname")`.
- The new plurals for endings `x`, `z`, `ch`, `sh` and the dictionary entries `Quiz` and `Buzz` can change table names. When the name changes, `migrate` creates a new empty table next to the old one. Your data stays in the old table. Rename it first or keep its name with `@table`.

With `--json` (schema version 1), `data.sql` is a single string when a plan is generated. It contains either an ordered list of standalone `CREATE TABLE IF NOT EXISTS` statements or one PostgreSQL `DO` block. Run the statements in order and keep any block intact. There is no `data.statements` array. The optional `data.differences` array contains the message text of PostgreSQL notices with code `CH001` during apply. It is omitted on dry runs and when there are no such notices.

Without deferred constraints, the generator emits one plain `CREATE TABLE IF NOT EXISTS` statement per table, with inline foreign keys. Referenced tables come first. Self-references are inline even if the same table participates in a cycle. Only edges that close a cycle between two or more tables require a `DO` block. The block records which tables existed before creation and adds deferred constraints afterward. It runs `ALTER TABLE ... ADD CONSTRAINT` only for a table created by that block and only when the named constraint is absent.

A resolved belongs-to relation contributes a constraint even without a
has-many declaration. Matching inverse declarations produce one key.
The block postpones creation of the constraint. It does not defer row checks
until commit. A cycle with mandatory references can prevent the first insert.
See [an example with a nullable parent](../examples/relational.cham).

A missing inline key, including a self-reference, produces no `CH001` notice. When a pre-existing table lacks a deferred constraint, the block leaves it unchanged and emits `CH001`. During execution, the CLI prints the difference and includes it in `data.differences` with `--json`. For example, `table "beta" exists without constraint "beta_alpha_id_fkey"; not altered`. The check matches the constraint name on the owning table. An equivalent constraint under a different name is reported as missing. It does not compare definitions or inspect a live catalog on a dry run. If the vault already records the current schema as applied, the CLI can return without executing the script.
