# Reliability contracts

## Editing alerts

The signed-in dashboard lists an opaque `version` per email rule and webhook. Send it as `expectedVersion` alongside the creation fields in a PATCH to `/app/api/email-alerts/rules/:id` or `/app/api/webhooks/:id`. Re-enter the webhook URL. The server never returns it. Activation remains a separate enabled-only PATCH. Bearer clients keep the existing interface.

- A single transaction checks the current version, validates the source and recipients and updates the same rule. Keep the ID and enabled switch. Stale edits return 409. Reopen and review the current rule. Pending deliveries must finish before an edit. A webhook with a security notification route cannot be edited.
- Migration 037 retains finished delivery records when a recipient leaves a rule. Queued items still require a current recipient mapping. Deleting the entire rule or recipient retains the existing cascading deletion behavior. Changes to labels, recipients, timing or recovery notices preserve open incidents. Changes to email conditions or source restart evaluation.
- Server messages can include the threshold, measured value and UTC sample time for the affected resources. Missing or stale samples supply no readings. Recovery can identify the cleared condition. Workspace details require sign-in. The recipient stop link remains independent.

## Public measurement context

Radar returns `region` per published entry. Detailed status includes `monitoringSince` in Unix milliseconds for monitored components. Creation time alone cannot establish uninterrupted coverage. The `external` flag requires the configured pilot GitHub Homepage ID, name, HTTP type and exact target. Private URLs and credentials stay out of both responses.

## Email recipients

- Keep verification and stop proofs separate, high entropy and out of query strings, logs, analytics and auth redirects. Read the fragment in the browser and clear it. Use a cookie-free same-origin POST to `/app/api/email-verification`. The two preview actions return only workspace name, slug and masked email. Link loads and previews make no changes.
- A token-only body confirms an unexpired invitation for compatibility. Only the explicit stop action can consume a stop proof. It affects a single workspace-recipient pair. A failed service call warrants a retry. A consumed or invalid proof must not be retried automatically.
- Lock the workspace before editing the recipient and cancel queued deliveries. Keep the worker eligibility check before handoff. Delivery to the provider cannot be recalled. Distinguish queued, accepted and actual inbox delivery. No live email is needed to exercise the lifecycle.
- Apply 024 before serving the dashboard. Preserve the migration, recipient decisions and working stop routes on rollback. Older servers reject the preview actions and cannot serve stop links. Prefer rolling forward those handlers if a rollback is needed.

## Monitor and server links

### Uptime address suggestions

- Only a successful agent report can replace the previous observation. Ignore IP chains, private and reserved addresses. Direct Vercel requests use the platform source header. The Express route sets a dedicated gateway marker and signs the edge IP, timestamp and exact authorization value using HMAC-SHA256. Relay signatures expire after 60 seconds with up to 10 seconds of forward clock skew. Never log the signed input, IP, credentials or relay headers.
- Configure the same randomly generated 32-byte hex string in `DOWNBAD_REPORT_RELAY_KEY` as a sensitive production variable on both Vercel projects. Keep it out of preview and source. Rotate on both projects together, then redeploy API followed by web. A missing key, bad signature or unrecognized address suppresses the relay suggestion while allowing normal authenticated reporting. A signature authenticates the observation only. It does not grant access.
- A hint never establishes reachability. NAT, VPNs and shared gateways can give multiple hosts the same egress. A private service still needs a local check. For public HTTPS, use a hostname covered by the certificate.
- The dashboard requests a hint only while setting up a specific server. No IP history is added to telemetry. The worker clears stale observations on the cleanup cycle. A suggestion must match the latest sample and be at most 90 seconds old. When saving the suggested host, pass `useReportIP: true` together with `createOnly: true`. The API checks the exact host again under the server lock. A stale result returns 409. Keep manual entry, explicit link review and approved combined enrollment independent.

### Connect & monitor

