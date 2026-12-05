# ADR-0016: Semantic, backend-neutral DSL types

- **Status:** Proposed. Decision 1 (`int` is 64-bit) is confirmed by the maintainer; the others are the recommended options and wait for confirmation.
- **Date:** 2026-12-05
- **Related:** [ADR-0002](0002-honest-claims-policy.md), [ADR-0005](0005-canonical-schema-digest.md), [ADR-0008](0008-schema-source-dsl-vs-sql-first.md), [ADR-0010](0010-backend-strategy-and-capability-declarations.md), backlog E1-17, E1-18, E1-19

## Context

The DSL types were chosen by looking at PostgreSQL. Their meaning is whatever the generator emits today:

| DSL | Emitted (PostgreSQL) | What a user would expect |
|---|---|---|
| `int` | `INTEGER` (32-bit) | An ordinary whole number. Application code (Go `int`, JSON numbers, counters, epoch values) is 64-bit, so an insert can fail with "out of range" on a value the application considers valid. |
| `timestamp` | `TIMESTAMP` (no time zone) | A point in time. Without a zone the database stores a wall-clock reading; the same value written by two clients with different session zones is two different instants. |
| (none) | | A calendar date, a JSON document. Users use `string` for both. |

Three facts shape the decision:

- **The generator is create-only.** It emits `CREATE TABLE IF NOT EXISTS` and never `ALTER` (`migration/generator.rs`). Changing what `int` emits changes new tables only; existing tables keep their columns.
- **The canonical digest names meanings** ([ADR-0005](0005-canonical-schema-digest.md), decision 5): today `int` is `int32` and `timestamp` is `local_datetime`. When the DSL changes meaning, the mapping in one file (`canonical/vocabulary.rs`) changes and digests of affected schemas change. No digest has been stored in a vault yet (E1-13 is not released), so the change is free now and costs a re-hash later.
- **ADR-0010** makes the generator mapping the seam between the DSL and a backend. A DSL type is therefore a contract that each adapter must meet or declare it cannot.

## Options considered

### Q1. What is `int`?

- **A. Keep `int` at 32 bits and add `int64` (or `bigint`).** No behavior change; the DSL keeps a vocabulary that mirrors engine sizes.
- **B. `int` is 64-bit; a smaller integer, if ever needed, is a later, explicit type.** One name for the common case; existing 32-bit columns are not altered.
- **C. As B, and also add `int32` now.** More choice before there is a demonstrated need.

### Q2. What is `timestamp`?

- **A. `timestamp` is an instant (PostgreSQL `TIMESTAMPTZ`).** The name says "a moment"; a zone-less reading needs its own name later.
- **B. Keep `timestamp` as zone-less and add `timestamptz`.** No change for current users; the common case needs the longer, engine-flavoured name.
- **C. Both types now (`timestamp` as instant and `local_datetime`).** More surface in a first phase.

### Q3. Which new types in phase 1?

- **A. `date` and `json` only** (the backlog proposal).
- **B. A larger set now** (`time`, `bytes`, enums, sized strings, `decimal(p,s)`).
- **C. None; keep the vocabulary closed until the digest ships.**

### Q4. Defaults for the new and changed types

- **A. One default per type, no new function names** (matrix below). `date` and `json` have none in phase 1.
- **B. Allow literals for `date` and `json`** (`default "2026-01-01"`, `default "{}"`). Needs string-to-type validation in the type checker and an escape rule for strings that does not exist yet (E1-13 handoff, problem 6).
- **C. `now()` also on `date`.** Reuses a name, but the meaning (current date in which zone?) is exactly what this ADR is trying to remove.

## Decision

Adopt **B for `int`, A for `timestamp`, A for the new types and A for defaults.**

1. **DSL types are semantic.** Each type has a contract written in engine-neutral terms. The generator's mapping per backend is the only place where an engine type appears. A backend that cannot meet a contract says so in its capability matrix ([ADR-0010](0010-backend-strategy-and-capability-declarations.md)); it does not silently approximate.
2. **Phase 1 vocabulary** (this release):

| DSL type | Contract | PostgreSQL | Canonical name (`chm1`) |
|---|---|---|---|
| `uuid` | 128-bit identifier | `UUID` | `uuid` |
| `string` | Unbounded text. No length. | `VARCHAR` (unchanged) | `string` |
| `int` | Signed 64-bit integer | `BIGINT` | `int64` |
| `decimal` | Exact decimal, arbitrary precision, no declared scale | `NUMERIC` | `decimal` |
| `float` | IEEE 754 binary64 | `DOUBLE PRECISION` | `float64` |
| `bool` | true or false | `BOOLEAN` | `bool` |
| `timestamp` | An instant on the UTC timeline. Zone is not stored; clients may display it in any zone. Precision is the backend's (PostgreSQL: microseconds) and is declared in its capability matrix. | `TIMESTAMPTZ` | `instant` |
| `date` | A calendar date, no time of day, no zone | `DATE` | `date` |
| `json` | A JSON value. Key order, duplicate keys and insignificant whitespace are **not** preserved; two values equal as JSON are equal. | `JSONB` | `json` |
| `vector(n)` | Unchanged | `VECTOR(n)` | `vector(n)` |
| `array<T>` | Unchanged | `T[]` | `array<T>` |

   `string` keeps `VARCHAR`: `TEXT` and unbounded `VARCHAR` behave the same in PostgreSQL, and changing it would alter nothing but the digest.
