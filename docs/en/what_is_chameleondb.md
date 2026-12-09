# What is ChameleonDB?

ChameleonDB helps you keep a reliable relationship between the schema you declare, the changes you make to it and the real state of your PostgreSQL database.

**Status: alpha.** It has not been independently audited. Do not use it with untrusted input or for production data. See [SECURITY.md](../../SECURITY.md).

## What it does today

- You declare entities, fields and relations in `.cham` files. ChameleonDB parses and type-checks them.
- It generates PostgreSQL migrations. You preview the SQL (`chameleon migrate --dry-run`) before anything touches a database. Migrations are create-only: they do not alter or drop existing tables.
- It records every registered schema version in a local **Schema Vault**, with a schema digest (the identity of the content) and a SHA-256 hash of each snapshot. The CLI checks them before it migrates and stops if a snapshot was changed outside the tool.
- It has four **integrity modes** that make the CLI refuse to apply a schema change by mistake.
- It can generate a schema from an existing PostgreSQL database (`chameleon introspect`).
- It offers a Go library to query and write data, with write guards. This part is a supporting component.

## What it is not

- It is not a database engine. It does not store data, and it works with PostgreSQL only.
- It is not access control. The vault and the modes guard against accidents and against edits made outside the tool. Database roles and operating-system permissions are what enforce access. See the [security model](SECURITY.md).
- It does not compare a live database with your schema yet, does not alter existing tables and has no rollback or backups.

## Where it is going

The near-term goal is to make schema change observable and reviewable: know how a database differs from what you think it has, and review each change with its risk. That is a plan, not a description of the current code. See the [product definition](../product-definition.md) and the public roadmap on https://chameleondb.dev.

## Next steps

- [Quick start](quick_start.md)
- Full reference: https://docs.chameleondb.dev