1. The machine can include `monitorTarget` in `POST /v1/authorization/start`. The response echoes it exactly. Only machine enrollment may propose this field. An older agent can omit it and the user can choose an endpoint in the browser. Host-only enrollment remains unchanged. Keep endpoints out of request URLs, telemetry, agent logs and chat transcripts.
2. The signed-in browser shows the exact endpoint, host and workspace. For `decision: approve`, send `monitorTarget` along with the usual code or proof and workspace. An installer proposal must match exactly. Deny without the endpoint. A proposal alone can never create a check. The browser can close after approval.
3. The API snapshots a matching private monitor and confirms workspace capacity. Only a single active private match qualifies. Public, paused or ambiguous matches require review. The agent receives only the usual one-use install ticket. Its polling scope and permissions stay unchanged.
4. When the approved server has reported and the desktop service has confirmed startup, the API checks the unexpired plan, issuer membership, host and endpoint under transaction locks. It creates a private check due now or reuses a compatible check. It atomically links the server. Existing schedules, notification settings and public pages are unchanged. Existing workspace-wide alert rules may cover new monitors.
5. The request issuer can read progress in the same workspace. `coverage.state` is `waiting`, `linked` or `failed`. Linked coverage includes `monitorId`, `created`, `status` and, when observed, `checkedAt`. Use the actual timestamp for reused checks. The latest check may predate enrollment. Never present a pending or stale reading as current uptime. A failed link includes a safe `error` and leaves the accepted telemetry intact.

Use one canonical public HTTP(S) URL or TCP host and port up to 300 ASCII characters. Use lowercase DNS names or canonical public IP addresses. Bare origins may omit the final slash. Simple paths can include letters, digits, dots, underscores, slashes, tildes and hyphens. Avoid secrets, query strings, fragments, credentials, escapes and private addresses. Normal worker DNS and egress checks still run before any probe.

For an existing reporting server, or after resolving a quota or selection error, use the same dashboard origin and workspace header with `POST /app/api/links` and `{"serverId":"…","expectedName":"api-prod","monitorTarget":"https://example.org/health"}`. A successful 200 response contains `state`, `monitorId` and `created`. Repeating the operation reuses the same active private monitor. Review conflicts before trying again. Never reinstall to recover a missing link.

### Manual links

Monitor checks measure endpoint reachability. Infrastructure reports come from an agent on the selected host. Enrollment creates a server and the request identifies it by `serverId`. Confirm the expected host, workspace and first accepted report before declaring success. Neither a monitor nor a browser approval alone proves that a server is reporting.

- `GET /app/api/links` returns `{"items":[{"monitorId":"…","serverId":"…"}]}` in the signed-in workspace. The empty result is `{"items":[]}`.
- `POST /app/api/links` takes `{"monitorId":"…","serverId":"…","linked":true,"target":"https://example.org/"}`. Use the exact target from the displayed monitor or the empty string for a heartbeat. A mismatched target returns 409. Reload and review the new target before retrying. Keep targets out of logs. To unlink send `{"monitorId":"…","serverId":"…","linked":false}` without the target.
- Send the dashboard origin and one matching `X-Downbad-Workspace` header. Authorized admin visits use the existing audited workspace path. Repeating either change returns 204. Unknown or out-of-workspace resources return 404.
- A server may serve multiple endpoints and an endpoint may use multiple servers. Choose pairs explicitly. Linking never creates a check, grants access, merges alerts or publishes a server. No bearer, public or MCP read includes these pairs.
- Renaming or pausing keeps links. Unlinking preserves both resources and histories. Deleting either resource removes its links. Confirming a target replacement discards that monitor’s checks and links in one transaction. Recheck which hosts serve a new target before linking it.

## Evidence and freshness

Monitor reads, linked components and public status responses distinguish `checkedAt` (Unix milliseconds) from `updatedAt` (page generation time). A reading becomes `stale` after `intervalSeconds` plus 90 seconds. A paused monitor is `paused`, a monitor awaiting its first reading is `pending` and a standalone component is `manual`. A recent measurement is `fresh`. The observed state remains separate so an outage stays visible even if checking stops.

Private analytics and public time windows return `since` and `observed` for the earliest and latest actual samples. The window ends at `until`. Empty intervals contribute no pass or failure. Use the sample count with uptime. The span between the first and last reading does not guarantee continuous coverage.

Server reports accept optional `dockerAgeSeconds`, `dockerComplete`, `dockerLimit`, `checksComplete`, `dockerIssue` and `checksIssue` under `services`. Keep older reports valid. Missing quality metadata means unknown. The API derives `dockerObservedAt` from bounded age and server receipt time. Docker snapshots over 150 seconds old are stale. Complete private checks get a server-side `checksObservedAt`. Report labels and quality only. Private destinations remain local.

