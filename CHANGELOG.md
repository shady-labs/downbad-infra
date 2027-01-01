# Changelog

## Unreleased

- Start bounded public probe trials after verified pairing, review the outcome
  in God Mode, and issue account-bound customer offer links after approval.
- Queue a private review email when a platform admin confirms a Delhi scope offer or emails the current pending offer. Keep approval device-bound and customer dispatch closed.
- Link to recovery instructions for the paired probe’s operating system in Delhi offer emails.

- Separate tentative community probe pairings from verified review capacity. Add expiring invited-account trials and audited decline notices. Preserve the first-party workload and closed public intake default.

- Create and rename projects inside an organization, rename the organization, and create new organizations (5 owned per person, 10 projects each). New projects open for every owner and admin. Migration 054 widens the history actions. The local database script prints a helper that makes one-time sign-in links, since no email leaves a local machine.

- Sign in or create an account with GitHub through a separate OAuth App that requests no scopes. Existing accounts connect GitHub while signed in; accounts are never matched by email and the access token is never stored. Administrator access still requires a passkey session. Migration 053 is additive.

- Sign in or create an account with a one-time email link as an alternative to a passkey. Accounts add one verified sign-in email; the request answers the same for every address, links work once for 15 minutes and only their digest is stored. Administrator access still requires a passkey session. Migration 052 is additive.

- Add a signed community probe application flow with passkey accounts, platform-admin review, private first-party results and volunteer pause and removal. Application intake is closed by default.

- Add host approval, DNS-verified project admission and private opt-in Delhi diagnostics. Customer dispatch starts closed.

- Choose an automatic or pinned primary for managed HTTP checks and add bounded secondary locations. Comparison history stays separate from incident and alert evaluation.

