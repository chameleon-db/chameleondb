# ADR-0005: Canonical schema digest as the first technical deliverable

- **Status:** Accepted (revised by the E1-12 spike) for declared schemas. Comparison with live databases stays Proposed until a catalog front-end exists (see Decision 6).
- **Date:** 2026-10-24; revised 2026-12-04
- **Related:** [ADR-0004](0004-git-as-history-substrate.md), [ADR-0008](0008-schema-source-dsl-vs-sql-first.md), [ADR-0010](0010-backend-strategy-and-capability-declarations.md), [vision-and-foundations §5](../vision-and-foundations.md), spike report [E1-12](../spikes/e1-12-canonical-digest.md)

## Context

Schema identity (`schema_digest`) underpins versioning, drift comparison, change history and any future signature scheme. Today:

- the vault hashes the raw schema text with SHA-256, so comments, whitespace or reordering change the hash while the meaning stays the same;
- the core represents fields and relations with unordered maps (outputs are now sorted, E1-04), and the parser does not keep declaration order;
- there is no identifier for the canonical format, so a future change to hashing rules would be ambiguous.

A digest identifies content. It is not a signature: anyone who can rewrite a schema can also recompute its digest.

## Options considered

1. Hash the **source text**.
2. Hash a **canonical form of the parsed model** (ordered, normalised, versioned).
3. Hash a **normalised catalog model** obtained by introspecting a live database (useful for drift, not for declared schemas).

## Decision

Adopt option 2 for declared schemas, and make the same canonical model the target of a future catalog front-end (option 3), so that declared and observed schemas are compared on one model.

1. **Document.** The canonical form has four members: `format`, `storage` (tables, columns, types, nullability, defaults, primary key, unique keys, foreign keys: what a database holds), `logical` (entity names and relations: what only ChameleonDB holds) and `unsupported` (every construct of the input outside the subset, as `{construct, detail, path}`).
2. **Identity.** The digest covers the whole document, `unsupported` included. Nothing from the input is dropped silently: it is either modelled or listed, and both are hashed. Inputs that cannot be represented faithfully (names that collide after case folding, storage names the database would change) have no digest; they are errors.
3. **Encoding.** Compact UTF-8 JSON with object keys sorted, no insignificant whitespace and **no JSON numbers** (numbers are strings). For this shape the output is the RFC 8785 (JCS) form without a JCS library; the property is enforced by a test. A general JCS implementation was not adopted because the hard parts of JCS (float formatting, UTF-16 key order) do not arise.
4. **Digest string.** `chm1:sha256:<64 lower-case hex>`. `chm1` identifies the canonical format: the encoding *and* the meaning of every canonical value. Any incompatible change to either needs a new format id. The document also contains `"format":"chm1"`.
5. **Vocabulary in one place.** Canonical types name meanings, not DSL keywords and not engine types (ADR-0010): `uuid`, `string`, `int32`, `decimal`, `bool`, `local_datetime`, `float64`, `vector(n)`, `array<T>`. When the DSL's types change meaning (E1-19), the mapping changes and affected digests change, which is correct; the format id does not.
6. **Database comparison** is a structural diff of the `storage` sections, not a digest equality: a database cannot hold `logical` names, and a list of differences is what drift needs. It requires a **catalog front-end** that builds the canonical model from the catalog. The current path (introspection → `.cham` → parser) is not adequate: the spike found it loses defaults, foreign keys, array element types and type parameters, and reports a composite unique key as per-column unique keys, so different databases can get the same identity.

### Answers to the open questions

- **Semantic orderings.** Not semantic: tables, columns, unique keys, foreign keys, relations, unsupported items (all sorted). Semantic: the order of columns inside a key. Column declaration order is already lost by the parser and nothing in ChameleonDB depends on it.
- **Identifier case and quoting.** Storage names are the names the database will hold: ASCII lower case, as PostgreSQL folds the unquoted names the generator emits. Names that collide after folding, or exceed the storage length limit (63 bytes for PostgreSQL), are errors. Logical names keep their case. The length limit belongs to the adapter's capabilities once a second engine exists (ADR-0010).
- **Defaults.** `{kind, value}` with `kind` in `function`, `string`, `number`, `bool` and `value` always a string. Aliases converge (`uuid()` and `uuid_v4()`, `1` and `1.0` on a float column; numbers use the shortest round-trip form without exponent). A catalog front-end must map engine expressions to these (`CURRENT_TIMESTAMP` → `now`, strip casts such as `'x'::character varying`).
- **Unsupported features.** Listed in `unsupported`, sorted and hashed; never ignored.

## Consequences

- Positive: one digest per meaning for declared schemas, independent of formatting, comments, declaration order and line endings; deterministic across runs; a versioned format; a model that can describe database columns the DSL cannot declare, so drift can be reported instead of hidden.
- Negative: changing the digest invalidates the comparison with existing vault hashes. The current vault hash has **two roles**: it detects schema change (identity) and checks the stored snapshot bytes (content integrity). The canonical digest replaces only the first; the vault keeps a byte hash for snapshots and adds `schema_digest`. Existing versions are re-hashed from their stored snapshot after it passes its content hash, the old value is kept, and versions whose snapshot does not parse get no digest and a recorded reason. The two forms are told apart by the prefix.
- Negative: the CLI shows hash prefixes (`Hash[:12]`); with `chm1:sha256:` that prefix carries no information, so displays must change.
- Negative: the foreign-key derivation now exists in the migration generator and in the canonical builder. The canonical model should become the single source for SQL planning, removing the copy.
- Digests of declared schemas will change when E1-19 changes the meaning of DSL types, and when the DSL defines string escapes (today a backslash is kept as written).

## Validation

Spike E1-12 (report: [docs/spikes/e1-12-canonical-digest.md](../spikes/e1-12-canonical-digest.md)), prototype in `chameleon-core/src/canonical/`, not wired into the CLI or the vault.

| Criterion | Result |
|---|---|
| (a) Reordering, comments and formatting keep the digest | Met: 4 equivalent inputs, 1 digest; CRLF inputs give the same digests. |
| (b) Semantic changes alter it | Met: 14 single changes, 15 distinct digests. |
| (c) Identical across runs and platforms | Runs: met (Linux x86-64, repeated parses). Platforms: **not verified** (no Windows test run in CI). |
| (d) Migration of existing vault hashes | Designed and shown on test data (old and new forms are distinguishable; four snapshots, one digest). Not implemented in the vault. |
| Round trip with PostgreSQL 16 | 9 storage differences, all caused by the introspection front-end (missing defaults and foreign keys, array type); none by the model. |

Revisit if: a second engine needs storage names that are not derivable from the naming rule; the catalog front-end cannot express a supported construct in this model; or users need a digest that ignores `logical` (for example, a storage-only identity for drift dashboards).
