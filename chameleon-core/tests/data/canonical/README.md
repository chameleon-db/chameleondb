# Canonical digest test vectors (`chm2`)

Test data of the canonical schema digest ([ADR-0005](../../../../docs/adr/0005-canonical-schema-digest.md)). Since v1.4.0 the vault records this digest for every version (`schema_digest`) and `migrate`, `status` and `verify` compare schemas by it, so a changed digest changes what those commands report for existing projects. Design notes and the evidence behind the format: [docs/spikes/e1-12-canonical-digest.md](../../../../docs/spikes/e1-12-canonical-digest.md).

A digest identifies content. It is not a signature: whoever can rewrite a schema can also recompute its digest.

The development branch writes `chm2`. The previous eight vectors are frozen
in `chm1.txt` as digest and canonical JSON pairs, one pair per line. Tests
check their original SHA-256 and format without regenerating them.

The current format includes data field mappings, the naming strategy and
ordered column pairs on each relation. Either relation direction contributes
a foreign key. The current DSL produces `plural` and null actions. Tests
for explicit actions and composite relations construct model values directly.

## Layout

| Path | Checked by | Meaning |
|---|---|---|
| `vectors/NNN-name.cham` | `vectors_match_their_canonical_json_and_digest` | Input. |
| `vectors/NNN-name.json` | same | Exact canonical bytes that are hashed (the file adds a final newline). |
| `vectors/NNN-name.digest` | same | Expected digest, `chm2:sha256:<hex>`. |
| `equivalent/<group>/*.cham` | `equivalent_schemas_share_one_digest` | Inputs that differ only in formatting, comments, declaration order or spelling; all must share `expected.digest`. |
| `different/*.cham` | `semantically_different_schemas_have_distinct_digests` | `00-base.cham` and one semantic change per file (first line says which); all digests must differ. `expected.digests` lists them. |
| `rejected/*.cham` | `rejected_schemas_fail_with_the_declared_error` | Inputs that have no canonical form; the first line is `// expect-error: <text>`. |
| `roundtrip/schema.cham` | Go `TestCanonicalRoundTrip` | Schema S of the round-trip experiment. |
| `roundtrip/introspected.cham`, `roundtrip/catalog.json` | Go `TestCanonicalRoundTrip` | What PostgreSQL 16 returns after migrating S: the `.cham` written by introspection, and the raw catalog values. |
| `roundtrip/differences.txt` | Rust `roundtrip_differences_are_the_documented_ones` | Storage differences between canonical(S) and canonical(introspected). Empty since S5. |
| `roundtrip/foreign.sql`, `foreign-*.{cham,json}` | Go `TestCanonicalForeignTable`, Rust `foreign_table_canonical_form_is_recorded` | A hand-written table outside the subset and what the introspection path makes of it. The ordered unique key survives. Review type and generation warnings. |

The Rust tests run with `cargo test` in `chameleon-core`. The Go tests need PostgreSQL 16 (`make test-integration`).

## Updating

A changed digest means the format changed. Do not regenerate the files to make a test pass without understanding why; if the meaning of a canonical value changed, the format identifier must change too.

```bash
# Rust golden files
cd chameleon-core && CHAMELEON_UPDATE_GOLDEN=1 cargo test --test canonical_vectors
# Round-trip golden files (needs the test database on port 5433)
cd chameleon && CHAMELEON_UPDATE_GOLDEN=1 go test ./tests/integration -run TestCanonical -count=1
```

Then review `git diff` of this directory.

## Line endings

Golden files are compared without trailing whitespace, and `vectors_do_not_depend_on_line_endings` checks that a CRLF checkout of an input gives the same digest.

### Development vectors for S3

The unreleased chm2 vector 007 preserves the case of implicit columns.
The rejected column-collision fixture uses an explicit mapping to the same
name. The chm1 archive retains its historical bytes. The same Rust test
target checks the SQL files in `../ddl` against their sibling schemas.
`CHAMELEON_UPDATE_GOLDEN=1` also updates these SQL files. Review both sets.
