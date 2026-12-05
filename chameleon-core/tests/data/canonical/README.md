# Canonical digest test vectors (`chm1`, spike prototype)

Test data of the canonical schema digest spike (E1-12, [ADR-0005](../../../../docs/adr/0005-canonical-schema-digest.md)). The format is a **prototype**: nothing in the CLI or the vault uses it yet, and the digests below may change before E1-13 fixes the format. Report: [docs/spikes/e1-12-canonical-digest.md](../../../../docs/spikes/e1-12-canonical-digest.md).

A digest identifies content. It is not a signature: whoever can rewrite a schema can also recompute its digest.

## Layout

| Path | Checked by | Meaning |
|---|---|---|
| `vectors/NNN-name.cham` | `vectors_match_their_canonical_json_and_digest` | Input. |
| `vectors/NNN-name.json` | same | Exact canonical bytes that are hashed (the file adds a final newline). |
| `vectors/NNN-name.digest` | same | Expected digest, `chm1:sha256:<hex>`. |
| `equivalent/<group>/*.cham` | `equivalent_schemas_share_one_digest` | Inputs that differ only in formatting, comments, declaration order or spelling; all must share `expected.digest`. |
| `different/*.cham` | `semantically_different_schemas_have_distinct_digests` | `00-base.cham` and one semantic change per file (first line says which); all digests must differ. `expected.digests` lists them. |
| `rejected/*.cham` | `rejected_schemas_fail_with_the_declared_error` | Inputs that have no canonical form; the first line is `// expect-error: <text>`. |
| `roundtrip/schema.cham` | Go `TestCanonicalRoundTrip` | Schema S of the round-trip experiment. |
| `roundtrip/introspected.cham`, `roundtrip/catalog.json` | Go `TestCanonicalRoundTrip` | What PostgreSQL 16 returns after migrating S: the `.cham` written by introspection, and the raw catalog values. |
| `roundtrip/differences.txt` | Rust `roundtrip_differences_are_the_documented_ones` | Storage differences between canonical(S) and canonical(introspected). Each one is explained in the report. |
| `roundtrip/foreign.sql`, `foreign-*.{cham,json}` | Go `TestCanonicalForeignTable`, Rust `foreign_table_canonical_form_is_recorded` | A hand-written table outside the subset and what the introspection path makes of it. Evidence of losses, not desired behaviour. |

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