Dashboard clients should use the newest sample. Only scoped MCP inventory tools expose their corresponding collector fields. The tools label unknown, stale, partial or fresh evidence, including Docker disabled as off. Stale rows provide context only. An omitted failed check or unhealthy container stays unresolved until reliable evidence for the same name returns. After permanently retiring a failing service, review the affected subscription rather than assuming it recovered. Fresh host metrics still evaluate independently.

## Delivery and worker progress

Automatic webhook deliveries are processed in transition order per subscription and monitored resource. A failed attempt can delay a newer event until the previous delivery succeeds or exhausts four attempts. Unrelated resources remain independent. Disable retires queued retries as `cancelled` in delivery history. Requests already claimed by a worker can finish. Explicit test sends still work. Receivers should deduplicate by delivery ID.

Operator-only overview settings use Unix milliseconds. Public health still checks worker liveness. Inspect the admin overview if results fall behind.

| Setting | Interpretation and recovery |
| --- | --- |
| heartbeat | Scheduler liveness. The scheduled threshold is 90 seconds and the daemon threshold is 30 seconds. |
| completed | Last successful finished cycle. Compare against heartbeat. Inspect active work when it lags more than 90 seconds. Successful idle cycles count. |
| overdue | Number of unpaused checks over 90 seconds past due. Returns to zero when scheduling catches up. |
| oldest_due | Oldest due time among queued notifications, including claims in progress. Null when none are due. Investigate delays over 90 seconds. |
| last_failure | Most recent recorded cycle or task processing error within 15 minutes. Clears with time. Probe outages and ordinary receiver retries are customer results, not worker errors. |

## Enrollment and backup credentials

Machine polling keeps its existing state. Additive `enrollmentState` distinguishes pending approval, unclaimed, claimed without a sample, active and failed. A request can expire even when the machine completed setup. Check Infrastructure before restarting. An expired registration can be cleared only if its original install digest is still present and the server has no history after 15 minutes. POST `/app/api/servers/{id}/recover` with `expectedName` and the workspace assertion. One winner returns 204 and frees quota. A conflict returns 409. Legacy rows without proof of an unused ticket are ineligible. Never infer identity from hostname alone.

## Passkey migration evidence

Migration 028 leaves older keys unclassified. Record only native or legacy scope from the verified relying party. The original window and related-origin flows both use the legacy key, even on pninefive.xyz. A successful registration or backup proof establishes scope. Only a successful login updates the separate sign-in timestamp in the session transaction. An old key used later updates legacy activity without undoing migration.

Only the authorized admin overview returns account status, native enrollment presence and last legacy sign-in. No credential IDs, public keys, labels or per-device details enter this summary. Unknown covers missing evidence. Pending covers known keys without a confirmed native login. Migrated requires a confirmed native login. The denominator includes every account, including suspended and unknown accounts.

Keep both domains active. Review retirement separately only after all accounts are confirmed and at least 30 days of continuous observation since tracking began or the most recent legacy login, whichever is later. Revisit gaps such as a rollback. No automatic retirement.

## Native passkeys

The public site uses pninefive.xyz for registration, login and adding credentials. The pilot still serves its own existing RP. Only the exact hosted pair enables the transition. Public sign-in can request the old RP via `/app/auth/login/window-options` for an original-site window, or `/app/auth/login/original-options` for a related-origin prompt. The browser submits the assertion on pninefive.xyz. Each one-time challenge selects exactly one server-configured RP and expected client origin. Challenges in flight before rollout keep their original verifier.

A verified old-key login on the new site issues the normal session first. Include optional `upgrade` creation options only while the account has room and no credential with verified `native` scope. After a native save, both old-key flows return ordinary login success and clear the challenge cookie. This applies across browsers before the first direct sign-in. Unknown keys alone do not suppress the offer. Admin migration tracking still requires a native login. Explicit backup creation stays available. The user can save a fresh, discoverable pninefive.xyz key or continue without it. Verify the creation response using `/app/auth/passkeys/verify`. Only the same authenticated user and session may redeem the challenge. No credential or session travels in a URL. Keep the existing eight-key cap. Full accounts retain sign-in access even without an upgrade offer.