- Widgets can optionally show machine specs. The new boolean `specs` (default `false`; an edit without it keeps the stored value) adds OS family, architecture, cores and total memory and disk from the latest accepted report to `GET /widget/{id}/data`, and is `null` when off. Kernel, uptime, hostname, interfaces and services never appear. Migration 048 adds one column; the cache header, 404s, metric filter, bearer keys, MCP and status snapshots are unchanged.
- Publish a read-only system stats widget for one server and embed it with an `<iframe>` ([#210](https://github.com/shady-labs/downbad-infra/issues/210)). Dashboard routes under `/app/api/widgets` create, list, edit (with a stale-version 409), disable and delete up to 20 widgets per workspace. `GET /widget/{id}/data` serves only the chosen metrics under an unguessable public ID, blanks readings past the stale cutoff, caches for at most 30 seconds and returns 404 for disabled, deleted, unknown and removed-server widgets. Migration 047 adds one table; bearer keys, MCP, OpenAPI and public status snapshots are unchanged.

- Public HTTP monitors now record private TLS, header and DNS observations during scheduled checks. Eligible .com and .net domains share a limited expiry lookup. Members can disable collection per monitor. Security warnings leave uptime and incident state unchanged.

- Connect the OpenAI plugin to one project through read-only OAuth with browser consent, short-lived tokens, refresh rotation and revocation. Migration 043 preserves existing keys.

- Document the [Sprint 5.5 detection plan](https://github.com/shady-labs/downbad-agent/issues/17). No new data collection, permissions or alerts are enabled.

- Owners and admins can change which projects a member opens after they join, and see who invited, removed or changed people in the last 90 days. Taking a project away ends that person's access there and keeps its monitors and history.

- Remove organization members or change their roles. Removal ends the person's sessions and revokes their API keys and assistant grants for the organization's projects in one step. Every monitor, its history and the project's assistant activity stay. The last owner always stays.

- Invite people to an organization as an admin or a member of chosen projects. The link is shown once to the inviter and also emailed when email is configured. Links are single-use, expire after 7 days, are stored only as digests, and grant nothing until a signed-in passkey user accepts.

- Keep shared projects safe for several people. Each person sees and revokes only their own API keys. Leaving an organization removes that person's access, keys and grants in its projects without touching monitors or history. The admin overview lists each project once.

- Model organizations with owner, admin and member roles. Each existing workspace becomes the project of a personal organization owned by its current user. The session also reports the organization, role and accessible projects. Existing fields, slugs, cookies, keys and agent enrollments are unchanged.

- Describe hosted MCP in a versioned registry manifest. Test the first read-only monitor query against two isolated workspaces and reject a revoked key. Existing connections and binaries are unchanged.

- Separate host reporting, backup passkey steps and GitHub deployment checks from routing. Remove a duplicate coverage lookup on existing GitHub routes. Share MCP tool validation and isolate CLI resource commands.

- Use database time for accepted reports and their 90-second IP suggestions. Keep stale and future hints hidden.
- Select individual API journeys on disposable PostgreSQL. Share bootstrap and storage fixtures, verify selected tests ran and isolate worker cycles. Separate target parsing and provider verification from workspace writes.

- The verified installers now offer agent v1.6.1 and CLI v1.1.6. Existing command names, host identity and saved sessions stay the same.

- Edit a dashboard alert in place without changing its enabled state. Keep past deliveries when changing recipients and reject stale edits. Server emails include relevant measurements when fresh.
- Show radar probe regions and public monitor start dates. Flag the pilot’s GitHub Homepage check as external.
- Clarify local logout and remote revocation under Integrations → Connections in CLI help.

- Report expiry, DNS, HTTPS, header and opt-in content changes from authorized sources. Compare settings against approved revisions and optionally send security events to a webhook by severity and environment. Existing monitors and alert destinations keep their current behavior.

- Suggest production domains during GitHub import without hosting credentials. Keep address discovery separate from deployment verification.

- Open GitHub import to signed-in workspace members. Verify the reviewed Next.js health route at the permanent URL without Vercel tokens, environment changes or deployment reporting.

- Detect native Vercel production deployments on GitHub and match the merged build at the approved URL. Keep previously reviewed PRs intact.

- Add opt-in GitHub App authorization, service discovery, reviewed Next.js PRs and deployment checks. Record the first monitor reading separately from setup.

- Pin the signed v1.6.0 agent manifest and Linux installer. Existing hosts keep their update policy.

- Accept opt-in interface rates and capacity on the latest host sample. Hide slots from bearer clients and keep historical totals unchanged.

- Skip documentation and test deployments before requesting a production build. Check production before manual retries and test deployment decisions on every PR.

- Group failed observations into [security findings](docs/security-findings.md). Track owners, acknowledgements, time-limited exceptions, verified resolution and reopening with history. The API and CLI use independent read and write scopes.

- Keep both regional build directories inside the requested temporary directory on macOS and Linux.

- Add “This inbox isn’t monitored.” to verification, test, outage and recovery emails in HTML and plain text.

- Default new probe invites to 24 hours. Admins can offer ongoing hosting at invitation or during a trial. Volunteers approve a separate grant before local installation. Keep ongoing readings for a rolling 48 hours and expire the browser session separately.

- Promote signed CLI v1.1.5 and test both standalone regional builds with the shared radar dependency.

- Add independently verified apex radar series and exact regional aliases. Keep saved CLI sessions on the issuing origin from the first request. Match the verified alert sender display name.

- Add audited community probe administration, single-use invitations, signed browser pairing and separate host and administrator pause controls.

- Skip the setup prompt on old-key sign-in once the account has a pninefive.xyz passkey. You can still add a backup manually.

- Add a closed, invite-only Delhi pilot with isolated signed measurements, participant controls and an operator stop switch.

- Keep verified old-domain credentials out of the new domain’s passkey duplicate check. Existing keys still work and count toward the account limit.

- Report passkey migration and the latest old-key sign-in per account in the admin overview. Migration 028 preserves existing credentials and sessions.

- Add [versioned security observations](docs/security-observations.md) with asset-bound writes, independent history access and stable receipts. Inventory coverage now accounts for late results, expired evidence and disconnected sources.

- Default to native pninefive.xyz credentials. Keep the original sign-in methods and offer optional session-bound enrollment after verified old-key sign-in. Keep legacy credentials valid after enrollment.

- Add workspace [asset inventory and check freshness](docs/security-inventory.md) with independent read and write permissions and the CLI commands `assets record` and `assets list`. An inventory with no applicable enabled checks has no coverage score.

- Support an optional original-domain passkey prompt for returning users on pninefive.xyz. Bind verification to the issuing site and the selected prompt origin.

- The [agent installer](https://pninefive.xyz/install.sh) serves signed v1.5.2. Existing hosts keep their identity and update policy.

- The [shell and Windows installers](https://pninefive.xyz/docs#cli) select the [attested CLI v1.1.4](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.4). The previous executable is saved on upgrade.

- CLI v1.1.4 uses [pninefive.xyz](https://pninefive.xyz) for new sign-ins. The command remains `downbad`. Existing saved CLI and MCP sessions stay bound to their original host.

- Use [pninefive.xyz](https://pninefive.xyz) for new API, MCP and email links. Accept that exact related origin for the existing hosted passkey RP. Existing CLI logins stay bound to their original destination. The [pilot status page](https://pninefive.xyz/status/pilot) and badges display pninefive for the original pilot labels while preserving stored monitor names and incident history.

- Use pninefive for alert email, passkey display text, API descriptions, CLI help, assistant labels and public radar names. [Epic #116](https://github.com/shady-labs/downbad-interface/issues/116).

- GitHub CI runs on every PR. Vercel automatically deploys `master` to production and limits branch previews to `preview/*`.

- Record where each HTTP check spent its time ([#125](https://github.com/shady-labs/downbad-infra/issues/125)). Migration 025 adds DNS, connect, TLS and cumulative time-to-first-byte columns to checks, and `GET /v1/monitors/{id}/checks` returns them as `phases`. Inapplicable or unreached phases are omitted and historical rows stay unknown. The degraded threshold is unchanged (2xx at or above a positive limit) and is now shared with the remote probe receipt check.

- Serve an embeddable status badge at `/status/{slug}/badge/{componentId}.svg` for published monitors and manual components ([#67](https://github.com/shady-labs/downbad-infra/issues/67)). Stale or missing readings show `unknown`, caching never outlasts the stale cutoff and private, removed or cross-workspace components return 404. No migration.

- Include heartbeat gaps, HTTP failure details, UTC timestamps, observed recovery duration and links to the affected resource in outage and recovery emails.

- Add regression coverage for stopping alerts after the worker claims a batch but before it hands messages to the email provider.

- Add a Docker-free localhost launcher with a disposable TLS PostgreSQL cluster, restricted runtime login, current migrations and local API worker. Clear hosted/provider settings and remove the cluster on exit.

- Promote [CLI v1.1.3](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.3) for shell and PowerShell. The MCP bridge now advises reauthentication for rejected credentials, permission review for denied access and retry for throttling or temporary failures.

- Preview email consent, retry transient failures and stop alerts for one workspace. Migration 024 preserves separate recipient decisions. Rule and delivery receipts identify the exact operation.
- Distinguish retrying checks from confirmed outages and record successful tool use per credential.
- Pin the verified [agent v1.5.1](https://github.com/shady-labs/downbad-agent/releases/tag/v1.5.1) installer and signed manifest for clearer recovery guidance.

- New website and port checks created from Infrastructure inherit the server name. Linking an existing monitor keeps its name.

- Add a platform-admin report archive in migration 023. Serve metadata, audited documents and on-demand screenshots through separate session checks.

- Suggest the public address observed on a recent agent report for external uptime setup. Migration 022 keeps the latest observation separate from history. Recheck the suggestion on creation, ignore unsigned gateway hints and keep agent reporting compatible.

- Preserve admin resource identity, expose actual heartbeat receipt time and let owners name passkeys. Add a create-only dashboard link guard and a transactional history of link changes in migration 021.

- Add an opt-in synthetic radar encoder, loopback HTTP and refresh baseline with allocation counts. Record the rejected serialized-cache experiment; retain the existing runtime cache and response behavior.

- Include measured check duration and successful probe latency in monitor webhooks. Recovery webhooks also report how long the automatic incident was open.

- Support single-location HTTP checks with signed remote observations and separate coverage gaps. See [HTTP locations](https://github.com/shady-labs/downbad-infra/issues/125).

- On opening, reopening or pushing to a PR, warn when the handoff, README or changelog lacks an update.

- Add a shared PR handoff for ongoing work, pending checks and decisions across repos.

- Link the team briefing to the live delivery board and flag the pending India probe decision.

- Give all six transactional email types the down bad header, a prominent action and a plain-text fallback. Show the actual verification deadline in UTC.

- Allow verified email alerts during a live God Mode visit. Require the visited workspace and audit management requests before dispatch.

- Add private, verified email recipients and per-server or per-monitor rules, sustained thresholds, cooldowns, recovery, tests and redacted history. Deliver with Brevo under bounded retry and daily quotas. Keep webhook destinations and developer access separate.

- Serve the signed v1.5.0 stable manifest and matching Linux installer. Keep existing update preferences and browser entry for older agents.

- Approve one optional uptime check with host enrollment. Create or reuse a private check and link it once server reporting is verified. Existing hosts can add coverage without reinstalling. Verify the endpoint observation separately.

- Link existing endpoint monitors and servers privately in the dashboard. Linking stops if the selected target has changed. Unlinking keeps both histories. Replacing a monitor target clears its server links along with old checks.

- Add per-machine update preferences and check requests in Infrastructure. The agent can report its version and updater status separately. Older agents keep reporting without a reinstall.

- Serve the verified v1.4.0 Linux installer with scheduled signed updates on new hosts. Existing machines require a local opt-in. The standalone CLI remains on v1.1.2.

- Upgrade go-webauthn to v0.18.2, use its built-in verifier for existing passkeys and resume monthly WebAuthn updates.
- Build with Go 1.27.5. Resume URL parser and terminal updates after migrating the parser module and checking saved target identity.

- Protect monitor history during target edits, including CLI plans and legacy clients. Active automatic incidents block replacement.
- Show delayed checks and partial infrastructure evidence. Order webhook retries and cancel pending automatic deliveries when their subscription is disabled.
- Track completed worker cycles and processing delays in the administrator overview.
- Allow signed-in users to add a backup passkey with fresh verification and clear only expired, unclaimed machine registrations.


- Desktop enrollment can verify the local machine without typing a code. The approving user can track installation through the first report. Code-based enrollment remains available for headless hosts and older clients.

- MCP asks assistants to use native choices before submitting a proposal, with explicit chat consent when choices are unavailable. The person who connected the assistant still reviews changes in the browser.

- Allow one browser-approved machine enrollment and verify the first report without a developer key.

- Add browser grants, scoped proposal review and 30-day redacted activity, signed CLI installation, local host plan export and verified GitHub and Vercel deployment events.

- Check dashboard workspace assertions, restrict report fields, record administrative decisions and rehearse a prior API against migration 011. Document consent for future optional telemetry.

- Summarize sprint progress by epic and expand individual tasks on request or when they need attention.

- Align the production migration guard with the current GitHub source, `shady-labs/downbad-infra` on `master`.

- Document [sprint delivery](AGENTS.md#sprint-delivery) with cross-repository epics, dependencies and verification before closing issues.

- Restore GitHub Actions checks on pull requests and master.

- Serve the same Linux installer from the pinned downbad-agent v1.1.1 module. Client development and future releases move to [downbad-agent](https://github.com/shady-labs/downbad-agent). Existing installs continue unchanged.

- Add scoped developer access, audit events, deployment history, the down bad CLI, monitoring as code, OpenAPI and 14 read-only MCP tools. Migration 010 is additive.

- Add monitor latency percentiles, public uptime windows and server history with bounded raw, five-minute, hourly and daily retention in migration 009.

- Add hourly, six-hour and daily radar history with per-interval latency, availability and worst state.

- Keep HTTP and TCP checks on their scheduled cadence, expose the next due time and server clock on radar and shorten the feed cache to eight seconds.

- Expose effective monitor visibility on authenticated reads. Share radar selection across queries and remove duplicate startup and session paths.

- Document Go package ownership, native agents, fixture safety and the production migration gate in AGENTS.md alongside the shared branch, verification and release workflow.

- Add a read-only pilot radar feed with recent checks, observed availability and outage times. Use lowercase down bad in product text.

### Changed

- Use Go for builds, transactional Supabase releases, provisioning, deployment checks and tests. Remove the JavaScript server, package dependencies and local SQLite mode. Local development now requires PostgreSQL. Compose runs a single Go API and worker process.

- Windows agents install as **down bad Agent**, an automatic Windows service that continues reporting after sign-out. It uses Local Service, a protected ProgramData folder and the Windows Application log. The Windows build collects native host metrics and private checks. Docker discovery continues on Linux and macOS.

### Go runtime

- Compile from Vercel source archives without a local Git directory.

- Serve the PostgreSQL API, scheduled monitoring, webhook delivery, browser accounts, admin and agent traffic from Go.
- Keep the existing production migration check and add a restricted-role preflight. No schema migration is needed.
- Add Node comparison suites and Chrome passkey cutover tests. Preserve the existing agent installer and credential formats.

### Removed

- Removed the failing GitHub Actions test and release workflow. Vercel still runs previews, production builds and Supabase migrations.

### Added

- Native Windows and macOS agents for x64 and ARM64 with host metrics and private checks. The API accepts OS labels and treats older reports as Linux.

- Ported service discovery, worker readiness, public status feeds, heartbeat ingestion, browser session discovery, and session-scoped monitor reads to Go.
- Expanded PostgreSQL parity verification to 35 HTTP cases in local and scheduled configurations, plus heartbeat row and lease checks.
- Added Lakshay’s ordered takeover checklist for writes, passkeys, agent intake, worker execution, and the Vercel cutover.

- Added a PostgreSQL-backed Go implementation of the three workspace-key monitor read endpoints, with Node-versus-Go contract tests.
- Added a Go outbox dispatcher and lease-fenced PostgreSQL repository. The dispatcher is exercised with an injected transport, and the Go scheduler consumes the same queue.
- Documented which API modules can migrate without consumer changes and established the README, HANDOFF, and changelog update rule for every change.
