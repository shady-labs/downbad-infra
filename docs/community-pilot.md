# Invite-only Delhi pilot

[Delivery plan](https://github.com/shady-labs/downbad-interface/issues/132) · [Manual baseline](https://pninefive.xyz/delhi) · [Volunteer controls](https://pninefive.xyz/delhi/pilot) · [Worker and safety limits](https://github.com/shady-labs/downbad-agent/blob/master/docs/probe.md)

**Default closed.** One consenting Windows x64 host can measure one first-party health endpoint for a supervised window of up to 24 hours. No public enrollment. Leave the gate closed until the retention review, resource allowance and stop time are agreed. A single contributor represents one connection. A signed measurement authenticates a key but cannot establish accuracy or location.

## Decision and trust boundaries

```text
authenticated God Mode admin → private invitation → consenting browser
                                                     ↓
untrusted foreground device → signed poll → isolated API → singleton lease + observations
                           ← signed job   ←             ↑
                           → GET /health → signed result┘
existing maintenance worker → bounded cleanup only
```

The connector initiates outbound HTTPS only. No local listener, root privileges, workspace credential, monitoring agent, MCP or command channel. The device ID alone grants no access. Customer APIs do not accept pilot credentials. The same hosting and database infrastructure is trusted, with separate tables, routes and signing material. No dispatch through customer queues and no effects on alerts, incidents, published status, uptime or billing.

## Before inviting anyone

1. The pilot coordinator obtains private permission for the host and network, documents an exact cutoff and confirms the operator is reachable. Record the applicable hosting log, database backup and recovery windows privately and explain them to the volunteer **before** issuing a code. Unknown retention blocks activation. Separate consent is required for public credit.
2. The release maintainer checks migration 029, green checks, signature and checksum for the standalone Windows x64 prerelease. The dedicated 32-byte Ed25519 seed uses unpadded base64url in the sensitive production setting `P95_COMMUNITY_SIGNING_SEED`. Keep the private half in the production API only. Compare the public half from provisioning with the worker pin. Preview cannot sign. To rotate, stop the pilot, release a verified build with the new public pin, change the production secret and redeploy before a fresh pairing. Never print or pull a production environment.
3. The [quick test](https://pninefive.xyz/delhi) is optional and independent of hosting. With a fresh passkey session, open **God Mode → Community probes**. Choose an agreed stop in IST, more than 15 minutes and at most 24 hours away. Confirm permission, retention and budget. **Create invite** occupies the one available slot. No measurement can start yet.
4. Copy the private link once. Give it directly to the intended person using a trusted private channel. Anyone holding it can review the invite. Keep it out of tickets, bots, logs and screenshots. The fragment is removed on page entry. Only **Review invite** consumes it. If lost, revoke and delete before creating another. Unfinished setup expires 15 minutes after issue.
5. The volunteer opens the invitation in their default browser on Windows x64. The service replaces the code digest with a session digest. Browser POSTs require the exact HTTPS origin, a dedicated Secure HttpOnly SameSite=Strict cookie after redemption and a matching session identifier on changes. The host reads and accepts the terms, verifies the signed probe-v0.2.0 download and launches the foreground executable. **Confirm this PC** only when all eight characters match the local program. No exchange of device IDs. Declining before pairing clears that slot.
6. The program asks for binding every five seconds for up to five minutes. Its public locator is base64url SHA-256 of ASCII `p95-pair-v1.<device>.<nonce>`. The nonce is 16 random bytes encoded as raw base64url, separate from the device key. Neither the browser fragment nor the display code authorizes pairing alone. Only a matching signed `pair` request from that key within the approved window can activate the slot. On lost confirmation, an already bound identity can reconnect. Never declare success before a fresh accepted reading.
7. The host controls active hours in IST, pause, resume, revoke and deletion. Local limits also apply. Signing out ends browser access. On session loss contact the coordinator for stop and deletion. The regular monitoring agent is independent. Previous pre-bound invites retain the old ID comparison. Never ask a guided host for a device ID.

## Administration and fallback

Migration 030 adds consent, pairing, pause, version and budget fields to the existing table without enabling dispatch. GET `/admin/community` returns an aggregate and the six latest observations. POST requires an admin session, the matching origin and current revision. Invitation, pause, lift, quarantine, revoke and delete actions commit with a sanitized audit entry. The secret is returned only once. A pause from God Mode blocks outstanding results and cannot be lifted by the host. Lifting it preserves any previous host pause. Revoke before deletion. Do not reactivate a quarantined identity.

For emergency intervention use the operator CLI only with a verified TLS runtime connection via `OVERLINE_DATABASE_URL` and `OVERLINE_DATABASE_CA`. Check `go run ./cmd/pilot status` before changing state. The older CLI invite command remains solely for compatible pre-bound trials. Prefer the audited page for all new invitations.

## Wire contract v1

- JSON POSTs to `/v1/community/poll` and `/v1/community/result` carry device, payload and signature. Encode binary fields as unpadded base64url. Sign the decoded JSON bytes. Match the inner device key, version and type. A poll includes a random 16-byte nonce and Unix seconds. Reject skew beyond 30 seconds and consume monotonically increasing poll timestamps even while idle.
- Under the singleton lock, return no job or a signed job for the approved device, random 16-byte ID, policy, issued time and 45-second expiry. The only target ID is `p95-health`. It maps locally to HTTPS GET `https://pninefive.xyz/health`. Validate every DNS address, reject private, metadata and special ranges, dial the validated address with normal hostname TLS verification and disable redirects and proxy lookup. No alternate URL, custom request or script. Eight seconds maximum within the assignment deadline, 4 KiB body cap and one overflow detection byte.
- The signed result echoes the job ID. Record sample Unix seconds, HTTP status, first byte and total milliseconds through bounded body completion. Status zero requires a coarse timeout, TLS, network, DNS, policy or oversize error. Only HTTP 200 counts as success. Atomically accept one current, uncancelled result under the same policy. Failed attempts and missing opportunities are separate. A fresh reading can be a failure. After ten minutes without a new reading, show stale. A missing first reading after a missed interval can also be stale.
- One global lease per 300 seconds gives at most 288 in a rolling day, including across deletions. No catch-up or retry of expired observations. The local worker waits at least a minute between idle polls and five minutes after a check, with jitter. A full active day budgets up to 288 polls with jobs, 288 health calls and 288 results. Pairing adds up to 60 short requests per five-minute attempt. Idle online polling alone can reach 1,440 calls a day. Include gateway, API and database usage, operator views and maintenance in hosting estimates. A stopped process polls zero times. The 128 MiB local reservation ceiling excludes protocol overhead and downloads. Check actual capacity before proceeding.

## Intervention and removal

The on-call maintainer owns immediate containment. Run `go run ./cmd/pilot quarantine` for suspect readings or `go run ./cmd/pilot stop` for any isolation, budget, signature, consent or incident concern. Check status and managed health. Pause, quarantine, revoke and global stop invalidate outstanding submissions at commit. An already issued job can run until its 45-second expiry. A disconnected worker can still attempt coordination until its local trial limit. Ask the host to use Ctrl+C at or before cutoff and remove local state following the worker guide. Never treat silence as recovery. Quarantined and revoked hosts cannot self-resume.

| Data | Access and removal |
| --- | --- |
| Device public ID, consent, hours, session digest, public locator, jobs, timings, latest reported data reservation and limit | Volunteer sees own summary and six latest readings. Restricted operators handle support. Immediate deletion on request. Expired invitations and trial data older than stop plus 24 hours are swept by maintenance. Coordinator verifies deletion within 48 hours of stop and removes manually on missed cleanup. |
| Next global allowance and cumulative refusal count | Survive deletion for rate limits and aggregate diagnostics. No host identifier. |
| Source IP and transport metadata | Visible to network and hosting providers. No IP, SSID, precise location, customer target, body, headers or host metrics in readings. Restricted provider administrators only. Logs and backups expire under separately confirmed provider policies. Reapply deletions after restore before enabling dispatch. |

The coordinator runs `go run ./cmd/pilot delete` to erase the active host and cascade its jobs. Verify empty status and closed gate. On rollback stop first, keep operator deletion available, revert the affected executable and leave additive 029 and 030 intact. Correct schema by forward migration.

## Evidence and trial decision

[API fixtures](../internal/community/pilot_test.go) cover disabled, pairing, skew, eight concurrent submissions with one acceptance, duplicate and late results, stale coverage, quarantine and removal. [Worker bridge](https://github.com/shady-labs/downbad-agent/blob/master/cmd/pninefive-probe/fixture_test.go) uses loopback and a synthetic health response. Browser fixtures live in the interface repository. The cross-repository rehearsal used disposable TLS PostgreSQL, synthetic keys, Chrome and a local origin adapter. It exercised consent, signed exchange, HTTP 200 display, pause, resume, revoke and deletion. Independent review led to narrower bootstrap grants, consumed idle poll timestamps, key availability handling and a request deadline bounded by the lease. No real host evidence yet.

For [the supervised trial](https://github.com/shady-labs/downbad-infra/issues/164), plan six matched windows at least five minutes apart in Delhi, Mumbai and Singapore. Use identical target, method, timeout and timing definitions only where capacity is approved. Example accounting for one path with six planned opportunities, five issued, four accepted and one failed among those four gives three successes and two missing. Record attempts separately if known. Report median and range of comparable successful samples only. Record unavailable comparisons as missing. Review resource use, shutdown, removal and deletion with a second reviewer before any expansion.
