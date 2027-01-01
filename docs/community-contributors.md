# Community contributors

[Community probes](https://pninefive.xyz/community-probes) keeps the optional quick test available while applications are closed. The [launch runbook](community-launch.md) covers the matched trial, limited cohort and public launch decision.

## Volunteer flow

1. Download and verify the published build for the machine running the probe.
2. Open it, sign in on pninefive.xyz and match the short verification code in the terminal. Confirm the connection in the browser within five minutes.
3. Keep the probe open while an admin reviews the application. If you close it, reopen the signed probe on the same machine within the trial window. An approved trial uses the time remaining on the 24-hour window that started at setup. The status page shows accepted readings, the trial deadline and any private decline notice.
4. Pause or remove the pairing from status at any time. To keep running, request ongoing hosting while the trial is active. Once approved, the probe offers a local background service setup. The volunteer approves that separately. A check already in progress can take up to eight seconds to finish after a remote pause.

## Boundaries

- One machine per passkey account across all workspaces. Browser controls use the owner session and an opaque pairing ID. Same-origin writes require the pninefive.xyz origin. Platform-admin decisions require a fresh admin session and are audited.
- One tentative pairing per signed-in account expires within five minutes. Tentative records share a separate 50-slot cap and contain a locator digest. Only a valid, time-limited signed proof from the matching device can claim one of 25 verified application slots. Concurrent proofs serialize on that limit. The worker keeps its private key on the machine. Every check requires a signed, device-bound lease. Matching results are accepted once.
- The tentative handshake itself remains a shared, time-bounded resource. At capacity, the browser offers a retry and workers awaiting a verified slot receive no assignments. Established reviewers and probes keep their own limits. Monitor capacity and review demand when the invited cohort starts and close intake if new legitimate applicants cannot get through.
- The signed worker runs an exact first-party HTTPS health check. Each host can receive at most one job every five minutes. The full contributor pool issues at most one every minute. At most five devices can be approved, including paused devices. The existing Delhi pilot retains its own budget and consent.
- Results are private diagnostics. The database stores status, duration, time and a bounded outcome category. It drops result records after 48 hours. Browser status shows the last accepted result and the number accepted in the last 24 hours. Removal deletes the linked observations. A target sees the probe's public connection IP during a request.
- Declining a pending application erases the pairing. The applicant alone receives a 48-hour notice with no retained device key, locator or result. They can clear the notice from status. The administrator decision remains in the existing audit log.
- Customer assignments, workspace security checks, alert dispatch, incidents and public radar calculations use their existing paths. Review aggregate publication separately after collecting cohort evidence.

## Operations and release

1. Ship migration 055 and the API before the web. Verify runtime preflight, health and the continuing Delhi cadence. Keep the existing signed probe downloads. Leave intake closed during rollback to the previous API.
2. To rehearse a private trial with global intake closed, set `P95_COMMUNITY_INVITED_ACCOUNT_IDS` to at most five exact, comma-separated account UUIDs and `P95_COMMUNITY_INVITE_UNTIL` to an RFC3339 time within 48 hours. Use consenting test accounts and keep their IDs out of public notes. The invited account signs in before starting enrollment. Apply the environment to production through the normal release process and remove both settings when done. The invitation expires without a restart and uses the same signed proof, review, limits and removal as public applications.
3. Apply [the limited-cohort checks](https://github.com/shady-labs/downbad-infra/issues/165) before setting production `P95_COMMUNITY_APPLICATIONS_OPEN=1`. Review in God Mode → Community probes. Approve or decline pending first-party trials, promote after the volunteer requests ongoing hosting, or revoke. Remove both public and invited admission settings to close new applications. Set `P95_COMMUNITY_APPLICATIONS_DISABLED=1` to halt contributor assignments and new pairing. Existing volunteers can still view status, pause or remove.
4. Keep `P95_COMMUNITY_CUSTOMER_BETA` absent. On regression restore the previous web and API releases. Retain the additive migration and preserve Delhi identity. Only use disposable session, signature and database fixtures to test pairing.
