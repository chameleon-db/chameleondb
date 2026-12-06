# ChameleonDB Architecture

![Chameleon logo](../logo-200x150.png)

## System Overview

![System Overview diagram](../diagrams/system_overview.png)

ChameleonDB keeps your schema in `.cham` files, generates migrations and queries for PostgreSQL from it, and records each schema version locally with hashes that detect unexpected changes. Operational modes make the CLI refuse to apply a migration by mistake. These are local guards, not access control; see [SECURITY.md](SECURITY.md) for what they do and do not cover.

---

## Architecture Layers

```
┌─────────────────────────────────────────────┐
│  Application Layer                          │
│  - Query Builder API                        │
│  - Mutations (Insert/Update/Delete)         │
│  - Debug Mode                               │
└─────────────────────────────────────────────┘
                    ↓
┌─────────────────────────────────────────────┐
│  Guards                                     │
│  - Integrity Modes (readonly/standard/...)  │
│  - Mode password for raising the mode       │
│  - Checked by the CLI, not a barrier        │
└─────────────────────────────────────────────┘
                    ↓
┌─────────────────────────────────────────────┐
│  Schema Vault                               │
│  - Versioned schemas (v001, v002, ...)      │
│  - SHA256 hash and schema digest per version│
│  - Snapshots (changes are detected)         │
│  - Plain-text event log                     │
└─────────────────────────────────────────────┘
                    ↓
┌─────────────────────────────────────────────┐
│  Runtime Layer                              │
│  - Query Executor                           │
│  - Connection Pool (pgx)                    │
│  - Error Mapping                            │
│  - IdentityMap (deduplication)              │
└─────────────────────────────────────────────┘
                    ↓
┌─────────────────────────────────────────────┐
│  Database Backend                           │
│  - PostgreSQL (v1.0)                        │
│  - MySQL (planned v1.2)                     │
│  - DuckDB (planned v1.5)                    │
└─────────────────────────────────────────────┘
```

---

## Core Components

### 1. Rust Core (`chameleon-core`)

**Parser**  
Transforms `.cham` source into an AST using LALRPOP grammar. Handles entities, fields, relations, type modifiers, default values, and backend annotations.

**Type Checker**  
Validates the AST before runtime. Organized in three modules:
- `relations.rs` - Entity references and foreign key consistency
- `constraints.rs` - Primary keys and annotation rules  
- `mod.rs` - Pipeline orchestration and error reporting

**Query Optimizer** (Planned v1.5)  
Rule-based optimization for query execution plans. Deterministic, no ML in v1.x.

**Status:** ✅ Complete

---

### 2. Schema Vault

**Purpose:** Local, versioned schema storage. Changes made to its files outside the tool are detected; they are not prevented.

**Structure:**
```
.chameleon/vault/
├── manifest.json       # Current version + history
├── integrity.log       # Plain-text event log (appended by the CLI)
├── versions/
│   ├── v001.json      # Schema snapshot
│   └── v002.json
└── hashes/
    ├── v001.hash      # SHA256 verification
    └── v002.hash
```

**Features:**
- ✅ Automatic version registration on every migration
- ✅ SHA256 hash verification before every operation
- ✅ Detection of changed snapshots (a hash mismatch stops the command)
- ✅ Lineage tracking (parent versions)
- ✅ Event log of what the CLI did, with times. It is a plain file: it can be edited, and it is not a compliance record

**Workflow:**
```
1. User modifies schema.cham
2. chameleon migrate detects changes
3. Compute the schema digest and the SHA256 hash of the snapshot
4. Register as v002 (parent: v001)
5. Save snapshot to vault/versions/v002.json
6. Save hash to vault/hashes/v002.hash
7. Update manifest.json
8. Log to integrity.log
9. Apply migration to database
```

**Status:** ✅ Complete (v1.0)

---

### 3. Integrity Modes

**Purpose:** Guards that make the CLI refuse schema changes by mistake. A mode is not access control.

| Mode | Ring | Use Case | Schema Changes |
|------|------|----------|----------------|
| **readonly** | R3 | Production (default) | ❌ Blocked |
| **standard** | R2 | Development teams | ✅ Controlled |
| **privileged** | R1 | DBAs | ✅ Same as `standard` today |
| **emergency** | R0 | Incident recovery | ✅ Same as `standard` today |

**Mode Enforcement:**
- The CLI checks the mode before `migrate` and `introspect`; queries and mutations through the Go API do not read it
- Raising the mode asks for the mode password
- Downgrades don't require password
- Mode changes are written to the event log

