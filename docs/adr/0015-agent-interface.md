# ADR-0015: Agent interface — one contract, read-only by construction

- **Status:** Proposed. The design decisions are made; a spike still has to validate the SDK choice and the tests listed below before acceptance.
- **Date:** 2026-12-02
- **Related:** [ADR-0002](0002-honest-claims-policy.md), [ADR-0003](0003-initial-audience-and-claims-boundary.md), [ADR-0006](0006-levels-of-control-and-role-enforcement.md), [ADR-0013](0013-mode-and-password-threat-model.md), [ADR-0014](0014-open-core-boundary.md), [vision §15](../vision-and-foundations.md), [CLI reference: JSON output and exit codes](../cli-reference.md#json-output-and-exit-codes)

## Context

Coding agents already run `chameleon` in people's projects. Since v1.3.0-alpha the CLI gives them a machine-readable contract: `--json` on `validate`, `status`, `verify`, `migrate` and `introspect` (one envelope on stdout, human text on stderr, no prompts), stable exit codes 1 to 8, and `chameleon init --agents`, which writes the rules for agents into `AGENTS.md` and `CHAMELEON.md`.

What exists today, and what it is worth:

- **The contract is real and tested.** The envelope is versioned (`schema_version`), the exit codes are the same with and without `--json`, and passwords in connection strings are redacted.
- **"Ask a human before `migrate --apply`" is a convention.** It is text that the agent is asked to follow. Nothing in the CLI stops an agent that has the credentials from applying.
- **The only technical stop is credential separation.** An agent that holds the migrator credentials, or a shell with `DATABASE_URL`, can change the database with or without ChameleonDB ([ADR-0006](0006-levels-of-control-and-role-enforcement.md)). The integrity modes are local guards; the mode password is something an agent does not have unless someone gives it ([ADR-0013](0013-mode-and-password-threat-model.md)).
- **There is no agent-native transport.** Agents that speak the Model Context Protocol (MCP) cannot discover or call ChameleonDB without a shell. Vision §15 and [ADR-0014](0014-open-core-boundary.md) already place a read-only MCP server (plans and status, no apply) in the core. Neither says how it is built or what it may promise.

Two risks decide the design. A tool that can change a database, exposed to a model, is a tool that a prompt injection can use. And a server that calls itself "read-only" or "safe" without a precise scope breaks [ADR-0002](0002-honest-claims-policy.md).

## Options considered

1. **CLI and `--json` only (status quo).** No new surface to maintain or attack. Agents without a shell cannot use it, and every client re-learns the rules.
2. **A read-only MCP server in the core, over the same contract.** A small tool set that cannot apply. Adds a transport and a dependency on the protocol.
3. **An MCP server that can also apply, behind an approval.** More useful, and it needs an approval model (who approves, how an approval is bound to a plan) that does not exist yet. Exposing it before then moves the human check from the person to the client's prompts.
4. **A network API (HTTP) for agents.** Needs authentication, authorization and a deployment story. That is organization-level work ([ADR-0014](0014-open-core-boundary.md), extensions).

## Proposal

Choose **option 2**, with option 3 left for the approval model of H2 (see "What this does not decide").

### 1. One contract

The MCP tools return the **same envelope** as the CLI with `--json` (`schema_version`, `command`, `ok`, `data`, `errors[]` with the stable `code`). The server does not add rules, checks or fields of its own: it is a transport for the CLI contract (vision principle 13, one core). A change to the contract is a change to the CLI first.

### 2. Tool set, version 1

| Tool | Equivalent | Notes |
|---|---|---|
| `validate` | `chameleon validate --json` | Optional `file`, inside the project |
| `status` | `chameleon status --json` | |
| `verify` | `chameleon verify --json` | |
| `plan` | `chameleon migrate --dry-run --json` | Returns the SQL and whether anything is pending. Needs the CLI change in section 4 |

Tool names carry the prefix `chameleon_` (`chameleon_validate`, `chameleon_status`, `chameleon_verify`, `chameleon_plan`), so they do not collide in clients that list the tools of several servers together.

Not exposed: `migrate --apply`, `init`, `config` (including `set mode` and passwords), `--set-mode`, `introspect`, `journal`.

**`introspect` is not in version 1, by decision.** It needs a database connection, which would break the property that the server holds no credentials, and what it returns (table and column names) goes into the model's context. It is revisited in H1a together with E2-05 (running observation with a read-only role) and E2-09 (protecting credentials and sensitive metadata in observation). The likely shape is a separate observer credential that is passed only to that tool; the claim "read-only" would then depend on the role the team configured, until control-level verification ([ADR-0006](0006-levels-of-control-and-role-enforcement.md)) can check it.

The tool list is a **fixed allowlist in the code**. There is no flag, environment variable or configuration that adds an apply tool to the core server. An agent cannot call a tool that does not exist, so the guarantee does not depend on a mode, a prompt or a client setting.

### 3. Transport and process boundary

- `chameleon mcp serve` speaks MCP over **stdio**. It opens no network port.
- The server is started for **one project directory** (the current directory or `--project`). Tools take no path outside it: a `file` argument is resolved against the project and rejected if it escapes it (`..`, absolute paths, symlinks to outside).
- Each tool call runs the **same `chameleon` binary as a subprocess with `--json`**, not the command code in-process. The CLI keeps global state (redirected stdout, JSON mode); a subprocess gives the exact contract of the CLI, isolates failures and keeps the server small. The cost is one process per call, which is acceptable for these tools.
- The child process gets a **scrubbed environment**: `DATABASE_URL`, `CHAMELEON_MODE_PASSWORD` and any variable the project config names for credentials are removed. The four tools above do not connect to the database (`migrate --dry-run` returns before it does), so they do not need them. A test enforces it.

### 4. What "read-only" means here

Precise wording, to use in documentation (ADR-0002):

- The server **does not change the database**: it has no credentials and no tool that applies.
- It **does not register schema versions**, does not create the vault and does not change the mode. This holds because of a CLI change that comes first: `migrate --dry-run` becomes a pure preview and no longer creates `.chameleon/vault/` (see below).
- It **may append to the local journal** (`.chameleon/journal/`), as the CLI does. The spike confirms the complete list of files a `plan` writes, and the documentation lists it.
- It is **not a security boundary against an agent that also has a shell** in the same project. That agent can run `chameleon migrate --apply` or `psql` if it has credentials. Credential separation (an application role without DDL for the agent) remains the control that matters ([ADR-0006](0006-levels-of-control-and-role-enforcement.md)).

#### Prerequisite: `migrate --dry-run` becomes a pure preview

Decision: the current behavior, where `migrate --dry-run` creates the vault, is treated as a bug and not as a contract. It is fixed in the CLI, before the server exists, so that every client benefits and the server needs no rule of its own (one contract, section 1).

After the change:

- `migrate --dry-run` and `--check` do not create `.chameleon/vault/`. The vault is created by the first `migrate --apply`, as the first-apply rule of v1.3.1 already assumes.
- Without a vault there is no mode to enforce, so a preview runs. This is what happens today on the first `migrate`.
- `status` and `verify` before the first apply report `not_initialized` (exit 7).
- `introspect` is no longer blocked by a vault that only a preview created. This closes the finding "introspect blocked after a dry-run".
- `--set-mode standard` keeps working on the first successful apply, because that apply creates the vault.
- It changes documented behavior, so it ships as a minor release with notes, and the documentation that says "the vault is created by the first `migrate` (even `--dry-run`)" is updated with it.

### 5. Output is data, not instructions

Results contain text that comes from the project: schema snippets, entity and field names, error messages, SQL. A hostile or careless schema can contain text written to steer a model. The server returns this text inside structured fields and marks results as data in the tool description; it does not interpret or execute it. The documentation says that the client must treat tool results as untrusted input.

### 6. Where it lives

In the core, as [ADR-0014](0014-open-core-boundary.md) states. Authentication, remote or hosted serving, multi-project or organization-wide policy for agents, and approval workflows across people are extension territory.

## What this does not decide

- **The approval model for apply** (option 3). Any future tool that can apply has to be bound to a specific plan: the person approves the plan they saw, and the apply refuses a different one. That needs a plan identifier (for example a hash of the SQL) in the `migrate` output and a place to record an approval. It belongs with H2 ("agent-safe interfaces, approvals", vision §17), not here.
- **A `propose` tool** that writes a change proposal for review.
- **Resources and prompts** (MCP concepts beyond tools).

## Consequences

- Positive: agents that speak MCP can validate, check status and preview migrations without a shell, with the contract they already know.
- Positive: the "cannot apply" property is structural, testable and easy to explain.
- Positive: no extra implementation of rules; a contract change shows up in the CLI tests first.
- Negative: a dependency on the MCP protocol, which is still evolving, and probably on an SDK (see the spike). The tool descriptions and the schema of results become a second public surface to keep stable.
- Negative: a subprocess per call; the binary must find itself (`os.Executable`).
- Negative: the server depends on a CLI behavior change (pure `--dry-run`) that has to ship first, with its tests and documentation updates.
- Negative: a "read-only" label can be misread as "safe". The documentation has to state the limit in section 4 next to the feature, every time.
- `init --agents` and the `AGENTS.md` rules are updated when the server ships, and still say that applying needs a human.

## Validation (spike, time box: 2 days)

1. **SDK or own code.** Evaluate the official Go SDK (`github.com/modelcontextprotocol/go-sdk`; the project describes its license as Apache 2.0 for new contributions with existing code under MIT, and says it is maintained with Google; to verify against the version we would pin). Check: the license passes `scripts/third_party_licenses.py`, size of the dependency tree, effect on the release archives and on the Go version requirement, and whether stdio and `tools/list` plus `tools/call` are enough. The alternative is a small stdio JSON-RPC implementation of those three methods; compare the protocol drift risk against the dependency.
2. **Prototype** `chameleon mcp serve` with the four tools. Connect two real clients and record what each needs.
3. **Tests that must exist before acceptance:**
   - the list of tools equals the allowlist, and adding a tool fails the test until this ADR is changed;
   - the child environment contains no `DATABASE_URL` or `CHAMELEON_MODE_PASSWORD`, even if the server's own environment has them;
   - a `file` argument that escapes the project is rejected (relative `..`, absolute, symlink);
   - each tool's result equals the CLI's envelope for the same project (golden files);
   - with a project in `readonly` after the first apply, `plan` returns `mode_blocked` and exit class 4 in `errors[0].code`, not a transport error.
4. **A `plan` leaves no vault.** In a project without `.chameleon/vault/`, `chameleon_plan` returns the SQL and leaves the directory without a vault. Record the complete list of files written by a `plan` (journal, state) for the documentation.

Accept the ADR when the tests above pass in a prototype and the documentation wording of section 4 has been reviewed against it.
