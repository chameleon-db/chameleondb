# ADR-0018: Relations are constraint declarations; keys may be composite

- **Status:** Accepted (2026-12-19). Proposed on 2026-12-15 with directions confirmed by the maintainer (decisions R5, R6, R7, R8). Implemented and verified in v1.5.0-alpha.
- **Date:** 2026-12-15
- **Related:** [ADR-0005](0005-canonical-schema-digest.md), [ADR-0008](0008-schema-source-dsl-vs-sql-first.md), [ADR-0016](0016-semantic-dsl-types.md), [ADR-0017](0017-storage-names-and-naming-policy.md), [ADR-0019](0019-row-identity-in-the-runtime.md), issues #116, #119

## Context

Verified in the code at the v1.4.1 base:

- **Only has-many creates a foreign key.** `Owner.items: [Item] via owner_id` puts `FOREIGN KEY (owner_id) REFERENCES owner(id)` on `item`. A belongs-to alone creates none. Since v1.4.0 the typechecker resolves a belongs-to key (explicit key, the `via` of a has-many pointing back, or a field `<relation>_id`) and rejects a missing or mistyped key, but still emits no constraint. A schema written with belongs-to only generates four tables without a single `FOREIGN KEY`, with no warning.
- **Creation order looks only at has-many** (`topo_sort`), and a cycle of has-many, or a self-referencing has-many, is an error. Cycles made only of belongs-to are allowed, because nothing was emitted for them.
- **A foreign key always has one column and always references `id`.** Every `foreign_key` use in the core (38 places) assumes one column. There is no `ON DELETE` or `ON UPDATE`.
- **Keys are single.** `unique` is a field modifier; two `primary` fields are `MultiplePrimaryKeys`. A table cannot express "unique per tenant" (`unique (tenant_id, slug)`), a join table without a surrogate `id`, or a foreign key to a composite key.
- **The canonical model already can.** `primary_key: Vec<String>`, `unique: Vec<Vec<String>>` and `ForeignKey { columns, referenced_columns, referenced_table }` are lists. The introspector (`pkg/engine/introspect`) cannot read them yet: it returns no foreign keys and treats a composite `UNIQUE` as one key per column (the two blockers noted for E2-02).
- **The Go runtime identifies a row by `id`** ([ADR-0019](0019-row-identity-in-the-runtime.md)).

## Options considered

### Q1. Does a belongs-to create a constraint?

- **A. No; warn when it is missing.** Smallest change; the schema still says one thing and the database holds another.
- **B. Yes.** A relation with a resolved key is a constraint declaration. Belongs-to and has-many are two views of the same foreign key: declaring both yields one constraint (the canonical model deduplicates), and declaring them with different columns, target or action is an error.

### Q2. Cycles and self-reference

- **A. Keep them forbidden.** `Category.parent` and mutual references stay impossible, and the user has to drop the constraint.
- **B. Allow them** by emitting the constraints that close a cycle (and every self-reference) as separate `ALTER TABLE ... ADD CONSTRAINT` statements after all tables exist, each guarded so that rerunning the migration is a no-op; the rest stay inside `CREATE TABLE`. This does not break the create-only rule: no existing table or column is altered or dropped.

### Q3. Referential actions

- **A. None.** PostgreSQL's default (`NO ACTION`) applies.
- **B. `on delete` / `on update` with `cascade`, `restrict`, `set null`, `set default` and `no action`.** Absent means the engine default and is recorded as absent in the canonical model, so adding the clause later is a visible change.

### Q4. Composite keys

- **A. Only a composite `unique`.**
- **B. Composite `unique`, composite primary key and composite foreign key, and a foreign key may reference any unique key of the target, not only `id`.**

## Decision

