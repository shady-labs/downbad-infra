# Community contributors

[Community probes](https://pninefive.xyz/community-probes) opens with the optional quick test and closed applications. The [limited-cohort gate](https://github.com/shady-labs/downbad-infra/issues/165) tracks the evidence and decision to open applications.

## Volunteer flow

1. Download and verify the published build for the machine running the probe.
2. Open it, sign in on pninefive.xyz and match the short verification code in the terminal. Confirm the connection in the browser within five minutes.
3. Keep the probe open while an admin reviews the application. An approved trial lasts up to 24 hours from initial setup. The status page shows accepted readings and the trial deadline.
4. Pause or remove the pairing from status at any time. To keep running, request ongoing hosting while the trial is active. Once approved, the probe offers a local background service setup. The volunteer approves that separately. A check already in progress can take up to eight seconds to finish after a remote pause.

## Boundaries

- One machine per passkey account across all workspaces. Browser controls use the owner session and an opaque pairing ID. Same-origin writes require the pninefive.xyz origin. Platform-admin decisions require a fresh admin session and are audited.
- A five-minute pending locator digest binds to a valid, time-limited signed proof from the same device. The private worker key stays on the machine. Browser links contain only the derived locator. Every check requires a signed, device-bound lease. Matching results are accepted once.
- The signed worker runs an exact first-party HTTPS health check. Each host can receive at most one job every five minutes. The full contributor pool issues at most one every minute. The initial capacity is 25 applications and five approved devices, including paused devices. The existing Delhi pilot retains its own budget and consent.
- Results are private diagnostics. The database stores status, duration, time and a bounded outcome category. It drops result records after 48 hours. Browser status shows the last accepted result and the number accepted in the last 24 hours. Removal deletes the linked observations. A target sees the probe's public connection IP during a request.
- Customer assignments, workspace security checks, alert dispatch, incidents and public radar calculations use their existing paths. Review aggregate publication separately after collecting cohort evidence.

## Operations and release

1. Ship migration 051 and the API before the web. Verify health, runtime preflight and the continuing Delhi cadence. Keep the existing signed probe downloads.
2. Apply the limited-cohort checks in #165 before setting production `P95_COMMUNITY_APPLICATIONS_OPEN=1`. Queue slots require sign-in but exist briefly before signed pairing. Exercise queue saturation in the cohort and review admission controls before advertising public signup. Unmatched entries expire in five minutes. Pending trials expire at the displayed deadline.
3. Review pending applications under God Mode → Community probes. Approve first-party trials, promote after the volunteer requests ongoing hosting, or revoke. Close new applications by removing `P95_COMMUNITY_APPLICATIONS_OPEN`. To halt first-party contributor jobs and new pairing, set `P95_COMMUNITY_APPLICATIONS_DISABLED=1`. Existing volunteers can still view status, pause or remove.
4. Keep `P95_COMMUNITY_CUSTOMER_BETA` absent. On regression restore the previous web and API releases. Retain the additive migration and preserve Delhi identity. Only use disposable session, signature and database fixtures to test pairing.
