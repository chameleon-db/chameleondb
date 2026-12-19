# Types

ChameleonDB types are **semantic**: each one has a contract written without reference to a database engine, and the generator maps it to a PostgreSQL type. The decision and its reasons are in [ADR-0016](adr/0016-semantic-dsl-types.md). PostgreSQL is the only backend today.

## Types and their PostgreSQL mapping

The table between the markers is compared with the generator by the test `docs_type_table_matches_the_generator` (`chameleon-core/src/migration/type_map.rs`). Edit both together.

<!-- type-table:start -->
| DSL type | Contract | PostgreSQL | Canonical name |
|---|---|---|---|
| `uuid` | 128-bit identifier | `UUID` | `uuid` |
| `string` | Unbounded text, no length | `VARCHAR` | `string` |
| `int` | Signed 64-bit integer, from -9223372036854775808 to 9223372036854775807 | `BIGINT` | `int64` |
| `decimal` | Exact decimal, arbitrary precision, no declared scale | `NUMERIC` | `decimal` |
| `float` | IEEE 754 binary64 | `DOUBLE PRECISION` | `float64` |
| `bool` | `true` or `false` | `BOOLEAN` | `bool` |
| `timestamp` | An instant on the UTC timeline; the zone it was written in is not stored | `TIMESTAMPTZ` | `instant` |
| `date` | A calendar date: no time of day, no zone | `DATE` | `date` |
| `json` | A JSON value; key order, duplicate keys and whitespace are not kept | `JSONB` | `json` |
<!-- type-table:end -->

Compound types:

| DSL type | Contract | PostgreSQL | Canonical name |
|---|---|---|---|
| `vector(n)` | `n` single-precision floats (pgvector) | `VECTOR(n)` | `vector(n)` |
| `[T]` | A list of `T` | `T[]` (for example `[int]` → `BIGINT[]`, `[json]` → `JSONB[]`) | `array<T>` |

`[json]` is a list of separate JSON values (`JSONB[]`). A JSON array is a single `json` value; prefer `json` for it.

`vector(n)` needs the `vector` extension, which `migrate` does not create.

### PostgreSQL specifics

