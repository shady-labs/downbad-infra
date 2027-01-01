# pninefive API contracts

[Testing](../README.md#testing) · [Release procedure](../RELEASING.md) · [Current work](../HANDOFF.md)

The [agent](https://github.com/shady-labs/downbad-agent/tree/master/testdata) owns the report examples. Compare each with its small [receiver fixture](../internal/agents/testdata) when changing the wire format. Run TestReportFixtureRoundTrip in the agent and TestObservationContract here. Each suite works offline from its own checkout.

## Delhi customer diagnostics

The [operator runbook](../docs/delhi-customer-beta.md) owns admission, consent
and rollout. Restrict selection to the dashboard owner session and verified
endpoint. The signed beta worker exchange stays separate from normal agent
intake. Store diagnostic observations outside managed history, status and alerts.

## Managed HTTP probe regions

[Managed regions](../docs/http-locations.md) carry actual source on each result.
Configure `regionMode`, pin with `region` and add optional `secondaryRegions`.
The scoped `/v1/monitors/{id}/regions` read returns independent history with
aligned buckets. The previous client contract keeps primary-only reads. Never
put comparison samples in primary history or advance alerts from a probe gap.

## Security observations, baselines and delivery

[Scheduled HTTP monitors](../docs/website-monitoring.md) write private typed observations in `monitored` with source `uptime:<region>`. Join the first part of `sourceId` to the monitor ID and the second to the asset revision. Read through the existing scoped inventory, observations and findings APIs. A selected member may use `POST /app/api/monitor-security` with `{"monitorId":"<UUID>","enabled":false}` to opt out. Never issue an external writer for this source.

Keep external website measurements limited to typed facts from an asset-bound reporter. Keep raw content local. Only a signed-in member of the selected workspace may approve a [baseline](../docs/security-baselines.md) or opt a webhook into [security delivery](../docs/security-notifications.md). Never add these writes to MCP or treat a missing measurement as recovery. Exercise the full journey in TestDeveloperLifecycle, delivery revocation and retries on disposable TLS PostgreSQL. Rehearse the prior API against the migrated database.

## System stats widgets

The [widget contract](../README.md#embeddable-system-stats-widgets) is shared with the web builder and embed page. Keep the field names, the 26-character `[a-z2-7]` public ID and the 404 cases unchanged. Never derive the public ID from a server, add host, address, workspace or agent fields to `/widget/{id}/data`, or expose widgets through bearer keys, MCP, OpenAPI or status snapshots. Readings past the stale cutoff are `null`, and caching never outlasts it. `specs` holds exactly `os`, `arch`, `cores`, `memory` and `disk` from the latest report and is `null` when off; never add kernel, uptime or other report fields, and keep a PATCH without `specs` from changing it. Test isolation, the cap, stale edits and removed servers on disposable TLS PostgreSQL.

## GitHub service imports

Test public enrollment with an ordinary member, a nonmember and two separate workspaces. A public installation never grants pninefive account or workspace access. Exercise generated routes with both Vercel system variables and GitHub deployment records absent. Preserve earlier approved template bytes, reject temporary targets and verify the first scheduled reading separately.

Keep GitHub user authorization bound to the initiating dashboard session and workspace. Recheck access before writes. Webhooks only schedule fresh provider reads. Preserve per-repo tokens, explicit diff approval and a verified production endpoint before activating generated routes. Run the TLS database suite and follow the [pilot runbook](../docs/github-import.md). Use disposable fixtures. Never publish private project data, tokens or callback URLs as evidence.

## Community probes

Keep the optional test separate. For guided invitations require a fresh administrator session, audit every mutation in the same transaction and expose the private link only on creation. Bind a device only after explicit consent, browser confirmation and signed proof within the trial window. Test with loopback fixtures only. Never issue a live invitation as a deploy check. Follow the [runbook](../docs/community-pilot.md). Keep the 24-hour trial default and 15-minute pairing deadline. Require separate ongoing consent for Skip trial and promotion. Verify the signed mode proof, rolling retention, paused grants, expiry and revocation without changing regular agents.

For [community applications](../docs/community-contributors.md), keep the tentative handshake and verified review budgets separate. Only signed worker proof can claim a verified slot. A private test window targets exact account IDs, stays closed to other accounts and uses the normal review and first-party budget. Review decline with the same audit transaction and keep device identity out of the notice. Use the [launch runbook](../docs/community-launch.md) for opted-in live evidence. Keep customer dispatch separate.

## Workspace review safeguards

Keep current monitor decisions, individual attempts and coverage gaps distinct. Test duplicate reuse and name inheritance against the locked server, with no retroactive rename. Retest email preview, consent, scoped opt-out, provider failures and queued delivery on disposable TLS PostgreSQL before changing the sender. Keep CLI login advice specific to authentication failures. See [reliability contracts](../docs/reliability.md).

## Combined setup

Keep the reviewed endpoint on the expiring machine request. No browser polling side effects or new bearer scopes. Verify the issuer, workspace, exact server, first sample and desktop service signal before creating or reusing a private monitor. Keep link creation atomic. Never attach a different target’s history after an edit. Test both arrival orders, quota changes, stale and denied approvals, reused checks, compatibility and existing-host recovery through the TLS fixture. See the [setup contract](../docs/reliability.md#connect--monitor).

## Target selection

Disambiguate an endpoint check, metrics on a named host, or both. Confirm remote execution on the intended host. Keep enrollment success tied to the exact approved server and an accepted sample. Preserve the [dashboard link contract](../docs/reliability.md#monitor-and-server-links), workspace assertions, scoped admin audits and deletion rules. Never infer a link from a hostname, IP address or similar name. Keep associations out of bearer, MCP and public responses. Exercise isolation, replacement, cascade cleanup and prior API compatibility in the disposable database.

## Agent lifecycle

Keep version evidence on accepted reports, helper observations on the server token and desired policy on the signed-in dashboard. Never turn the policy into a command, URL or arbitrary release selector. Preserve headerless reporting, local updater opt-in for existing hosts and the existing server identity. Test token revocation, tenant boundaries, UTC windows and the previous API against the migrated schema. Deploy the compatible API before promoting release pins.

## Monitoring and releases

Review [the quality contracts](../docs/reliability.md) before changing monitor edits, server enrollment, webhook dispatch or backup passkeys. Maintain separate clocks for request generation, observation and cycle completion. Keep expired enrollment recovery fenced by workspace, ID, name, original ticket and empty history. Require independent review for changes to passkey verification. Keep one browser-only assertion path through go-webauthn, preserve required presence and user verification, and run TestStoredMLDSA44Assertion alongside the database-backed ES256 ceremonies. Rehearse the previous executable against the new migration before promotion.

Keep the CLI release candidate in `internal/cliinstall/VERSION` separate from the hosted installer pin in `SERVED_VERSION`. Promote the served pin only after authorized publication and verification of all assets. Use a `test/published-cli` branch for promotion. Require the three hosted checks for clean install, upgrade, backup and reinstall before merging the pin.

## Machine connections

Keep browser consent in `internal/identity` and agent registration, claim and ingestion in `internal/agents`. Preserve manual and headless enrollment. A local proof confirms the machine only. Always require a signed-in user to approve the workspace. Grant only `agent:enroll`, keep progress visible only to its issuer in that workspace, and test both orderings of local startup and first telemetry. Never include approval secrets in URLs, logs, assistant prompts or fixtures copied from real sessions.

## Assistant access

Retain browser grant isolation and the read-only MCP default. Route all proposal decisions through the original issuer in Developers. Rehearse approval, replay, cancellation, expiry and revocation on disposable accounts. Never configure live provider bindings from a fixture. Test shell and Windows installers and verify provenance against the release workflow and master. Only dispatch a public CLI release with explicit authorization.

Use lowercase **pninefive** in customer copy. Keep existing commands, package IDs, service names, signed release paths and sign-in origins compatible. Follow [the rename plan](https://github.com/shady-labs/downbad-interface/issues/116) before changing compatibility paths. Use `https://pninefive.xyz` for new customer links. Preserve signed source identifiers, operational settings and changelog history.

## Backend boundaries

- Keep scoped authorization in `internal/service/developer.go`, session-only key issuance in `internal/identity`, and digest storage, auditing and quota checks in PostgreSQL. Deny admin visits, bearer issuance, cross-tenant access and expired or revoked keys. Test these cases against the disposable TLS fixture.
- Keep MCP in `internal/mcp` on the scoped read callback. Never forward client-supplied paths, targets, credentials, raw errors or messages into tools. Test tool discovery and execution with distinct permissions. Update the OpenAPI operation list, CLI, web guides and [skills](https://github.com/shady-labs/downbad-skills) together when contracts change.
- Keep `cmd/downbad` on the REST boundary. Preserve validate, plan, dry-run and repeat-apply safety. Test all six OS/CPU builds before a CLI release. The infrastructure agent is separate.

- Use Go 1.27.5, standard library HTTP and pgx with TLS PostgreSQL on Supabase. Keep the API, worker, native agent, builds, migration runner, provisioning and verification tools in Go. Do not restore Node, npm, Express or SQLite here. React, TypeScript, Zustand, Express and esbuild belong in [the web repo](https://github.com/shady-labs/downbad-interface).
- Keep one API executable at `main.go`. Resolve workspace scope before calling `monitorapi.ServeScopedRead`. Keep SQL out of `internal/service` and reuse the radar predicate in `internal/postgres` for both publication and monitor visibility. Run `TestArchitecture` with the root suite.
- Wire routes in `internal/service`. Keep passkeys, sessions and admin checks in `internal/identity`, workspace operations in `internal/features`, monitor reads in `internal/monitorapi`, public endpoints in `internal/publicapi` and shared storage in `internal/postgres`. Enforce authorization and tenant isolation on the server. Keep public responses explicitly scoped, including the pilot radar allowlist.
- Keep enrollment and reporting in `internal/agents` and client sources and packaging in [downbad-agent](https://github.com/shady-labs/downbad-agent). Pin the exact signed Linux release asset and its matching SHA256SUMS and signature under internal/service/agentrelease. Verify all nine published assets, compare against a clean tagged module and update TestLinuxInstallerCompatibility without changing the trusted key. Do not import the agent module into the API or edit the generated script. Verify /install.sh against the previous release, test enrollment and reporting, and coordinate desktop URL and checksum changes with the web repo. Keep legacy downloads available. Use `internal/worker`, `internal/network` and `internal/outbox` for scheduling, probes and webhook delivery. Keep one production scheduler. Never run local polling against the pilot.
- Supply graphs through scoped Go reads and the web repo’s shared charts. Keep numeric server history in `internal/postgres/metrics.go`, range analytics in `analytics.go` and retention in the worker. Preserve empty intervals and sample weighting. Test tenant isolation, time boundaries, expiry and public field restrictions. Keep private telemetry and probe details off status pages.
- Append the next consecutively numbered SQL file in `supabase/migrations/`. Preserve applied files and the frozen baseline. Leave transaction control to `cmd/build`. Use backward-compatible changes and keep runtime and migration roles separate.
- Vercel builds this repo in `team-shady/cockblock-api`. Previews validate migration files only. The guarded production build applies pending migrations and checks runtime privileges before promotion. Verify the applied list and preflight logs. A deployment rollback cannot undo committed SQL. Fix schema issues with a forward migration.
