# Security model: what ChameleonDB guarantees and what it does not

This document states what the Schema Vault and the integrity modes protect against, the threats they were designed for and the ones they do not cover. It follows [ADR-0002](../adr/0002-honest-claims-policy.md) (every claim needs an implementation or a test) and [ADR-0013](../adr/0013-mode-and-password-threat-model.md) (modes and password). The README, the CLI help and the website must not make a stronger claim than this page. If one does, it is a bug: please report it.

To report a vulnerability, see [SECURITY.md in the repository root](../../SECURITY.md).

**Status:** ChameleonDB is alpha software. It has not been independently audited and makes no compliance or certification claim. Do not use the current alpha with untrusted input or for production data.

## In one paragraph

ChameleonDB keeps **local files** that describe your schema history and checks them for **unexpected changes**. It also has **modes** that make the CLI refuse to apply a migration by mistake. Both are guards against accidents and against edits made outside the tool. Neither is access control: anyone who can write to the project directory, run the CLI as the project's user or connect to the database with the right credentials is not stopped by them. Real enforcement is done by database roles and operating-system permissions.

## What each part does

| Part | What it does | What it does not do |
|------|--------------|---------------------|
| **Schema Vault** (`.chameleon/vault/`) | Stores each registered schema version as a snapshot, with its SHA-256 hash and a schema digest. `verify`, `migrate` and the Go engine at start-up recompute the hash of every snapshot and stop on a mismatch. | Does not prevent edits. Does not detect an edit that also rewrites the hash, the digest, the manifest and the log. |
| **Schema digest** (`chm1:sha256:...`) | Identifies the content of a schema regardless of comments, formatting and declaration order. | It is not a signature. It says whether two schemas are the same, not who wrote them. |
| **Integrity modes** (`mode.json`) | `readonly` makes `migrate` and `introspect` refuse to run after the first successful apply. Raising the mode asks for a password. | Not access control. Does not affect queries or mutations through the Go API. `privileged` and `emergency` behave like `standard` today. |
| **Mode password** (`mode_auth.json`) | Argon2id verifier. Changing an existing password needs the current one. | See "Known gaps": deleting the file lets a new password be set. |
| **Mode consistency check** | `verify`, `migrate` and the Go engine at start-up compare `mode.json` with the last mode recorded in `integrity.log`, and report a mismatch as an integrity failure. | Does not detect an edit of both files. |
| **Event log** (`integrity.log`) and **journal** | Plain-text records of what the CLI did, with times. Useful to reconstruct what happened. | Not tamper-proof: they are plain files that anyone with write access can edit or delete. The journal is git-ignored and local to each machine. Not a legal or compliance record. |
| **Go engine** (`engine.NewEngine`, `NewEngineAt`) | Loads the schema from `.chameleon/state/schema.merged.cham` after verifying the vault. | See the next section. |

## Threat model

Who can do what, and what ChameleonDB does about it.

| Scenario | Result |
|----------|--------|
| A teammate or a tool edits a snapshot (`versions/vNNN.json`) or its hash file by mistake | **Detected** by `verify`, `migrate` and the engine at start-up. The command stops and names the version. |
| `mode.json` is edited to a less restrictive mode, `integrity.log` is not | **Detected** (mode consistency check). |
| Someone edits `mode.json` **and** `integrity.log` | Not detected. The log is a plain text file. |
| Someone edits a snapshot **and** its hash file, digest and manifest entry | Not detected. The hashes are stored next to what they cover. |
| `.chameleon/state/schema.merged.cham` is edited after the last `migrate` | `verify` reports it (the merged file no longer has the digest of the current version). The Go engine reads this file at start-up and does **not** compare it with the vault. |
| A Go program uses the exported API to load a schema of its own (`NewEngineForCLI`, `LoadSchemaFromString`) | Not prevented. Those functions exist for the CLI and for tests; the "load only from the vault" behaviour of `NewEngine` is a convention of that constructor, not a barrier. |
| Someone with write access to `.chameleon/` deletes `mode_auth.json` and sets a new password | Possible. See "Known gaps". |
| Someone who can run `chameleon` as the project's user sets the mode with the password in the environment (`CHAMELEON_MODE_PASSWORD`) | Allowed: that is what the password is for. Whoever has the password has the mode. |
| Someone with database credentials runs SQL directly | **Outside** ChameleonDB. Neither the vault nor the modes see it. |
| Someone intercepts the connection between ChameleonDB and PostgreSQL | Depends on `sslmode`. The default is `prefer`, which does not verify the certificate. See "Connecting to the database". |
| An application sends untrusted values to a query or mutation | Values are sent as bound parameters; table and column names are validated against the schema and quoted. This is not a claim about the rest of the application. |
| Someone with root on the machine | Outside the model. |

## What ChameleonDB guarantees

