# Contributing to ChameleonDB

Thank you for your interest. ChameleonDB is an early-stage project; contributions of code, tests, documentation, bug reports and design feedback are welcome.

## Before you start

- Read the [README](README.md), the [vision](docs/vision-and-foundations.md) and the [ADR index](docs/adr/README.md). The project is **alpha** and the direction is still being validated.
- Look at the open issues and the project board. Issues labelled `good first issue` are a gentle start; `help wanted` marks work where outside help is especially useful.
- For anything larger than a small fix, comment on the issue (or open one) before writing code, so we can agree on the approach.
- **Security problems are not reported in public issues.** See [SECURITY.md](SECURITY.md).

## Scope: open core

This repository is the open-source core of ChameleonDB, licensed under the [Apache License 2.0](LICENSE). The maintainers may offer commercial extensions in separate repositories in the future; none exists today. What belongs to the core, and what the maintainers commit to (security fixes are never withheld, open features stay open, the core never requires a commercial component), is in [ADR-0014](docs/adr/0014-open-core-boundary.md).

For a large feature, open an issue first so we can confirm that it belongs in the core.

## Development setup

See [DEVELOPERS.md](DEVELOPERS.md).

## Making a change

1. Fork the repository and create a branch from `main`, for example `fix/short-description` or `feat/short-description`.
2. Keep the change focused. One pull request, one purpose.
3. Add or update tests, including failure cases.
4. Run the checks described in [DEVELOPERS.md](DEVELOPERS.md#quality-gates).
5. Update documentation in the same change: the security model (`docs/en/SECURITY.md`, with its Spanish translation in `docs/es/`) and the ADRs live in this repository; the reference documentation lives in the documentation site repository. Do not describe behaviour that is not implemented ([ADR-0002](docs/adr/0002-honest-claims-policy.md)).
6. Open a pull request using the template and link the issue.

## Commit messages

Short imperative subject (about 70 characters), blank line, then the reason for the change. Reference issues with `Refs #123` or `Fixes #123`.

## Architecture decisions

Significant decisions are recorded as ADRs in `docs/adr`. If your change needs one, propose it in the pull request or in an issue first.

## Using coding agents

Agents are welcome as tools. The contributor is responsible for the change: review it, run the tests, and make sure the pull request description is accurate. Agents should follow [AGENTS.md](AGENTS.md).

You must have the right to submit everything in your pull request, including code produced with AI tools: review the output, and do not submit code that you know or suspect was copied from a source with an incompatible license.

## License and Contributor License Agreement

Contributions are accepted under the [Apache License 2.0](LICENSE) and the [Contributor License Agreement](CLA.md) (CLA).

- **You sign once.** On your first pull request, the CLA Assistant bot posts a link; sign with your GitHub account. The check must pass before a pull request is merged.
- **You keep the copyright** in your work. You grant the project steward a copyright and patent license for your contributions.
- **Contributing for an employer?** Your employer may own your work; write to hi@chameleondb.dev for the corporate agreement.

Issues, bug reports and design feedback need no CLA.

## Trademarks

The name "ChameleonDB" and its logo are not licensed under the Apache License 2.0. See [TRADEMARKS.md](TRADEMARKS.md).

## Conduct

Participation is governed by the [Code of Conduct](CODE_OF_CONDUCT.md).