3. **The canonical vocabulary is wider than the DSL.** It may name types that the DSL cannot declare (`int32`, `int16`, `local_datetime`, `time`, `bytes`), so that a catalog front-end (E2-02) can report a database column honestly instead of mapping it to the nearest DSL type. This answers the open question of the E1-12 handoff: `local_datetime` stays in the canonical vocabulary, and the DSL `timestamp` becomes `instant`.
4. **Defaults matrix.** One default per type; no new function names.

| Type | Allowed defaults |
|---|---|
| `uuid` | `uuid()` |
| `string` | string literal |
| `int` | integer literal |
| `decimal`, `float` | integer or decimal literal |
| `bool` | `true`, `false` |
| `timestamp` | `now()` |
| `date`, `json` | none in phase 1 |
| `vector`, `array` | none (unchanged) |

   `now()` means the current instant; it is not allowed on `date`.
5. **Existing databases are not altered.** Existing tables keep `INTEGER` and `TIMESTAMP` columns. A schema that says `int` while the column is `INTEGER` is a difference between the declared contract and the database; ChameleonDB does not hide it, and until a catalog front-end and drift report exist (E2-02) the release notes give the manual `ALTER TABLE ... TYPE` statements, with the warning that rewriting a large table takes locks. For `timestamp`, the notes state the zone in which existing values were written is the user's to decide (`USING col AT TIME ZONE 'zone'`).
6. **`introspect` reports what it cannot map.** `bigint` → `int`; `integer` and `smallint` → `int` **with a warning** that the DSL `int` is 64-bit; `timestamptz` → `timestamp`; `timestamp without time zone` → `timestamp` **with a warning** that the DSL has no zone-less type; `date` → `date`; `json` and `jsonb` → `json`. Any other type is listed as unmapped in the output (and in `--json`), not folded into a nearby type.
7. **Phase 2 is out of scope** and needs its own proposal: sizes and precision (`string(n)`, `decimal(p,s)`), a zone-less `local_datetime`, `time`, `bytes`, enums, smaller integers, identity or serial columns, generated columns, case-insensitive text. A type enters the DSL only with: a written contract, a mapping or a declared absence for each adapter, a default rule, a canonical name, an introspection rule and a test that round-trips values.
8. **One breaking release.** The type changes and the table-name rule (E1-17) ship in the same release as the canonical digest (E1-13), with migration notes. The vault re-hash happens once, under the final meaning of the types. The stored snapshots of old versions are re-hashed as they are; the digest then says `int64` even for a version that was applied as `INTEGER`. The release notes say so.

## Assumptions

| Assumption | If it is false |
|---|---|
| The project is alpha and few installed databases depend on `int` being 32-bit or `timestamp` being zone-less. | A larger base means more weight on the migration notes and a case for a `--legacy-types` bridge, which this ADR does not provide. |
| Most `timestamp` columns hold moments (created, updated, expires). | Users with wall-clock readings (opening hours) need `local_datetime` sooner than phase 2. |
| `date` and `json` without defaults is enough for a first use. | Option B for defaults, with the string-escape rule decided first. |
| PostgreSQL stays the only generator until the type contracts are written down. | Each new adapter must publish its mapping table against this one. |
| `JSONB` is acceptable as `json`. Plain `JSON` (text preserved) is not offered. | A need for byte-exact documents appears and gets its own type. |

## Consequences

- Positive: values the application produces fit the column; the meaning of `timestamp` no longer depends on a session setting; two common types stop being stored as `string`; each type has a contract that a second engine can be checked against.
- Positive: the digest, the type mapping and introspection use one vocabulary.
- Negative: **breaking for new tables.** The same `.cham` produces different columns after the upgrade. A schema applied before and a schema applied after differ in the database, and ChameleonDB does not alter the old one.
- Negative: `INTEGER` columns that are foreign keys to a `BIGINT` primary key (or the reverse) work, but join performance and index size differ; the notes mention it.
- Negative: `timestamp` without a zone cannot be declared until phase 2.
- Negative: the mutation and query layers must accept `time.Time` for `timestamp` and `date`, and a JSON value for `json`; that includes the filter gaps of E1-21.
- Neutral: `vector` still depends on an extension that the generator does not create (separate issue).

## Validation (what E1-18 must show)

- A table of every type with its contract and PostgreSQL mapping appears in the docs and matches the generator (a test compares them).
- A schema using each new type is migrated on PostgreSQL 16 and values round-trip through insert and read: the extreme `int` values (`-2^63`, `2^63-1`), a `timestamp` written with two different session zones that reads back as the same instant, a `date`, a `json` value with reordered keys.
- `introspect` reports each warning in decision 6, and an unmapped type.
- The canonical vocabulary maps `int` → `int64` and `timestamp` → `instant`; golden digests under `chm1` are regenerated on purpose and reviewed.
- The release notes show the `ALTER TABLE` statements of decision 5, tested on a table created by v1.3.3.