Each item says how it is checked.

- **A changed snapshot is reported.** If a version file, its hash file or its manifest entry no longer match, `verify` exits `5` and `migrate` stops before it reads your schema. Tested in `pkg/vault` and in the CLI end-to-end tests.
- **A change of mode outside the CLI is reported** when the log was not edited with it. Tested in `pkg/vault` (`mode_consistency_test.go`).
- **`readonly` stops `migrate` after the first successful apply, and `introspect` once the vault exists,** with exit code `4` (`mode_blocked`). Tested in the CLI end-to-end tests and the integration tests.
- **Previews write nothing.** `migrate` without `--apply` does not create the vault, register a version or connect to the database. Tested.
- **An existing mode password cannot be replaced without the current one** through `config auth set-password`. The verifier is Argon2id with the OWASP minimum parameters. Tested in `pkg/vault` (`mode_auth_test.go`).
- **The tool does not create backups and has no rollback.** It says so when you apply a migration. Take your own backup (`pg_dump`) first.

## What ChameleonDB does not guarantee

- It does not stop anyone who can write to `.chameleon/`, run the CLI as you or reach the database.
- It does not prove who changed what. `author` in the manifest is the `USER` environment variable.
- It does not keep records that would stand as an audit trail, as evidence or for a compliance regime.
- It does not protect a stolen password, a password in a shell history or in a CI log, or a machine that is already compromised.
- It does not compare a live database with your schema yet. A table created by an older version, or changed by hand, can differ from the schema without any warning.
- It does not alter existing tables. `migrate` is create-only.
- It does not enforce roles or permissions in PostgreSQL.

## Known gaps

These are known and written down; none is a surprise.

- **Mode state is not signed.** Editing `mode.json` and `integrity.log` together goes undetected. A signed mode state is a direction in ADR-0013 (H1), not a commitment, and needs a spike.
- **`mode_auth.json` is git-ignored on purpose** (a fresh clone has none). Deleting it and setting a new password therefore works. Treat the password as a safeguard against accidents.
- **The Go engine does not compare the merged schema file with the vault** at start-up.
- **Vaults created before the initial mode was recorded in the log** are not checked for mode edits.
- **`privileged` and `emergency` behave like `standard`.** They have no extra checks and log nothing extra.
- **File permissions follow the process umask.** The CLI creates directories with `0755` and files with `0644`, except `mode_auth.json` (`0600`). If the machine is shared, restrict `.chameleon/` yourself (`chmod -R go-rwx .chameleon`).
- **The journal records `tables_created=0` for every apply** (a known bug, tracked as an issue).

## Connecting to the database

The CLI and the Go library read `sslmode` and the other `ssl*` parameters of the connection string. Without `sslmode` the default is `prefer`: TLS when the server offers it, certificate not verified, plain text otherwise. For a database that you reach over a network you do not control, use `sslmode=verify-full` and `sslrootcert`. Before v1.4.0-alpha the Go library ignored `sslmode` and connected in plain text. See [Database connection and TLS](../cli-reference.md#database-connection-and-tls).

Keep the connection string out of files: use `DATABASE_URL` in the environment, and `${DATABASE_URL}` in `.chameleon.yml`, which is what `init` writes. Keep it out of anything an AI agent can read, unless you intend it to have those credentials.

## What to commit and what to ignore

`init` writes `.chameleon/.gitignore`:

- **Ignored:** `state/`, `journal/`, `backups/` and `vault/mode_auth.json`.
- **Commit:** `.chameleon.yml`, `schemas/`, and `.chameleon/vault/` (`manifest.json`, `mode.json`, `integrity.log`, `versions/`, `hashes/`).

Committing the vault is what gives you a history that other people can review: review changes to `.chameleon/vault/` in pull requests, and run `chameleon verify` in CI. Without version control, nobody but you can tell that the vault was replaced as a whole.

## Recommendations

1. Use PostgreSQL roles for what must be enforced: a role that can only read for the application, a different one for migrations.
2. Keep production at `readonly` and change the mode through a reviewed process.
3. Set a mode password. Do not store it in files that are committed. In CI, pass `CHAMELEON_MODE_PASSWORD` as a masked secret, not on the command line.
4. Run `chameleon verify` in CI and treat exit code `5` as a failure.
5. Commit the vault and review its diffs.
6. Take a `pg_dump` before you apply a migration.
7. Restrict the permissions of `.chameleon/` on shared machines.

## If `verify` fails

1. Do not run `migrate`. Read which version failed.
2. Compare with version control: `git log -p .chameleon/vault/`.
3. Restore the vault files from version control or from your own backup. ChameleonDB has no backup of the vault and cannot repair it.
4. Run `chameleon verify` again.
5. If the change was not made by someone you know, treat the machine and the credentials as suspect: that decision is yours; the tool cannot make it.
