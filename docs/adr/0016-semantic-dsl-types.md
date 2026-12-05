# ADR-0016: Semantic, backend-neutral DSL types

- **Status:** Accepted (2026-12-05). All decisions are confirmed by the maintainer, including decisions 9 to 11, added after a review against the code.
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
| `timestamp` | An instant on the UTC timeline. Zone is not stored; clients may display it in any zone. Precision is the backend's (PostgreSQL: microseconds; finer input is truncated by the Go driver and rounded by PostgreSQL for text input) and is declared in [docs/types.md](../types.md) until a capability matrix exists ([ADR-0010](0010-backend-strategy-and-capability-declarations.md)). | `TIMESTAMPTZ` | `instant` |
| `date` | A calendar date, no time of day, no zone | `DATE` | `date` |
| `json` | A JSON value. Key order, duplicate keys and insignificant whitespace are **not** preserved; two values equal as JSON are equal. On a nullable field, SQL NULL (Go `nil`) and the JSON value `null` are different values (decision 11). | `JSONB` | `json` |
| `vector(n)` | Unchanged | `VECTOR(n)` | `vector(n)` |
| `[T]` | Unchanged: a list of `T`, for any `T` the DSL accepted before (nested lists included). Phase 1 adds `[date]` and `[json]` (`JSONB[]`, a list of separate JSON values, not a JSON array). | `T[]` | `array<T>` |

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
| `vector(n)`, `[T]` | none (unchanged) |

   `now()` means the current instant; it is not allowed on `date`.
5. **Existing databases are not altered.** Existing tables keep `INTEGER` and `TIMESTAMP` columns. A schema that says `int` while the column is `INTEGER` is a difference between the declared contract and the database; ChameleonDB does not hide it, and until a catalog front-end and drift report exist (E2-02) the release notes give the manual `ALTER TABLE ... TYPE` statements, with the warning that rewriting a large table takes locks. For `timestamp`, the notes state the zone in which existing values were written is the user's to decide (`USING col AT TIME ZONE 'zone'`).
6. **`introspect` reports what it cannot map.** It suggests a DSL type for each column and warns when the column does not meet the contract of that type:

   | PostgreSQL (`information_schema.columns.data_type`) | Suggested DSL type | Warning |
   |---|---|---|
   | `bigint` | `int` | none |
   | `integer`, `smallint` | `int` | the DSL `int` is 64-bit; the column is narrower |
   | `timestamp with time zone` | `timestamp` | none |
   | `timestamp without time zone` | `timestamp` | the DSL has no zone-less type; the column holds wall-clock readings |
   | `date` | `date` | none (before this ADR it was suggested as `timestamp`) |
   | `json`, `jsonb` | `json` | `json` only: the column keeps text and key order, the DSL `json` does not |
   | `real` | `float` | the DSL `float` is binary64; the column is binary32 |
   | `double precision`, `numeric`, `boolean`, `uuid`, `text`, `character varying`, `character` | `float`, `decimal`, `bool`, `uuid`, `string` | none |

   Any other type (arrays, `time`, `bytea`, enums, domains, ...) is listed as **unmapped**, in the text output and in `--json`, not folded into a nearby type. `introspect` reads `data_type` only, so lengths and precision (`varchar(n)`, `numeric(p,s)`) are not seen and not reported in phase 1; the documentation says so.
7. **Phase 2 is out of scope** and needs its own proposal: sizes and precision (`string(n)`, `decimal(p,s)`), a zone-less `local_datetime`, `time`, `bytes`, enums, smaller integers, identity or serial columns, generated columns, case-insensitive text. A type enters the DSL only with: a written contract, a mapping or a declared absence for each adapter, a default rule, a canonical name, an introspection rule and a test that round-trips values.
8. **One breaking release.** The type changes and the table-name rule (E1-17) ship in the same release as the canonical digest (E1-13), with migration notes. The vault re-hash happens once, under the final meaning of the types. The stored snapshots of old versions are re-hashed as they are; the digest then says `int64` even for a version that was applied as `INTEGER`. The release notes say so.
9. **Type names are contextual, not reserved.** A type keyword is a type only after the `:` of a field. In the name position of a field or a relation it is an ordinary name: `date: date`, `timestamp: timestamp`, `json: json`, `int: int` are valid. Before this ADR every type keyword was reserved everywhere (a field named `timestamp` or `int` failed to parse), so adding `date` and `json` as reserved words would have broken every schema with a field called `date` or `json`, and `introspect` produced an unparseable schema for such columns. Entity names and relation targets are unchanged. The modifiers (`primary`, `unique`, `nullable`, `default`), `entity` and `via` stay reserved; making them contextual is not needed by this ADR.
10. **Values in the Go runtime.** The contracts above are engine-neutral; the Go data-access layer maps them as follows. `int`: Go integers, read back as `int64`. `timestamp`: `time.Time` in any location; the instant is preserved, the location of the value read back is not part of the contract. `date`: `time.Time`, of which only the year, month and day **in the value's own location** are used; read back as midnight UTC of that date. `json`: any value `encoding/json` can encode, or `json.RawMessage` for raw JSON; read back decoded (`map[string]any`, `[]any`, `string`, `float64`, `bool`). Values that arrive through JSON (CLI, playground) are numbers in binary64, so `int` values beyond ±2^53 lose precision on that path; the Go API with `int64` does not. Filters on these types beyond what the round-trip tests need are tracked in E1-21.
11. **SQL NULL and JSON `null` are different.** On a nullable `json` field, Go `nil` writes SQL NULL and SQL NULL reads back as `nil`. The JSON value `null` is written only when passed explicitly as `json.RawMessage("null")` and reads back as the JSON value. A non-nullable `json` field rejects `nil` like any other type and accepts the JSON value `null`.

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
- Positive: type keywords stop being reserved names (decision 9), so fields called `date`, `timestamp` or `json` parse, and `introspect` output for such columns becomes valid.
- Negative: `[json]` maps to `JSONB[]`, which is rarely what a user wants (a JSON array is a single `json` value). It is allowed for completeness and documented.
- Neutral: `vector` still depends on an extension that the generator does not create (separate issue).

## Validation (what E1-18 must show)

- A table of every type with its contract and PostgreSQL mapping appears in [docs/types.md](../types.md) and matches the generator (a test compares them).
- A schema using each new type is migrated on PostgreSQL 16 and values round-trip through insert and read: the extreme `int` values (`-2^63`, `2^63-1`), a `timestamp` written with two different session zones that reads back as the same instant, a `date`, a `json` value with reordered keys.
- `introspect` reports each warning in decision 6, and an unmapped type, in the text output and in `--json`.
- Parser tests: each type keyword is accepted as a field name and as a relation name (decision 9), and a relation to an entity is not confused with a type.
- `[date]` and `[json]` round-trip; a nullable `json` field stores SQL NULL for `nil` and the JSON value `null` for `json.RawMessage("null")`, and the two read back differently (decision 11).
- A `timestamp` value with nanoseconds reads back at microsecond precision, as documented (truncated on the Go path, rounded for text input).
- The canonical vocabulary maps `int` → `int64` and `timestamp` → `instant`; golden digests under `chm1` are regenerated on purpose and reviewed.
- The release notes show the `ALTER TABLE` statements of decision 5, tested on a table created by v1.3.3.
