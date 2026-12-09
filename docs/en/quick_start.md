# Quick start

Create a project, declare a schema, preview the SQL and register the first version. This is a short version; the full guide, with every option, is on https://docs.chameleondb.dev/quickstart.

## Prerequisites

- PostgreSQL, running. Integration tests run against PostgreSQL 16; other versions are not verified yet.
- Linux, macOS or Windows. See https://docs.chameleondb.dev/installation.

## Install

On Linux and macOS:

```bash
curl -sSL https://chameleondb.dev/install | sh
chameleon version
```

The script checks the archive against the `.sha256` published with the release. That detects a corrupted download; it does not protect against a compromised release.

## Create a project

```bash
mkdir my-app && cd my-app
chameleon init
```

`init` creates `.chameleon/`, `.chameleon.yml` and an example schema in `schemas/example.cham`. The Schema Vault is created by your first `migrate --apply`.

## Validate and preview

```bash
export DATABASE_URL="postgresql://user:password@localhost:5432/mydb"
chameleon validate schemas/example.cham
chameleon migrate --dry-run
```

`--dry-run` prints the SQL and writes nothing. Read it before you apply it.

## Apply

Use an empty or disposable database. `migrate --apply` is create-only and ChameleonDB has no rollback or backups: take your own backup first.

```bash
chameleon migrate --apply
```

After the first successful apply, the vault starts in `readonly` mode and later migrations are refused until you set a mode password and switch to `standard`. In a terminal, `--apply` offers to do it; the options for scripts are on the documentation site.

## Check the result

```bash
chameleon status
chameleon verify
```

`verify` recomputes the hash of every snapshot and exits with code `5` if one changed.

## Where to go next

- [Security model](SECURITY.md): read it before you rely on the vault or the modes.
- Commands, schema language and the Go library: https://docs.chameleondb.dev
