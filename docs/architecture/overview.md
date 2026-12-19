# Architecture overview

> Part 1 describes the v1.5 candidate. Part 2 is the proposed target ([ADR-0002](../adr/0002-honest-claims-policy.md)).

## Part 1 — Current architecture

### Shape

A monorepo with two programs joined by a native boundary:

```mermaid
flowchart LR
  subgraph Go["chameleon (Go runtime and CLI)"]
    CLI["cmd/chameleon<br/>cobra commands"]
    ENG["pkg/engine<br/>query + mutation engine"]
    VAULT["pkg/vault<br/>versions, integrity modes"]
    INT["internal/<br/>config, state, journal, admin"]
    FFI["internal/ffi<br/>cgo bridge"]
    OBS["Go catalog reader"]
  end
  subgraph Rust["chameleon-core (Rust)"]
    ABI["C ABI (JSON in / JSON out)"]
    PARSE["parser (LALRPOP) + AST"]
    TC["type checker"]
    MODEL["chm2 canonical model"]
    GEN["SQL / mutation / migration generators"]
  end
  CLI --> ENG
  CLI --> VAULT
  CLI --> INT
  CLI --> OBS
  OBS -->|pgx| PG
  OBS -->|exact names| FFI
  ENG --> FFI
  VAULT --> FFI
  FFI --> ABI
  ABI --> PARSE --> TC --> MODEL -->|migration| GEN
  TC -->|queries| GEN
  ENG -->|pgx| PG[(PostgreSQL)]
```

### Components

| Component | Responsibility | Language |
|---|---|---|
| Parser and AST | Read `.cham` schema files into a typed tree | Rust |
| Type checker | Validate entities, fields, relations and annotations | Rust |
| SQL generator | Produce SQL for queries from a query description | Rust |
| Mutation generator | Produce SQL for inserts, updates and deletes. **Not used at runtime**; the Go implementation is the real path | Rust |
| Migration generator | Produce DDL from a schema | Rust |
| C ABI | Expose the above to other languages as JSON-in / JSON-out functions | Rust |
| FFI bridge | Call the C ABI through cgo | Go |
| Engine | Build queries, execute them, run mutations with write guards, map results | Go |
| Connector | PostgreSQL connection pool (pgx) | Go |
| Vault | Store schema versions under `.chameleon/vault`, identify them by canonical digest (computed in Rust through the FFI) and keep the SHA-256 of each stored snapshot, enforce integrity modes (readonly, standard, privileged, emergency), keep an integrity log | Go |
| Journal and state | Local record of operations and migration state | Go |
| Introspection | Read a PostgreSQL catalog snapshot, project supported storage and generate a reviewable schema | Go |
| CLI | User-facing commands ([reference](../cli-reference.md)) | Go |
| Playground | Local HTTP server for SQL compilation experiments | Go |

### Main flows

**Check a schema.** `chameleon check|validate file.cham` → Go reads the file → FFI → Rust parses and type-checks → diagnostics returned as JSON → printed.

**Migrate.** The CLI checks the merged declaration and asks Rust for DDL.
A preview leaves the vault and database unchanged. An eligible apply can
refresh older digest metadata before the no-change return. If work is due,
the CLI registers or retries a version, executes the DDL through pgx and
records the result. Registration alone does not establish a successful apply.
See the [upgrade guide](../migration/v1.5.md).

**Observe.** Go reads PostgreSQL catalog tables in a repeatable-read,
read-only transaction. The supported projection retains ordered keys and
records unsupported constructs separately. The DSL generator uses the raw
catalog so a type limitation cannot turn a keyed table into a keyless one.
Corpus tests canonicalize the generated DSL and compare storage through
the Rust FFI in observed mode. The CLI exposes introspection and findings.
A general drift command remains planned.

**Query.** Application code uses the engine API (`Filter`, `Include`, `OrderBy`, …) → query description serialised to JSON → Rust generates SQL → Go executes it through the connection pool → rows are mapped to results.

**Mutate.** Engine mutation builders create SQL with positional parameters in Go and execute it through pgx; updates and deletes without filters are blocked by the builders.

**Vault and modes.** The mode (stored in `.chameleon/vault`) decides which operations are allowed; changing to a higher privilege needs the configured password; every transition is recorded in the integrity log.

### Current behavior and limits

