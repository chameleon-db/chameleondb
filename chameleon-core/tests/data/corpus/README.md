# PostgreSQL 16 reference corpus

Each SQL file describes an empty database. Run `make corpus` from the repository
root to check the pairs and load each example in isolation. The default uses
Docker Compose. For an external test server, follow DEVELOPERS.md and grant
the test role CREATEDB on the disposable instance. The integration suite
creates a fresh randomly named database ending in `_test` per case and drops
it after the test. The configured connection must also point to a `_test`
database.

The cycle needs an ALTER after both tables exist. The unsupported case also creates an index.

The hand-authored expectations specify planned chm2 catalog output. S0 checks
fixture structure and SQL loading. S5 will compare observed storage with these
expectations and with storage regenerated through the DSL. Logical names belong
to declared schemas only. Report every expectation change in the stage handoff.

Sort tables and columns by name, unique keys and foreign keys lexicographically
by their column lists, and unsupported entries by (path, construct). Preserve
the order inside each key. Both action fields are required. Use null for the
catalog default, including explicit NO ACTION. Declared digests will distinguish
those cases. Unsupported objects appear only in the unsupported list, with a
table, table.column or table.object path and a nonempty detail.

| Stable construct | Catalog feature |
| --- | --- |
| `check_constraint` | CHECK |
| `deferrable_foreign_key` | DEFERRABLE foreign key |
| `partial_index` | Index with a predicate |
| `exclusion_constraint` | EXCLUDE |
| `fk_match_full` | MATCH FULL |
| `set_null_column_list` | SET NULL or SET DEFAULT with a column list |

Record any change to the identifiers in the stage handoff. The 64-byte
rejection case belongs in DSL validation because PostgreSQL can truncate names.