**Password Protection:**
```bash
# Set password
chameleon config auth set-password

# Upgrade (requires password)
chameleon config set mode=standard
🔐 Enter password: ****

# Downgrade (no password)
chameleon config set mode=readonly
```

**Status:** ✅ Complete (v1.0)

---

### 4. Go Runtime (`chameleon`)

**Engine**  
Entry point for Go applications. `NewEngine` verifies the vault, loads the merged schema and exposes the public API. It does not read the mode on queries or mutations.

```go
eng, err := engine.NewEngine()
// Verifies the vault (snapshot hashes and mode consistency).
// Loads the schema from .chameleon/state/schema.merged.cham;
// it does not compare that file with the vault.
```

`NewEngineForCLI` and `LoadSchemaFromString` are exported for the CLI and for tests. They are not a barrier: a Go program can call them.

**Query Executor**  
Translates validated queries into backend-specific SQL. Handles field projection (`.Select()`), eager loading (`.Include()`), and filters.

**Connection Pool**  
pgx-based PostgreSQL connection management with automatic reconnection and health checks.

**IdentityMap** (NEW in v1.0)  
Automatic object deduplication in memory. When querying with `.Include()`, parent objects are deduplicated to save memory.

Example:
```go
// User with 100 posts
result := db.Query("User").
    Include("posts").
    Execute(ctx)

// Without IdentityMap: User duplicated 100 times (wasteful)
// With IdentityMap: User appears only once (efficient)
```

**Error Mapping**  
Comprehensive PostgreSQL error → ChameleonDB error mapping with clear messages and suggestions.

**Status:** ✅ Complete (v1.0)

---

### 5. CLI Tools

**Commands:**

| Command | Purpose | Status |
|---------|---------|--------|
| `init` | Initialize project + vault | ✅ v1.0 |
| `migrate` | Generate & apply migrations | ✅ v1.0 |
| `validate` | Validate schema syntax | ✅ v1.0 |
| `verify` | Verify vault integrity | ✅ v1.0 |
| `status` | Show vault + mode status | ✅ v1.0 |
| `journal schema` | View version history | ✅ v1.0 |
| `config` | Manage modes & settings | ✅ v1.0 |
| `introspect` | DB → Schema generation | ✅ v1.0 |

**Status:** ✅ Complete (v1.0)

---

### 6. FFI Boundary

Communication between Rust core and Go runtime via C ABI.

**How it works:**
- Schemas serialized to JSON in Rust
- Passed to Go via C strings
- Go deserializes and uses
- Memory managed explicitly (Rust allocates, Go frees)

**Overhead:** ~100ns per call (negligible for DB operations)

**Status:** ✅ Complete

---

## Compilation & Validation Flow

![Compilation Flow](../diagrams/Compilation_Flow.png)

```
.cham files
    ↓
Parser (LALRPOP)
    ↓
AST
    ↓
Type Checker
  - Relations validation
  - Constraints validation
  - Cycle detection
    ↓
Validated Schema
    ↓
JSON Serialization
    ↓
FFI Boundary (C ABI)
    ↓
Go Runtime
    ↓
Schema Vault Registration
  - Compute SHA256
  - Save snapshot
  - Update manifest
    ↓
Migration Generation
    ↓
SQL Execution (PostgreSQL)
```

---

## Security Model

See [SECURITY.md](SECURITY.md) for complete details.

**What exists:**
1. **Hash and digest per version** - detect changes made to the vault files outside the tool
2. **Integrity modes** - guards in the CLI, with a mode password
3. **Event log and journal** - plain-text records of what the CLI did

None of them stops someone who can write to the project directory or reach the database. Use PostgreSQL roles and operating-system permissions for enforcement.

---

## Design Decisions

### Why Rust for Core?

- True lambdas and closures (essential for query API)
- Extreme type safety (catch errors at compile time)
- Operator overloading (natural query syntax)
- Excellent performance on parser hot paths

### Why Go for Runtime?

- Simple concurrency (goroutines for connection pooling)
- Excellent PostgreSQL driver (pgx)
- Single-binary deployment
- Great debugging tools

### Why FFI?

- Each language does what it does best
- Minimal overhead (~100ns)
- Future-proof (easy to add Node, Python, Java bindings)

### Why Schema Vault?

- Treats schemas as first-class artifacts
- Changes to recorded versions are detected, which makes silent drift visible
- SHA256 hashes of the snapshots and a canonical schema digest
- A local history of what the CLI did