In Workspace & account → Passkeys, use `list` for labels and usage dates. Use `options` for a native proof or `window-options` for an old-key proof, then `register` for native creation and `verify` to save. User verification is required. Challenges expire in five minutes and are consumed once. A failed enrollment leaves the original credential intact. No password or email recovery is added. Retain both verifiers, the pilot domain and its related-origin document. Restore the previous UI before changing enrollment behavior. Keep native verification live for users who only have a native passkey.

Build the duplicate list after verifying the existing key. Only a verified credential from the other hosted domain can be omitted. Include unclassified credentials, and include everything on custom installations. All keys count toward the eight-key limit. A browser can fail after biometric approval. Without a successful registration response the upgrade remains unconfirmed.

Start again for HTTP 400, sign in again for 401 and check the current account for 403. HTTP 409 can indicate a changed, duplicate or eighth existing key. Successful additions are audited without passkey material.

## Agent lifecycle

Migration 016 adds three fields on each existing server. No process runs on a machine as a result of applying SQL. Agents older than v1.4.0 need a one-time local setup to schedule the helper. The host keeps its current identity and history. Removing the server revokes its token, including access to update settings.

### Interface readings

Only a committed 204 from `POST /v1/agent/report` advertises `Pninefive-Interfaces: 1`. Send an ordinary report first. Without that acknowledgement omit `interfaces`. A host configured for two adapters might send this field alongside the unchanged aggregate `rx` and `tx` in bytes per second.

```json
{"interfaces":[{"slot":1,"state":"ok","rxBps":0,"txBps":800000,"capacityBps":1000000},{"slot":2,"state":"reset"}]}
```

Supply one to eight distinct slots numbered 1–8. Rates in bits per second are required together for `ok` and absent for `warming`, `reset`, `missing` and `unavailable`. Zero means measured idle traffic. Optional capacity must be positive. Use integers up to 10¹⁵. Reject extra fields, including adapter names and addresses. The next accepted sample replaces all slots, including when omitted. Only the workspace dashboard can read them. Historical rollups, alerts and assistant reads continue to use host totals.

### What the host can send

The existing server bearer token selects exactly one machine. The helper and reporter cannot change desired settings. Update URLs, commands, caller-provided server IDs and free-form error messages are outside the contract.

- `POST /v1/agent/report` keeps the existing body and 204 response. A versioned agent sends `Downbad-Agent: {"version":"v1.4.0","kind":"windows"}`. Supported kinds are `windows`, `macos`, `linux` and `docker`. An accepted headerless sample clears previous version evidence. Rejected or rate-limited reports leave it untouched.
- `GET /v1/agent/updates` returns `automatic`, `pin`, `windowUTC`, `checkId`, `version` and `reportedAt`. Before the first report the last two are an empty string and zero. A legacy sample has a time but no version. This lets a helper bootstrap an older installation.
- `POST /v1/agent/updates` replaces helper status and returns 204. Send `managed` (boolean), `kind` and `state` with optional `latest`, `checkedAt`, `updatedAt` and acknowledged `checkId`. States are `idle`, `checking`, `current`, `available`, `scheduled`, `updating`, `failed` and `rolled_back`. Acknowledgement and helper observations do not refresh telemetry or change policy. All times and check IDs are Unix milliseconds.

### What the dashboard can change

The signed-in workspace sees `updatePolicy` and, when present, `agent` in `GET /app/api/servers`. These fields stay off public pages and the workspace bearer inventory. Send the workspace assertion and browser session to `POST /app/api/servers/{id}/updates`. The response contains the saved policy. A host must report `managed: true` before changes are allowed.

- Send `{"automatic":true,"pin":"","windowUTC":""}` for the defaults. Empty pin follows stable releases. A nonempty pin must be a canonical stable `vX.Y.Z` tag at or above the reported version. The host verifies actual releases independently. An empty window is unrestricted. Otherwise choose two UTC times at least five minutes apart, such as `23:00-02:00`. Overnight windows are supported.
- Send `{"check":true}` separately to request a check on the next helper poll. The policy keeps the latest request ID across acknowledgements and setting changes. A second request within one minute returns 429. A missing local helper, unknown version for pinning or requested downgrade returns 409.

Deploy the API first. Rolling back the executable leaves migration 016 in place. An older API can continue ingesting samples but cannot update version metadata. Pause managed updates before a planned rollback and wait for a fresh versioned sample after restoring service before relying on version evidence.
