# ADR-0017: Storage names and naming policy

- **Status:** Accepted (2026-12-19). Proposed on 2026-12-15 with directions confirmed by the maintainer (decisions R2, R3, R4, R8 of the v1.5 plan). Implemented and verified in v1.5.0-alpha.
- **Date:** 2026-12-15
- **Related:** [ADR-0002](0002-honest-claims-policy.md), [ADR-0005](0005-canonical-schema-digest.md), [ADR-0008](0008-schema-source-dsl-vs-sql-first.md), [ADR-0016](0016-semantic-dsl-types.md), [ADR-0018](0018-relations-and-referential-constraints.md), issues #117, #118

## Context

The name of a table is derived, not declared. `entity_to_table` (`chameleon-core/src/sql/naming.rs`) takes the entity name, converts it to snake_case and pluralizes the last word with an English rule set. Facts verified in the code:

- **One implementation.** Go calls the Rust function through the FFI (`EntityToTable`, `TableToEntity`). Both the migration generator and the runtime (queries, mutations, playground) use it.
- **The rule is English only.** `Quiz` gave `quizs` (fixed in #117 with a dictionary). `Cancion` gives `cancions`, `Leccion` gives `leccions`, `Papel` gives `papels`. A dictionary cannot fix this: the rules of Spanish differ from those of English, and a project may name entities in any language.
- **Columns have no mapping.** A column is the field name. `createdAt` cannot be a field name in practice, because the DDL emits identifiers unquoted (PostgreSQL folds them to lower case) while the runtime quotes them after folding (`quote_ident` lowers the name and accepts only ASCII letters, digits and `_`). The two paths agree only by that accident.
- **The canonical model already stores names.** `storage.tables[].name` and `logical.entities[].table` exist in `chm1`. The DSL has no way to set them.
- **Real databases do not follow our rule.** A table may be `user` (singular, and a reserved word), `Order` (quoted, mixed case), `tbl_clientes` or `Producto`. For drift and introspection (E2) the DSL must be able to name any table and column that PostgreSQL allows, or the report says "unsupported" for most real databases.

## Options considered

### Q1. Where does the naming rule live?

- **A. Keep it in the tool, add more dictionaries.** No schema change. The rule stays implicit, so two versions of the tool can name the same entity differently, and the schema does not say what it means.
- **B. The schema states its naming strategy** and the strategy is part of the digest. A different tool version cannot silently rename tables.

### Q2. Which strategies?

- **A. Only `plural` (today's rule).**
- **B. `plural` and `exact`.** `exact` is the snake_case of the entity name with no pluralization. It fits Spanish and any language, and it is predictable: what you write is what you get.
- **C. Per-language pluralizers now.** Large and never complete; deferred until there is demand.

### Q3. Can a single table or column be named explicitly?

- **A. No.**
- **B. Yes: `@table("...")` on an entity and `@column("...")` on a field.** Needed to describe existing databases and to escape the strategy where it fails.

### Q4. How are identifiers written in SQL?

- **A. As today:** unquoted in the DDL, folded and restricted in the runtime.
- **B. Always quoted, case preserved, in DDL and runtime from one function.** Needed for `exact` names, reserved words (`user`, `order`, `group`) and existing mixed-case databases.

## Decision

1. **The schema declares a naming strategy.** `naming plural;` or `naming exact;` at the top of the file, before any entity. A schema with no declaration is treated as `plural` and the canonical model records it, so the digest does not depend on a default that could change. `chameleon init` writes the declaration explicitly and asks whether names are in Spanish (it then proposes `exact`). *(Confirmed: R2.)*
2. **Strategies.** `plural` is today's rule in `naming.rs` (English), including the #117 changes. `exact` converts to snake_case and nothing else. No other strategy exists in v1.5.
3. **Explicit names.** `@table("name")` placed before the entity and `@column("name")` after the field type override the derived name. A name is a non-empty string up to 63 bytes. *(Confirmed: R3.)*
4. **Identifiers are always quoted and case is preserved**, in the DDL and in every runtime statement, through one function. A name may contain any character PostgreSQL accepts in a quoted identifier except NUL and a double quote, and must fit in 63 bytes. *(Confirmed: R4.)* The old restriction to ASCII and the folding to lower case are removed.
5. **Collisions are errors at validation.** Two entities that resolve to the same table, or two fields of an entity that resolve to the same column, are rejected with both paths in the message.
6. **The canonical model records the strategy and explicit names**, and the format becomes `chm2` ([ADR-0018](0018-relations-and-referential-constraints.md) also needs it). `logical.entities[].table` and `storage.tables[].name` keep their meaning; a new `logical.naming` carries the strategy.
7. **Introspection emits overrides.** When the strategy would not reproduce the table or column name found in the database, the generated schema carries `@table`/`@column`. A schema produced from a database and compared with its own canonical form has no naming difference.
8. **Go keeps no naming logic.** It asks the core, as today, now with the schema in hand (the strategy and overrides come from the loaded schema, not from a global function).
9. **No automatic renaming.** Migrations stay create-only. A schema whose names changed (for example moving from `plural` to `exact`, or the `quizs` fix of #117) creates new tables next to the old ones; `plan`/`migrate --dry-run` tells the user (E3 adds the real rename plan).

**Clarifications (2026-12-17).** Decision 6: `logical.fields` records every data field with its column, sorted by `(entity, name)`, and `logical.naming` records the strategy. A logical field rename changes the digest, as a relation rename does (ADR-0005 decision 8). Decision 7: the schema generated from a database uses strategy `exact`; logical names of inferred entities are derived deterministically and are not part of any database comparison, which compares `storage` only (ADR-0005 decision 6).

## Consequences

- **Breaking, once.** Digests change (`chm2`), table names resolve through the schema, and quoting changes the DDL text. All of it ships in v1.5.0-alpha with one migration guide. Nothing created by v1.4 is altered.
- **Honest limit:** `plural` stays English only. The documentation says so, and `exact` is the recommended path for other languages.
- **The runtime needs the schema to name a table.** The playground and any code that called `EntityToTable` without a schema change to pass one.
- **The corpus gains cases:** reserved words, mixed case, accents, a name of 63 bytes, a name of 64 (rejected).

## Validation

(a) Every name in the corpus round-trips: database → schema → canonical equals the canonical of the database. (b) Golden vectors for each strategy and for explicit names. (c) A property test: for any entity name and strategy, `table_to_entity(entity_to_table(x)) == x` where the strategy defines an inverse, and the rule is declared as lossy where it does not. (d) Integration test: create, query, insert, update and delete on `"user"`, `"Order"` and an accented name.