- `timestamp`: PostgreSQL stores microseconds. The Go driver truncates a `time.Time` to the microsecond before sending it (`.123456789` is stored as `.123456`); text input is rounded by PostgreSQL (`'...00.1234567+00'` is stored as `.123457`). Values read back are the same instant; the zone of the value you get is not part of the contract (the Go driver returns it in the process's local zone).
- `json`: stored as `JSONB`. `{"b": 1, "a": 2}` reads back as `{"a": 2, "b": 1}`; the last of two duplicate keys wins.
- `string` is `VARCHAR` without a length, which PostgreSQL treats like `TEXT`.

## Defaults

One kind of default per type. There are no other default functions.

| Type | Allowed defaults |
|---|---|
| `uuid` | `uuid()` (also spelled `uuid_v4()`) |
| `string` | a string literal |
| `int` | an integer literal in the 64-bit range |
| `decimal`, `float` | an integer or decimal literal |
| `bool` | `true`, `false` |
| `timestamp` | `now()`, the current instant |
| `date`, `json` | none |
| `vector(n)`, `[T]` | none |

`check` and `migrate` reject any other combination. A literal outside the range of its type (for example `default 9223372036854775808` on an `int`) is a parse error.

### String literals

A string literal is written between double quotes. Since v1.4.0 these escapes are decoded, and the database stores the decoded value:

| Escape | Value |
|---|---|
| `\"` | `"` |
| `\\` | `\` |
| `\n`, `\r`, `\t` | line feed, carriage return, tab |

Any other backslash sequence (`\p`, `\u0041`, `\0`) is a parse error, so a Windows path is written `"C:\\temp"`. A single quote needs no escape (`"it's"`). Before v1.4.0 nothing was decoded: `"a\"b"` stored `a\"b` with its backslash.

## Names

Type keywords are types only after the `:` of a field. Anywhere a field or relation name goes, they are ordinary names: `date: date`, `json: json nullable` and `timestamp: timestamp default now()` are valid. Entity names and relation targets cannot be type keywords; a lower-case word after `:` is read as a type (`a: date,`), a capitalised one as an entity (`b: Date,`).

## Values in the Go runtime

| Type | Write | Read back |
|---|---|---|
| `int` | Go integer types | `int64` |
| `timestamp` | `time.Time`, any location | `time.Time`, same instant |
| `date` | `time.Time`; only its year, month and day **in its own location** are used | `time.Time` at midnight UTC of that date |
| `json` | any value `encoding/json` can encode, or `json.RawMessage` | decoded: `map[string]any`, `[]any`, `string`, `float64`, `bool` |

On a nullable `json` field, `nil` writes SQL NULL and SQL NULL reads back as `nil`. The JSON value `null` is written only with `json.RawMessage("null")`; it is a different value from SQL NULL.

Values that reach ChameleonDB as JSON text (the CLI and the playground) are decoded as binary64 numbers, so an `int` beyond ±2^53 (9007199254740992) loses precision on that path. The Go API with `int64` keeps every value.

Query filters on `timestamp`, `date` and `json` values are limited; see backlog item E1-21.

## Introspection

`chameleon introspect` suggests a type for each column of an existing database. It reads PostgreSQL catalog types. Arrays of mapped types use `[T]`. Length or precision on `varchar(n)` and `numeric(p,s)` triggers a warning because the DSL cannot retain those limits. Supported literal defaults, `now()`, `CURRENT_TIMESTAMP` and `gen_random_uuid()` are translated to DSL defaults. A generated column or an unrecognized default gets a warning in the file. Expressions are never executed.

### PostgreSQL 16 catalog mapping

`TestIntrospectPostgresTypeMatrix` in
[the integration suite](../chameleon/tests/integration/introspect_scope_test.go)
checks the observed types, findings, generated declarations and type notes.
The catalog can represent more types than the DSL can declare. A warning
means the suggested declaration changes some aspect of the original column.
An `unsupported_type` finding excludes the column from supported storage.

| PostgreSQL | Observed type or finding | Generated DSL | Reason |
|---|---|---|---|
| `smallint` | `int16` | `int` with warning | The DSL widens the signed 16-bit value to 64 bits. |
| `integer` | `int32` | `int` with warning | The DSL widens the signed 32-bit value to 64 bits. |
| `bigint` | `int64` | `int` | Both use signed 64-bit integers. |
| `serial` | `int32` | `int` with warning | PostgreSQL exposes an integer and a sequence default, so the width changes and the default gets `unsupported_default`. |
| `bigserial` | `int64` | `int` | The bigint width matches but the sequence default gets `unsupported_default`. |
| `text`, unbounded `varchar` | `string` | `string` | Both hold unbounded text. |
| `varchar(n)` | `unsupported_type` | `string` with warning | The model cannot preserve the length limit. |
| `char(n)` | `unsupported_type` | `string` with warning | A string cannot preserve fixed width and padding. |
| `numeric(p,s)` | `unsupported_type` | `decimal` with warning | The model has no declared precision or scale. |
| Unbounded `numeric` | `decimal` | `decimal` | No precision or scale needs to be retained. |
| `real` | `unsupported_type` | `float` with warning | The model has binary64 but no binary32 type. |
| `double precision` | `float64` | `float` | Both use binary64. |
| `boolean` | `bool` | `bool` | The Boolean values map directly. |
| `uuid` | `uuid` | `uuid` | Both represent a 128-bit UUID. |
| `date` | `date` | `date` | Both represent a calendar date. |
| `timestamp without time zone` | `local_datetime` | `timestamp` with warning | The catalog preserves local time while the DSL describes an instant. |
| `timestamptz` | `instant` | `timestamp` | Both identify an instant. |
| `json` | `unsupported_type` | `json` with warning | The DSL uses JSONB semantics and loses original text and key order. |
| `jsonb` | `json` | `json` | The DSL uses PostgreSQL JSONB semantics. |
| `bytea` | `bytes` | `string` placeholder | The catalog preserves the binary type but the DSL lacks a bytes type. |
| Arrays | `array<T>` or `unsupported_type` | `[T]` for mapped elements | The reader applies the element mapping recursively, so `integer[]` retains `array<int32>` with a widening warning and `varchar(3)[]` gets `unsupported_type`. |

Columns without a DSL mapping are listed in `data.unmapped` and receive a
`string` placeholder with a review comment. An unsupported default or
generation rule gets `unsupported_default` separately from the type finding.
Review both findings and type notes before using the file.

## Existing databases

`migrate` creates tables and never alters them. A table created before v1.4.0 keeps `INTEGER` for `int` and `TIMESTAMP` (without zone) for `timestamp`. See the CHANGELOG migration notes for the `ALTER TABLE` statements that bring such columns to the current contracts.
