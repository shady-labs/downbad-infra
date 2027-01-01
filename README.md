# pninefive API

**Connect an assistant** · Verify `xyz.pninefive/mcp` and `https://pninefive.xyz/mcp` in the [registry manifest](server.json). Follow the [first query and privacy guide](docs/mcp-registry.md) for read-only access to one workspace. [Distribution status](https://github.com/shady-labs/downbad-skills/issues/14) tracks directory availability.

**Alerts** · [Edit a dashboard rule](docs/reliability.md#editing-alerts) without changing its delivery switch. Server emails identify the problem and include fresh measurements when available. CLI help points to Integrations → Connections for revoking access. `downbad logout` clears only the local copy.

**Public monitoring** · Radar lists the probe region. Detailed public status includes the monitor start date, and the pilot’s GitHub Homepage check is marked external. Private targets remain hidden.

**GitHub import** · [Connect GitHub](https://pninefive.xyz/app#monitors?github) to reuse an existing URL or propose a Next.js health route. Review the suggested production URL, choose between domains or enter your own. Suggestions use GitHub metadata and the selected service’s package.json. Vercel users can keep their defaults. [Operator guide](docs/github-import.md) covers public availability, production verification and rollback.

**Network interfaces** · A successful agent report advertises optional [per-interface readings](docs/reliability.md#interface-readings). Adapter names stay local. Only the signed-in Infrastructure view receives slot details. Ordinary host totals and existing agents continue unchanged.

**Website security** · Existing public HTTP monitors now [collect private security observations](docs/website-monitoring.md) during normal checks. A site can return 200 and have a certificate warning. Review [DNS baselines](docs/security-baselines.md) and [limited domain lookups](docs/domain-expiry.md). Content comparison and [webhook delivery](docs/security-notifications.md) require separate opt-in.

**Planned for Sprint 5.5** · The [security roadmap](https://github.com/shady-labs/downbad-interface/blob/master/IDEAS.md) starts with opt-in [Linux and Docker signals](https://github.com/shady-labs/downbad-agent/issues/17) and [private review](https://github.com/shady-labs/downbad-interface/issues/54). Server enrollment grants no permission to collect these signals. A gap in collection leaves coverage unknown even if uptime is healthy.

**Security findings** · [Review and manage a finding](docs/security-findings.md) from the API or source-built CLI. Each asset and rule has a single record. Exceptions expire automatically and a fresh passing observation verifies recovery.

**Managed monitor regions** · [Configure Auto, pin a primary or compare selected locations](docs/http-locations.md). Primary checks own alerts. Secondary history stays scoped to the observed source.

**Community probes** · [Volunteer onboarding and review](docs/community-contributors.md) pairs one signed device per account for private first-party health diagnostics. Applications start closed. A signed proof claims a review slot, and God Mode can approve, decline or revoke contributions. The [launch runbook](docs/community-launch.md) covers the invited rehearsal and public rollout.

**Delhi customer beta** · [Opt-in setup and operator runbook](docs/delhi-customer-beta.md). Confirm an offer in God Mode to email the paired host a review link. The pilot page shows recovery instructions for their probe’s operating system. Dispatch starts closed. The existing pilot keeps its first-party health check.

**Regional packaging** · Run `sh scripts/package-probe.sh bom1` or `sh scripts/package-probe.sh sin1` from the repository root. Each build prints its own directory under `TMPDIR` (default `/tmp`). Deploy only that directory to the matching [regional project](docs/http-locations.md).

**Service addresses** · Use [pninefive.xyz](https://pninefive.xyz) for the dashboard, CLI sign-in and MCP. Direct integrations can use [api.pninefive.xyz](https://api.pninefive.xyz/health). Keep each existing credential on its original host. See [routing and rollback](docs/service-routing.md), [radar history](docs/radar.md) and [email delivery](docs/email-alerts.md).

**Guided invitations** · [God Mode → Community probes](https://pninefive.xyz/admin#probes) manages one Windows PC. New invitations default to 24 hours. With a fresh admin session, offer ongoing hosting through **Skip trial** or choose **Offer ongoing hosting** during a current trial. Both require explicit volunteer consent and separate local approval for a background service. [How access, pairing and withdrawal work](docs/community-pilot.md).

**Delhi pilot** · [Operator guide and consent contract](docs/community-pilot.md). The manual baseline stays public. One separate Windows probe can participate by invitation only. Dispatch starts closed.

**Passkeys** · New signups, sign-ins and backups on [pninefive.xyz](https://pninefive.xyz/app?login) default to pninefive.xyz. Returning users can select **Can’t use your passkey? → Use my old passkey**, then **Save passkey** to add a native credential to the same account. After the first native key is saved, old-key sign-ins skip the offer on every device. The original key still works. New passkey requests check for duplicates on the destination domain and retain unclassified credentials in that check. God Mode → Users tracks confirmed sign-ins after migration 028. Credentials with no evidence stay unknown. [How sign-in transitions work](docs/reliability.md#native-passkeys).

**Security observations** · [Connect an asset-bound writer](docs/security-observations.md) to record a check result or a collection gap. Review its source time, receipt time and rule version through the API or source-built CLI. A retry reuses the original receipt.

**Security inventory** · [Register one authorized asset](docs/security-inventory.md) without creating an uptime monitor. The API and source-built CLI calculate fresh coverage across applicable enabled checks and show pending, stale, disabled and unsupported checks separately. No collector is enabled.

The [agent installer](https://pninefive.xyz/install.sh) serves signed v1.6.1. Existing hosts keep their identity and update policy.

The [shell and Windows installers](https://pninefive.xyz/docs#cli) select the [attested CLI v1.1.6](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.6). The previous executable is saved on upgrade.

CLI v1.1.6 uses [pninefive.xyz](https://pninefive.xyz) for new sign-ins. The command remains `downbad`. Existing saved CLI and MCP sessions stay bound to their original host.

The CLI command remains `downbad`. The MCP server keeps its `down-bad` identifier. Token formats, signed installer files and authorization rules stay unchanged. See [Epic #116](https://github.com/shady-labs/downbad-interface/issues/116) for rollout details.

Use [pninefive.xyz](https://pninefive.xyz) for new API, MCP and email links. Accept that exact related origin for the existing hosted passkey RP. Existing CLI logins stay bound to their original destination. The [pilot status page](https://pninefive.xyz/status/pilot) and badges display pninefive for the original pilot labels while preserving stored monitor names and incident history.

[Current priorities and pending decisions](HANDOFF.md#current-priorities-and-pending-decisions) · [Live delivery board](https://github.com/orgs/shady-labs/projects/1/views/2) · [Roadmap](https://github.com/shady-labs/downbad-interface/blob/master/ai/roadmap.md)

## Organizations and projects

An organization holds people with the role `owner`, `admin` or `member`. Each workspace is a project of exactly one organization. Migration 038 gave every existing workspace a personal organization with the same slug and made its current user the owner. Slugs, sessions, cookies, agent enrollments, API keys and status pages did not change.

`GET /app/auth/session` keeps `workspace` and `workspaces` and adds `organization` (`slug`, `name`, `role` for the current project), `organizations` (each with the user's role) and `projects` (the projects the user can open in the current organization). A session only works while its user belongs to the project's organization.

The database enforces the rules for older and newer API releases alike. A new workspace gets its own organization. The first person to join an organization with no members becomes its owner. Project access requires organization membership, so nobody reaches a project before joining. The last owner cannot be demoted or removed. Deleting the account still cascades. Leaving an organization (migration 039) removes the person's project access there, with their sessions, device requests and GitHub connections in those projects. Their API keys and assistant grants there are revoked and kept (migration 041); monitors, servers, alerts and history stay. A workspace key claims only a workspace whose organization has no members. API keys are listed and revoked only by the person who issued them. The admin overview lists each project once with its earliest owner and member count. Invitations, member removal and role changes are described below ([#190](https://github.com/shady-labs/downbad-infra/issues/190)).

### Invitations

`GET /app/api/organization` returns the current project's organization, the caller's role, members (name, handle, role, joined) and the projects the caller can open. Owners and admins also get the 50 most recent invitations with `state` (`pending`, `expired`, `accepted`, `revoked`) and `delivery` (`queued`, `accepted`, `failed`, `cancelled`, `unavailable`).

Owners and admins manage invitations from a session with the `X-Downbad-Workspace` assertion. Bearer keys and admin visits cannot.

- `POST /app/api/organization/invitations` with `{email, role, projects}`. `role` is `admin` (every project, `projects` empty) or `member` (1–20 projects in this organization). Returns 201 with the invitation and `link`, shown once. Limits: one pending invitation per address, 25 pending and 50 created per day per organization.
- `POST /app/api/organization/invitations/{id}/resend` replaces both links, restarts the 7-day expiry and queues a new email. Once a minute at most.
- `DELETE /app/api/organization/invitations/{id}` revokes a pending invitation.

The link is `/app#invite=<token>`. When email is configured the worker also emails a separate single-use link derived for that delivery, within the shared daily budget and a per-organization allowance. Only digests of either link are stored; neither is logged. Accounts have no email address, so whoever holds a live link can accept it: share the link only with the person invited, and revoke an invitation sent to the wrong place. Writes lock the caller's membership row as well as the organization, so a person removed or demoted mid-request is refused. The runtime role may change only an invitation's lifecycle and delivery columns.

If the API is rolled back to a release before 038 after people share a project, the schema still holds, but that release shows every member's API keys on the project and treats one member as its owner. Restore the organizations release first.

`POST /app/api/invitation` takes `{action, token}`. `preview` needs no session and returns the organization, role, inviter, project names and expiry. `accept` needs a signed-in passkey session: it adds the organization role and project access, uses the invitation up and returns the organization and projects. Someone already in the organization gets 409 and the invitation stays pending. An invitation stops working when it expires, is revoked, resent or accepted, or its inviter is no longer an owner or admin. Missing projects are skipped at acceptance. Every invalid case returns the same 400.

### Removing members and changing roles

Send these from a session with the `X-Downbad-Workspace` assertion. The body repeats the role the screen showed (`{"role": "member"}`); if it changed, the API returns 409 and nothing happens.

- `DELETE /app/api/organization/members/{handle}`. Anyone may leave, owners remove anyone and admins remove members. One transaction removes the person's access to every project in the organization and ends their sessions, device requests and GitHub connections there. Their API keys and assistant grants there are revoked, not deleted (migration 041), so the project's assistant activity, plans and key audit stay. A key also stops working once its issuer has no access to its project. Invitations they sent stop working. Monitors, servers, alerts, status pages and history stay. Their other organizations are untouched.
- `PATCH /app/api/organization/members/{handle}` with `{"role": "member", "to": "admin"}`. Owners only. A new owner or admin gets every project. A demoted admin keeps the projects they had until removed.

The last owner can't leave, be removed or be demoted: that returns 409, and the database enforces it too.

### Member projects and organization history

- `PATCH /app/api/organization/members/{handle}/projects` with `{"role": "member", "projects": ["api", "web"]}`. Owners and admins replace a member's list with 1–20 projects in this organization; owners and admins already open every project, so only members have a list. A project taken away ends the person's sessions, device requests and GitHub connections there and revokes their keys and assistant grants; its monitors and history stay. A changed role returns 409.
- `GET /app/api/organization` shows owners and admins each member's `projects` and an `audit` list: the last 100 changes in 90 days, each with `action` (`invite`, `resend`, `revoke`, `accept`, `remove`, `leave`, `role`, `projects`, `project`, `rename`), the actor's current name and handle, the target person or invitation address, a short `detail` (a role, `admin → owner`, or project slugs) and `created`. Members see neither.
- Migration 042 stores the history in `organization_audit` in the same transaction as each change. Actor and target are user or invitation IDs, so a removed account keeps its entries with no name. Links, codes and digests are never recorded. The runtime role may only read and append; rows stay until an approved retention policy removes them.
- The session's `user` adds `handle`, and each `workspaces` entry adds its `organization`, so a dashboard can group projects and recognize its own member row. Existing fields are unchanged.

### Projects and new organizations

The dashboard calls an organization a **workspace** and a workspace row a **project**; the API keeps its names.

- `POST /app/api/organization/projects` with `{"name": "Billing"}` (1–60 characters). Owners and admins add a project to the current organization, up to 10. Every owner and admin opens it at once; members get it only when someone adds it to their list. It keeps the plan and limits of the project it was created from. Returns 201 with `slug` and `name`.
- `PATCH /app/api/organization/projects/{slug}` with `{"name": …}`. Owners and admins rename a project in this organization.
- `PATCH /app/api/organization` with `{"name": …}`. Owners rename the organization.
- `POST /app/api/organizations` with `{"name": …}` creates an organization with a first project named `Default`, owned by the caller, on the self-serve plan. A person may own 5 organizations; joining others by invitation has no limit. Returns 201 with `organization` and `project`; the dashboard then selects the project with `/app/auth/workspace/select`.
- Each needs the dashboard session and the `X-Downbad-Workspace` assertion; bearer tokens are refused. Migration 054 lets history record `project` (`created Billing`, `renamed Billing to Payments`) and `rename` (`Old → New`) entries; their target is a slug, not a person.

## Admin reports

Platform administrators open **Reports** in the web dashboard at `/admin#reports`. Each GET checks the current platform session. The index at `/admin/reports` returns published metadata. Opening `/admin/reports/{slug}` records a read in the admin audit and returns the structured document. Each PNG or JPEG loads separately at `/admin/reports/{slug}/images/{asset}`. Use lowercase letters, digits and hyphens for identifiers, up to 64 characters.

Migration 023 gives the runtime read access. A database maintainer imports reviewed material privately under a fresh slug with published set to false. Store the title, summary, category, report date and a JSON document with an introduction and a nonempty sections array. Each section has a title and entries with title and text. Optional entry fields are area, priority, recommendation, retest, links (label and HTTPS href) and images (asset, label and optional detail). Use unique section and entry titles within their parent. Store each image as a separate row for that report. Keep the document under 1 MB and each capture at or below 3 MB. Check references, byte counts, content and permissions before marking the complete record published. Set published to false to withdraw a report and its images. Keep all imports and private evidence outside Git.

## Uptime suggestions for reporting servers

Creating a check from Infrastructure copies the server name once. Rename it later in **Monitors → Edit**. Matching uses the endpoint. Linking an existing monitor preserves its name.

The dashboard can request an editable host with `GET /app/api/servers/{id}/uptime-hint`. A recent accepted report supplies `suggestedIP`, otherwise an empty string. Only the signed-in workspace and its authorized admin visit can use the route. Normal inventory, public status, bearer clients and MCP do not include this field. No agent upgrade is needed.

Migration 022 stores only the latest outgoing public IP and timestamp on the server. New reports replace or clear it. The suggestion expires after 90 seconds, and scheduled cleanup removes stale values. Creating a monitor saves its target separately. Detection never creates checks or changes saved targets. See [relay setup and validation](docs/reliability.md#uptime-address-suggestions).

## Workspace context and setup

The monitor list reports the worker’s consecutive failure count when nonzero. A failed attempt below the configured threshold can coexist with a pending or healthy decision. The newest failed sample includes its detail when the observation matches the monitor timestamp. A coverage gap alone never increments this count.

Assistant activity records the most recent successful tool call per credential in the last 1,000 workspace events over 30 days. The same credential can be shared across clients. When diagnosing MCP connections, sign in again for a rejected credential (401). Check grants for 403 and retry later for throttling, temporary service errors or malformed replies.

The dashboard uses workspace-scoped IDs for server and monitor navigation. The admin overview returns those IDs and monitor due times. Always authorize the visit and load the resource in that workspace again. Job history uses `lastHeartbeatAt` (Unix milliseconds, null before the first report), independent of probe execution time.

A browser adding uptime to an existing server sends `createOnly: true` with the server ID, expected name and target on `POST /app/api/links`. A matching check returns 409 for explicit review. Confirming an existing check uses the original monitor ID and expected target. Legacy clients and approved combined enrollments retain their previous reuse behavior. Migration 021 records link, unlink, create and reuse transitions atomically without targets or hostnames. Runtime access to that history is insert-only.

Passkey lists include an opaque display ID, label and last known use. Send `{id, label}` to `POST /app/auth/passkeys/label` as the signed-in owner. An empty label clears it. No credential values are required. Labels are limited to 48 characters.

See the [HTTP location guide](docs/http-locations.md) for optional Mumbai and Singapore probes, the US East default, authenticated deployment, capacity limits, verification and rollback. Migration 020 records historical evidence separately from current settings.

For work still on a branch, check the [open PRs](https://github.com/shady-labs/downbad-infra/pulls) and their [parallel work notes](AGENTS.md#keep-parallel-work-visible).

On PRs to master, **Check handoff and docs (advisory)** warns in the Checks tab if HANDOFF.md, README.md or CHANGELOG.md lacks added lines. Opening, reopening or pushing to the PR runs it. Description edits alone do not. The check reviews the cumulative diff and leaves merging available.

The Go sender embeds the [alert template](internal/emaildelivery/alert.html). Branding uses versioned PNGs under the app origin. Delivery links, workspace information and the verification deadline remain readable without images.

## Sprint 4.10 · Email alerts

`alerts@pninefive.xyz` sends notifications only. Replies aren’t monitored. Manage rules in Alerts or choose **Stop alerts from this workspace** in a notification. See [email delivery](docs/email-alerts.md#replies).

Outage emails include the detection time and any available failure details, such as the last agent heartbeat, an HTTP status code or a check timeout. Recovery emails include the detection time, recovery time and observed duration when available. Links open the affected monitor or server in the signed-in dashboard.

For delivery QA, track the exact delivery ID. **Accepted** means the provider took the message. Confirm receipt separately with the recipient. To test a stop during dispatch, run `bash scripts/test-postgres.sh` with Docker. The disposable test claims two jobs, stops one subscription and checks that only the other address reaches the fake provider. No real mail is sent by this suite.

Recipients can review the workspace and masked address before deciding. A temporary error permits retry. Every new test or alert email offers **Stop alerts** for that address in that workspace. The explicit stop cancels queued delivery and removes verification. A message already handed to the provider may still arrive. Other subscriptions stay active. To rejoin after opting out, remove the stopped address from rules, remove the recipient and invite again with their permission. Verification is required again.

Migration 024 adds the stop proof digest and stop time. The dashboard receives the rule ID on creation and delivery IDs on test to track just that action. See [recipient safeguards](docs/reliability.md#email-recipients).

In **Alerts → Create alert → Email**, add verified recipients, choose individual servers or uptime monitors, and configure thresholds, cooldown and recovery. The Go worker handles Brevo delivery separately from webhooks. The [operator guide](docs/email-alerts.md) covers production activation, limits, consent, testing and rollback. Email is disabled without sender settings. No new agent, CLI, MCP or bearer API access is required.

The bundled installer and stable update manifest track [agent v1.6.1](https://github.com/shady-labs/downbad-agent/releases/tag/v1.6.1). During a new enrollment the agent can propose the approved public endpoint for review. An update alone never adds a monitor. To add one to a reporting server use **Add uptime check**.

God Mode can manage email rules in the workspace being visited. The API logs write requests before dispatch and requires each recipient to verify their own address.

## Sprint 4.9 · Connect & monitor

Want machine metrics **and** uptime? Review the server, workspace and one public URL or TCP endpoint together in the browser. The API waits for that host’s first accepted report and desktop startup where required. It then creates a private check or reuses an active private match and links the two records. You can close the approval page after confirming. The server finishes the work. No assistant login or API key is required.

New checks are due immediately, then run every two minutes in self-serve workspaces and every minute elsewhere. Existing checks keep their settings. Wait for a timestamped check result to verify uptime. If a conflict prevents linking, use the existing host in Infrastructure after you resolve it. [Setup contract and recovery](docs/reliability.md#connect--monitor).

## Reliable monitoring and setup

- [Replacing a target](docs/cli.md#replacing-a-target) requires deliberate confirmation. Create a separate monitor to keep history.
- [Reading status and infrastructure](docs/reliability.md) covers sample age, coverage gaps, alert order and worker diagnostics.
- From a signed-in browser, add a backup passkey while you still have a working one. You must verify your existing passkey first. There is no password reset if you lose every passkey.
- If a machine never registers, wait for the expired setup action in Infrastructure. Confirm the workspace, exact server ID and name before clearing the unused installation. A fresh setup requires new approval. Never delete a reporting machine to repair its connection.


### CLI releases

The [shell and PowerShell installers](docs/cli.md) select [CLI v1.1.6](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.6). Rerun the installer to upgrade an existing CLI, then check `downbad version`. No agent reinstall or new sign-in is required for this update. The MCP bridge now distinguishes invalid credentials from permission errors, throttling and temporary failures.

[VERSION](internal/cliinstall/VERSION) selects the next CLI build. [SERVED_VERSION](internal/cliinstall/SERVED_VERSION) controls both hosted installers and their availability checks. Only promote a version after [release verification](docs/cli.md#verified-installation-and-recovery). Existing CLI installations never update automatically.

## Assistant approvals

MCP asks assistants to use native choices before submitting a proposal, with explicit chat consent when choices are unavailable. The person who connected the assistant still reviews changes in the browser.

## Connect a machine

Decide what to watch before [starting setup](https://pninefive.xyz/#ai). Add a monitor to check a URL or TCP endpoint. For CPU, memory, disk or network metrics, run the agent **on the intended machine**. For a remote server such as an EC2 instance, confirm the exact host and use an authorized session there. Sign up if you are new. You can approve the remote request from a different device. Verify the hostname, OS and workspace and explicitly approve in your browser within five minutes. Windows and macOS use native services. Linux uses Docker. The agent keeps reporting when you close the browser. This does not connect an assistant. MCP requires its own authorization. A CLI login and an API key are optional for other workflows.

Open Infrastructure in the workspace you approved and verify the first report from that server. For both kinds of monitoring use Connect & monitor. If the host already reports, add coverage there or [link an existing check](docs/reliability.md#monitor-and-server-links). If a teammate changes the target while you are choosing a server, reload and review the new target before linking. Each side keeps its own health and alerts. Links are optional and private.

### Agent updates

In **Infrastructure**, choose the machine and check its installed version. Existing agents keep reporting. To enable updates on an older machine, run **Enable updates** once on that host using the command for that server. Keep its current configuration and token private. You do not need to register another server.

Once the host reports a managed updater, you can pause automatic updates, pin a stable version, choose a UTC maintenance window or request a check. The host pulls these preferences. A check request alone does not prove that an installation succeeded. Confirm the new version on a fresh report. See [agent lifecycle](docs/reliability.md#agent-lifecycle) for the API and rollout details.

### Machine authorization contract

1. Start with `POST /v1/authorization/start` and send `client=machine`, `access=enroll`, the host `name` and `platform` (windows, darwin or linux). To propose one public check include `monitorTarget`. The response must echo the exact value. A desktop agent also sends its loopback `port` (integer 1024–65535) and `challenge`, the unpadded base64url SHA-256 digest of its 43-character ASCII proof. Generate the proof from 32 random bytes using unpadded base64url. The response confirms `desktop=true`. Keep the polling verifier private to the agent. Open `/connect#request=<uuid>` with only the opaque request ID.
2. The signed-in browser reads `GET /app/api/developers/requests/{id}`. For combined coverage display and send the reviewed `monitorTarget` on approval. After explicit user approval, post the workspace and decision to that route with either the local proof or the eight-character code. Use the code on headless machines or when local browser access fails. Five incorrect attempts end the request. Keep proofs, codes, tickets, verifiers and tokens out of logs and chat.
3. Poll `POST /v1/authorization/poll` with client, ID and verifier. Approval gives one install ticket for `/v1/agent/claim`. After claim, desktop agents send `progress=running` once the service is running. They can report `progress=failed` if installation fails after receiving the ticket. Wait for `state=reported` before confirming success.
4. The approving user in the same workspace can read progress on the request for up to 15 minutes after ticket issuance. Stages include `approved`, `installing`, `claimed`, `running`, `reported` and `failed`. Desktop completion requires both the local running signal and a stored sample from that exact server. Older clients without a loopback challenge continue to complete on the first sample.

## Browser access and deployment evidence

See the [CLI guide](docs/cli.md) for signed installation, browser login, read-only MCP, local host plans and recovery. Integrations shows connected clients and recent assistant activity. Only an explicit proposal grant and a separate browser approval can apply the three supported changes. Configure [provider events](docs/provider-events.md) separately for each approved project. The API serves installers from internal/cliinstall, routes signed events to internal/features and stores consent and review state in PostgreSQL.

## Release safeguards

See the [cross-repository release checklist](docs/release-safeguards.md), [admin audit semantics](docs/audit.md) and [optional telemetry policy](docs/optional-telemetry.md). Dashboard callers can assert the current workspace using X-Downbad-Workspace. A mismatch returns 403. Older clients may omit the header and always use the session scope.

## Production source

The build checks for GitHub repository `shady-labs/downbad-infra` on `master`. The Vercel project name and Go module path remain unchanged. Review the source guard and its tests before any future repository rename.

## Working on a sprint

Ask your agent for the sprint goal and epic summaries. Ask for a breakdown of any epic when you need its tasks. See [team updates](AGENTS.md#team-updates).

[Sprint epics](https://github.com/orgs/shady-labs/projects/1/views/1) · [All issues](https://github.com/orgs/shady-labs/projects/1/views/2)

Choose an epic for a coordinated release or pick an unblocked child issue to contribute independently. Follow the [sprint delivery procedure](AGENTS.md#sprint-delivery) and link your PR to the relevant issues across repositories.

## Testing

### Fast checks

Use Go 1.27.5 from the API root. Run `go test -count=1 -v ./internal/features/endpoint` for endpoint review. Look for TestReviewedTarget. For an exact test, use the Docker runner below. It fails on a missing or skipped selection. Plain Go can exit successfully when nothing matched.

### Full checks

Use Docker, OpenSSL 3 and jq. [Run the complete verification path](docs/go-migration.md#verification) before merging. For example, check one hosted dashboard journey or the full database suite with these commands.

```sh
bash scripts/test-postgres.sh ./internal/service TestDeveloperLifecycle/hosted/agent_updates
bash scripts/test-postgres.sh
```

The [CI workflow](.github/workflows/ci.yml) also checks deployment filtering, preview compilation, all six CLI builds and installers. Windows runs the PowerShell exercise. [Feature contracts](ai/README.md) cover manual checks, releases and cross-repo ownership.

## Sprint 4 · Developer access

Create a short-lived key in [Integrations → API & CLI → API keys](https://pninefive.xyz/app#developers?api). Start with `monitors:read`. Each key is scoped to one membership, visible only to its issuer, shown once, stored as a digest server-side and individually revocable. Keys expire after 1–365 days. Limits are 25 active keys per workspace, 50 issued per day and 120 authenticated requests per minute per key. Keep credentials out of chat, arguments, source control and CI logs.

- [Scoped REST operations](https://pninefive.xyz/openapi.json) use a bearer key. Read and write permissions are independent. Scoped keys cannot delete, enroll agents, issue credentials or use platform administration. Legacy workspace keys remain compatible with existing REST automation.
- [OpenAI plugin access](docs/openai-oauth.md) uses OAuth 2.1 with browser approval for one project. It can read monitoring data for up to seven days. Use Connections to revoke access. Existing MCP and CLI setups stay unchanged.

- [MCP setup](https://pninefive.xyz/docs#mcp) uses stateless Streamable HTTP at `https://pninefive.xyz/mcp`. All 14 tools are read-only. Discovery varies by scope. Tool results omit targets, probe details and free-form incident messages. Treat names and titles as untrusted.
- [CLI and YAML](docs/cli.md) cover interactive login, CI, dry runs, explicit updates and deployment recording. [Skills](https://github.com/shady-labs/downbad-skills) add workflows for coding agents.
- Record a successful release with `downbad deployments record --environment production --commit abc1234` using the actual commit. GET and POST `/v1/deployments` use the corresponding deployments scope. Events are workspace-wide, timestamped on receipt and limited to the latest 500.

Migration 010 adds developer keys, request audit entries and deployment events. Integrations → Activity shows the latest 100 audit entries. Entries record request category, key and time. They do not prove success or store request content.

See [AGENTS.md](AGENTS.md) for Go package ownership, native agents, fixture safety and the production migration gate, local checks and the shared PR workflow.

## Observability

Monitor details accept `GET /v1/monitors/{id}/analytics?range=24h` with 1h, 6h, 24h, 7d, 30d or 90d. Aggregates include counts, mean, minimum, maximum, discrete P95 and P99 plus sparse response buckets. Only completed checks count. Percentiles ignore missing latency. Live uses the existing checks endpoint. Public status snapshots expose availability counts only for published monitors. Use `/status/{slug}/data?history=1` to request the full snapshot. Embed one component in a README with `![API status](https://pninefive.xyz/status/{slug}/badge/{componentId}.svg)` using the component ID from the snapshot. Renaming keeps the URL; caching never outlasts the stale cutoff.

`GET /v1/servers/{id}/history?range=1h` accepts 1m, 5m, 10m, 15m, 1h, 6h, 24h, 7d, 30d and 90d. The server returns UTC-aligned slots including the current partial interval. Sums and peaks are ordered CPU %, memory %, disk %, inbound kB/s and outbound kB/s. Divide sums by count for averages. Server removal cascades to history.

Migration 009 records numeric history as agents report. Keep the latest 60 inventory reports for live display. The worker prunes raw numeric samples after 24 hours, five-minute totals after seven days, hourly totals after 30 days and daily totals after 90 days. Existing monitor retention stays at 90 days. No agent update or historical backfill is required.

**Public radar** uses GET /v1/radar. It returns the latest 24 observations, check-based uptime over 1, 7, 30 and 90 days and up to 12 automatic outage intervals per selected pilot monitor. Missing history stays empty. The response includes `serverTime` and each monitor’s `nextDue` in Unix milliseconds. The feed caches readings for eight seconds per warm instance. The server clock advances on every request. A due time is a scheduling target, never proof of a new reading. Only the exact pilot entries in `internal/postgres/radar.go` are shared. Protect private checks by keeping them off this list.

The opt-in synthetic baseline in `internal/service/radar_benchmark_test.go` measures encoding, serial loopback HTTP and refresh work without a database. Run `RADAR_HTTP_SAMPLE=1 go test ./internal/service -run '^TestRadarHTTPBaseline$' -count=1 -v` for three bounded HTTP samples, or `go test ./internal/service -run '^$' -bench '^BenchmarkRadar(Encoder|Mixed)$' -benchmem -benchtime=1s -count=3` for allocations and handler work. Its clock-controlled reference is frozen at `ac3781e`; check it against the runtime handler before future comparisons. The 143,129-byte full fixture matches the historical monitor and bucket counts, not the original fixture bytes. A serialized-cache experiment improved warm responses but failed a refresh guardrail; no runtime optimization is retained. See [the local experiment evidence](https://github.com/shady-labs/downbad-infra/blob/8a8d616e0052d8539c06c26e8d0cd710fb6db43d/HANDOFF.md#radar-synthetic-baseline--26-dec-2026). This is a narrow contribution to #69, not completion of it or removal of #73's dependency.

HTTP and TCP probes keep their scheduled cadence across probe latency. The worker picks the first future slot and skips missed slots. The existing 30-second cron and available worker capacity determine when due probes actually run. Heartbeats retain their own deadlines.

Radar windows include an `until` Unix millisecond timestamp and sparse `buckets` numbered from slot zero (oldest). The rolling 24h, 7d, 30d and 90d windows use 24 hourly, 28 six-hour, 30 daily and 90 daily slots respectively. Slots end at the snapshot time. A check exactly on a boundary belongs to the older slot, including the oldest window cutoff. Each bucket includes total and passing counts, mean recorded latency rounded to milliseconds (null without measurements) and worst observed state. Pending checks are excluded. Degraded checks count as passing. Missing slots have no data. Live keeps the latest 24 individual checks.

Authenticated monitor list and detail reads include `visibility` as `private`, `status`, `radar` or `both`. The stored `published` flag selects status page membership. Disabling the page hides both public surfaces. Pausing a monitor removes it from radar. Allow for the public feed cache when changing visibility.

This repository owns the API, background worker, Supabase migrations and agent ingestion. [downbad-agent](https://github.com/shady-labs/downbad-agent) owns the Linux, Windows and macOS clients and installer packaging. The [web repository](https://github.com/shady-labs/downbad-interface) owns the dashboard and public HTML. In Infrastructure, choose the target OS and run the one-time enrollment command on that host. Linux uses Docker. Windows uses a native service that starts at boot and keeps running after sign-out. macOS uses a per-user LaunchAgent. The Go 1.27.5 API embeds the unmodified signed [v1.6.1 Linux installer](https://github.com/shady-labs/downbad-agent/releases/tag/v1.6.1). The agent release controls its Docker build independently. The signature and digest test pins the reviewed script. On new hosts the v1.6.1 installer schedules signed stable updates. Linux shell setup needs OpenSSL 3 to verify the host helper and user systemd or cron to schedule it. If scheduling fails, monitoring continues. Set DOWNBAD_AUTO_UPDATE=0 on the installer to opt out locally. See [agent updates](https://github.com/shady-labs/downbad-agent/blob/v1.6.1/README.md#agent-updates) for manual controls and removal. Existing desktop commands still download verified assets from [GitHub Releases](https://github.com/shady-labs/downbad-agent/releases).

## Go API and worker

Use Go 1.27.5 with a migrated PostgreSQL database. Set `OVERLINE_DATABASE_URL` and `OVERLINE_DATABASE_CA` for the restricted runtime login. Set `OVERLINE_APP_ORIGIN` to the exact browser origin. The local default is `http://localhost:3000`. For a dedicated local database without another scheduler, run from the repository root:

```sh
PORT=4388 OVERLINE_LOCAL_WORKER=1 go run .
```

PORT defaults to 4390. Polling is opt-in. On Vercel the existing Supabase schedule calls the protected tick endpoint. The Vercel build records source provenance through the deployment SHA and works without a Git checkout. See the [Go verification guide](docs/go-migration.md), [handoff](HANDOFF.md) and [release guide](RELEASING.md).

### Disposable localhost setup without Docker

With Go 1.27.5, PostgreSQL 15 or newer (including `pg_config`, `initdb`, `pg_ctl` and `psql`) and OpenSSL 3 on PATH, run:

```sh
bash scripts/local-postgres.sh
```

The launcher creates a private temporary cluster on `127.0.0.1:55438`, enables verified TLS, applies the baseline and release ledger migrations, and starts the API and worker at [localhost:4388](http://localhost:4388/health). It uses the existing migration test fixture and requires the Go module dependencies. It never connects to an existing database or installs a scheduler. Hosted database settings, email provider credentials, remote probe settings and Vercel flags are omitted from the child environment.

Start the [web repository](https://github.com/shady-labs/downbad-interface) separately with Node 24: `npm ci --ignore-scripts`, `npm run build`, then `npm start`. Open [localhost:3000/app](http://localhost:3000/app) and create a local passkey account, or explore [the synthetic demo](http://localhost:3000/demo). Local accounts are separate from production. Email delivery is disabled. Ctrl-C stops the API and deletes this disposable database, including its accounts and monitoring history.

Override `DOWNBAD_LOCAL_DB_PORT` or `DOWNBAD_LOCAL_API_PORT` if a port is occupied. When changing the API port, set the web server's `OVERLINE_API_ORIGIN` accordingly. Put the intended PostgreSQL version's binaries first on PATH if several versions are installed. To run checks instead of the server on another fresh cluster:

```sh
DOWNBAD_LOCAL_DB_PORT=55439 bash scripts/local-postgres.sh \
  bash -c 'go test -race -count=1 -p 1 ./... && OVERLINE_GO_TEST_WORKER_ONLY=1 go test -race -count=1 ./internal/worker'
```

### Dependency maintenance

[Dependabot](.github/dependabot.yml) groups monthly Go updates. The URL parser, terminal library and WebAuthn all receive minor and patch updates. Passkeys use go-webauthn v0.18.2 with Go 1.27.5, including verification of stored ML-DSA-44 credentials. Keep the [passkey checks](docs/go-migration.md#verification) and independent review for subsequent updates.

## Local operations

Use a dedicated TLS PostgreSQL database with the [required schema and grants](DEPLOY.md). Local SQLite support has been retired. Existing database files are left untouched and are never imported automatically. Export the settings in .env.example in your shell. Keep secrets out of source control.

    go run ./cmd/provision create acme "Acme"
    go run ./cmd/provision rotate acme

Each command prints a workspace key once. Store it privately and send it as a bearer token for /v1 requests. Rotation invalidates the previous key immediately.

Alternatively, run **docker compose up --build** with a database reachable from the container. Compose runs the API and worker in a single unprivileged container on 127.0.0.1:4388. Only use a dedicated database without Cron. The web client runs separately.

## Email sign-in

Email is a second sign-in method beside passkeys; there is no password. An account has at most one verified sign-in email (`overline.app_emails`).

- `POST /app/auth/email/request` `{email}` always answers 202. A verified address gets a sign-in link, an unknown one a signup link, a suspended one nothing. Limits: 3 links per address and 10 per client in 15 minutes, 100 queued overall, and a shared daily `sign-in` email allowance.
- The worker emails `/app#email-sign-in=<proof>`, an HMAC of the link ID; only its digest is stored. `preview` `{token}` reads without consuming. `use` `{token, name?, handle?}` consumes it once within 15 minutes: it signs in, creates the account (a rejected username keeps the link) or confirms an added address, and deletes every other link for that address.
- Signed in, `add` `{email}` sends a confirmation link (another account's address answers 202 and sends nothing) and `remove` refuses while the account has no passkey.
- `app_sessions.method` records `passkey` or `email`. Platform administration requires `passkey`. `POST /app/auth/passkeys/first` saves the first passkey of an account without one, only within 15 minutes of signing in.

## GitHub sign-in

GitHub is a third sign-in method, from its own OAuth App (`PNINEFIVE_GITHUB_LOGIN_CLIENT_ID`, `PNINEFIVE_GITHUB_LOGIN_CLIENT_SECRET`) with no scopes, callback `https://pninefive.xyz/app?sign-in=github`. It is unrelated to the GitHub import App and grants nothing beyond signing in. Without both values, or on any other origin, the routes answer 404.

- `POST /app/auth/github/start` `{connect?}` returns a GitHub authorize `url` with a one-time state and PKCE challenge held in the challenge cookie. `connect` requires a session and binds the state to it.
- `finish` `{code, state}` consumes the state, exchanges the code and reads only the numeric GitHub ID and login; the token is never stored. A connected ID signs in (`purpose: sign-in`, `suggestPasskey` on a first sign-in without a passkey). In connect mode it links the current account, 409 when another account holds that ID. Otherwise it answers `purpose: sign-up` and holds the identity for `create` `{name, handle}`, which creates the account; a rejected username keeps it.
- `unlink` refuses while GitHub is the only sign-in method. Accounts are never matched by email.
- Sessions carry `githubSignIn` and `user.github`. `app_sessions.method` records `github`; platform administration still requires `passkey`.

## Embeddable system stats widgets

A workspace can publish read-only CPU, memory, disk and network readings for one server and embed them on any website with an `<iframe>` ([#210](https://github.com/shady-labs/downbad-infra/issues/210)). Widgets never carry an API key. Each widget has its own random public ID: 26 characters of lowercase base32 (128 bits), never derived from the server ID. The web builder and the embed page live in the web repository and ship after this API.

Manage widgets from the signed-in dashboard with the same session, workspace assertion and admin-visit rules as `GET /app/api/servers/{id}/uptime-hint`. Requests carrying `Authorization` get 403, and the bearer API, MCP and OpenAPI have no widget routes. A widget has a name (1–40 characters), 1–4 unique metrics from `cpu`, `memory`, `disk` and `network`, a range of `1h`, `24h` or `7d`, `anySite`, up to 10 `origins`, `enabled` and `specs` (default `false`). Each origin is exactly `https://host[:port]` in lowercase with no path, or `http://localhost:<port>` or `http://127.0.0.1:<port>` for testing. Origins apply only when `anySite` is false and feed the embed page's `frame-ancestors`. A workspace may keep 20 widgets. An edit replaces every editable field, keeps the server and must send the `version` it displayed, otherwise it gets 409. An edit that omits `specs` keeps the stored value, so an older client never turns it off; when present it must be a boolean.

`GET /widget/{id}/data` needs no credentials and sets no cookies. It returns the name, range, metrics, `anySite`, `origins`, the latest accepted report as `current`, and `history` from the same buckets as the dashboard history, with each value the bucket average in the dashboard's units. Readings the owner did not choose are `null`; `network` controls both `rx` and `tx`. `current` is `null` once the report is older than the 90-second stale cutoff, and `Cache-Control: public, max-age=30` never outlasts that cutoff. The response never includes the hostname, addresses, server ID, workspace or agent details. Unknown, malformed, disabled, deleted, removed-server and other-workspace IDs return the same 404. Malformed IDs are rejected before any database read.

`specs` is `null` unless the owner turned it on. Then it is exactly `{ "os", "arch", "cores", "memory", "disk" }` from the latest accepted report whatever its age: `os` is `linux`, `darwin` or `windows`, `cores` is a positive integer, and `memory` and `disk` are total bytes. A missing or invalid value is `null`. Kernel, uptime, hostname, interfaces, services and every other report field stay out.

Migration 047 adds `overline.server_widgets` with runtime grants and changes no existing table. Migration 048 adds its `specs` column, default `false`, covered by the existing grants. Removing a server or workspace removes its widgets. No agent upgrade is needed.

## Repository structure

| Changing | Start here | Focused check |
| --- | --- | --- |
| Host reports and update requests | [Agent routes](internal/agents/http.go) and [report transaction](internal/agents/report.go) | TestAgentRouteBoundaries |
| Backup passkeys | [Session binding and registration](internal/identity/backup.go) | TestAccountAndAdminLifecycle on disposable PostgreSQL |
| GitHub setup PRs | [Resume and persist](internal/githubimport/progress.go) and [review and deployment checks](internal/githubimport/rollout.go) | TestResumeReviewedTemplates and TestGitHubImport |
| Assistant tools | [MCP tool definitions](internal/mcp/tools.go) and [request handling](internal/mcp/server.go) | TestCallAudit |
| CLI resource commands | [Resource arguments and requests](cmd/downbad/resources.go) | TestCommands |
| Embeddable server widgets | [Dashboard routes](internal/widgets/http.go), [storage](internal/postgres/widgets.go) and [public data](internal/publicapi/widget.go) | TestWidget, TestServerWidgets and TestDeveloperLifecycle/local/widgets |

`internal/features/endpoint` parses reviewed uptime targets. `internal/features/deployment` verifies provider events. Workspace decisions, transactions and creation defaults stay in `internal/features`.

~~~text
.
├── main.go                  Go HTTP service and optional local worker
├── cmd/
│   ├── downbad/             Native developer CLI and configuration planner
│   ├── build/               API compilation, migration checks and preflight
│   ├── provision/           Create a workspace or rotate its API key
│   ├── smoke/               Read-only release checks
│   ├── verify/              Disposable deployment-check workspace test
│   └── website-facts/       Local DNS and content comparison helper
├── internal/
│   ├── mcp/                 Read-only MCP tools and developer OpenAPI
│   ├── service/             Router and server lifecycle
│   ├── apihttp/             HTTP response helpers
│   ├── identity/            Passkeys, workspaces and administration
│   ├── agents/              Enrollment, telemetry and update policy
│   ├── features/            Monitoring, security, incidents, status and webhook operations
│   ├── monitorapi/          Workspace-scoped monitor reads
│   ├── publicapi/           Health, public snapshots, badges, widget data and heartbeat ingestion
│   ├── widgets/             Dashboard management of embeddable server widgets
│   ├── postgres/            Verified TLS pool and data access
│   ├── network/             Destination rules and probe transport
│   ├── emaildelivery/       Brevo messages, quotas, delivery claims and retry policy
│   ├── worker/              Scheduled monitoring and alerts
│   └── outbox/              Webhook dispatch
├── scripts/                 CLI packaging
├── supabase/                SQL history, grants and migration baseline
├── docs/                    Verification and rollout guide
├── Dockerfile               Static Go server image
├── compose.yml              Local API with polling
└── vercel.json              Native Go deployment
~~~

## API reference

| Method and route | Behavior |
| --- | --- |
| `GET, POST /app/api/links` | List, link or unlink records, or create or reuse a check on a reporting host in the dashboard |
| `GET, POST /app/api/widgets` | List the workspace's system stats widgets as `{ "items": [...] }`, or create one for a server in this workspace (201). Dashboard session only; at most 20 per workspace |
| `PATCH, DELETE /app/api/widgets/{id}` | Replace a widget's name, metrics, range, sites and enabled state, and `specs` when sent, with the displayed `version` (409 when stale), or delete it (204) |
| `GET /v1/radar` | Public read-only feed for the curated pilot monitors |
| `GET, POST /v1/servers` | List private server histories or register a server with a name. Creation returns a reporting token once, or a single-use 15-minute code with `"install": true`. |
| `GET /install.sh` | Download the Linux Docker installer with embedded agent build inputs |
| `POST /v1/agent/claim` | Exchange the install code as a bearer credential for a plain-text reporting token. |
| `DELETE /v1/servers/{id}` | Revoke the agent token and delete the server history |
| `POST /v1/agent/report` | Submit host metrics (optional os field accepts linux, windows or darwin) with a server-specific bearer token |
| `GET /health` | Read API and worker readiness |
| `GET /v1/workspace` | Read the authenticated workspace |
| `GET, POST /v1/monitors` | List or create monitors |
| `GET, PATCH, DELETE /v1/monitors/{id}` | Read, edit, pause, resume, or delete a monitor |
| `POST /v1/monitors/{id}/check` | Queue a check, subject to the monitor’s rate limits |
| `GET /v1/monitors/{id}/checks` | Read history with optional `limit` and `before` parameters. HTTP checks include region, status, duration, threshold and, from migration 025, per-phase `phases` timings ([details](docs/http-locations.md)) |
| `POST /heartbeat/{token}` | Record a successful scheduled job |
| `GET, POST /v1/webhooks` | List or create webhook rules. Use `event: "infrastructure"` without a monitor ID for all servers |
| `PATCH, DELETE /v1/webhooks/{id}` | Enable, disable, or delete a rule |
| `POST /v1/webhooks/{id}/test` | Queue a test delivery |
| `GET /v1/deliveries` | Read recent delivery results |
| `GET, POST /v1/incidents` | List incidents or post a manual incident. Use `?published=true` to list incidents eligible for the status page |
| `POST /v1/incidents/{id}/updates` | Add an incident update or resolve it |
| `GET, PATCH /v1/status-page` | Read or edit the page title, description, visibility, and public theme (`light` or `graphite`) |
| `GET, POST /v1/status-page/components` | List manual components and published monitors, or add a manual component |
| `PATCH, DELETE /v1/status-page/components/{id}` | Edit or remove a manual component |
| `GET /status/{slug}` and `GET /status/{slug}/data` | Read the published snapshot with daily samples or the compact JSON feed |
| `GET /status/{slug}/badge/{componentId}.svg` | Embed an accessible SVG badge for one published monitor or manual component. Shows `unknown` once readings are missing or stale; hidden, removed and cross-workspace components return 404 |
| `GET /widget/{id}/data` | Public JSON for one enabled system stats widget: only the chosen metrics, the latest fresh reading, range history and, when turned on, OS, architecture, cores and total memory and disk, with no host-identifying fields. Cached for up to 30 seconds and never past the stale cutoff; unknown, malformed, disabled, deleted and removed-server IDs return 404 |

To post a manual incident for the public page, send `title`, `impact`, `state`, `message`, and `published: true`. Optionally send `componentId` for a manual component or `monitorId` for a published monitor. The page must also be enabled for visitors to see it.

### Monitor webhook timing

Automatic `down` and `recovery` webhooks can include these top-level integer fields in milliseconds.

| Field | Meaning |
| --- | --- |
| `checkDurationMs` | Elapsed time at the HTTP or TCP probe, including failed attempts when measured. |
| `latencyMs` | Latency of a successful HTTP or TCP check, including a slow check that recovers to `degraded`. |
| `incidentDurationMs` | Time from opening the automatic incident at the failure threshold to resolving it. Only present on recovery when the interval is known and nonnegative. |

Heartbeats can report incident duration but have no probe timing. An omitted field means no measurement is available. Zero is a valid reading. Retries reuse the original payload and `deliveryId`. Test and infrastructure webhooks keep their existing format.

## Pull request workflow

GitHub protects `master` for everyone, including admins. Direct pushes, force pushes and deletion of `master` are blocked.

1. Start a short-lived branch from the latest `master`. Use a fork if you lack write access.
2. Run the [local checks](CONTRIBUTING.md), update [HANDOFF.md](HANDOFF.md) before each push and push your branch.
3. Open a pull request into `master`. Include test results. For a hosted preview, use a branch like `preview/login` and review the build for the current commit. A contributor with merge access can merge their own PR without a second approval.
4. Merge on GitHub and verify the [production release](RELEASING.md). GitHub automatically deletes eligible source branches in this repository after merge. Forks control their own cleanup.

Batch related changes into one PR. Before a manual retry run `bash scripts/check-production.sh` from current master. See [release checks](RELEASING.md).

The [Production workflow](.github/workflows/production.yml) automatically deploys runtime changes on `master` through a Vercel hook, skips documentation and tests. Only `preview/*` branches request a hosted preview. GitHub CI runs local preview compilation and migration validation on every PR. On production builds it applies pending Supabase migrations before publishing the API. A migration failure stops the release.

Vercel handles builds directly through its Git integration. Run the full test suite locally and include the results in your PR.

## Project guides

[Contributing](CONTRIBUTING.md) · [Deployment](DEPLOY.md) · [Releases](RELEASING.md) · [Handoff](HANDOFF.md) · [Security](SECURITY.md) · [MIT](LICENSE)