### Why Integrity Modes?

- Explicit, visible state instead of an implicit one
- The CLI refuses a schema change by mistake
- Raising the mode asks for a password
- A guard, not access control: the database roles do the enforcing

---

## Performance Targets (v1.0)

| Operation | Target | Notes |
|-----------|--------|-------|
| Schema parse | < 10ms | One-time, cold start |
| Type check | < 5ms | Per schema validation |
| FFI call | < 100ns | Per boundary crossing |
| Hash verification | < 1ms | SHA256 computation |
| Query compilation | < 1ms | Per query |
| Query execution | DB-bound | Optimized SQL generation |

---

## Component Status

| Component | Status | Version | Notes |
|-----------|--------|---------|-------|
| Parser | ✅ Complete | v1.0 | LALRPOP, all types |
| Type Checker | ✅ Complete | v1.0 | Relations, constraints, cycles |
| **Schema Vault** | ✅ Implemented | v1.0 | Versioning, hashing, digest, event log |
| **Integrity Modes** | ✅ Implemented | v1.0 | 4 modes (two behave like `standard`), mode password |
| FFI Layer | ✅ Complete | v1.0 | C ABI bridge |
| Query Builder | ✅ Complete | v1.0 | Filter, Include, Select |
| Mutations | ✅ Complete | v1.0 | Insert, Update, Delete |
| **IdentityMap** | ✅ Complete | v1.0 | Object deduplication |
| Connection Pool | ✅ Complete | v1.0 | pgx-based |
| Error Mapping | ✅ Complete | v1.0 | Comprehensive |
| Migration Gen | ✅ Complete | v1.0 | PostgreSQL DDL |
| **Introspection** | ✅ Complete | v1.0 | DB → Schema |
| Debug Mode | ✅ Complete | v1.0 | SQL visibility |
| CLI Tools | ✅ Complete | v1.0 | 8 commands |
| Backend Registry | ⏳ Planned | v2.0 | Multi-backend routing |
| Code Generator | ⏳ Planned | v1.1+ | Boilerplate generation |
| Query Optimizer | ⏳ Planned | v1.5+ | Rule-based optimization |

---

## Future Architecture (v2.0+)

![Future Architecture](../diagrams/Future%20Architecture.png)

**Planned features (not in v1.x):**
- Multi-backend routing (PostgreSQL + DuckDB + Redis)
- ML-based query optimization
- Visual schema editor
- Distributed vault (multi-node)
- Advanced observability

**Note:** v2.0 features are not part of the open-source v1.x releases.

---

## Project Structure

```
chameleondb/
├── chameleon-core/          # Rust core
│   ├── src/
│   │   ├── ast/             # Schema structures
│   │   ├── parser/          # LALRPOP grammar
│   │   ├── typechecker/     # Validation
│   │   └── ffi/             # C ABI bridge
│   └── tests/               # Integration tests
│
├── chameleon/               # Go runtime
│   ├── cmd/chameleon/       # CLI tool
│   ├── pkg/
│   │   ├── engine/          # Public API
│   │   └── vault/           # Schema Vault (NEW)
│   └── internal/
│       ├── admin/           # Journal, state tracking
│       └── schema/          # Schema merge
│
├── examples/                # Example apps
│   └── todo-app/            # Complete CRUD example
│
└── docs/                    # Documentation
    ├── architecture.md      # This file
    ├── SECURITY.md          # Security model
    ├── QUICK_START.md       # 5 min tutorial
    └── ...
```

---

## Testing

**Test coverage:**
- Rust: 96 tests ✅
- Go: 188 tests ✅
- Integration: 30 tests ✅
- **Total: 314 tests passing**

**Test categories:**
- Parser tests (syntax, error handling)
- Type checker tests (relations, cycles, constraints)
- Vault tests (versioning, integrity, modes)
- Query tests (filters, includes, selects)
- Mutation tests (CRUD operations)
- Error mapping tests (PostgreSQL → ChameleonDB)

---

## Summary

ChameleonDB v1.0 provides:
- ✅ **Schema Vault** - Versioned, hash-verified schemas
- ✅ **Integrity Modes** - Explicit runtime governance
- ✅ **Type-safe queries** - Validated before execution
- ✅ **Event log** - what the CLI did and when (a plain file, not a compliance record)
- ✅ **Safe defaults** - the first apply leaves the project in `readonly`
- ⚠️ **Alpha** - not audited; do not use with untrusted input or for production data

**Philosophy:** Explicit over implicit, safety over convenience, governance over magic.