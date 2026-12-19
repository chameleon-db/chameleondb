# ADR-0019: Row identity in the runtime is the primary-key tuple

- **Status:** Accepted (2026-12-19). Proposed on 2026-12-15 and confirmed by the maintainer (decision R7). Implemented and verified in v1.5.0-alpha.
- **Date:** 2026-12-15
- **Related:** [ADR-0007](0007-data-access-layer-scope.md), [ADR-0017](0017-storage-names-and-naming-policy.md), [ADR-0018](0018-relations-and-referential-constraints.md), issue #119

## Context

The runtime assumes every entity has a single column called `id`. Counted in the code: 11 uses of the literal `"id"` in 7 non-test Go files (mutation builders, error mapping, query, validation errors, executor, identity map, playground) and about 60 in the Rust core (SQL generation, parser, mutation, query, relation checks, migration). The identity map keys rows by `row["id"]`; `Get`, `Update`, `Delete`, `Include` and the join conditions of relations use it. With composite keys ([ADR-0018](0018-relations-and-referential-constraints.md)) that assumption is false: a join table's identity is `(post_id, tag_id)`, and a tenant-scoped table's is `(tenant_id, id)`.

## Options considered

- **A. Keep a surrogate `id` on every table** and treat composite keys as constraints only. Smallest change, and the user keeps a surplus column in every join table, but a table described from a real database with no `id` cannot be used by the runtime at all.
- **B. The primary key is a tuple.** The core exposes each entity's key columns; the runtime builds an identity from the tuple, and operations that took an `id` take a key value.
- **C. B, and keep `id` as the default name** when an entity declares one `primary` field, so existing code and examples keep working.

## Decision

Option **C**.

1. **The core is the single source of the key.** The compiled schema exposes `primary_key(entity) -> [column]` (in key order). No Go or Rust code outside that accessor writes the literal `"id"`.
2. **A key value** is an ordered list of column values. Its string form (used as map key and in error messages) is deterministic and unambiguous: components are length-prefixed, never joined with a separator that a value could contain.
3. **Public API.** For a single-column key the call sites keep their shape (`Get(ctx, "Quiz", id)`). For a composite key the same calls take a key map (`Get(ctx, "PostTag", Key{"post_id": p, "tag_id": t})`); passing a scalar to a composite entity is an error that names the columns.
4. **Mutations** (update and delete) use the full key in `WHERE`; a partial key is rejected before any SQL runs.
5. **Include and relation joins** use the relation's column list ([ADR-0018](0018-relations-and-referential-constraints.md)): one equality per column pair, combined with `AND`. Includes batch by tuple, with `(a, b) IN (...)` or an equivalent that keeps one parameter per value.
6. **Entities without a primary key** are readable but not updatable or deletable by identity; the error says so. (Tables from real databases may have none.) The explicit entity declaration `keyless;` opts into this behavior. Validation rejects both a primary key together with `keyless;` and the absence of both declarations.
7. **The identity map** keys on `(entity, key string)`.

## Consequences

- **The largest part of the work.** The Go API of mutations and the identity map change shape, and every test that uses `id` literals is reviewed.
- **Join tables lose their surrogate key** if the user wants, and a schema read from a database with composite keys works in the runtime.
- **The playground** (`playground-sql`) is updated with the rest: its table naming and key handling were duplicates of the engine's.

## Validation

(a) Existing single-`id` tests pass unchanged. (b) New tests for composite create, get, update, delete and include. (c) A test that a value containing the separator characters cannot collide with another key. (d) A `grep` check in CI that no non-test file contains the literal `"id"` outside the key accessor and the generated-code allowlist.
