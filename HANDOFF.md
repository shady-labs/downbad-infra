# pninefive API handoff

## Verified installers · 29 Dec 2026 UTC

[API #185](https://github.com/shady-labs/downbad-infra/pull/185) reached production with the API and worker online. All ten radar entries returned regions. The full pilot history includes three start times and one external reference. The UI depends on the versioned alert edits and migration 037. Leave 037 applied on rollback.

[Agent v1.6.1](https://github.com/shady-labs/downbad-agent/releases/tag/v1.6.1) and [CLI v1.1.6](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.6) are published. The agent signature, CLI workflow provenance and checksums were verified against their source commits. The CLI passed a disposable Mac onboarding test. Hosted clean-install, upgrade and reinstall checks on all three platforms must pass before promotion. Confirm /install.sh and both /cli installers after deployment, then release the interface. To revert, restore the previous verified installer pins as a set. Keep credentials and update policies intact.

## Alert edits and public context · 29 Dec 2026 UTC

Apply migration 037 before the API, then deploy the interface. [Alert edits](docs/reliability.md#editing-alerts) preserve delivery history and paused state. Keep opt-outs in force. Check a paused edit, stale tab and a recipient change on a disposable workspace. Server notification content was tested with fixtures only. Radar exposes the probe region. Public status adds monitor start dates and marks only the pilot’s exact GitHub Homepage check external.

The local Go vet, race, disposable TLS database, previous executable and preview build checks passed. Confirm the live migration, worker and public output after deployment. For rollback restore the previous interface and API in that order and keep 037. The earlier worker can use the new schema.

CLI v1.1.6 is a help-only candidate. All six builds and checksums passed locally. Verify release provenance and run the hosted installer tests before changing the served pin. Existing sessions and agent updates are independent.

## Website security and drift · 29 Dec 2026 UTC

[API epic #80](https://github.com/shady-labs/downbad-infra/issues/80) · Backend only. [Website intake](docs/website-monitoring.md) (#36) evaluates facts supplied by an authorized reporter. It never fetches a site. The source owns measurement accuracy, collection cadence, local exclusions and fingerprint keys. [Baseline decisions](docs/security-baselines.md) (#37) require a current member and a fresh, matching asset, environment, rule, observation and revision. An accepted difference does not dismiss a finding. [Security delivery](docs/security-notifications.md) (#38) defaults off. A member can explicitly route new events by environment and severity to an existing workspace-wide webhook. Deduplicate retries by delivery ID. No dashboard edits, new secrets, release pins or changes to email.

At handoff, the local race suite, previous API rehearsal, CLI checks, deployment filter and preview compilation passed. Independent review prompted an active membership recheck and consistent lock order on concurrent opt-out and recovery. Both fixes passed re-review. GitHub checks and production verification follow on the PR. No pending product decision.

The disposable TLS journey uses a healthy certificate, approval, expiry warning, exact replay, missing measurement and a fresh passing result. Check for one opening, no recovery on missing evidence and one recovery verified by the source-built CLI. Separate worker fixtures cover escalation, cancellation and retries. The synthetic delivery comparison is documented with the webhook contract.

Release with additive migrations 034–036. Check the Production run, Vercel applied list and runtime preflight, authorized route boundaries and worker freshness after 90 seconds. Keep deployment evidence on the epic. To roll back, withdraw active security routes first to cancel pending sends, then restore the previous API. In-flight requests may finish. Older builds can write observations and trigger the queue but cannot dispatch security deliveries. Keep the tables and history, and fix schema issues forward. Next owner for any UI work is the interface team.

## Production URL discovery · 29 Dec 2026 UTC

[Interface #122](https://github.com/shady-labs/downbad-interface/issues/122) · Ship API before web. The [import guide](docs/github-import.md#production-url-suggestions) describes optional per-service suggestions and compatibility. No migration, new secrets, provider settings or agent release. Keep review and activation independent. The [fixture](https://github.com/shady-labs/pninefive-import-fixture) has a homepage and no deployment record at the tested SHA. The disposable database rehearsal used simulated authorization and PR state, matched the deployed route and test, then recorded a real worker HTTP 200. Retest manual fallback and service isolation when changing discovery.

## Public GitHub import · 29 Dec 2026 UTC

[Interface #122](https://github.com/shady-labs/downbad-interface/issues/122) · [GitHub App](https://github.com/apps/pninefive-monitoring) is publicly listed. Existing installation scope stays selected. Each member authorizes their own GitHub account and approves a production target and any diff. Earlier pilot limits below are historical.

[Fixture #4](https://github.com/shady-labs/pninefive-import-fixture/pull/4) served the reviewed bytes without GitHub deployment records. Rehearsed with system variables off and on, then restored the fixture settings. In disposable TLS Postgres, simulated GitHub consent and PR state, matched the live route and recorded a real worker HTTP 200 twice in separate runs. No second production monitor or external account was created. Watch first external installs for organization approval delays, GitHub quota, duplicate jobs and time to first reading.

Set `PNINEFIVE_GITHUB_WORKSPACES` to a standalone `*` for the production build. Verify API and worker before shipping the web PR. [Rollback and operator guide](docs/github-import.md) covers switching back to named workspaces. Preserve the master enable flag, token encryption key and all existing connections. No schema change or binary release.

## GitHub import pilot · 29 Dec 2026 UTC

[GitHub import #122](https://github.com/shady-labs/downbad-interface/issues/122) · Deploy the compatible API first. Migration 033 stores encrypted user grants, expiring challenges, job snapshots, delivery fingerprints and audit outcomes. The scheduler reconciles one due job after regular checks. A signed delivery can wake a job, never approve it. The [operator guide](docs/github-import.md) covers credentials, quota measurements, rollback and disconnect. The local fixtures exercise scoped GitHub calls, concurrent PR recovery, failed deployments, duplicate deliveries, revocation and monitor history.

The initial pilot verified one selected fixture repository and one real deployed reading. Keep the workspace allowlist in place. Keep existing URL and host flows. No agent or CLI release.

## Agent installer promotion · 29 Dec 2026 UTC

The receiver from [#177](https://github.com/shady-labs/downbad-infra/pull/177) precedes this pin. Verified the tag, nine digests, signed manifest, installer and six binaries for [v1.6.0](https://github.com/shady-labs/downbad-agent/releases/tag/v1.6.0). Release owner verifies the hosted installer hash, API revision and fresh worker after deployment. Restore the previous pin separately from installed-host recovery. Keep the CLI at v1.1.5. See the PR for final evidence.

## Monitoring polish · 29 Dec 2026 UTC

[Agent #15](https://github.com/shady-labs/downbad-agent/issues/15) and [Infrastructure #44](https://github.com/shady-labs/downbad-interface/issues/44) share the [report contract](docs/reliability.md#interface-readings). No migration or new credential. Release owner deploys this receiver first, verifies the runtime and worker, then promotes signed agent v1.6.0 and the installer pins. Keep the existing installer until signature and digest verification. On rollback an older API can reject one in-flight extended report. The agent resumes ordinary sampling. See the PR for PostgreSQL and production evidence.

## Deployment budget · 28 Dec 2026 UTC

Keep related changes in one PR. Use `bash scripts/check-production.sh` on current master before a manual retry. It checks for a pending production deployment and compares the live tree with master. CI tests the filter on disposable history, including mixed changes, renames and a missing baseline. It would skip one of the last 30 API merges through 6d525d9. Vet, TLS PostgreSQL race suite, standalone worker, preview build, CLI builds and installer checks passed. A dedicated master-only hook is configured. The Production workflow replaces direct Git production builds. Preview branches stay native. Release owner to verify hosted checks, production revision and health. See the companion PR for final rollout status.

## Security findings · 27 Dec 2026 UTC

[Infra #35](https://github.com/shady-labs/downbad-infra/issues/35) under [#80](https://github.com/shady-labs/downbad-infra/issues/80) builds on [observations #160](https://github.com/shady-labs/downbad-infra/pull/160). Migration 032 groups historical failures into open findings pending fresh verification and tracks subsequent transitions atomically with observation delivery. [API and CLI contract](docs/security-findings.md) covers effective exception expiry, assignment, verification, history and read/write separation. Certificate checks default to high severity and other rules to medium. No automatic scanning, notifications or CLI publication. The web inbox remains [interface #26](https://github.com/shady-labs/downbad-interface/issues/26).

Go 1.27.5 module verification, vet, preview build, six CLI builds and shell installer passed. Disposable TLS PostgreSQL covered a healthy site with an expiring certificate, duplicate delivery, expiry, stale and late results, recurrence, scoped CLI and browser access, migration import, previous API d8bcccb and worker rollback. The first race run failed macOS probe staging. The full suite passed with GNU coreutils. After integrating the independent #173 fix at d268a08 the default Mac root race tests, vet and preview build passed. No production writes during testing. See the PR for hosted and deployment evidence. Release owner checks migration 032, runtime preflight, signed-out routing, both production aliases and worker freshness before closing #35. Roll back the executable only and retain the additive schema and history.

## Service verification · 27 Dec 2026

[Technical rebrand](https://github.com/shady-labs/downbad-interface/issues/125) · [Probe verification](https://github.com/shady-labs/downbad-infra/issues/157). CLI v1.1.5 matched both live installers on all four routes after #171. The web upstream uses api.pninefive.xyz. Both regional aliases produced signed samples. One 30-second scheduler remains. Production mail verification, test, simulated outage, recovery and opt-out passed. The sender is outbound only. Inbound mail is deferred. Keep the old routes and sender available for independent rollback.

On macOS a bare mktemp can put a probe build outside the test directory. Use an explicit staging template. Recheck both builds with TestIsolatedProbePackages and keep the signed live probes unchanged. No service or database migration is needed for this packaging fix. See [integration notes](https://github.com/shady-labs/downbad-interface/issues/127).

## Outbound alerts · 27 Dec 2026

[Email #158](https://github.com/shady-labs/downbad-infra/issues/158) · All six email types include “This inbox isn’t monitored.” in HTML and plain text. The owner deferred inbound mail. See [reply handling](docs/email-alerts.md#replies) before offering support by email. Preserve verification links and workspace opt-outs. No DNS, Brevo, recipient or scheduler changes.

TestEmailLayouts passed for all six formats in HTML and plain text. The release owner should verify the deployed master revision and worker heartbeat before announcing the footer. Vercel previously hit its daily limit. A merge alone does not confirm deployment.

## Ongoing community probes · 27 Dec 2026

[Community probes #132](https://github.com/shady-labs/downbad-interface/issues/132) · [Runbook](docs/community-pilot.md). A new link starts a 24-hour trial by default. Skip trial and later promotion require explicit ongoing consent before the signed mode proof can authorize a local Windows installation prompt. The invitation still expires in 15 minutes. Browser access ends 48 hours from issue. Existing guided and legacy trials retain their deadlines. Hourly maintenance clears ongoing readings older than 48 hours.

Go vet, six CLI builds, installer checks, preview compilation and the full race suite with disposable TLS PostgreSQL, worker isolation and previous API rollback passed. An earlier run failed the existing report IP hint assertion. The full rerun passed unchanged on that path.

Deploy additive migration 031 and verify the Go runtime and worker before promoting the signed probe-v0.3.0 and web changes. The coordinator owns permission, hosting limits, provider retention and real PC testing. No production invitation during release verification. Revoke before rollback and retain the migration. The integrated branch preserves the separate CLI v1.1.5 promotion and regional packaging from #171. See the PR for release evidence.

## Installer promotion and regional packages · 27 Dec 2026

[API #170](https://github.com/shady-labs/downbad-infra/pull/170) and [web #142](https://github.com/shady-labs/downbad-interface/pull/142) shipped. Radar switched at 21:01:20 UTC after the slow sample gate held. All three series advanced with untouched prior history. The web gateway now uses the verified direct alias. One scheduler remained active. Both isolated packages build with the new dependency. The release owner should recheck signed receipt timestamps after each regional promotion and use [the service runbook](docs/service-routing.md) for independent rollback.

[CLI v1.1.5](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.5) passed publisher, master commit, provenance, eight GitHub asset digests and six binary checksum checks. The PR requires the three hosted signed install, upgrade, reinstall and rollback jobs. Check both installer paths on the four API entry points after promotion. Restore SERVED_VERSION v1.1.4 separately if needed. No change to the agent or browser origins.

## Technical rebrand · radar and service compatibility · 27 Dec 2026

[Web #125](https://github.com/shady-labs/downbad-interface/issues/125) covers API #155–159. At baseline the pilot had three operational legacy series, no associated active alert rules or open incidents, and one 30-second schedule. Keep that job and the previous hostnames. The new direct API passed public HTTPS comparisons. Both probe aliases terminated TLS and rejected anonymous traffic. Signed observations still gate dispatch.

The release owner should verify the deployed revision, execute the [guarded radar comparison](docs/radar.md), check the new sender with the authorized test inbox and switch one regional pair at a time. See [service routing](docs/service-routing.md) for rollback. Do not edit customer monitors. Go tests, installer and disposable TLS fixtures cover both sets of URLs, private series exclusion and rollback. Check the linked PRs for final hosted results. Publish CLI v1.1.5 only after master CI and verify provenance before a separate served-pin PR. No agent release or retirement.

## Guided Delhi pilot · 27 Dec 2026

[Web #132](https://github.com/shady-labs/downbad-interface/issues/132) · [Runbook](docs/community-pilot.md). Deploy additive 030 first, then signed probe-v0.2.0 and the web and skills changes. Default empty slot. Never issue a real invite during rollout. Coordinator must confirm retention, authority, budget and stop time before a supervised trial. Keep old device-bound invitations working. Check the PR for current production evidence.

Passed disposable TLS PostgreSQL, race, CLI, preview validation, prior-revision rehearsal and synthetic Chrome administrator → host → signed worker → first reading → withdrawal. Independent review covered isolation and pause controls. Operator verifies migration logs, gate, API and worker beyond 90 seconds. Stop dispatch before rollback and retain schema. Field evidence stays with #164.

## Skip repeat passkey setup · 27 Dec 2026

[Returning sign-in #126](https://github.com/shady-labs/downbad-interface/issues/126). Both old-key login paths now skip automatic creation when this account has a saved native key. This works before the first native sign-in. Keep migration reporting tied to actual native use. Manual backup registration keeps duplicate protection.

Go vet, race tests, disposable TLS PostgreSQL including the separate worker cycle, preview build and CLI tests passed. The first build overlapped a temporary browser fixture. Rebuilding from tracked files passed. At push, hosted checks and rollout are pending. Release owner should verify API first, then web, and confirm both sign-in domains and worker health. Keep both keys usable. No migration or key rotation is required.

## Delhi pilot · 27 Dec 2026

[Contract and queue](docs/community-pilot.md) cover infra #162 and #163 under [web #132](https://github.com/shady-labs/downbad-interface/issues/132). Migration 029 starts closed. The production-only signing seed is provisioned. No invitations authorized. The coordinator owns baseline, retention, consent and cutoff before #164. See the PR for deployment evidence.

Vet, preview build, race suite, disposable TLS PostgreSQL, previous API rehearsal and Chrome → Go → worker fixtures passed. An initial previous-version address hint test failed once and passed on a clean rerun without a code change. Independent review fixes are recorded in the operator guide. Verify production migration, closed status and heartbeat beyond 90 seconds before web rollout. Stop dispatch before rollback. Keep 029 intact.

## Passkey registration by domain · 27 Dec 2026

[Sign-in follow-up #126](https://github.com/shady-labs/downbad-interface/issues/126). Creation options now omit verified credentials from the opposite hosted domain. Unknown keys remain in the duplicate check. No schema, login verification, quota or session changes.

Go vet, race tests, preview build, CLI checks and disposable TLS PostgreSQL passed, including first save, backup proof, mixed and unclassified keys. Local Chrome with a virtual authenticator covered the retry and direct login. At handoff, CI and deployment are pending. Release owner should verify API first, then web. A physical Apple Passwords save and subsequent direct login are still needed to confirm the reported Mac case. Keep both domains available.

## Passkey migration evidence · 27 Dec 2026

Part of [interface #126](https://github.com/shady-labs/downbad-interface/issues/126). API first, then the Users view. The production build applies additive migration 028. Existing credentials start unknown. A verified sign-in with a pninefive.xyz key marks the account migrated. Saving or proving a backup alone does not. Keep both domains working.

Local vet, race tests, preview build, CLI builds and disposable TLS PostgreSQL passed, including a previous-API rehearsal on 028. Keep #160’s security observation migration 027 intact. Release owner should check CI, migration logs, both login hosts and worker health. Roll back the executable only if needed. Any gap in tracking requires a fresh observation period before considering retirement. [Operating guidance](docs/reliability.md#passkey-migration-evidence).

## Security observations · 27 Dec 2026

[Infra #34](https://github.com/shady-labs/downbad-infra/issues/34) under [#80](https://github.com/shady-labs/downbad-infra/issues/80) adds [observation history](docs/security-observations.md) and coverage from authorized sources. [Inventory #153](https://github.com/shady-labs/downbad-infra/pull/153) shipped as 772e450 with migration 026, verified preflight and advancing worker health. This branch includes native passkeys from #154. Migration 027 adds the asset binding for dedicated writers and an append-only history. Manual metadata and existing scopes remain compatible. No collector is enabled. Findings and website checks stay with #35 and #36.

Go 1.27.5 module verification, vet, disposable TLS PostgreSQL race tests, concurrent replay, real CLI and API isolation, worker cycle, rollback rehearsal against 3782f83, preview build, shell installer and six CLI builds passed locally. Check the PR for CI, Windows installer and deployment evidence. Before rollout, keep writes on disposable fixtures. Release owner verifies migration 027, preflight, public scope discovery, signed-out denial and worker health over 90 seconds. No CLI publication. Review history volume and retention before enabling high-frequency reporting. For rollback retain the migration and restore the prior dual-RP API.

## Native passkeys · 27 Dec 2026

Follow-up to [#116](https://github.com/shady-labs/downbad-interface/issues/116). Release this API before the web client. The public site now defaults to its own RP. The original RP remains available through explicit sign-in and backup proof. A successful original sign-in on pninefive.xyz offers optional native enrollment bound to that new session. No batch conversion or database migration. Keep the original site and related-origin policy online.

Disposable TLS PostgreSQL and Chrome virtual passkeys covered new signup, legacy verification, skipping, cancellation, same-workspace upgrade and direct return. After CI, verify both challenge origins, preflight and worker. For rollback restore web first and retain the dual-RP API. Reverting to the pilot-only API would strand native-only users. See [reliability](docs/reliability.md). Reconciled the parallel inventory changes in #153. This login path uses the existing challenge and passkey tables.

## Asset inventory and coverage · 27 Dec 2026

[Infra #33](https://github.com/shady-labs/downbad-infra/issues/33) under [#80](https://github.com/shady-labs/downbad-infra/issues/80) is in development. Migration 026 adds private workspace inventory. The [contract](docs/security-inventory.md) covers the session route, opt-in developer scopes, source-built CLI, identity conflicts and check expiry. Registration starts without a monitor. Missing evidence never establishes health. No source collection, observation ingestion, MCP tool or default grant changed.

Local verification passed with Go 1.27.5. Module verification, vet, disposable TLS PostgreSQL race tests with the real CLI and two workspaces, separate worker tests, previous API rehearsal at 12b415e, preview validation, six CLI cross-builds and the shell installer passed. See the PR for hosted checks including Windows. No deployment or CLI publication. Review the 250-asset and 32-check bounds and manual snapshot semantics before merge. Release owner verifies migration 026, runtime grants, API health and worker heartbeat after an authorized rollout. Deploy API before [web #26](https://github.com/shady-labs/downbad-interface/issues/26) and client releases. Provenance stays with [#34](https://github.com/shady-labs/downbad-infra/issues/34).

## Returning-user sign-in · 27 Dec 2026

Follow-up to [#116](https://github.com/shady-labs/downbad-interface/issues/116). Deploy API before web. Only the related production site can issue a login window challenge. It requires a verified assertion from the original RP and the issuing site's single-use cookie. Direct login, registration, backup and service access keep their existing verifier. No database or configuration change.

Local TLS PostgreSQL and synthetic Chrome tests confirmed same-workspace sign-in, cancellation, rejected mismatched origins and replay protection. Check CI, production preflight, both login origins and worker health. Restore the previous web build before reverting the API if necessary.

## Distribution · 27 Dec 2026

The [agent installer](https://pninefive.xyz/install.sh) serves signed v1.5.2. Existing hosts keep their identity and update policy.

The nine agent assets, signature, version, tagged source and generated installer were verified against the pinned key. Require signed migration checks before promotion. After release compare the live installer hash and validate health, deployment revision and runtime preflight. Restore the previous installer if needed. Never rewrite an existing tag.

## Distribution · 27 Dec 2026

The [shell and Windows installers](https://pninefive.xyz/docs#cli) select the [attested CLI v1.1.4](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.4). The previous executable is saved on upgrade.

The six binary checksums, GitHub digests, master SHA and workflow provenance were verified. Both local and hosted-origin tests passed on disposable PostgreSQL, including approval and revocation. Run the signed install, upgrade and reinstall matrix from a test/published-cli branch on every served CLI bump. Verify runtime preflight, installer URLs and worker after merging. Restore the previous served pin if needed.

## Distribution · 27 Dec 2026

CLI v1.1.4 uses [pninefive.xyz](https://pninefive.xyz) for new sign-ins. The command remains `downbad`. Existing saved CLI and MCP sessions stay bound to their original host.

See [#116](https://github.com/shady-labs/downbad-interface/issues/116). After the release commit passes master CI, publish through the signed CLI workflow. Check all six binaries and provenance before advancing SERVED_VERSION. The promotion above supersedes the original v1.1.3 pin. Run the identity, grant, worker and installer suites with disposable data.

## pninefive rollout · 27 Dec 2026

[Epic #116](https://github.com/shady-labs/downbad-interface/issues/116) · Use [pninefive.xyz](https://pninefive.xyz) for new API, MCP and email links. Accept that exact related origin for the existing hosted passkey RP. Existing CLI logins stay bound to their original destination. The [pilot status page](https://pninefive.xyz/status/pilot) and badges display pninefive for the original pilot labels while preserving stored monitor names and incident history.

Go vet, race suite, preview build, shell installer checks and disposable TLS PostgreSQL passed, including pilot registration followed by a pninefive assertion. Confirm the worker after rollout.

The release owner verifies the API before the web rollout, then the agent source and skills. Track final deployment checks on the epic. Preserve previous hosts, published downloads, updater paths, migration guards and the single scheduler. Revert the affected PR or restore the last working deployment if needed.

## Opt-in Vercel previews · 27 Dec 2026

Every pull request runs GitHub CI. Choose a branch such as `preview/login` for a hosted review. Routine branches save deployment capacity. Merging to `master` triggers production. See [release steps](RELEASING.md).

Vet, race tests, local preview build and disposable TLS PostgreSQL with migration 025 and worker tests passed. Local branch matching covered production, opt-in, routine and nested names. Release owner to check the ordinary PR, then verify the production SHA and health after merge. Record quota delays and final results on the paired PRs.

## HTTP check phase timings · 27 Dec 2026

Part 1 of [#125](https://github.com/shady-labs/downbad-infra/issues/125). Region, status, duration and threshold already shipped in #129; this adds the remaining phase breakdown. `internal/network/timing.go` times DNS and connect inside the public-address dialer (Go's trace hooks do not fire for a custom resolver and dialer) and TLS and first byte through `httptrace`. Timing starts inside the probe, so scheduler delay and worker startup are excluded, and the body is never awaited. `Classify` keeps the existing rule: a 2xx at or above a positive slow limit is degraded. The remote probe receipt check now uses the same function. Phases travel as an optional field in the signed probe reply. Older probes simply omit it, and phases that do not fit inside the total are dropped without losing the observation. The worker stores them for HTTP checks only. TCP results carry DNS and connect in memory but are not persisted yet.

**Migration 025** adds nullable, non-negative `dns_ms`, `connect_ms`, `tls_ms` and `first_byte_ms` to `overline.checks`. It never backfills, and the existing table grants cover the new columns. Deploy API first; the web interface can then show `phases` on monitor detail and in Copy for AI. Rolling back the executable leaves the columns unused. Do not roll back the schema.

Verification: `go vet`, the full race suite against a disposable loopback TLS PostgreSQL 15 database (025 applied through the ledger test), the worker-only cycle and the preview build passed locally. New coverage: the 499/500/501 ms boundaries, a disabled threshold, 302 and 503 responses, delayed headers versus a delayed body, a literal IP skipping DNS, a timeout keeping the phases reached, TCP, a timed TLS handshake, remote phase validation, worker storage and history reads including a historical row. Still open in #125: the multi-location comparison and the regional pilot decision.

## Status badge · 27 Dec 2026

[#67](https://github.com/shady-labs/downbad-infra/issues/67): `GET /status/{slug}/badge/{componentId}.svg` renders one published monitor or manual component as an accessible SVG with a `<title>` and `aria-label`. `internal/postgres/public.go` applies the status page visibility rule (page enabled, monitor published, same workspace). Missing or stale readings show `unknown`, a paused monitor shows `paused`. `Cache-Control` stays at or below 60 seconds and ends at the stale cutoff. Hidden, removed and cross-workspace IDs get the same uncached 404. Names are XML-escaped and shortened to 40 characters. The SVG carries no IDs or incident detail.

Verification: `go vet`, the full race suite against a disposable loopback TLS PostgreSQL 15 database, the worker-only cycle and the preview build all passed locally. `TestBadge` covers states, cache bounds, escaping, truncation and malformed paths. `TestPublicBadgeVisibility` covers published, unpublished, cross-workspace, paused, renamed, removed and disabled-page cases. No migration, CLI, MCP or agent change. The web interface can add a copy-embed control later; the API is usable without it. After deployment, request a badge for a published pilot component and check the 404 for an unpublished one.

## Outage and recovery email details · 27 Dec 2026

The email worker captures heartbeat gaps and approved HTTP failure details at alert time. Both message formats include UTC timestamps and a link to the affected server or monitor. Recovery emails include the observed duration. The regression cases cover queued payloads, HTML and plain text, and the exclusion of raw probe details. GitHub CI runs the disposable TLS PostgreSQL suite before pilot rollout. Verify the updated outage and recovery separately in the test inbox after deployment. The API rollout has no migration or agent upgrade.

## Workspace validation · 27 Dec 2026

The production API at [#136](https://github.com/shady-labs/downbad-infra/pull/136) served both verified CLI v1.1.3 scripts. Worker and API health passed after rollout. The independent web follow-up covers enrollment wording and narrow layouts.

Recipient QA covers preview, replay, retry and stop in disposable PostgreSQL. The new test in `internal/service/email_test.go` also checks that a stop between claim and dispatch excludes only that recipient. One pilot verification reached provider acceptance on the first attempt. Keep personal delivery evidence out of the repo. No new migration, runtime change or binary release. Check the validation PR for CI and production results. After merge, confirm worker health past 90 seconds.

## Disposable localhost launcher · 27 Dec 2026

`bash scripts/local-postgres.sh` starts a fresh native PostgreSQL 15+ TLS fixture and the API worker on loopback. It applies baseline grants and uses the existing migration ledger fixture before starting. Node 24 web runs separately at localhost:3000. Accounts and history disappear when the launcher exits. The child environment excludes inherited hosted database, provider, remote probe and scheduler settings. No production changes or migration files are included.

Backend owns `scripts/local-postgres.sh` and these three root docs exclusively. No shared contract, web change, roadmap change or release dependency. Open PR #17 is independent dependency maintenance. Email PR #138 shares the root docs but changes separate sections; the launcher does not touch sender or worker source.

Go module verification, vet, the complete race suite on native TLS PostgreSQL 15, the separate worker suite and preview build passed. Web typecheck/build and all 83 tests passed with loopback access. The initial launcher trials exposed PostgreSQL 14 syntax incompatibility and strict fixture-name checks; the final launcher requires 15+ and uses `cockblock_go_test`. Invalid ports, inherited provider/hosted settings, child failure cleanup and an occupied database port were exercised. Default startup passed on alternate ports; SIGTERM stopped both API and database and preserved exit 143. Local browser inspection confirmed the synthetic demo and account entry page; API and web health reported worker online beyond 90 seconds. Native launcher checks ran on macOS ARM64; Linux execution, inbox delivery and hardware accessibility are unverified. Merge and production promotion remain separate.

## CLI v1.1.3 installer promotion · 27 Dec 2026

[Master CI](https://github.com/shady-labs/downbad-infra/actions/runs/52033133121) passed on c841ab0. The [release workflow](https://github.com/shady-labs/downbad-infra/actions/runs/52033511976) published [v1.1.3](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.3). Verified the tag and attested manifest against that SHA, checked all six binaries against independent builds and ran the macOS ARM64 version command.

Both installer routes use one served version. See the [promotion PR](https://github.com/shady-labs/downbad-infra/pulls?q=is%3Apr+v1.1.3+installer) for hosted Windows, preview, deployment and GET/HEAD results. Verify API and worker health after the heartbeat window. Roll back by restoring SERVED_VERSION to v1.1.2 through a PR. Preserve the published tag and candidate version. No migration or agent change.

## Workspace review · 27 Dec 2026

**API first.** The interface needs migration 024 and the recipient preview and stop routes. Recipient decisions are explicit, and queued mail is cancelled on opt-out. Verify the delivery ID of the specific test. Recheck [the PRs](https://github.com/shady-labs/downbad-infra/pulls?q=is%3Apr+audit) for release evidence. Preserve stop routes and the schema on rollback. See [recipient safeguards](docs/reliability.md#email-recipients).

**Integration.** The private list separates probe failure count and evidence from the monitor decision. Infrastructure uses the locked server name on creation. Reusing an endpoint leaves names and links alone. The credential view shows bounded tool activity. Keep assistant grants separate from host monitoring. [Agent #43](https://github.com/shady-labs/downbad-agent/pull/43) shipped v1.5.1. Its new installer and signed manifest passed independent verification. [Skills #34](https://github.com/shady-labs/downbad-skills/pull/34) follows the interface.

**Verification and release.** Local race tests, CLI builds for all six targets, installer checks, disposable database flows and the browser integration rehearsal cover the release. Use the latest PR for the final migration, previous-binary, hosted CI and production results. The API and interface deployed in order. Migration 024 passed and all seven skills were verified remotely. Recheck the production SHA and worker after 90 seconds. No live recipient tests or existing monitor edits required.

## Admin reports · 27 Dec 2026

Release candidate for [web Reports](https://github.com/shady-labs/downbad-interface/blob/master/IDEAS.md#admin-reports). Deploy API first. Migration 023 adds a read-only runtime archive in the private schema. The admin transaction gates metadata, documents and individual images. The archive follows fresh platform sessions and stays outside workspace visits and bearer routes.

Local vet, race, disposable TLS PostgreSQL including worker, and preview validation passed. Release owner should verify the migration ledger and runtime permissions, import reviewed reports privately, verify published counts and direct access denial, then deploy web. Record rollout evidence on the paired PRs. Roll back the executable independently of the additive tables.

## Uptime suggestions · 27 Dec 2026

[Web companion](https://github.com/shady-labs/downbad-interface/tree/feat/uptime-suggestions) uses a session-only server hint and an optional create-only guard. Migration 022 adds nullable report address and timestamp columns. The relay signing secret is configured on the two Production projects only. No new agent binary, MCP scope, external lookup or scheduler. Never copy actual report addresses into release notes.

Go verification, vet, preview build, the race suite with disposable TLS PostgreSQL, previous master against the migrated schema, worker checks and signed gateway contract tests passed locally. The release owner verifies current GitHub checks, the API production migration and worker freshness first, then the web rollout. Check both PRs for deployed revisions. If necessary restore web first and roll back only the API executable. Leave 022 applied. Retain the [link safety contract](docs/reliability.md#uptime-address-suggestions) and review detection behavior on shared networks.

## Monitor webhook timing · 27 Dec 2026

The worker stores [optional timing fields](README.md#monitor-webhook-timing) in the original delivery payload. Failed HTTP and TCP attempts can include elapsed time. Only successful probes supply latency. Recovery measures the automatic incident from opening to resolution, including for heartbeat monitors. Retry delays cannot change these values. No migration, new permissions, or changes to email, test sends or infrastructure alerts.

Go module verification, vet, the race suite on disposable TLS PostgreSQL, the isolated worker suite and the local preview build passed. The tests cover a delayed retry, a degraded recovery, zero readings, a missing incident and a clock moving backwards. The combined race and worker suites also passed with the UX changes. A merge check against [#134](https://github.com/shady-labs/downbad-infra/pull/134) at `d02cc3d` was clean on top of [Admin Reports](https://github.com/shady-labs/downbad-infra/pull/133). The only difference from the tested combination was CLI release documentation.

Reconciled the branch with master after UX #134 merged. The prior combined tests covered the resulting code. Fresh CI and a hosted preview are tracked in [PR #135](https://github.com/shady-labs/downbad-infra/pull/135). Production rollout is pending. Before release, confirm a disposable receiver accepts the optional fields. Rolling back the API stops new fields on future events. Already queued deliveries retain their original payload.

## Workspace UX audit · 27 Dec 2026

API candidate for [interface #97](https://github.com/shady-labs/downbad-interface/issues/97) and the four UX packages. Deploy this PR first. Migration 021 adds passkey display metadata and an insert-only link event table. The public monitor contract adds heartbeat receipt time only to scheduled jobs. Reusing an endpoint through combined enrollment still works. A dashboard create-only race now returns 409 for review. The admin overview carries exact IDs and due timestamps.

Local checks include disposable PostgreSQL migration, account isolation, shared monitor IDs, coverage reuse, worker and browser tests. The PR holds final run results and live evidence. Before merging web, check the production build ledger, runtime privileges, health and a fresh worker heartbeat. Roll back the executable if needed, leave additive SQL in place and fix schema forward. Owners should decide a retention window for link events before growing the pilot. No agent, CLI, scheduler or regional deployment requested.

## Radar synthetic baseline · 26 Dec 2026

Test-only baseline and local experiment evidence, prepared for a draft PR after focused QA/Optimisation review. Backend owns the baseline, related documentation and subsequent PR checks/review fixes. No deployment, schema or runtime change is part of this work. The API handler and existing tests were restored byte-for-byte after rejecting a serialized-cache candidate. Keep #69 and #73 open and their native dependency unchanged; this does not cover the other API routes, SQL/pool profiling, worker lag, instrumentation overhead or sustainable throughput in #69.

Environment: source `ac3781ee8c0fdf5685994a6f481d6d75b69c3577`, Apple M2, darwin/arm64, macOS 27.2.1 (26B131), Go 1.27.5, GOMAXPROCS=2. The exact official `go1.27.5.darwin-arm64.tar.gz` archive was verified against SHA256 `fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0` before user-local installation. No global PATH/profile or manifest changes. Power/background workload was not controlled, so variability and outliers remain relevant.

The deterministic full fixture has ten synthetic monitors, 24 live samples each, no incidents and full 24/28/30/90 bucket windows. Fixed serverTime is 1800000000000. Response length including newline is 143,129 bytes; SHA256 of the response **without** newline is `4069a3559bf5787aed3bcaeab8150f03e0f70d071f34482df964f9a4f7febaf0`. Empty response length is 40 bytes including newline, hash without newline `521f245df51e6162d039109fda9626a88f281605bc15f8eb8272083b03db871d`. This independently generated workload is not the historical 148,489-byte #68 fixture and does not satisfy exact reproduction of that fixture. Nil, empty, escaped Unicode/HTML, partial/null and malformed RawMessage responses are checked against the runtime handler by `TestRadarSyntheticBaselineParity`.

Reproduction from the repository root, using an explicitly selected Go 1.27.5 bin directory on PATH and GOTOOLCHAIN=local:

```sh
GOMAXPROCS=2 RADAR_HTTP_SAMPLE=1 go test -mod=readonly ./internal/service -run '^TestRadarHTTPBaseline$' -count=1 -v
GOMAXPROCS=2 go test -mod=readonly ./internal/service -run '^$' -bench '^BenchmarkRadar(Encoder|Mixed)$' -benchmem -benchtime=1s -count=3
```

These commands reproduce only the retained baseline. The rejected candidate, paired comparison and heap sampler are not included in this repository and cannot be reproduced from this checkout; their results below document the local experiment only.

Fixture construction is outside timing. The encoder reuses a bytes.Buffer and envelope; its allocations do not represent a whole HTTP response. HTTP is serial loopback TCP with reused client connections and complete body draining, 100 warmup requests followed by 3,000 measured requests per case/run and three runs. The test-only frozen reference injects only the clock into the original handler, with a parity check against the actual handler; it must be reviewed after runtime edits. Advancing that clock by 8,001 ms forces one refresh per request on the same warm handler. The injected read returns synthetic items immediately: no SQL, pool, network probe, cold start or database timing is included.

Final experimental HTTP samples were paired baseline/candidate, reversing order in run 2. All numbers below are p95 milliseconds, each computed from 3,000 individual request durations; these are the three individual run samples, not p99 estimates or confidence intervals.

| Path | Baseline runs 1 / 2 / 3 | Rejected candidate runs 1 / 2 / 3 |
| --- | --- | --- |
| Full warm | 0.471583 / 0.378834 / 0.449500 | 0.127750 / 0.117666 / 0.119292 |
| Empty warm | 0.063500 / 0.072458 / 0.066542 | 0.062584 / 0.061833 / 0.070542 |
| Full refresh | 0.408083 / 0.436041 / 0.430500 | 0.540125 / 0.522959 / 0.526083 |

Warm savings exceed the >=10% and >=0.10 ms experiment gates in every pair. Refresh deltas are +0.132042 / +0.086918 / +0.095583 ms: the first run exceeds the max(5%, 0.10 ms) guardrail. The median delta narrowly fits, but that is insufficient confidence to retain a candidate with this guardrail. Empty warm fits the guardrail. Runtime optimization was discarded rather than selecting favorable samples.

Encoder samples (ns/op, 1 second per sample, three repeats): full baseline 201878 / 201850 / 200125; cached assembly 2367 / 2783 / 2341. Empty baseline 610.1 / 578.0 / 719.3; cached assembly 24.83 / 26.49 / 25.03. Baseline encoder is 136 B/op and 9 allocs/op, versus 0 and 0 with pre-encoded items and a reused output buffer. Precomputation is deliberately excluded here and included in refresh measurements. This passes only the encoder gate (>=25% lower B/op, no allocation-count increase), not the complete acceptance criteria.

Handler elapsed CPU-work proxy (discard writer, ns/op; this is not a process CPU profile): full refresh baseline 200832 / 204196 / 201266, candidate 220251 / 217242 / 218420. At the hypothetical 99:1 hit/refresh mix, baseline 208059 / 204812 / 203427, candidate 5362 / 5426 / 5339. Baseline is 584 B/op and 18 allocs/op for both; candidate refresh is 147598–148105 B/op and 8 allocs/op, mixed is 1650–1667 B/op and 5 allocs/op. Mixed work improves, but allocation volume increases despite fewer objects. The synthetic ratio is a sensitivity case, not observed customer traffic; ns/op does not prove the process CPU gate.

A separate 100-refresh heap sample kept handlers live across GC. Baseline heap before/warm/after-GC: 826816 / 1045400 / 1044384 bytes, sampled peak 1105152. Candidate: 873496 / 1340200 / 1339184, sampled peak 4144776. These are process heap observations, not RSS or exact per-instance memory. Candidate source bounded idle response buffering to one buffer plus current encoded items and in-flight responses; serial GC observations did not grow across generations. Concurrency/peak-memory acceptance is incomplete and cannot be inferred from this sample.

The discarded prototype preserved the original encoder-error fallback instead of introducing a 503. Before the final buffer implementation, focused candidate tests passed fixed-time body/header/newline/null/escaping parity, malformed RawMessage committed-status behavior, writer failure, strict expiry equality, completion-based expiry, cancellation, one concurrent refresh, error caching, removal and independent handler instances. Its later in-flight test and final candidate race checks were not executed before rejection; do not treat them as passed. Current runtime still serializes reads under its mutex, caches success for eight seconds and read errors for three seconds after completion, and allows old in-flight snapshots to finish. Invalid encoding still uses the existing writer's ignored error semantics. Publication SQL and predicates were never changed.

An initial encoder and HTTP trial accidentally overlapped; those timing results were excluded. Serial actual-handler baselines were then run, followed by the controlled-clock matched comparisons above. An earlier fresh-handler-per-request refresh surrogate incurred cold setup costs and was superseded for warm-refresh decisions. These discarded trials are not production or acceptance evidence. No production requests or database fixtures were used.

Final checks passed: `go vet -mod=readonly ./...`; `GOMAXPROCS=2 go test -mod=readonly -race -count=1 -p 1 ./...` (including root architecture checks, with disposable DB settings explicitly empty); focused runtime cache/privacy and synthetic-reference parity tests; and the preview build with a temporary output directory, using `VERCEL_ENV=preview` and `go run -mod=readonly -buildvcs=false ./cmd/build` (`Migration checks complete: validation only`). The HTTP sampler is opt-in and skipped in ordinary suites. A focused verbose run confirmed `TestRadarVisibility` skips without the disposable TLS database; database-backed integration and the separate empty-database worker cycle were not exercised. `git diff --check` passed, and runtime handler/existing tests compare identical to the initial revision. There is no public release, and no runtime behavior to roll back. Remove the baseline benchmark file and this documentation to discard the remaining local work. Any future cache attempt should first address refresh allocation/latency, agree how to assess variance, then rerun equivalent HTTP/compatibility/freshness/failure/race checks with the full gates; encoder savings alone do not justify shipping.

## Current priorities and pending decisions

**29 Dec 2026** · [Signed agent rollout](#agent-installer-promotion--29-dec-2026-utc). Keep the receiver compatible with older reports.

**Documentation reminder · 26 Dec 2026.** The [PR workflow](.github/workflows/docs.yml) reads changed filenames and addition counts without checking out code. Opening, reopening and new commits trigger it. Editing the handoff in the PR description does not rerun it. Check the latest summary after pushing. An incomplete file list calls for manual review. Verify meaningful edits, per-push freshness and any shared roadmap change during review. See the workflow PR for fixture tests and rollout evidence. No branch rules change.

**Parallel work · 26 Dec 2026.** Read the [open PRs](https://github.com/shady-labs/downbad-infra/pulls) alongside the board for changes since this snapshot. Keep the [PR handoff](.github/pull_request_template.md) current on every push. This docs-only change follows the [coordination rules](AGENTS.md#keep-parallel-work-visible). Check its PR for test and merge evidence. The location release is in review.

**Snapshot · 26 Dec 2026.** Follow [Team updates](AGENTS.md#team-updates) and refresh the [live board](https://github.com/orgs/shady-labs/projects/1/views/2) before briefing a teammate. Issue #125 is in progress. Older rollout notes below describe their own release dates.

- **Shipped** — Sprint 4.9 linked server and endpoint setup with [agent v1.5.0](https://github.com/shady-labs/downbad-agent/releases/tag/v1.5.0). Sprint 4.10 added verified email alerts, audited admin controls and branded messages ([web](https://github.com/shady-labs/downbad-interface/pull/91), [API](https://github.com/shady-labs/downbad-infra/pull/124), [setup guidance](https://github.com/shady-labs/downbad-skills/pull/30)). Provider acceptance was confirmed. Gmail rendering still needs recipient feedback.
- **In review · 26 Dec 2026** — [HTTP locations](https://github.com/shady-labs/downbad-infra/issues/125) adds one location per public HTTP monitor. Go vet, signed TLS tests, the disposable PostgreSQL race suite, worker-only gap and outage checks, previous API rehearsal, preview build and both regional packages passed locally. Review the [deployment guide](docs/http-locations.md) before setting any regional binding. QA owns independent checks in all three locations, gaps versus target failures, preview and CI review. Deploy the compatible API first, verify migration 020 and advancing worker health, then release web. No production rollout yet.
- **Next numbered milestone** — Sprint 5 covers [asset inventory and findings](https://github.com/shady-labs/downbad-infra/issues/80) and the [security dashboard](https://github.com/shady-labs/downbad-interface/issues/54). The [roadmap](https://github.com/shady-labs/downbad-interface/blob/master/IDEAS.md#proposed-roadmap) keeps performance work conditional on measurements.
- **In this repo** — Keep one scheduler. Define regional timing and missing-coverage semantics before enabling any new alert behavior. [Maintenance PR #17](https://github.com/shady-labs/downbad-infra/pull/17) showed conflicts and a failing check. Check whether newer dependency updates supersede it before proposing a refresh.

**Briefing verification** — Go vet, the disposable TLS PostgreSQL race suite, separate worker cycle and preview build passed locally. Check the docs PR for hosted results. Verify the Vercel production SHA after merge.

## Branded email previews

The sender uses one embedded HTML template for verification, test, outage, server issue and both recovery messages. The plain version ends with the same action link. Both the queue and copy use the original creation time and 30-minute lifetime. Keep .dockerignore in sync with the embedded template.

For an offline preview, create an empty directory, set BRAND_PREVIEW_DIR to its absolute path and run `go test -count=1 -run TestEmailLayouts ./internal/emaildelivery`. The fixture emits synthetic messages and removes the usable verification URL. Never preview using customer data. The web project must already serve both v1 PNG paths before enabling this template. No migration, credentials or client update required. Revert the API template first and retain the published artwork. The disposable TLS database, worker, preview build and all six template fixtures passed locally. After the production rollout, check the delivery state and ask recipients to review Gmail rendering separately. Provider acceptance alone cannot establish inbox placement.

## God Mode and alert creation

The web client sends X-Downbad-Workspace for the visited workspace on email management requests. Require a matching, unexpired visit and browser session. Keep the recipient proof endpoint outside the visit. The existing access log records the admin, workspace and method with a fixed class for recipients, rules or tests. An allowed request can still fail validation. Check delivery history separately.

Roll out this compatible API before the alert picker. Migration 019 is already live. No new SQL, sender configuration or binary releases. Local TLS integration tests cover workspace separation, verification, test queueing, audit entries and suppression after disable. Recheck production preflight and worker progress after merge without sending live mail. To roll back, restore web first and API second.

## Sprint 4.10 · Verified email alerts

[Operating guide](docs/email-alerts.md) · [Existing multi-channel backlog](https://github.com/shady-labs/downbad-infra/issues/42). This increment covers private email rules only. Keep public subscriptions and other channels separate. The release does not change agent or CLI versions.

Deploy migration 019 with the guarded API build. Check the applied list, runtime permissions, signed installer bytes and worker progress after 90 seconds. Deploy web then skills. Keep the existing webhooks. Verify sender activation separately using an approved inbox. Tests exercise a fake provider, never actual customer delivery. Without production-only BREVO_API_KEY and BREVO_SENDER_EMAIL, email stays disabled. Removing the settings and redeploying stops the sender. Roll back the web before API binaries, retain 019.

Vercel metadata confirmed both settings on Production only. The sender is verified in Brevo with a free mailbox domain warning. Before depending on it for incidents, test confirmation, a rule notification and recovery in an approved inbox. Authenticate the eventual sending domain. Fake delivery, CLI checks and the previous-executable rehearsal passed against disposable fixtures.

The independent review covered recipient boundaries, check history, missing telemetry, cancellation and recovery after cooldown. Keep the regression tests and disposable TLS database rehearsal with the previous API. Alert evaluation uses server reports and confirmed monitor states. Provider acknowledgement can precede a bounce. Do not claim inbox delivery from it.

## Agent v1.5.0

[Release](https://github.com/shady-labs/downbad-agent/releases/tag/v1.5.0) from a804831212a3b8fa9fc237d9862c654484b64b58. Verified the signature, all nine asset digests and a clean module rebuild of the six executables and installer. The install.sh SHA-256 is `391d2cc0d7113e2beeb76f830a21faf96d9a8090d3b32f0eb5b773c89c820bd4`. Keep the signed manifest, detached signature and embedded installer together.

Migration 018 already supports the optional public endpoint. No new SQL or CLI release. Deploy the API first. Confirm the installer bytes on all three routes and check that the healthy worker advances before rolling out web pins and the setup skill. Managed agents follow local policy. To halt distribution revert web and API pins together. Use a higher signed release for machines already updated.

## Sprint 4.9 · One browser approval

Ship API migration 018 before the interface, agent and skills instructions. It adds optional fields to expiring device requests. The old API still handles ordinary enrollment on the new schema. A proposal without a recorded browser decision authorizes no monitor. Restore the previous clients first if necessary, leave 018 intact, and correct SQL using a forward migration.

`internal/identity` binds the optional public target to the machine request. `internal/agents` handles the first report. `internal/features/coverage.go` coordinates it with the desktop running signal and the existing-server dashboard path. Both use the same private-match, quota and link checks. The agent never receives workspace write credentials. Monitor creation is due immediately. A missing result is pending until the worker reports. See [recovery instructions](docs/reliability.md#connect--monitor).

Local verification covers Go vet, module integrity, preview compilation, six CLI builds, installer fixtures, disposable PostgreSQL 17 with TLS, race tests and worker execution plus API 5b4d8a7 before and after migration. The combined fixture covers headless and desktop startup, legacy enrollment, repeated requests, suspended access, stale target, denial, expiration and quota conflicts. Installer pins are unchanged in this PR. Require green hosted checks and a matching preview before merge. After deployment confirm migration 018, preflight, signed-out access denial, API and worker health and fresh observations past 90 seconds.

## Sprint 4.8 · Connect monitors and servers

The API adds [explicit dashboard links](docs/reliability.md#monitor-and-server-links). Migration 017 starts empty, with workspace-qualified foreign keys and no backfill. Agent enrollment still creates only a server. A monitor alone cannot confirm installation. Check the approved workspace and the exact request’s server ID for a stored report before offering a link.

Local checks use Go 1.27.5, six CLI builds, the preview build, TLS PostgreSQL 17 race tests and the separate worker suite. The previous API at `53b1077` was exercised before and after migration. Dashboard tests cover wrong workspaces, admin visits, duplicate requests, deletion, target changes and restricted access. Enrollment fixtures cover Windows, macOS and Linux.

Linking compares the displayed target under a row lock. A stale selection returns 409 without exposing the previous or current target. Test coverage includes stale and empty targets and a replay of the pilot grant block after migration 017. Runtime checks require select, insert and delete privileges on the link table and reject update privileges.

Pending rollout at authoring. Deploy the API first and verify migration 017, runtime grants and health beyond 90 seconds. Then deploy the dashboard and verify both directions in a disposable workspace. Roll the dashboard back first if needed and leave 017 in place. Before restoring the new API, review links if targets changed under the old API. Use forward migrations for schema fixes. No agent update is required. CLI preview copy changes take effect on the next CLI release.

## Agent lifecycle API

[Lifecycle contract](docs/reliability.md#agent-lifecycle) covers the two host calls, dashboard settings and accepted version header. Migration 016 adds per-machine policy, last build and helper status on the existing server row. Existing agents stay unmanaged until someone schedules a helper locally. Keep the original server identity and bearer. A helper status or check request alone cannot establish a healthy upgrade.

Local verification passed with Go 1.27.5, vet, the preview build, CLI packaging and shell checks, and the TLS PostgreSQL 17 race suite. Rehearsed the previous API at `0808545` before and after migration, including the worker. The integration tests cover dashboard isolation, policy retention, legacy reports, rejected metadata and revocation.

## Verified agent v1.4.0 distribution

Migration 016 went live with API 995fa81. Runtime preflight and worker checks passed. The gateway at 63d640a forwards build metadata only on reports. Disposable Chrome, TLS PostgreSQL and real API checks kept two readings on a single server across the simulated client change. Reviewed policy permissions and token boundaries independently.

The agent [v1.4.0 release](https://github.com/shady-labs/downbad-agent/releases/tag/v1.4.0) passed the hosted lifecycle checks. Verified the release commit, all nine files, Ed25519 signature, clean module and generated script before adoption. Compare the public /install.sh on the pilot and API to SHA-256 85919f10b7c46831c258858cb06233f65d8244f6d52299efc478c17254598e52. CLI remains v1.1.2. Use an existing server’s Agent updates command for an in-place transition. Never re-enroll a working machine.

Verify preview and production SHAs, installer bytes, worker progress over 90 seconds and both web guides. Restore the previous v1.3.2 distribution and matching web pins if necessary. Keep the backward-compatible API and migration. Managed hosts can pause automatic application and wait for a higher signed fix. Never change tags.

## Passkey maintenance and CLI v1.1.2

Go 1.27.5 enables go-webauthn v0.18.2 to handle the existing ML-DSA-44 public keys directly. The single assertion path uses the configured browser origin and strict signature policy. Existing counters, session binding, single-use challenges, user verification and presence remain required. No credential rewrite or database migration is needed. Dependabot now includes all three previously deferred minor updates.

The synthetic ML-DSA-44 assertion suite passed with both verifiers. The TLS PostgreSQL suite passed for ES256 registration, sign-in, backup enrollment and replay. Independent review and a disposable Chrome rehearsal passed for both an existing backup key across the API upgrade and fresh registration. Preserve the requested credProps extension in primary registration verification. Hosted checks passed and Dependabot completed a clean run with all three exceptions removed. Restore the previous API deployment on a sign-in regression.

## Go 1.27.5 maintenance

The API, worker, CLI and Docker build use Go 1.27.5. CI and Vercel read go.mod. The URL parser moved to github.com/nationallibraryofnorway/whatwg-url v0.9.2 and x/term to v0.49.0. Both resume monthly updates. Preserve target identity, including internationalized hosts and encoded paths. The separate passkey change above completes the dependency updates.

Local Go module verification, vet, the TLS PostgreSQL race and worker suite, preview build, six CLI builds and shell installer checks passed. Docker uses a pinned multi-platform builder. Include the embedded installer files in its build context. Verify the production SHA, unchanged migration ledger and advancing readings beyond 90 seconds. Roll back the deployment if required. No new migrations or changes to existing downloads in this step.

## Sprint 4.7 · Verified installer promotion

[Data integrity](https://github.com/shady-labs/downbad-infra/issues/98) promotes [CLI v1.1.1](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.1) after the signed manifest, master commit and six binaries were checked. The release candidate stays unchanged. Verify GET and HEAD for both hosted CLI installers after deployment. To undo the CLI promotion alone, restore SERVED_VERSION to v1.1.0. Existing CLI installations do not auto-update.

### Linux distribution

[Monitoring reliability](https://github.com/shady-labs/downbad-infra/issues/99) and [Agent reliability](https://github.com/shady-labs/downbad-agent/issues/28) use the signed [v1.3.1](https://github.com/shady-labs/downbad-agent/releases/tag/v1.3.1) installer asset for new Docker setups. Its SHA-256 is `94cdcda086ec83164faae9fe6726564797f75f02d39b7990ab6562db7a15083b`. The API no longer imports v1.1.1 or needs the agent’s Go 1.26 toolchain. Client development stays upstream. Do not edit generated release bytes.

Verified the nine assets, detached manifest signature, live tag, clean module archive and local installer match. Go 1.25.12 passed vet, race tests with disposable TLS PostgreSQL 17, worker checks, preview compile, six CLI builds, shell fixtures, manifest verification and local installer byte checks. Hosted CI covers Windows. After deployment compare GET /install.sh byte-for-byte and check worker health across the heartbeat window. Revert the pin PR to restore the original installer without deleting any installed host, credentials, historical releases or data.

## Sprint 4.7 · Product quality and reliability

The API owner ships first. Current local evidence covers the four [delivery epics](https://github.com/orgs/shady-labs/projects/1/views/9) with [contracts and operator guidance](docs/reliability.md).

- [Data integrity](https://github.com/shady-labs/downbad-infra/issues/98) — PATCH rejects unconfirmed changes and open automatic incidents. CLI dry runs, refusal, explicit replacement and repeat apply passed against the local PostgreSQL fixture. Verify the dashboard and keep prior CLI binaries on safe errors until a separate release.
- [Monitoring reliability](https://github.com/shady-labs/downbad-infra/issues/99) — Refresh cannot renew stale samples. Queued automatic retries respect disable and resource ordering. Worker progress, partial collection and scoped MCP fields have fixture coverage. Verify public pages, admin progress and webhook behavior after rollout.
- [Agent reliability](https://github.com/shady-labs/downbad-agent/issues/28) — An expired, provably unclaimed ticket can be cleared once. Lost-response, wrong-workspace, racing recovery and old reporter tests passed. Verify native flows separately. Keep legacy downloads until an authorized installer pin update.
- [Customer experience](https://github.com/shady-labs/downbad-interface/issues/72) — Adding a passkey requires fresh proof in the original session. Two simulated authenticators, cancellation, cross-account, expiry and replay cases passed. The integration lead reviewed the passkey change independently. Verify both browser credentials with the new interface before closing.

Local checks passed on Go 1.25, including vet, module verification, the race suite with disposable TLS PostgreSQL 17, separate worker execution, previous API rollback rehearsal, preview validation, six CLI builds and the shell installer fixture. Windows installer execution remains with hosted CI. No public CLI or agent release is part of this API change.

Before promoting the clients, confirm Vercel applied `015_reliability.sql` once, completed the restricted-role checks and serves the merged SHA. Verify public health and advancing worker activity beyond 90 seconds. If needed, revert dependent clients first. Keep SQL in place and use a forward migration. The previous API executable lacks the replacement guard, so suspend target changes during rollback. Check deployed revisions and client evidence in the sprint PRs.


### Historical release staging · CLI v1.1.1

The release candidate is v1.1.1 for reviewed monitor replacements. Both hosted installers and HEAD checks remain on v1.1.0 through publication. The release owner must wait for green master CI and dispatch Publish signed CLI on that exact master revision. Freeze other API merges until the workflow verifies and publishes all eight assets. Verify the downloaded attestation against the workflow, source SHA and master ref. Check all six hashes, then promote only SERVED_VERSION in the installer PR. If publication fails, keep the previous pin and inspect the draft. Existing users keep their installed CLI.

Local release checks cover the served pin for GET and HEAD, missing artifact handling, the shell installer, CLI build matrix and server preview. Windows checks and the full TLS database suite run in CI. Production promotion and release evidence belong in the release record.

## Sprint 4.6 · Browser-first machine enrollment

The API accepts a desktop challenge and port, verifies the user-approved proof or fallback code and tracks installation for the approving user and workspace. The agent submits its service check and the API checks for server history independently. Machine enrollment grants only `agent:enroll`. MCP, CLI and browser automation remain separate. See the [contract](README.md#machine-authorization-contract).

Deploy the API first. Confirm `014_connect_desktop.sql` and runtime preflight in build logs, verify the deployed SHA and check worker health again after 90 seconds. Then release the compatible interface and native agent together. The API keeps its existing embedded Docker installer pin. Verify any installer update against the separate signed agent release. If a release fails, revert the interface and agent guidance first. Leave additive SQL in place when rolling back the API. Pending desktop requests may need to restart using a code.

Local verification passed Go module verification, vet, the race suite, a preview build, six CLI builds and installer tests, plus disposable TLS PostgreSQL 17 migration, worker and previous-executable rollback tests. The integration tests cover approval and replay, workspace isolation, duplicate registration, failure, expiry, old code clients and both orders of first report and local startup. Use `PREVIOUS_API_REF=origin/master bash scripts/test-postgres.sh` before merge for a disposable TLS migration and rollback rehearsal. Verify the actual desktop browser, OS prompts and running service separately on each clean OS. Production and native results belong in the release record.

## Assistant approvals

MCP initialization and propose_change describe the consent boundary. TestSession checks the negotiation contract. No new scopes, mutations or migrations. Reconnect clients to refresh instructions. Revert the instruction change to roll back. Verify native choices and chat fallback separately in the target client. Automated tests check the instructions, not the rendering in third-party clients.

## Machine enrollment

Deploy the API first. Migration 013 extends device_requests without granting machine access to developer_keys. Confirm the migration and runtime preflight on production before shipping the interface, then check worker health after 90 seconds. The client must never treat ticket exchange as proof of reporting. Check the exact server, workspace and membership, and keep registration serialized against manual additions. No binary release. Roll back the UI first, then the API if needed. Leave applied SQL in place.

Verified locally with Go vet, race tests, disposable TLS PostgreSQL, previous API rollback, separate worker tests, preview build, six CLI builds and a virtual passkey through the interface. Three platform fixtures claimed a single ticket each and posted synthetic reports. Actual host installation is a separate OS test.

## Sprint 4.5 · rollout

Apply migration 012 with the guarded API deployment. Verify the ledger, runtime preflight, health and a second worker heartbeat after 90 seconds. Keep agent v1.1.1 pinned. Release the CLI via [keyless publication](docs/cli.md#verified-installation-and-recovery) after master CI. Ship the compatible Developers UI before setting DOWNBAD_MCP_APPROVALS=1 and redeploying. Default grants stay read-only. Disable the flag and redeploy on regression. Roll back the executable separately from schema fixes. Use a forward migration only.

Disposable TLS PostgreSQL, previous API compatibility, worker, six CLI builds, signed webhook fixtures and virtual-passkey browser rehearsal passed locally. Independent review cleared scoped proposals after the gateway fix. Check Windows installer CI and the public attestation before announcing downloads. No live provider bindings are included. Follow [operator setup](docs/provider-events.md). Confirm release evidence on the linked PRs.

## Sprint 4.4 access review

Roll out migration 011 and this API before the browser session changes. Follow the [rehearsal and recovery checklist](docs/release-safeguards.md). The access tests exercise two isolated owners, workspace switching, scoped key rotation, CLI and MCP denial, role separation and concurrent agent claims. See [audit decisions](docs/audit.md) for retention and offboarding.

The [telemetry contract](docs/optional-telemetry.md) is for future opt-in sources. No collectors were enabled. Keep MCP read-only until separate approval tests pass. Check the current deployment logs and retain revision-specific decisions privately.

## Production source correction

The documentation build for #90 stopped before promotion. Both GitHub URLs resolve to repository ID 1510385126. The guard now requires the current slug `downbad-infra` and rejects the old name. The new fixture reproduced the rejection before the fix. Run TestBuildContext, the race suite and preview validation, then check the production migration count, runtime preflight and worker heartbeat. No migration files, deployment credentials or project names changed.

## Sprint handoff

Follow [team updates](AGENTS.md#team-updates). Lead with the goal and one line per epic across repos. Flag decisions and blockers up front. Keep detailed verification and rollout evidence below the summary or in linked PRs.

Go vet, race suite and preview build passed locally. Database integration and the worker fixture run in CI. No SQL or runtime code changed. Check the current PR and master runs for final results.

[Sprint epics](https://github.com/orgs/shady-labs/projects/1/views/1) · [All issues](https://github.com/orgs/shady-labs/projects/1/views/2) · [Delivery procedure](AGENTS.md#sprint-delivery)

The roadmap groups existing issues under cross-repository epics. The two performance epics belong to Sprint 5.5. Start with [Sprint 4.4](https://github.com/orgs/shady-labs/projects/1/views/3) for hardening and [Sprint 4.5](https://github.com/orgs/shady-labs/projects/1/views/4) for onboarding. The independent release decision in shady-labs/downbad-infra#25 gates browser authorization. Check live blockers before starting.

At each handoff record the sprint, epics, active PRs and owners, verified revisions, checks run or skipped, remaining dependencies and the next safe release step. This change only documents coordination. No sprint features or releases are included.

Agree on the API contract and migration order with consumers. Test old clients against the new API and run database and worker tests with disposable fixtures. After an authorized rollout verify migration records, health and the worker heartbeat beyond 90 seconds. Correct committed schema changes with a forward migration.

## GitHub Actions

[GitHub Actions](.github/workflows/ci.yml) runs on pull requests to master, pushes to master and manual runs. Local vet, race and worker suites passed with fresh TLS PostgreSQL. Preview validation and six CLI checksum checks passed. Check Vercel preview and production migration logs. No SQL changes. Check the current PR and master runs on GitHub. Branch protection remains unchanged.

## Infrastructure agent split

[Agent PR #2](https://github.com/shady-labs/downbad-agent/pull/2) is merged and [v1.1.1](https://github.com/shady-labs/downbad-agent/releases/tag/v1.1.1) is published. See the [history map](https://github.com/shady-labs/downbad-agent/blob/master/HISTORY.md). Change client code and installer packaging there. This API pins the module in go.mod and go.sum, embeds the installer at compile time and owns enrollment, reporting, retention and revocation. Update the compatibility digest only after reviewing the complete rendered script.

Local checks passed for module verification, vet, race tests with disposable TLS PostgreSQL, the separate worker suite, Docker and the database-free preview. The served script matched the previous pilot byte for byte. All four active desktop hashes matched the original downloads. Keep those releases available. The agent was built for all six targets. Windows tests were cross-compiled only.

At PR creation, verify Vercel preview before merge. Check production SHA, migration log, runtime preflight, installer bytes on the API, web and pilot domains, signed-out routes and health beyond 90 seconds. No new SQL, credentials, scheduler or host changes. Restore the previous API deployment on regression. Leave desktop commands pinned until a separately tested client upgrade.

## Sprint 4 · Developer platform (historical rollout)

Deploy this PR first. The Vercel production build applies 010_developer_access.sql and checks runtime grants. Keep the existing scheduler, passkey origin and agent installer. Verify the production SHA, migration name, runtime preflight, installer, status and health beyond 90 seconds before completing rollout. Revert the deployment for a runtime regression. Keep applied SQL and use forward migrations.

Go vet, race tests, disposable TLS PostgreSQL ledger, tenant and permission tests, separate worker tests, installer syntax and Vercel preview build passed locally. The official MCP SDK exercised all 14 tools, restricted discovery, redaction and revocation. The CLI applied four local changes, then planned zero. Six CLI binaries cross-built. Release and hosted checks pending at PR creation. Publish cli-v1.0.0 with checksums and coordinate the web and skills repos.

CLI login requires manual entry of the browser-issued key at the hidden prompt. No automatic OAuth grant. Keep hosted MCP read-only. Deployment events are explicitly recorded. Private checks stay with the infrastructure agent. See [CLI reference](docs/cli.md).

## Sprint 3.5 · Observability

Release this API before the web change. The guarded production build applies 009_server_metrics.sql. Verify the applied list, runtime privileges, status history and worker health beyond 90 seconds. Production promotion is pending at PR creation. Rollback restores the previous binary and leaves the additive table intact. Keep the release ledger. Existing agents need no reinstall. Numeric history starts with new reports. The live inventory cache is unchanged.

Go vet and race suites for both modules, isolated TLS PostgreSQL migration, rollback, idempotence, percentiles, privacy, retention, scheduled worker, installer syntax, preview build and runtime preflight passed. A synthetic agent report returned 204 and the authenticated dashboard exercised historical reads. Keep the public feed free of server data and private response details.

## Radar timeframe history

The allowlisted radar query now groups the existing 90-day check history into sparse rolling buckets. Window totals and chart values come from the same checks. Keep the raw samples for Live. No migration, cron or credential change.

Passed Go vet and race tests in both modules, TLS PostgreSQL fixtures including exact cutoffs, mixed states, averages, missing latency and missing intervals, separate worker run, installer syntax, preview build and runtime preflight. Production verification pending at PR creation. Deploy before web and verify bucket totals, public health and worker heartbeat. Restore the previous Vercel build for rollback.

## Live gateway and radar timing

HTTP and TCP probe scheduling advances from the prior due time. A late completion skips missed slots without replaying probes. Heartbeats retain the original deadline logic. Radar adds serverTime and nextDue in Unix milliseconds with an eight-second per-instance cache. Keep the original allowlist and one scheduler.

Go vet and race suites in both modules, disposable TLS PostgreSQL, the isolated scheduled worker test, installer syntax, preview build and runtime preflight passed. Release before the web PR. Production verification pending at PR creation. Check build logs, worker health beyond 90 seconds, and successive public timestamps. No SQL, secret or cron changes. The prior deployment accepts the same data for rollback.

## Architecture cleanup

The root executable owns startup. Session checks run through identity and workspace keys resolve through the store. Monitor reads consume the authorized scope. The radar feed and authenticated visibility labels share a PostgreSQL predicate. Keep the existing published flag for older clients.

Verified vet and race tests in both Go modules, disposable TLS PostgreSQL integration tests, the separate scheduled cycle, installer syntax, Linux amd64 and macOS and Windows amd64/arm64 builds, preview build and runtime check. Cross-builds do not verify native installation.

Release this API before the companion web change. No schema or credential changes. At PR creation production verification is pending. Check the deployed commit, migration preflight, radar feed and worker heartbeat after promotion. Roll back the API deployment if needed.

## Agent workflow

[AGENTS.md](AGENTS.md) now documents Go package ownership, native agents, fixture safety and the production migration gate. Keep the shared workflow aligned with the companion repo. Go vet and race suites passed in both modules, along with installer syntax and the preview build. Optional PostgreSQL fixtures were not configured. This documentation change follows the normal PR and Vercel release path. No application, schema or credential changes.

## Public radar

The pilot now runs ten HTTPS monitors, including eight new two-minute checks. The direct GitHub API rejects the anonymous probe, so use GitHub Status API. The new third-party checks stay off the service status page. Radar publication is independent of the published flag. Pause, rename or remove an entry to stop radar sharing, or disable the pilot page for the entire feed. The cache lasts up to 25 seconds. Never return targets, raw errors, credentials, incident messages or other tenants.

All ten checks reported live samples. Validated the aggregate query read-only, Go vet and race tests without database fixtures, shell syntax, desktop cross-builds and preview build. Deploy the API before web and check /v1/radar and /health. No migration. Keep legacy configuration names, domains, delivery headers and native service identifiers stable. Existing signed-in sessions and packaged desktop releases are unchanged.

## Native agents

The Windows installer registers **down bad Agent** with Windows Service Control Manager. It uses automatic startup, Local Service, a service SID with read and execute access to a protected ProgramData folder, and the Application event log. It collects native host metrics and optional private checks. macOS still uses its per-user LaunchAgent, and Linux keeps the Docker `/install.sh` flow. All three use the same one-time enrollment and report endpoints. Go ingestion keeps the OS field and defaults older reports to Linux. See [agent installation and recovery](https://github.com/shady-labs/downbad-agent).

Go 1.25.12 tests and vet passed on Windows, including native counter collection and cancellation of in-flight reports on service stop and shutdown. Linux amd64 and both desktop architectures built. The Linux installer passed shell syntax verification. Keep the SQL baseline and migrations in LF format as specified by .gitattributes. Race tests require a C compiler.

The Windows x64 build enrolled against a loopback receiver, started through Service Control Manager and delivered a valid Windows host metrics report. The Application log recorded start and stop, and uninstall removed the test service, event source and configuration. Follow-up testing covers the credential ACL from a standard account and reports through sign-out and reboot. Both public Windows downloads from [agent-v1.1.0](https://github.com/shady-labs/downbad-infra/releases/tag/agent-v1.1.0) match the web installer's pins. macOS stays pinned to `agent-v1.0.0`.

## Go-only backend

Go 1.25 now runs the API, scheduler, migration gate, provisioning, smoke checks, deployment rehearsal and tests. The Windows service release is included. PostgreSQL with verified TLS is required locally. No automatic conversion of old SQLite data is provided. See [setup and directory tree](README.md) and [verification](docs/go-migration.md). Do not run local polling against the pilot.

The server switched to Go in f731bc4. This cleanup changes the build tooling and removes the legacy runtime. It needs no SQL, secret, domain, scheduler, frontend or agent release. The production build must validate the frozen baseline, lock the existing ledger as overline_migrator, apply only new migrations and run the restricted role preflight. Keep the prior ready deployment from b18a970 available for rollback.

Local verification passed with Go vet and race tests in both modules, restricted TLS PostgreSQL, migration rollback and repeat runs, synthetic ES256 registration and login, 39 workspace cases, provisioning, enrollment, worker and webhook fixtures. Docker served the same installer checksum as the pilot. Both desktop architectures compiled for Windows and macOS. The read-only deployment check passed against the prior release. The new build goes live through the normal PR workflow. Check the preview, confirm the production SHA and verify worker health beyond 90 seconds after promotion. The full deployment rehearsal writes test data and is reserved for isolated environments.

## History, checks and rollout

- This master branch was filtered from the combined repo by path. Earlier commit IDs changed. The personal repository retains its original history. Start new branches here. Update the root README, HANDOFF, and CHANGELOG for each change set.
- Local tests passed in both repos. Chrome with a disposable database and a virtual passkey verified the two servers together, including sign-in, role changes, workspace visits, demo navigation, the landing page and public status visibility.

## Native Git deployments

Open a PR for each change. Verify the backend and agent Go tests, the preview validation log and the production migration check. Retain the prior deployment for rollback.

Vercel builds merges into `master` for production in `team-shady/cockblock-api`. Other branches get preview URLs. Run the [local checks](CONTRIBUTING.md) before merging. Vercel builds do not run the full test suite. Native production builds run pending migrations. The existing scheduler stays in place. Configure a separate preview database and app origin before testing authenticated requests. Keep pilot credentials out of previews.

## Live pilot routing

Use [pninefive.xyz](https://pninefive.xyz) for the website, dashboard, guides, /mcp and /v1. Keep the original Vercel router for earlier clients, passkeys and the scheduler. The API project remains the direct destination for provider webhooks and internal jobs. Do not change the original RP ID or give previews production origins. After deploying, check the original RP’s `/.well-known/webauthn` for the single pninefive origin and test both passkey paths before retiring any compatibility routes.

The existing Supabase database and the single 30-second Cron job are unchanged. Cron still posts to the pilot's /internal/tick. Keep the original pilot origin for passkeys. The restricted database connection, CA and worker token are configured on the production API. Never put them in previews. After a release check /health for both services online, /app, /demo, /status/pilot and /install.sh. Verify the worker heartbeat advances.

For a service regression restore its previous working team deployment. For a routing failure promote the last compatible combined deployment from the personal project's history after checking schema compatibility. Keep one scheduler. The router source is in [the web repository](https://github.com/shady-labs/downbad-interface/blob/master/deploy/pilot/config.json). To rebuild it, copy only that file to .vercel/output/config.json in an empty directory linked to the personal pilot, set .vercel/output/builds.json to `{"target":"production"}`, stage with `vercel deploy --prebuilt --prod --skip-domain`, test the candidate, then promote it. No router deployment is needed for normal releases.

The [README directory tree](README.md#repository-structure) was checked against tracked paths. Update it when moving components.

## Supabase migration automation

Backend master builds use the Go command in vercel.json to check and apply pending migrations before the API publishes. Preview builds validate files only. See [release instructions](RELEASING.md#supabase-migrations-on-master).

The pilot already has 001–008. Start with 009 and never replay the baseline. The one-time setup transferred the 20 application tables and change_admin function to overline_migrator. Its credentials are scoped to the production API project, including server functions. Keep master access limited to trusted contributors. The runtime role remains separate. A transactional write probe rolled back cleanly and the runtime role cannot access overline_release.applied or insert admin grants.

Check Vercel logs for “Migration checks complete: production” and the applied file list. Verify /health after a release. If a build fails after SQL commits, use a backward-compatible forward migration. Do not rerun setup-migrator.sql on the pilot.
