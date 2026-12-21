# ChameleonDB releases

**Current release: [v1.5.1-alpha](https://github.com/chameleon-db/chameleondb/releases/tag/v1.5.1-alpha)** (2026-12-21)

This page is the overview of the current release: what it contains, what works, what does not, how to install it and what we are working on. The complete, version-by-version list of changes is the [CHANGELOG](CHANGELOG.md).

## At a glance

| | |
|---|---|
| **Stage** | Alpha. Syntax, APIs and behavior can still change. Do not use it with untrusted input or production data yet. |
| **Database** | PostgreSQL only (integration tests run on 16; `default uuid()` needs 13 or newer, or `pgcrypto`) |
| **Platforms** | Linux x86-64 and arm64, macOS Apple Silicon (arm64), Windows x86-64. No prebuilt binary for Intel Macs. |
| **Components** | Rust core (parser, type checker, SQL and migration generation), Go runtime and CLI |
| **License** | Apache 2.0 ([NOTICE](NOTICE)); name and logo under the [trademark policy](TRADEMARKS.md) |
| **Contributing** | Under a [CLA](CLA.md), see [CONTRIBUTING.md](CONTRIBUTING.md); open-core boundary in [ADR-0014](docs/adr/0014-open-core-boundary.md) |
| **Security** | Report vulnerabilities privately, see [SECURITY.md](SECURITY.md) |
| **Documentation** | [docs.chameleondb.dev](https://docs.chameleondb.dev) |

## In this release: v1.5.1-alpha

A small follow-up to v1.5.0-alpha. No schema, vault or generated-SQL changes for existing projects; no migration is needed. See the [release notes](docs/releases/v1.5.1-alpha.md).

- **A better first run.** `chameleon init` now writes an example schema that declares its relations, so the first `migrate --dry-run` shows the foreign keys and the order of the tables.
- **A missing `DATABASE_URL` is reported as such.** `migrate --apply` without a connection string stops with `no database connection string` and a hint, before it records a version or a failed migration.
- **Clearer messages.** A retried version says it was already registered, and a foreign key declared with different actions on both sides says which action differs.

## Previous release: v1.5.0-alpha

**That release is breaking for projects that already applied a schema. Read the [upgrade guide](docs/migration/v1.5.md) ([Español](docs/migration/v1.5.es.md)) and the [release notes](docs/releases/v1.5.0-alpha.md) before upgrading.** A project with no applied schema can start fresh with `chameleon init`.

- **Storage names.** `naming plural;` or `naming exact;`, plus `@table` and `@column`. PostgreSQL identifiers are always quoted and keep their case, so a v1.4 field `displayName` stored as `displayname` is no longer found without `@column("displayname")`. The plural rule changed for endings x, z, ch and sh (`Quiz` becomes `quizzes`): a new name creates an empty table beside the old one.
- **Relations are constraints.** A belongs-to creates its foreign key on a new table without the inverse. Composite primary, unique and foreign keys, alternate unique targets, `on delete` and `on update`, and `keyless;` for a table without a key. Self-references stay inline in `CREATE TABLE`; only cycles between two or more tables use one guarded `DO` block.
- **Row identity.** The Go runtime identifies a row by its primary-key tuple (`engine.Key`), not by a column named `id`.
- **Schema identity.** The declared digest is `chm2:sha256:...`. `verify` marks recorded `chm1` entries with `older_format`; the first eligible `migrate --apply` records the new digest.
- **Introspection** reads the PostgreSQL 16 catalog, returns foreign keys and composite keys, generates `naming exact;` schemas and reports what it cannot represent (`data.foreign_keys`, `data.unsupported`).
- **Go 1.26.12 or newer** is needed to build from source or to use the Go library (was 1.26.11).

Details are in the [CHANGELOG](CHANGELOG.md).

## Earlier: v1.4.1-alpha

A maintenance release. No schema, vault or SQL changes; no migration is needed. Upgrade to get binaries built with a patched Go toolchain and updated dependencies.

- **Go 1.26.11 or newer** is needed to build from source or to use the Go library (was 1.25.6). Release binaries are built with Go 1.26.11. `pgx` is v5.9.2 and `golang.org/x/text` is v0.41.0.
- **`playground-sql serve`** listens on `127.0.0.1:8090` by default, refuses other addresses unless `--allow-non-loopback` is given, and requires a bearer token (`CHAMELEON_PLAYGROUND_TOKEN`, or one printed at start). Scripts that called it without a token must send one.
- The FFI turns more invalid input (NULL, bad UTF-8, malformed JSON) and internal panics into errors.
- CI checks every pull request with `clippy`, `gofmt` and `go vet`, and reports `cargo audit` and `govulncheck`; `make sanity` runs the same checks locally.

Details are in the [CHANGELOG](CHANGELOG.md).

## Earlier: v1.4.0-alpha

**This release is breaking for projects that already applied a schema. Read the migration notes in the [CHANGELOG](CHANGELOG.md) before upgrading.**

- **Table names** follow one rule, implemented once in the core and used by migrations, queries, mutations and `introspect`. Before, a mutation could target a table that the migration had not created. Some names change (`Person` → `people`, `Category` → `categories`, `Address` → `addresses`, `UUIDKey` → `uuid_keys`). Tables created earlier keep their names; rename them by hand or the new names will be created next to them.
- **Types are contracts** ([ADR-0016](docs/adr/0016-semantic-dsl-types.md), [docs/types.md](docs/types.md)). `int` is 64-bit (`BIGINT`), `timestamp` is an instant (`TIMESTAMPTZ`), and `date` and `json` are new. New tables get the new columns; **existing tables are not altered**, and the CHANGELOG has the `ALTER TABLE` statements.
- **Schema identity.** The vault identifies a version by a canonical digest (`chm1:sha256:...`) instead of the hash of the file, so comments, formatting and declaration order no longer create a new version. The first `migrate --apply` adds digests to the versions registered before; commit the changed `manifest.json` and `integrity.log`.
- **String defaults** decode `\"`, `\\`, `\n`, `\r` and `\t`; any other backslash sequence is an error.
- `migrate` without `--apply` (including `--dry-run`) writes nothing: it no longer creates the vault. `status` and `verify` report "no vault" until the first apply.
- The Go connector honors `sslmode` and the other connection-string parameters, and the default is now `prefer`.
- Fixes: out-of-range integer literals no longer crash the parser, parse errors report the right position, and the FFI turns internal panics into errors.

## Earlier: v1.3.3-alpha

A fix for editor integrations: `chameleon check --json` works again with its own editor format. No migration was needed. Details are in the [CHANGELOG](CHANGELOG.md).

## Earlier: v1.3.2-alpha

Licensing and contribution terms. The release archives contain `LICENSE`, `NOTICE` and `THIRD_PARTY_LICENSES` (the licenses of the Go and Rust dependencies compiled into the binaries), and a dependency with a license outside a permissive allowlist fails the release and the pull request checks. Contributions are accepted under a [CLA](CLA.md); [ADR-0014](docs/adr/0014-open-core-boundary.md) records the open-core boundary, and the name and logo are covered by the [trademark policy](TRADEMARKS.md). Details are in the [CHANGELOG](CHANGELOG.md).

## Earlier: v1.3.1-alpha

A failed first `migrate --apply` (database unreachable, or migration rejected) can be retried in `readonly` mode, and `--set-mode standard` works after a dry run; `readonly` locks the schema after the first successful apply. CI applies every example schema on PostgreSQL 16. Details are in the [CHANGELOG](CHANGELOG.md) and in [Paranoid mode and the first apply](docs/cli-reference.md#paranoid-mode-and-the-first-apply).

## Earlier: v1.3.0-alpha

`--json` output and stable exit codes (2 to 8 instead of 1) for `validate`, `status`, `verify`, `migrate` and `introspect`, rules for coding agents in `CHAMELEON.md` and `init --agents`, deterministic generated output, and an install script fix for custom library directories. Details are in the [CHANGELOG](CHANGELOG.md) and the [JSON output and exit codes](docs/cli-reference.md#json-output-and-exit-codes) reference.

## What works today

| Area | State | Notes |
|---|---|---|
| Schema language (`.cham`) | Working | Entities, fields, relations, defaults (`uuid()`, `now()`, literals), `unique`, `nullable`, `date`, `json`, `vector(N)` (needs the pgvector extension, see below), arrays. Types are contracts, see [docs/types.md](docs/types.md) |
| Type checker (`validate`, `check`) | Working | Rejects invalid primary keys, `vector(0)` and mismatched relation keys; accepts self-references and cycles |
| Migrations (`migrate`) | Partial | Create-only: `CREATE TABLE IF NOT EXISTS` in foreign-key order, with quoted names. Existing tables are left as they are. |
| Schema Vault | Working | Versions identified by a canonical schema digest, with the SHA-256 of each stored snapshot and the parent version, stored locally. Detects edits made outside the tool. |
| Integrity modes | Working | `readonly`, `standard`, `privileged`, `emergency`. They guard against accidental changes through the CLI; they are not access control and do not set database permissions. The password is stored with Argon2id. |
| JSON output and exit codes | Working | `--json` on `validate`, `status`, `verify`, `migrate`, `introspect`; stable exit codes. `check --json` has its own editor format. Other commands do not support `--json` yet. |
| Journal | Working | Operation log with `journal last`, `migrations`, `errors`, `schema` and `search` |
| Introspection | Working | Generates a schema from PostgreSQL 16 with foreign keys and composite keys, and reports what it cannot represent |
| Go data-access layer | Working, frozen | Query and mutation builders with eager loading, write guards (no update or delete without a filter) and typed constraint errors. Scope under review ([ADR-0007](docs/adr/0007-data-access-layer-scope.md)). |
| Annotations (`@cache`, `@olap`, `@vector`, `@ml`) | Parsed only | They have no effect today |
| Other databases | Not available | Only PostgreSQL |

### What the guarantees mean

- The vault detects changes made to its files outside the tool, including an edit of `mode.json`. It does not stop someone who can edit the files and the integrity log together.
- Integrity modes do not replace database permissions. A user with direct access to the database is not restricted by them.
- The schema digest identifies content (the canonical form of the schema, [ADR-0005](docs/adr/0005-canonical-schema-digest.md)). It is not a signature: anyone who can rewrite a snapshot can also recompute its digest and hash.
- The digest is computed from the schema files only. Comparing a live database with a schema is not available yet (planned for H1a).

## Known limitations

- **No schema diff.** `migrate` creates missing tables only. Changes to existing tables (new columns, type changes) must be applied by hand.
- **No rollback and no backups.** The old `rollback_enabled`, `audit_logging`, `backup_on_migrate` and `backup_before_apply` settings are not implemented: `init` no longer writes them and a file that sets them gets a warning. `migrate --apply` says that no backup is created.
- **No transactions** in the data-access layer; each mutation is its own statement.
- **Existing tables keep their old columns.** `migrate` never alters a table, so a table created before v1.4.0 keeps `INTEGER` and `TIMESTAMP` columns while the schema says `int` and `timestamp`. ChameleonDB does not report this difference yet; the CHANGELOG has the `ALTER TABLE` statements.
- **Types:** no sizes or precision (`string(n)`, `decimal(p,s)`), no zone-less timestamp, no `time` or `bytes` yet (phase 2 of ADR-0016). `date` and `json` take no default.
- **Names that change create new tables.** `migrate` never renames a table or a column. Keep an old name with `@table` and `@column`, or rename it yourself. A preview can say `up_to_date` while the physical names would change: it compares the schema with the recorded version, not with the database.
- **Filters:** the `in` operator and `OR` are not supported, and filters on `timestamp`, `date` and `json` columns pass the value as text. A mutation or query that writes or reads those columns converts `time.Time` and JSON values; a filter does not yet. A filter can follow one relation (`posts.published`); two or more fail with `UnsupportedPath`.
- **`updated_at`:** ChameleonDB does not maintain it. Set it in your code when you update a row.
- **Intel Macs and Windows on ARM** have no prebuilt binary. Build from source.
- **Install script:** it does not install on Windows (download the archive by hand). It verifies the SHA-256 checksum of the archive, but the checksum comes from the same release page as the archive, so it detects corrupted downloads, not a compromised release. Release signing is not available yet.
- **`vector(N)`** needs the pgvector extension. ChameleonDB does not install it, and on a database without it `migrate --apply` fails with `type "vector" does not exist` (exit 8). Run `CREATE EXTENSION vector` first if you use the type.
- **Parser messages** can show internal token numbers (`Token(20, "entity")`), and an unclosed block can get the hint "Did you mean 'entity'?".
- **`introspect` without a vault** skips the mode check (it prints a warning). Inside a project in `readonly` mode it is blocked.
- **Developer server** (`playground-sql serve`) is for local use. It listens on loopback and needs a token, but it has no TLS: do not expose it to a network unless it is behind a TLS-terminating reverse proxy.

## What we are working on

Work is organised by horizon, not by date. The board and the issues are the source of truth: [project board](https://github.com/orgs/chameleon-db/projects/1) and [issues](https://github.com/chameleon-db/chameleondb/issues). What follows is direction, not a commitment.

| Horizon | Goal | Examples |
|---|---|---|
| **H1a, observe and drift** | Point the tool at a PostgreSQL database with read-only access and see how it differs from a reference | Specification of the supported PostgreSQL subset, more declarable column types, baseline snapshots, `drift` command with text and JSON reports |
| **H1b, controlled change** | Review each change with its risk before it is applied | Risk-classified change plans, gates for destructive changes, verification of the control level |
| **Later** | Beyond PostgreSQL and a single team | Additional backends, offline-first compatibility between schema revisions |

See the [product definition](docs/product-definition.md) for scope and the [architecture overview](docs/architecture/overview.md) for how today's code relates to the target.

## Install

### Linux and macOS

```bash
curl -sSL https://chameleondb.dev/install | sh
```

Supported: Linux x86-64 and arm64, macOS on Apple Silicon. The script installs `chameleon`, the shared library, the C header and a `pkg-config` file, and verifies the SHA-256 checksum of the archive. It asks before reinstalling. Set `CHAMELEON_INSTALL_DIR`, `CHAMELEON_LIB_DIR`, `CHAMELEON_INCLUDE_DIR` or `CHAMELEON_PKGCONFIG_DIR` to change the destinations. With a custom `CHAMELEON_LIB_DIR`, the script prints the `LD_LIBRARY_PATH` (Linux) or `DYLD_LIBRARY_PATH` (macOS) line to add to your shell profile.

On Intel Macs, build from source (below).

### Windows

Download the archive from [chameleondb.dev/windows](https://www.chameleondb.dev/windows) or from the release page (`chameleon-windows-amd64.tar.gz`). These two files must stay together:

- `chameleon.exe`
- `chameleon.dll`

The archive also contains the C header, a `pkg-config` file and the license files (`LICENSE`, `NOTICE`, `THIRD_PARTY_LICENSES`).

Put them in a folder (for example `c:\chameleon\`), add that folder to `Path` (System Settings, Environment Variables), then open a new terminal.

### From source

```bash
git clone https://github.com/chameleon-db/chameleondb.git
cd chameleondb
make build            # builds the Rust core first, then chameleon/bin/chameleon
```

You need Go 1.26.12 or newer, a stable Rust toolchain, a C compiler and `make`.

### Verify

```bash
chameleon version
# ChameleonDB v1.5.1-alpha
```

## Try it

```bash
mkdir test-chameleondb && cd test-chameleondb
chameleon init                        # asks how to connect; CHAMELEON.md explains the layout
chameleon validate                    # add --json for scripts and agents
chameleon migrate --dry-run           # preview the SQL
chameleon migrate --apply             # then offers a password and standard mode
chameleon status
chameleon journal schema
```

If the first `migrate --apply` fails (database down, for example), fix the cause and run it again. If you decline the password, the project stays in `readonly` and the next `migrate --apply` is refused until you run `chameleon config auth set-password` and `chameleon config set mode=standard`.

Use a test database. See the [documentation](https://docs.chameleondb.dev) for the schema language, queries, mutations and the security model.

## Release history

| Version | Date | Highlights |
|---|---|---|
| [v1.5.1-alpha](CHANGELOG.md) | 2026-12-21 | `init` example with relations, clear error for a missing `DATABASE_URL`, clearer retry and foreign-key conflict messages |
| [v1.5.0-alpha](CHANGELOG.md) | 2026-12-19 | Exact storage names (`naming`, `@table`, `@column`), relations as foreign keys, composite keys and `keyless;`, row identity by primary key, `chm2` digests, catalog-based introspection (breaking for applied schemas) |
| [v1.4.1-alpha](CHANGELOG.md) | 2026-12-07 | Go 1.26.11 and updated dependencies, FFI hardening, `playground-sql serve` on loopback with a token, PR checks in CI, `make sanity` |
| [v1.4.0-alpha](CHANGELOG.md) | 2026-12-05 | Table names and types as contracts (breaking for applied schemas), canonical schema digest, pure `migrate` preview, TLS `sslmode` honored |
| [v1.3.3-alpha](CHANGELOG.md) | 2026-12-02 | `check --json` works again (editor format) |
| [v1.3.2-alpha](CHANGELOG.md) | 2026-11-29 | Contributor License Agreement, open-core boundary (ADR-0014), trademark policy, license notices and third-party licenses in every release archive |
| [v1.3.1-alpha](CHANGELOG.md) | 2026-11-29 | A failed first apply can be retried in `readonly` mode, `--set-mode` works after a dry run, example schemas checked in CI, CI fails on Go unit test failures |
| [v1.3.0-alpha](CHANGELOG.md) | 2026-11-23 | `--json` output and stable exit codes, coding-agent rules in `CHAMELEON.md` and `init --agents`, deterministic generated output, install script fix for custom library directories |
| [v1.2.0-alpha](CHANGELOG.md) | 2026-11-09 | `init` asks how to connect and never overwrites files, password and `standard` mode offered after the first apply, Argon2id mode password, `mode.json` tampering detected, belongs-to `Include`, `NewEngineAt`, `dashboard` removed |
| [v1.1.3-alpha](CHANGELOG.md) | 2026-11-08 | Install script fixes for macOS and Linux arm64, SHA-256 files attached to releases |
| [v1.1.2-alpha](CHANGELOG.md) | 2026-11-06 | Mutation filter fixes (`IS NULL`, `like` as contains), foreign-key delete error, `CHAMELEON_DEBUG`, debug of eager queries, CLI reads `schema.paths`, `mode_auth.json` ignored by git |
| [v1.1.1-alpha](CHANGELOG.md) | 2026-11-06 | Stricter `validate`, self-referential relations, `introspect` fixes and warnings, journal rewrite and `journal search` |
| [v1.1.0-alpha](CHANGELOG.md) | 2026-11 | Security hardening of query and mutation generation (GHSA-2r6g-424r-6xmr), `migrate` is create-only and no longer drops tables, deterministic DDL |
| v1.0-alpha | 2026-02-25 | Schema Vault, integrity modes, identity map for eager loading, typed database errors, `status`, `verify` and `journal schema` |

Earlier pre-1.0 releases are in the [CHANGELOG](CHANGELOG.md). Releases before v1.1.0-alpha have a security issue in query generation; upgrade if you run one.

## Feedback

- Bugs and requests: [GitHub Issues](https://github.com/chameleon-db/chameleondb/issues)
- Vulnerabilities: privately, through the [security advisory form](https://github.com/chameleon-db/chameleondb/security/advisories/new)
- Questions and chat: [Discord](https://chameleondb.dev/discord)
- Contributing: [CONTRIBUTING.md](CONTRIBUTING.md)