1. **A relation with a resolved key creates its foreign key.** Declaring both sides is allowed and produces one constraint; a contradiction is a validation error naming both declarations. The "declare both sides" rule of the documentation is removed. *(R5.)*
2. **Constraints that close a cycle, and self-references, are emitted after the tables** as guarded `ALTER TABLE ... ADD CONSTRAINT`. Guard: the statement runs only if `pg_constraint` has no constraint with that name on that table. Constraint names are deterministic (`<table>_<columns>_fkey`, shortened with a hash when over 63 bytes) so the guard and the introspector agree. The creation order sorts by every relation, not only has-many; ties resolve by name. *(R5.)*
3. **Referential actions.** `on delete <action>` and `on update <action>` after a relation's `via`/key. They are stored in the canonical foreign key as optional `on_delete`/`on_update`. *(R6.)*
4. **Composite keys.**
   - Entity-level `unique (a, b);` (several allowed) and `primary (a, b);` replace nothing: the field modifiers `unique` and `primary` stay valid for a single column. A field `primary` together with an entity-level `primary` is an error.
   - A relation names its key with a list: `via (tenant_id, quiz_id)`, and the target columns with `references (tenant_id, id)` when they are not the target's primary key. The key must match the referenced columns in count and types; the referenced columns must be the target's primary key or one of its `unique` constraints, otherwise validation fails.
   - Types are checked column by column with the same rule as v1.4.0 (a key column's type equals the referenced column's type). *(R7.)*
5. **`through` (many-to-many) is out of scope.** It stays "unsupported" in the canonical model and gets its own issue; it can later desugar to a join table with a composite primary key, which this ADR makes possible.
6. **Canonical format `chm2`.** The foreign-key list grows `on_delete`/`on_update`; the format string changes, and so does the digest of every schema, because belongs-to now contributes constraints. The CLI recalculates the digest of recorded versions on the next `migrate --apply`, as v1.4.0 did, and the release carries a migration guide. *(R8.)*
7. **Introspection reads all of it:** composite `UNIQUE` as one key, composite `PRIMARY KEY`, foreign keys with several columns, their referenced columns and their actions. Anything outside the subset (deferrable constraints, `MATCH FULL`, partial indexes, exclusion constraints, check constraints) is reported under `unsupported`, never dropped silently.
8. **Still create-only.** An existing table is not altered to add a missing constraint; a plan reports the difference (E3 turns it into a change).

Clarification (2026-12-18): a self-reference is emitted inline in CREATE TABLE, because PostgreSQL accepts a table referencing itself. Only constraints that close a cycle between two or more tables are deferred, and the same-run rule of decision 8 applies to those.

**Clarifications (2026-12-17).** Decision 3: absent actions are serialized as `null` and explicit ones as lowercase strings (`"no action"`, `"restrict"`, `"cascade"`, `"set null"`, `"set default"`). Declared digests distinguish absent from explicit `no action`; a comparison against a catalog treats them as equal, because the catalog records one code for both. Column-list forms of `SET NULL` and `SET DEFAULT` are unsupported. Decision 4: `logical.relations` carries ordered `source_columns` and `target_columns` (null when unresolved). Decisions 2 and 8: a deferred constraint is added only to a table created by the same run, decided at run time inside the migration's transaction; for a pre-existing table the difference is reported and nothing is altered.

## Consequences

- **Breaking, once:** digests (`chm2`), SQL (new foreign keys), and the removal of the has-many cycle error. v1.5.0-alpha only.
- **A schema that had belongs-to without has-many now gets constraints,** so an existing database with orphan rows fails when the constraint is added. Create-only migrations never add them to tables that already exist, so the failure appears only on new databases; the guide says so.
- **The typechecker rules shrink** (the cycle and self-reference errors go), and a few grow (composite arity, referenced columns must be unique, action validity).
- **`order` of statements changes** for every migration that has a cycle-closing constraint.

## Validation

(a) Corpus databases with composite keys, cycles, self-references and actions introspect, regenerate and compare with no difference. (b) Property: the canonical form does not change if a relation is declared from one side or from both. (c) Running the same migration twice changes nothing. (d) Golden vectors for each construct. (e) Integration tests with deletes that cascade, restrict and set null.
