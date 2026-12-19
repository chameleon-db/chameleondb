# PostgreSQL 16 reference corpus

Each SQL file describes an empty database. Run `make corpus` from the repository
root to check the pairs and load each example in isolation. The default uses
Docker Compose. For an external test server, follow DEVELOPERS.md and grant
the test role CREATEDB on the disposable instance. The integration suite
creates a fresh randomly named database ending in `_test` per case and drops
it after the test. The configured connection must also point to a `_test`
database.

The cycle needs an ALTER after both tables exist. The unsupported case also creates an index.

S5 compares every hand-authored `chm2` catalog projection, including the
unsupported list, against a read-only snapshot of public tables. The reader
uses PostgreSQL catalogs for column positions, types, nullability, defaults,
ordered keys and actions. The generated `naming exact;` file uses PascalCase
table names without singularization, preserves valid field names and uses
overrides for physical spellings. It infers belongs-to names from a single
`_id` column or the target and key columns. Logical names cannot be recovered.

Each supported round trip reads the database twice, checks byte equality of
the generated files and compares canonical storage in observed mode. The
`keyless` fixture regenerates an explicit `keyless;` with an empty primary key.
A column without a canonical type and any keys that depend on it are excluded
from supported storage. An unsupported default leaves the typed column in
storage with a null default. Check the findings to distinguish this from
a column without a default. A column can have both findings.
Report every expectation change in the stage handoff.

Sort tables and columns by name, unique keys and foreign keys lexicographically
by their column lists, and unsupported entries by (path, construct). Preserve
the order inside each key. Both action fields are required. Use null for the
catalog default, including explicit NO ACTION. Declared digests will distinguish
those cases. Unsupported objects appear only in the unsupported list, with a
table, table.column or table.object path and a nonempty detail.

| Stable construct | Catalog feature |
| --- | --- |
| `partitioned_table` | Partitioned root at the physical table path. Keep supported columns and keys, skip individual partitions. |
| `unsupported_type` | No canonical representation for the PostgreSQL type |
| `unsupported_default` | Unrepresentable default, identity or generated column |
| `check_constraint` | CHECK |
| `deferrable_foreign_key` | DEFERRABLE foreign key |
| `partial_index` | Index with a predicate |
| `exclusion_constraint` | EXCLUDE |
| `fk_match_full` | MATCH FULL |
| `set_null_column_list` | SET NULL or SET DEFAULT with a column list |

Record any change to the identifiers in the stage handoff. The 64-byte
rejection case belongs in DSL validation because PostgreSQL can truncate names.
