# pninefive API handoff

## Current priorities and pending decisions

**29 Dec 2026 UTC** · [Maintainability #157](https://github.com/shady-labs/downbad-interface/issues/157) covers this API change. Muktanshu owns the interface. Check the [live board](https://github.com/orgs/shady-labs/projects/1/views/2) and [open PRs](https://github.com/shady-labs/downbad-infra/pulls) for ownership and blockers. Follow [team updates](AGENTS.md#team-updates) for a current briefing.

- Endpoint validation and deployment verification have separate packages. The workspace still owns authorization, naming, monitor intervals and writes. The accepted sample and hint use the database clock. Keep the 90-second freshness check, sample match and rejection of untrusted headers.
- [Test selection](README.md#testing) includes named developer journeys, one CLI build across both origins and a separate scheduler pass. Both local database runners use the same baseline. A synthetic target substitution failed the parser test and passed after removing the overlay.
- Local race, Docker TLS, focused hosted hint and local expiry tests, preview build, vet, six CLI targets and the shell installer passed. The unmatched selector failed as intended. Native PostgreSQL needs pg_config. Windows installer checks run in CI.
- The release owner should verify PR checks, the production decision, Vercel SHA and worker heartbeat. See the PR and epic for final timings and results. Restore the previous ready deployment on a regression. No SQL, binary publication or frontend changes are required.
- Preserve the signed agent v1.6.1 and CLI v1.1.6 installer pins, legacy routes, passkey recovery and existing host identities. The [release guide](RELEASING.md) covers migrations, production preflight and rollback.

[Contract map](ai/README.md) · [Previous handoff, open questions and experiment history](https://github.com/shady-labs/downbad-infra/blob/8a8d616e0052d8539c06c26e8d0cd710fb6db43d/HANDOFF.md) · [Roadmap](https://github.com/shady-labs/downbad-interface/blob/master/ai/roadmap.md)
