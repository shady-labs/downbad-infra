# pninefive API handoff

## Current priorities and pending decisions

**1 Jan 2027 UTC** · [Public probe trials and unique offers #223](https://github.com/shady-labs/downbad-infra/issues/223). Migration 057 adds trial review state and summary counters. Migration 058 adds account-bound offers and one-time pilot account linking. The API emits a signed trial-reopen grant for an eligible retest or approved ongoing device. God Mode delivers an offer to the verified account email. Existing pilot reviews and consent stay compatible. Offer replacements have a stable creation order even when requests share a timestamp.

- Release order is API and migrations, verified signed probe releases, then web. Keep public intake and customer dispatch closed. Use [first-party trial controls](docs/community-contributors.md) for capacity, pause and rollback. The customer launch decision stays in [#209](https://github.com/shady-labs/downbad-infra/issues/209).

**1 Jan 2027 UTC** · Delhi review email opens the pilot controls for recovery instructions matching the paired host’s operating system. The saved consent, pairing and dispatch gate are independent of email copy. Verify the link and copy with `go test ./internal/emaildelivery -run TestCommunityReviewEmail`. No new migration or probe release.

**1 Jan 2027 UTC** · Delhi review email for [#209](https://github.com/shady-labs/downbad-infra/issues/209). Migration 056 adds a private, one-off delivery for the current offer. Confirm and email the host in the same admin transaction, or send once for an eligible pending offer. The URL opens the fixed pilot page. Review still requires the paired browser session or signed device proof. Keep customer dispatch off.

- Deploy API before web. Check migration preflight, the provider acceptance status, and the API and worker. Use disposable fixtures for retries and withdrawal. For rollback, restore web then API and retain migration 056. The current email offer and host consent are separate.

**1 Jan 2027 UTC** · [Public Community Probes #211](https://github.com/shady-labs/downbad-interface/issues/211), API half. Tentative pairings expire under their own cap. The signed worker must claim one of 25 verified review slots, and at most five approved hosts can receive first-party work. Migration 055 records private decline notices for 48 hours. The temporary invited lane is scoped to exact existing account UUIDs and always expires. The signed worker protocol and old Delhi identity stay compatible.

- [Admission and review](docs/community-contributors.md) covers configuration, caps, and rollback. [Launch runbook](docs/community-launch.md) tracks the matched trial and cohort evidence. Deploy the API before web and verify passive health and the closed public gate. Keep customer dispatch off.
- Focused tests cover the default gate and invited-account comparison, a race for the final verified slot under tentative saturation, and applicant and reviewer controls with disposable PostgreSQL. Open public applications only after the live evidence and review in #211.

**1 Jan 2027 UTC** · Workspaces with several projects for the [organizations epic](https://github.com/shady-labs/downbad-interface/issues/173), API half. The dashboard renames organization to workspace and workspace to project; the wire names stay. The web half follows in shady-labs/downbad-interface after this deploys.

- Scope: `POST /app/api/organization/projects`, `PATCH /app/api/organization/projects/{slug}`, `PATCH /app/api/organization` and `POST /app/api/organizations` ([README](README.md#projects-and-new-organizations)). Limits: 5 owned organizations per person, 10 projects per organization. Migration 054 only widens the history action check. `scripts/local-postgres.sh` writes a `sign-in` helper that prints a one-time link for the disposable database; links still never reach the API log.
- Checks: TestWorkspaceProjects and TestOrganizations against disposable PostgreSQL.
- Compatibility: older dashboards ignore the new routes. Their history list shows an empty line for the two new actions until the web half ships.
- Rollback: revert; migration 054 can stay. Projects created meanwhile remain ordinary projects.

**1 Jan 2027 UTC** · GitHub sign-in, API half. The web half is shady-labs/downbad-interface `feat/github-sign-in`, released after this API. GitHub becomes a third sign-in method from a separate OAuth App with no scopes, unrelated to the import GitHub App.

- Scope: migration 053 widens `app_sessions.method` and `app_challenges.kind` and adds `app_github_accounts` (one GitHub ID per account). New routes `POST /app/auth/github/{start,finish,create,unlink}`; sessions report `githubSignIn` and `user.github`. The access token is used once to read the ID and login and is never stored. Accounts are never matched by email. Platform admin access still requires a passkey session. See the [README section](README.md#github-sign-in).
- Setup (owner): create a GitHub OAuth App with callback `https://pninefive.xyz/app?sign-in=github`, then set production `PNINEFIVE_GITHUB_LOGIN_CLIENT_ID` and `PNINEFIVE_GITHUB_LOGIN_CLIENT_SECRET`. Without both, every route answers 404 and the web hides the button.
- Checks: vet and `go test ./...` locally; TestGitHubSignInLifecycle runs against disposable PostgreSQL in CI with a fake GitHub provider.
- Release: not merged or deployed. Verify migration 053 and health, set the env vars, then sign in with a real GitHub account before releasing web. Rollback: first `DELETE FROM overline.app_sessions WHERE method='github'`, then revert. The schema is additive.

**1 Jan 2027 UTC** · Email sign-in, API half. Released in #217 (88d29b4). The web half is shady-labs/downbad-interface `feat/email-sign-in`, released after this API. Email becomes a second sign-in method beside passkeys; there is no password. GitHub sign-in follows separately.

- Scope: migration 052 adds `app_emails` (one verified address per account), `email_sign_in_links` and `app_sessions.method` (`passkey` default, or `email`). New routes `POST /app/auth/email/{request,preview,use,add,remove}` and `POST /app/auth/passkeys/first`. `request` answers 202 for every address. Links work once for 15 minutes; the worker derives the proof and stores only its digest. Platform admin access requires a passkey session. See the [README section](README.md#email-sign-in).
- Checks: unit tests ran locally (address validation, masking, email rendering, full `go test ./...` and vet). TestEmailSignInLifecycle needs disposable TLS PostgreSQL and runs in CI; Docker was not available locally.
- Release: deployed; route live, health online beyond 90 seconds. One real link end to end is still unverified. Rollback: first `DELETE FROM overline.app_sessions WHERE method='email'` (the previous API ignores the method, so an email session would regain admin access), then revert. The schema is additive.

**1 Jan 2027 UTC** · [Community contributions](https://github.com/shady-labs/downbad-interface/issues/135) add a passkey account, signed pairing, review and host controls over the existing probe builds. Migration 051 adds a separate first-party queue and observation store. See the [contract and operator guide](docs/community-contributors.md).

- API precedes web. Verify the migration, health, sustained worker cadence and the closed public view. Keep applications closed pending [acceptance evidence #165](https://github.com/shady-labs/downbad-infra/issues/165). Leave Delhi customer dispatch off.
- Disposable TLS PostgreSQL passed migration preflight, the signed contributor lifecycle, account and cross-origin isolation, and administrator audit checks. Rehearse the previous API on migration 051. Restore web then API on regression and preserve the additive schema.

**1 Jan 2027 UTC** · [Delhi beta #204](https://github.com/shady-labs/downbad-infra/issues/204). Migration 050, existing-pairing review, verified admission and diagnostic-only history support the [closed rollout](docs/delhi-customer-beta.md).

- Keep the existing health pilot running. Customer dispatch requires the signed Windows update, matched trial #164, native device checks #50, host consent and a reviewed cohort decision. Leave the production switch absent.
- Release the API before web. Rehearse the previous binary and verify worker health and first-party probe cadence after deployment. Restore web then API on regression. The paired identity and additive schema stay in place.

**1 Jan 2027 UTC** · [Managed probe selection and multi-region monitoring #205](https://github.com/shady-labs/downbad-infra/issues/205). The API and worker own location admission, primary selection and separate comparison history. [Contract and rollout](docs/http-locations.md) cover migration 049 and the one-reservation cap. Delhi remains separate.

- Release the API before web and verify exact revisions, worker health, primary cadence and capacity. Run disposable TLS PostgreSQL and prior API rollback before release. Record live evidence in the epic.
- Disposable tests cover source isolation, old clients, opt-in comparisons, primary promotion, shared reservations and protected target replacement. The cost fixture adds one request and one diagnostic row per configured secondary, with no extra incident or alert writes. The durable limit remains 288 scheduled requests per remote region per day.
- The diagnostic cost fixture keeps its simulated heartbeat behind wall time so the previous executable can verify later completion on the shared rehearsal database.
- The monitor response fixtures expect additive location fields while checking the previous fields and outcomes exactly.
- Restore web then API on regression. Retain additive schema and primary choices. The signed probe protocol stays compatible.

**31 Dec 2026 UTC** · Widget machine specs, follow-up to [#210](https://github.com/shady-labs/downbad-infra/issues/210) (merged and live in #211). The web half is built in parallel against the same contract.

- Scope: migration 048 adds `server_widgets.specs boolean NOT NULL DEFAULT false`. Dashboard widgets gain `specs` (POST default false; PATCH without it keeps the stored value). `GET /widget/{id}/data` gains `specs`: `null` when off, otherwise exactly OS family, architecture, cores and total memory and disk from the latest accepted report regardless of age, each `null` when missing or invalid. Nothing else changes. See the [README section](README.md#embeddable-system-stats-widgets).
- Checks: TestWidget and TestWidgetSpecs ran locally; TestServerWidgets and TestDeveloperLifecycle/*/widgets assert toggling, keep-on-omit, exact keys and no kernel or uptime on disposable TLS PostgreSQL in CI.
- Release: merge authorized. The guarded production build applies 048 automatically. Verify the deployed SHA, health and an anonymous widget read. Rollback: revert the code; the column stays unused.

**31 Dec 2026 UTC** · [Embeddable system stats widget #210](https://github.com/shady-labs/downbad-infra/issues/210), API half. The web builder and `/widget/<id>` embed page are shady-labs/downbad-interface#202, built against the same wire contract and released after this API is deployed. First target: a laptop's stats on the owner's portfolio.

- Scope: dashboard routes `GET, POST /app/api/widgets` and `PATCH, DELETE /app/api/widgets/{id}`, the public `GET /widget/{id}/data`, and migration 047 (one new table, `overline.server_widgets`, with runtime grants). Additive only: no existing table, route, bearer scope, MCP tool or agent changes. See the [README section](README.md#embeddable-system-stats-widgets).
- Checks: unit tests for the public route (metric filter, stale cutoff, cache header, malformed IDs never reach storage) and validation ran locally. TestServerWidgets and TestDeveloperLifecycle/*/widgets need disposable TLS PostgreSQL and run in CI; Docker was not available locally.
- Not merged or deployed; merging is not yet authorized. On release the guarded production build applies migration 047 automatically. Release owner: verify the migration log, API and worker health beyond 90 seconds and an anonymous `/widget/{id}/data` read, then release the web PR. Rollback: revert; the table stays unused.

**30 Dec 2026 UTC** · [Automatic website observations #184](https://github.com/shady-labs/downbad-infra/issues/184) and [first report guidance](https://github.com/shady-labs/downbad-skills/issues/5). API and worker only. Frontend reporting remains separate. [Contract and rollout](docs/website-monitoring.md) cover migration 044 (monitor lifecycle), 045 (registry budget) and 046 (inactive delivery guard). Use only the approved .com/.net pilot. Keep content opt-in.

- Local TLS, registrar, DNS and worker fixtures cover a green 200 through certificate warning, duplicate, gap and renewal. Independent review prompted fixes for baseline approval, stale results, unsafe names and retired notifications.
- Release owner checks current CI, regional packages, master preflight, normal cadence and duplicate counts, then records production evidence on #184. Verify skills discovery after the API rollout. Stop collection with a negative `website_security_start` and retain the schema on rollback.

**30 Dec 2026 UTC** · [OpenAI OAuth for skills #14](https://github.com/shady-labs/downbad-skills/issues/14). Deploy this API before the combined ZIP. [Contract and rollback](docs/openai-oauth.md) cover migration 043, the existing web gateway, one-project consent, token rotation and Connections revocation. Existing keys, MCP Registry, CLI and agent are unchanged. Muktanshu retains the frontend.

- The disposable hosted OAuth flow, token races, previous API compatibility and full release rehearsal passed. Check CI on the PR. Verify migration preflight, master SHA and sustained worker health.
- The release owner checks discovery, the exact callback and domain challenge, then completes the dashboard trial using a disposable project. Approved policy URLs, reviewer access and a walkthrough are outstanding. Keep #14 open.

**30 Dec 2026 UTC** · Planned Sprint 5.5 [Linux and Docker detection](https://github.com/shady-labs/downbad-agent/issues/17). Coordinate the [private dashboard](https://github.com/shady-labs/downbad-interface/issues/54) against the [shared roadmap](https://github.com/shady-labs/downbad-interface/blob/master/IDEAS.md). Website checks [#184](https://github.com/shady-labs/downbad-infra/issues/184) and [skills #5](https://github.com/shady-labs/downbad-skills/issues/5) proceed separately.

- API owners start with [consent, retention and purge](https://github.com/shady-labs/downbad-infra/issues/198), then [event history](https://github.com/shady-labs/downbad-infra/issues/40), [one private investigation](https://github.com/shady-labs/downbad-infra/issues/199) and [a separately enabled webhook](https://github.com/shady-labs/downbad-infra/issues/200). Preserve gaps and source times. Silence cannot prove recovery.
- Planning only. Synthetic tests, independent review and release approval under [#201](https://github.com/shady-labs/downbad-infra/issues/201) are pending before any pilot. [AWS context](https://github.com/shady-labs/downbad-infra/issues/202) is optional in Sprint 6.

**30 Dec 2026 UTC** · Organizations follow-up for [#173](https://github.com/shady-labs/downbad-interface/issues/173): parts 1–4 of #190 are merged and deployed (Vercel reported each merge commit deployed; health online after 90 s; the deployed SHA was read from GitHub's Vercel status because the Vercel CLI was not available). This change lets owners and admins edit a member's project list after acceptance and adds organization history (migration 042, read and append only). The session adds `user.handle` and `workspaces[].organization` for the web switcher and Members screen in shady-labs/downbad-interface#174.

- Checks: vet, full race suite on disposable TLS PostgreSQL, and the previous release's suites against the migrated schema.
- Release owner: verify the migration log and worker health beyond 90 seconds, then release the web PR.

**30 Dec 2026 UTC** · [Organizations #190](https://github.com/shady-labs/downbad-infra/issues/190) for the [organizations epic](https://github.com/shady-labs/downbad-interface/issues/173), first of four API PRs. Migration 038 adds organizations, organization members and `workspaces.organization`, drops the one-member UNIQUE on `app_members.workspace` and backfills a personal organization per workspace. Database triggers keep the previous API working and enforce membership and last-owner rules. The session adds `organization`, `organizations` and `projects`.

- Checks: vet, full race suite and worker suite on disposable TLS PostgreSQL, preview build. Rehearsed 038 on a seeded 001–037 schema and ran the previous API suites against it.
- Part 2 (stacked on part 1): the per-user write checks (agent enrollment, coverage, baselines, security notifications, GitHub import, key issuance) already filter by the acting user. Migration 039 makes leaving an organization drop the person's project rows, so those checks also prove organization membership. API keys are now per issuer, and the admin overview lists each project once. Assistant activity stays project-wide; only the granting user approves plans. Roles endpoints remain for a later PR.
- Part 3 (stacked on part 2): invitations (migration 040). The link is returned once and also emailed by the worker with a separately derived single-use proof (decision 30 Dec: both). Preview is cookie-free; accept needs a passkey session. Owner/admin only, with the workspace assertion. Web needs an accept screen for `#invite=` and a Members screen.
- Part 4 (stacked on part 3): member removal and role changes. Before merge, an independent review found that removal deleted the person's keys and with them the project's assistant activity and key audit. Migration 041 now revokes those keys instead, a key needs its issuer's project access to work, role checks lock the caller's membership row, and invitation updates are limited to lifecycle columns. Requests name the handle and repeat the role shown, so a stale screen gets 409. Permission is checked before the last-owner rule. With this, every acceptance item on #190 has an implementation and tests. Still open after merge: deployment verification, the web half (shady-labs/downbad-interface#174), docs and `/llms.txt` for teams, and per-member project changes beyond invitations.
- Release owner: verify the migration log, `/app/auth/session` for an existing account and worker health beyond 90 seconds. A committed migration is fixed forward; the previous API runs on the new schema.

**30 Dec 2026 UTC** · [AI discovery #14](https://github.com/shady-labs/downbad-skills/issues/14) covers [registry metadata and the connection test](docs/mcp-registry.md). The release owner verified domain control for `xyz.pninefive/mcp`. The API and skills PRs are independent of Muktanshu’s frontend work.

- The official validator and a disposable TLS query passed. Confirm full CI, master deployment and worker health before publishing 1.0.0. Check the public entry, search and first query. Record each result on #14, including any pending external review.
- No runtime, database, scope, agent or CLI change. The existing wire identifier stays `down-bad`. To withdraw faulty metadata follow the [registry rollback procedure](docs/mcp-registry.md#publication-and-rollback) and revert the manifest through a PR.

### Previous work


**29 Dec 2026 UTC** · [Maintainability #157](https://github.com/shady-labs/downbad-interface/issues/157) covers this API change. Muktanshu owns the interface. Check the [live board](https://github.com/orgs/shady-labs/projects/1/views/2) and [open PRs](https://github.com/shady-labs/downbad-infra/pulls) for ownership and blockers. Follow [team updates](AGENTS.md#team-updates) for a current briefing.

- [First pass](https://github.com/shady-labs/downbad-infra/pull/187) isolated parsing, deployment events and disposable database tests. This pass changes [production handlers](README.md#repository-structure). The agent report still locks the server row and uses database time. Passkey challenges stay bound to the original session, user and relying party.
- On GitHub import, check the exact reviewed template including older proposals. Recheck the merge head and write access after the endpoint request. Existing routes check coverage once during activation. MCP tools still require scope and audit. The CLI keeps the same command names and replacement consent.
- New tests cover agent routes, old setup PRs, CLI findings and MCP audit failures. The independent review found no regression in report authorization, backup passkeys or activation. See the PR for database, installer and platform results.
- Release owner checks the production workflow, Vercel revision, migration preflight, smoke routes and worker health beyond 90 seconds. Restore the previous ready deployment on regression. No migration or binary release is required.
- Preserve the signed agent v1.6.1 and CLI v1.1.6 installer pins, legacy routes, passkey recovery and existing host identities. The [release guide](RELEASING.md) covers migrations, production preflight and rollback.

[Contract map](ai/README.md) · [Previous handoff, open questions and experiment history](https://github.com/shady-labs/downbad-infra/blob/8a8d616e0052d8539c06c26e8d0cd710fb6db43d/HANDOFF.md) · [Roadmap](https://github.com/shady-labs/downbad-interface/blob/master/ai/roadmap.md)
