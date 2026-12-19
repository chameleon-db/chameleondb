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

| PostgreSQL | Suggested type | Warning |
|---|---|---|
| `bigint` | `int` | |
| `integer`, `smallint` | `int` | the DSL `int` is 64-bit; the column is narrower |
| `timestamp with time zone` | `timestamp` | |
| `timestamp without time zone` | `timestamp` | the column holds wall-clock readings; the DSL `timestamp` is an instant |
| `date` | `date` | |
| `jsonb` | `json` | |
| `json` | `json` | the column keeps text and key order; the DSL `json` does not |
| `real` | `float` | the DSL `float` is binary64; the column is binary32 |
| `double precision` | `float` | |
| `numeric` | `decimal` | |
| `boolean` | `bool` | |
| `uuid` | `uuid` | |
| `text`, `character varying`, `character` | `string` | |

Any other type is **unmapped**: the column is written as `string` with a comment, and listed in the summary and in `--json` (`data.unmapped`). Review the output before using it.

The observed catalog and the generated DSL have different roles. For example,
PostgreSQL `integer` has canonical type `int32` and gets a warning when
suggested as DSL `int`. PostgreSQL `json` has no equivalent to preserve its
text semantics, so it also gets `unsupported_type`. An unknown default
or column generation rule gets `unsupported_default`. Read both findings
and type notes before using the generated file.

## Existing databases

`migrate` creates tables and never alters them. A table created before v1.4.0 keeps `INTEGER` for `int` and `TIMESTAMP` (without zone) for `timestamp`. See the CHANGELOG migration notes for the `ALTER TABLE` statements that bring such columns to the current contracts.
