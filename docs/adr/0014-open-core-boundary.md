# ADR-0014: Open-core boundary and contribution terms

- **Status:** Accepted
- **Date:** 2026-11-29
- **Related:** [ADR-0002](0002-honest-claims-policy.md), [ADR-0003](0003-initial-audience-and-claims-boundary.md), [vision §15 and §16](../vision-and-foundations.md), [CONTRIBUTING.md](../../CONTRIBUTING.md), [CLA.md](../../CLA.md), [TRADEMARKS.md](../../TRADEMARKS.md)

## Context

ChameleonDB is open source under the Apache License 2.0. The vision (§16) agrees that the open component stays open and that self-hosted, local use never depends on a commercial service. It leaves open the business model, the contribution policy and the boundary of any commercial component.

The maintainers may later offer commercial extensions in separate repositories. **No commercial edition exists today**; per [ADR-0002](0002-honest-claims-policy.md), this ADR records an intention and rules, not a product.

Three groups need an answer now, before outside contributions start:

- **Contributors** need to know whether a feature belongs in the core before they invest in it, and that open functionality will not be withdrawn.
- **Users** need to know that the core they adopt stays usable on its own.
- **Future investors or a future company** need a clean chain of rights: who owns the code, and under what terms contributions arrive.

Facts at the date of this ADR: every commit in the repository was written by the maintainer, Daniel Peralta, who holds the copyright personally. No company owns or licenses the project. External contributions have not been merged.

## Options considered

**Business model**

1. **Fully open, monetized only through services or hosting.** No conflict with contributors. Hosting is capital-heavy, and support revenue depends on adoption the project does not have yet.
2. **Source-available license** (BSL or similar) for the whole product. Protects against competitors reselling, but it is not open source, conflicts with vision §16, and causes friction with users and contributors (vision §16.2 notes such a move by Liquibase in 2025).
3. **Strong copyleft core (AGPL) with commercial licenses.** Compatible with dual licensing, but many companies forbid AGPL dependencies, which hurts adoption by small teams, the initial audience ([ADR-0003](0003-initial-audience-and-claims-boundary.md)).
4. **Permissive core (Apache 2.0) plus separate commercial extensions (open core).** The chosen option.

**Contribution terms**

1. **Apache 2.0 inbound = outbound only** (contributions licensed under Apache 2.0, nothing else). Lowest friction, and already enough to build commercial extensions on top of the core. It does not give the steward a documented grant from each contributor, and it rules out any future relicensing.
2. **Developer Certificate of Origin (DCO)** (`Signed-off-by` on each commit). A per-commit statement of origin, low friction, but the same rights as option 1.
3. **Contributor License Agreement (CLA)**, signed once, collected by a bot. A documented license and patent grant from each contributor to the steward and its successors. More friction than a DCO, and some contributors distrust CLAs because they allow relicensing.
4. **Copyright assignment.** The strongest title for the steward, and the most friction; contributors lose ownership. Rejected.

## Decision

### 1. License and trademark

- The core is licensed under the **Apache License 2.0**. Every released version stays available under it.
- The name and logo are not covered by the license ([TRADEMARKS.md](../../TRADEMARKS.md)).

### 2. What belongs to the core (this repository)

What a single team needs to govern the schema of its own PostgreSQL databases, used locally or self-hosted:

- the schema language, parser and type checker;
- migrations and dry runs;
- the schema vault, hashing and integrity modes;
- the journal (local operation log);
- introspection and, when implemented, drift observation of a database;
- the CLI, its JSON output and exit codes, and the public Go and Rust APIs;
- **interfaces for agents**, including the planned read-only MCP server (plans and status, no apply; vision §15);
- future database adapters and framework integrations;
- security fixes for all of the above.

### 3. What may go into a commercial extension

Capabilities aimed at organizations rather than at a single team, and hosted services:

- centralized management of many projects, environments or teams from one place;
- organization identity and access integration (for example SSO and directory sync);
- aggregated or long-term storage and reporting of operation history across projects;
- hosted or managed offerings (for example scheduled drift observation), and commercial support.

The vision's Horizon 2 ("multi-environment platform") is split along the same line: what makes the tool work across environments for one team (adapters, integrations, the local dashboard, change review for a team) is core; managing many teams or projects centrally is extension territory.

### 4. Commitments

- **Security fixes are never withheld** from the core.
- **Functionality released in the core stays in the core.** It is not moved to a commercial edition.
- **The core is usable on its own.** It never requires a commercial component or service, and no security guarantee of the core depends on a private component (vision §16).
- **New capabilities are classified** as core or extension before work starts, and the classification is recorded in the issue.
- Commercial code lives in separate repositories and depends on the core; the core never depends on commercial code.

### 5. Contribution terms

- Contributions are accepted under the [Individual CLA](../../CLA.md), adapted from the Apache Software Foundation's ICLA. Contributors keep their copyright and grant the steward and its successors a license and a patent license. A corporate agreement is available on request.
- Signatures are collected by the CLA Assistant bot on the first pull request, so a contributor signs once, with their GitHub account.
- The steward is Daniel Peralta. If a company is formed to develop ChameleonDB, the project and the rights granted under the CLA pass to it; the CLA names successors and assignees for that reason.
- **Why a CLA and not only Apache 2.0 or a DCO:** a documented grant from each contributor, a clear patent license, and a chain of rights that can pass to a future company. The CLA would also allow relicensing contributions. **Changing the license of the core is not proposed** (vision §16.2); doing so would need a new ADR superseding this one, and versions already released remain under Apache 2.0.

## Consequences

- Contributors can tell from CONTRIBUTING.md and this ADR whether a feature fits the core, and what they agree to when they sign.
- Outside pull requests can be merged once the contributor has signed the CLA.
- The maintainers can build a business on organization-level features and hosting without changing the license of the core.
- A CLA adds a step for contributors and some will decline it. The bot keeps the step to one signature per person.
- Moving functionality across the boundary is a deliberate decision that requires a new ADR.
- The CLA text and the transfer of the project to a future company should be reviewed by a lawyer before the company is formed. This ADR does not replace that review.

## Validation

- The CLA Assistant check runs on pull requests before the first outside contribution is merged.
- Every merged outside contribution has a recorded CLA signature (the bot's signature list can be exported).
- Each new epic records its core or extension classification in its issue; the first one is the read-only MCP server (core).
