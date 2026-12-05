# Vault fixtures written by v1.3.3-alpha

Each directory is the content of `.chameleon/vault/` of a project, written by the vault code of the `v1.3.3-alpha` tag (`pkg/vault`, `RegisterVersion` with the merged schema of `internal/schema.SimpleMerger`). They are the input of the schema-digest migration tests in `../../digest_test.go`. Do not regenerate them with a newer build: their point is the format of the older one.

| Version | Snapshot | Under v1.4.0 |
|---|---|---|
| `v001` | `User` | parses; gets a digest |
| `v002` | `User` with `default "C:\profiles"` | parsed in v1.3.3; `\p` is now an unknown escape, so no digest and a recorded reason |
| `v003` | `User` and `Post` with relations (current) | parses; gets a digest |

`edited/` is a copy of `clean/` in which `versions/v001.json` was changed after registration (`name: string` → `name: string nullable`), so v001 fails its content hash. The changed snapshot still parses; the tests check that no digest is computed from it.

How they were produced: a `git worktree` of `v1.3.3-alpha`, a throw-away program that called `vault.Initialize`, then `DetectChanges` and `RegisterVersion` for the three schemas, and a copy of the resulting `.chameleon/vault/`.