- Two languages joined by cgo make building and installing harder ([ADR-0011](../adr/0011-language-runtime-and-distribution.md)).
- Behaviour is duplicated in Rust and Go for mutations.
- The core tests stable query and migration output for fixed inputs in [determinism.rs](../../chameleon-core/tests/determinism.rs).
- The vault identifies a schema version by its canonical digest (`chm2:sha256:…` on the v1.5 development branch, [ADR-0005](../adr/0005-canonical-schema-digest.md), `chameleon-core/src/canonical/`), computed in the Rust core and called from Go through the FFI. It still keeps the SHA-256 of each stored snapshot's bytes to detect a changed snapshot. On apply, the vault computes missing and previous-format digests from verified snapshots that still parse and type-check.
- In the v1.5 development branch, migration order follows canonical foreign keys from both relation directions. The parser and typechecker accept [ordered keys and storage mappings](../cli-reference.md#ordered-keys-and-relations-on-the-v15-development-branch). Validation, source digests and migration generation share the checked canonical model. The generator renders PostgreSQL identifiers through the Rust core. [Guarded constraints](../cli-reference.md#create-only-migrations-on-the-v15-development-branch) apply only to newly created tables. The runtime and playground use the core's physical names and ordered primary columns. Go maps returned columns back to logical fields. The identity map indexes complete length-prefixed tuples by entity. Eager queries bind relation tuples in declaration order, including references to alternate unique keys.
- The vault is a set of local files; its integrity checks detect accidental or unexpected change, not a privileged user who edits files and hashes.
- Only PostgreSQL is supported, and introspection covers a subset of objects.

## Part 2 — Target architecture (proposed)

Derived from [the vision](../vision-and-foundations.md) and ADRs 0004–0011. Everything here is subject to validation.

### Principles

1. **A modular monolith in one repository.** One product, one release, clear internal boundaries. No services until there is a reason.
2. **Layers with one-way dependencies.** A layer knows only the layers below it.
3. **A single canonical model** is the source of truth for digest, planning, drift and compatibility ([ADR-0005](../adr/0005-canonical-schema-digest.md), [ADR-0008](../adr/0008-schema-source-dsl-vs-sql-first.md)).
4. **Engines behind adapters** that declare their capabilities ([ADR-0010](../adr/0010-backend-strategy-and-capability-declarations.md)).
5. **Honest levels of control**: observe, mediated, enforced through database roles ([ADR-0006](../adr/0006-levels-of-control-and-role-enforcement.md)).
6. **Stable, versioned boundaries** for anything another language or process consumes.

### Layers

```mermaid
flowchart TB
  UI["6. Interfaces: CLI, local dashboard, library bindings"]
  APP["5. Application services: plan, apply, verify, drift report, audit"]
  GOV["4. Governance: policies, risk classification, control-level checks, history (git)"]
  PLAN["3. Diff and planning: canonical model comparison, compatibility verdict"]
  FRONT["2. Front-ends: .cham parser, SQL/DDL import, database introspection"]
  MODEL["1. Canonical model and digest"]
  ADAPT["Adapters: PostgreSQL, SQLite (capability declarations)"]
  UI --> APP --> GOV --> PLAN --> MODEL
  FRONT --> MODEL
  APP --> ADAPT
  ADAPT --> MODEL
```

| Layer | Responsibility |
|---|---|
| 1. Canonical model and digest | Engine-neutral representation of a schema; deterministic canonical form and `schema_digest` |
| 2. Front-ends | Produce the canonical model from `.cham`, from SQL/DDL, or from a live database |
| 3. Diff and planning | Compare two models, classify changes (additive, requires translation, destructive, locking), produce plans |
| 4. Governance | Policies, risk gates, control-level verification, history of revisions and proposals |
| 5. Application services | Use cases: `plan`, `apply`, `verify`, `drift`, `audit` |
| 6. Interfaces | CLI, optional dashboard, bindings |
| Adapters | Connect to an engine, introspect it, execute plans, declare capabilities |

### Delta from today

| Area | Today | Target |
|---|---|---|
| Schema identity | Canonical digest `chm2` on the development branch; SHA-256 of the snapshot bytes for snapshot integrity | Canonical digest |
| Source languages | `.cham` declarations and a supported PostgreSQL catalog projection | `.cham` plus SQL import and introspection into one model |
| Backends | PostgreSQL | PostgreSQL and SQLite behind adapters |
| Control | Local modes, password | Levels of control verified against database roles |
| History | Vault files | Git-based history with lifecycle states on references (proposed) |
| Drift | Not classified | Observed and classified |
| Boundary | cgo, JSON | To be decided ([ADR-0011](../adr/0011-language-runtime-and-distribution.md)) |

### Not in scope for the first horizons

Sync engines, compliance features, hosted services, additional engines beyond the first pair.
