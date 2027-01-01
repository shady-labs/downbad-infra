# Open Community Probes

[Launch epic](https://github.com/shady-labs/downbad-interface/issues/211) · [Matched trial](https://github.com/shady-labs/downbad-infra/issues/164) · [Invited cohort](https://github.com/shady-labs/downbad-infra/issues/165)

Public enrollment offers a reviewed trial for `GET https://pninefive.xyz/health`. Keep `P95_COMMUNITY_CUSTOMER_BETA` absent. Probe results stay private and separate from radar, incidents and alerts. The existing Delhi pairing and managed regional reservations retain their own consent and capacity.

## Rehearse a private trial

1. Use a named, consenting tester and the expiring account allowlist in the [contributor guide](community-contributors.md). Verify an anonymous visitor still sees closed applications. The reviewer signs in to God Mode with a current admin session.
2. Run the matching published build as a standard user. Match the code on the machine and in the browser. The application reaches Pending review only after signed device proof. Confirm the worker receives no work before approval.
3. Approve the trial and wait for a recorded first-party result. Compare its cadence to the assigned window. Pause, resume, then remove the test pairing and stop the foreground process. Keep machine names, addresses, account IDs and codes out of issue evidence.
4. Run the same bounded exercise on independent connections for the invited cohort. Measure active and idle API requests, storage growth and host transfer. Ask the host for resource usage, setup problems and removal confirmation. Use disposable fixtures for rejected or stale results, out-of-order requests and emergency-stop coverage.

## Match the existing Delhi readings

1. Confirm the signed build and first-party trial window with the host. Use the running pairing and its scheduled health checks. Record consent and the stop or continuation decision privately.
2. Use isolated Go QA probes in Mumbai and Singapore with scoped QA credentials. Confirm the receiving region and matching checker semantics. Use the same URL, method, eight-second timeout, redirect policy and time-to-first-byte definition. Keep production probe aliases, the live Mumbai reservation and customer data out of the trial.
3. Collect six opportunities at least five minutes apart. Match observed start times within 60 seconds. Keep missing or invalid observations as gaps. Record expected, attempted, accepted, failed and missing counts, plus median and range from matching successful checks. Distinguish earlier baseline readings from matched results.

## Review costs and coverage

For launch, budget at most five approved probes. The coordinator issues at most one measurement per device every five minutes and one across the pool every minute. That is at most 288 per device or 1,440 across the pool per rolling day. The worker reserves up to 128 MiB per day for TLS exchanges and limits first-party requests locally. Measure actual transfer separately.

Estimate idle API traffic at up to 1,440 polls per device per day before adding setup, mode checks and browser traffic. Ten, 100 and 1,000 devices would mean up to 14,400, 144,000 and 1,440,000 daily polls respectively. These are scaling scenarios. The launch cap remains five approved devices and the shared issuance limit stays in effect. Use the cohort's measured request and storage counts for the actual cost decision and compare them with the team's available allowance. Stop before adding any paid capacity.

Record the reviewer, the person handling appeals and abuse, the release owner, and cost and complaint limits. Start with the repository maintainer in [the private reporting guide](../SECURITY.md) for security reports. Share only redacted observations and the decision in the public issues. Set any public radar sample thresholds in the separate publication review.

## Open or stop

- Record the matched evidence, invited cohort outcome and security, privacy and UX review before opening public intake. Keep manual review for every application.
- Open `P95_COMMUNITY_APPLICATIONS_OPEN=1` on the verified production API revision through the standard deployment workflow. Confirm the public page and application route, one controlled approved and removed sample, worker health, and the closed customer gate. Remove the temporary tester access.
- To close intake, remove the open flag and deploy the reviewed revision. Use the existing admin revoke for an individual probe. Use the contributor emergency stop and redeploy to halt the pool. Existing volunteers retain pause and removal. On regression restore the verified builds in reverse order and retain the additive schema.
