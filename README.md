<div align="center">

![ChameleonDB](docs/logo-720x180.png)

*Keep the schema you declare, the changes you make to it and your PostgreSQL database in step*
 
[![License: Apache](https://img.shields.io/badge/license-Apache%20License%202.0-blue)](https://www.apache.org/licenses/LICENSE-2.0)
[![Rust](https://img.shields.io/badge/rust-stable-orange.svg)](https://www.rust-lang.org)
[![Go Version](https://img.shields.io/badge/go-1.26%2B-00ADD8.svg)](https://golang.org)
[![Status](https://img.shields.io/badge/status-alpha-orange)](https://github.com/chameleon-db/chameleondb)
[![codecov](https://codecov.io/github/chameleon-db/chameleondb/branch/main/graph/badge.svg)](https://codecov.io/github/chameleon-db/chameleondb)
[![OpenSSF Best Practices](https://www.bestpractices.dev/projects/16484/badge)](https://www.bestpractices.dev/projects/16484)


[ 🇺🇸 Documentation](docs/en/README.md) • [🇪🇸 Documentación en español](docs/es/README.md) • [Examples](https://github.com/chameleon-db/chameleon-examples) • [Discord](https://chameleondb.dev/discord)

</div>

---

> **Status: alpha.** Hardening work on query generation and related components is in progress and is tracked privately until fixes are released. Please do not use this version with untrusted input or for production data. See [SECURITY.md](SECURITY.md). Early adopters and feedback are welcome.

## What is ChameleonDB

ChameleonDB helps you keep a reliable relationship between the schema you declare, the changes you make to it, and the real state of your database. It treats the schema as a versioned artifact with a content digest and hashes that detect unexpected changes, records what the CLI does in a local log, and has integrity modes that make the CLI refuse a schema change by mistake. These are local guards, not access control: see the [security model](docs/en/SECURITY.md).

It is not a database engine. Today it works with PostgreSQL only.

### Where the project is going

The near-term goal is to make schema change **observable and reviewable**: know how a database differs from what you think it has, and review every change together with its risk, without having to rewrite your existing setup first. The longer-term ambition is an adaptive platform for governing the lifecycle of data models across engines and environments.

That direction is a plan, not a description of the current code. Read the [product definition](docs/product-definition.md) for scope, horizons and what is explicitly out of scope, and the [architecture overview](docs/architecture/overview.md) for how today's implementation relates to the target.

## Trying the v1.5 candidate

The examples on this branch target the v1.5 source tree. The published
installer follows tagged releases. Before switching an existing project,
read the [upgrade guide](docs/migration/v1.5.md) or its
[Spanish translation](docs/migration/v1.5.es.md). Check mixed-case columns
and plural names such as `Quiz` before applying DDL.

## What works on this branch

- **Schema language and checker.** Declare physical names, ordered keys, relations and referential actions in `.cham` files. Use `keyless;` explicitly for a table without a primary key.
- **Migration generation for PostgreSQL.** Preview SQL with `--dry-run`. Apply creates missing tables and adds cycle-closing constraints only to tables created in the same run. Existing tables keep their structure and data.
- **Schema Vault.** Each registered schema version is stored locally with its canonical schema digest (its identity: comments, formatting and declaration order do not change it), a SHA-256 hash of the stored text (to detect a snapshot changed later) and its parent version.
- **Integrity modes.** Four modes (`readonly`, `standard`, `privileged`, `emergency`) decide whether schema changes are allowed. Raising the mode asks for a password. The modes are guards in the CLI; they are not access control.
- **Integrity verification and event log.** Checks the vault before operations and appends the events of the CLI to a plain-text log. The log can be edited by anyone with write access; it is not a compliance record.
- **Introspection.** Generate a reviewable schema from PostgreSQL public tables. Inspect [unsupported objects and warnings](docs/cli-reference.md#postgresql-object-coverage) before using the file.
- **Data-access layer.** A query and mutation builder for Go with field selection, eager loading and write guards (updates and deletes without a filter are blocked). This layer is a supporting component and its scope is under review ([ADR-0007](docs/adr/0007-data-access-layer-scope.md)).

### What the guarantees mean

- The vault **detects** changes made to its files outside the tool. It does **not** protect against someone who can edit both the files and their hashes.
- Integrity modes control what the **CLI** allows. They do not replace database permissions; a user with direct database access is not restricted by them.
- The schema digest identifies content (comments, formatting and declaration order do not change it, [ADR-0005](docs/adr/0005-canonical-schema-digest.md)). It is not a signature. The CLI has no general live drift report. A vault match alone cannot confirm the live structure.
- The full list of guarantees, threats and exclusions is in the [security model](docs/en/SECURITY.md).

## Quick start

### Prerequisites

- PostgreSQL. Integration tests run against PostgreSQL 16; other versions are not yet verified. `default uuid()` uses `gen_random_uuid()`, which needs PostgreSQL 13 or newer (or the `pgcrypto` extension on older versions).
- To build from source: Go 1.26.12 or newer, a stable Rust toolchain, a C compiler and `make`.

### Install (Linux and macOS)

```bash
curl -sSL https://chameleondb.dev/install | sh
```

Prebuilt binaries: Linux (amd64, arm64) and macOS on Apple Silicon (arm64). Intel Macs have no prebuilt binary; build from source. The install script verifies the SHA-256 checksum published with each release and aborts on a mismatch.

Without `sudo`, set the destinations, for example `CHAMELEON_INSTALL_DIR=$HOME/.local/bin CHAMELEON_LIB_DIR=$HOME/.local/lib`. The binary only searches `/usr/local/lib` (and `/opt/homebrew/lib` on macOS) for its library, so with another directory the script ends by printing one `export LD_LIBRARY_PATH=...` line (`DYLD_LIBRARY_PATH` on macOS) to add to your shell profile. Without it, `chameleon` fails with `error while loading shared libraries: libchameleon.so` (Linux) or `dyld: Library not loaded: libchameleon.dylib` (macOS).

Build from source:

```bash
git clone https://github.com/chameleon-db/chameleondb.git
cd chameleondb
make build            # builds the Rust core first, then chameleon/bin/chameleon
```

### Install (Windows)

Download the compressed file from [chameleondb.dev/windows](https://www.chameleondb.dev/windows) and extract it. You get two files that must stay together:

- `chameleon.exe`
- `chameleon.dll`

Add the folder to your `PATH`. See [RELEASE.md](RELEASE.md) or the [installation guide](https://www.chameleondb.dev/docs/pages/installation.html) for details.

Check the installation:

```bash
chameleon version
```

### Your first project

Set `DATABASE_URL` in your environment to point to a disposable PostgreSQL database before applying.

```bash
mkdir my-project && cd my-project
chameleon init --no-input --no-example

cat > schemas/app.cham <<'EOF'
entity User {
    id: uuid primary,
    email: string unique,
    name: string,
}
EOF

chameleon validate                  # check the configured schema paths
chameleon migrate --dry-run         # preview the SQL
chameleon migrate --apply           # register the version and apply it
chameleon journal schema            # version history
```

The first apply creates
the vault. After the first successful apply, the default `readonly` mode
blocks further previews and applies. To continue editing in development:

```bash
chameleon config auth set-password  # recommended: password for mode upgrades
chameleon config set mode=standard
```

Downgrading to a lower mode does not ask for a password.

## Schema language

```
entity User {
    id: uuid primary,
    email: string unique,
    name: string,
    posts: [Post] via author_id,
}

entity Post {
    id: uuid primary,
    title: string,
    content: string,
    published: bool,
    author_id: uuid,
    author: User,
}
```

Try [the relational example](examples/relational.cham) on its own. It maps
a legacy table and column, targets an ordered unique pair and gives a tree
a nullable parent. Run `chameleon validate examples/relational.cham` from
the repository root. The [basic example](examples/basic_schema.cham) uses
the default English plural strategy.

## Schema Vault

The vault lives under `.chameleon/vault/`:

```
.chameleon/vault/
├── manifest.json       # current version and history
├── mode.json           # current integrity mode
├── integrity.log       # event log, appended by the CLI (a plain file)
├── versions/           # one snapshot per registered version (v001.json, ...)
└── hashes/             # SHA-256 of each version (v001.hash, ...)
```

When a vault exists, `migrate` checks its integrity. If a version file no longer matches its hash, the operation stops and reports which file differs. Treat this as **detection** of accidental or unexpected edits; see "What the guarantees mean" above.

## Integrity modes

| Mode | Ring | Intended use | Schema changes |
|------|------|--------------|----------------|
| `readonly` | R3 | Production (default) | Blocked |
| `standard` | R2 | Development teams | Allowed through the normal flow |
| `privileged` | R1 | DBAs | Allowed; behaves like `standard` today |
| `emergency` | R0 | Incident recovery | Allowed; behaves like `standard` today |

```bash
chameleon config get mode
chameleon config set mode=standard    # upgrade: asks for the mode password
chameleon config set mode=readonly    # downgrade: no password
```

The password check is a local safeguard: the password is stored as an Argon2id verifier, but anyone who can write to `.chameleon/` can delete `mode_auth.json` and set a new one. It is not a substitute for database roles.

## Using the Go library

The Go package `github.com/chameleon-db/chameleondb/chameleon/pkg/engine` calls the Rust core through cgo, so the native library must be available at build time.

```go
users, err := db.Query("User").
    Select("id", "name", "email").
    Filter("age", "gt", 25).
    Include("posts").
    Execute(ctx)

result, err := db.Update("User").
    Filter("id", "eq", userID).
    Set("name", "New Name").
    Execute(ctx)
// An update or delete without a filter is rejected with a SafetyError.
```

To use the package from another module you must build and install the core library yourself:

```bash
cd chameleon-core
cargo build --release
sudo cp target/release/libchameleon.so /usr/local/lib/   # Linux
sudo cp include/chameleon.h /usr/local/include/
sudo ldconfig
```

Then `go get github.com/chameleon-db/chameleondb/chameleon@latest`. If the library lives elsewhere, set `CGO_LDFLAGS` and `CGO_CFLAGS`. This installation path is a known source of friction and is being re-evaluated ([ADR-0011](docs/adr/0011-language-runtime-and-distribution.md)).

## Command overview

| Area | Commands |
|---|---|
| Project | `init`, `status`, `version`, `uninstall` |
| Schema | `check`, `validate`, `introspect <database-url>` |
| Migrations | `migrate` (`--dry-run`, `--apply`), `verify` |
| History | `journal schema`, `journal migrations`, `journal last`, `journal errors` |
| Configuration | `config get`, `config set`, `config auth set-password` |
| Development tools | `query`, `playground-sql` |

`validate`, `status`, `verify`, `migrate` and `introspect` accept `--json` (one JSON document on stdout) and use stable exit codes; see [JSON output and exit codes](docs/cli-reference.md#json-output-and-exit-codes).

See the [CLI reference](docs/cli-reference.md) for the current state and proposed changes of each command.

## Documentation

| Document | Contents |
|---|---|
| [Documentation index](docs/en/README.md) ([español](docs/es/README.md)) | Short guides and the security model; the reference is on [docs.chameleondb.dev](https://docs.chameleondb.dev) |
| [Product definition](docs/product-definition.md) | Scope, horizons, principles |
| [Vision and foundations](docs/vision-and-foundations.md) | Long-term concepts |
| [Architecture overview](docs/architecture/overview.md) | Current architecture and target |
| [ADR index](docs/adr/README.md) | Architecture decisions |
| [Planning](docs/planning/README.md) | How work is organised |

The roadmap is kept as issues and a project board, ordered by horizon and priority, without calendar dates.

## Contributing

Contributions are welcome: code, tests, documentation, bug reports and design feedback.

- Start with [CONTRIBUTING.md](CONTRIBUTING.md) and [DEVELOPERS.md](DEVELOPERS.md).
- Look for issues labelled `good first issue` and `help wanted`.
- Coding agents: see [AGENTS.md](AGENTS.md).
- Report security problems privately, as described in [SECURITY.md](SECURITY.md).

Areas where help is especially useful: Rust (core, canonical model), Go (runtime, vault), tests (adversarial and integration), documentation, and feedback from people who manage PostgreSQL schema changes in real projects.

## License

ChameleonDB is licensed under the **Apache License 2.0** ([LICENSE](LICENSE), [NOTICE](NOTICE)). Contributions are accepted under a [Contributor License Agreement](CLA.md); see [CONTRIBUTING.md](CONTRIBUTING.md). The name and logo are covered by the [trademark policy](TRADEMARKS.md), not by the license. What belongs to the open core is recorded in [ADR-0014](docs/adr/0014-open-core-boundary.md).

## Acknowledgments

Ideas that influenced the project: Unix protection rings, Git's content-addressed history, Prisma's schema-first approach and Datomic's immutability.

---

<div align="center">

[Website](https://chameleondb.dev) • [Documentation](https://chameleondb.dev/docs) • [Examples](https://github.com/chameleon-db/chameleon-examples)  
[Discord](https://chameleondb.dev/discord) • [X/Twitter](https://x.com/ChameleonDB)

</div>
