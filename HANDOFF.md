# pninefive API handoff

## Current priorities and pending decisions

**29 Dec 2026 UTC** · [Maintainability #157](https://github.com/shady-labs/downbad-interface/issues/157) covers this API change. Muktanshu owns the interface. Check the [live board](https://github.com/orgs/shady-labs/projects/1/views/2) and [open PRs](https://github.com/shady-labs/downbad-infra/pulls) for ownership and blockers. Follow [team updates](AGENTS.md#team-updates) for a current briefing.

- [First pass](https://github.com/shady-labs/downbad-infra/pull/187) isolated parsing, deployment events and disposable database tests. This pass changes [production handlers](README.md#repository-structure). The agent report still locks the server row and uses database time. Passkey challenges stay bound to the original session, user and relying party.
- On GitHub import, check the exact reviewed template including older proposals. Recheck the merge head and write access after the endpoint request. Existing routes check coverage once during activation. MCP tools still require scope and audit. The CLI keeps the same command names and replacement consent.
- New tests cover agent routes, old setup PRs, CLI findings and MCP audit failures. The independent review found no regression in report authorization, backup passkeys or activation. See the PR for database, installer and platform results.
- Release owner checks the production workflow, Vercel revision, migration preflight, smoke routes and worker health beyond 90 seconds. Restore the previous ready deployment on regression. No migration or binary release is required.
- Preserve the signed agent v1.6.1 and CLI v1.1.6 installer pins, legacy routes, passkey recovery and existing host identities. The [release guide](RELEASING.md) covers migrations, production preflight and rollback.

[Contract map](ai/README.md) · [Previous handoff, open questions and experiment history](https://github.com/shady-labs/downbad-infra/blob/8a8d616e0052d8539c06c26e8d0cd710fb6db43d/HANDOFF.md) · [Roadmap](https://github.com/shady-labs/downbad-interface/blob/master/ai/roadmap.md)
