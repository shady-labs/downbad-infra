# HTTP check locations

[Tracking issue](https://github.com/shady-labs/downbad-infra/issues/125) · [Release procedure](../RELEASING.md)

One scheduler owns leases, target validation, due times and alert evaluation.
Migration 049 retains existing HTTP locations as pinned. TCP, heartbeat and
infrastructure checks keep their earlier routing.

## Primary and additional locations

- **Auto** needs three fresh consecutive successful HTTP samples from each
  location and a median gain of at least 30 ms and 20%. A slow HTTP 200 is
  eligible. Probe gaps, target failures, open incidents or insufficient data
  keep the current primary. A switch has a 30-minute cooldown. Bounded trials
  use spare reservations. There is no automatic outage fallback.
- **Pinned** uses the selected primary. Send `regionMode: "pinned"` and a
  `region`, or send `regionMode: "auto"` and omit `region`. Existing clients
  sending only `region` still pin. Omitted location settings preserve policy.
- **Additional locations** use a distinct `secondaryRegions` array excluding
  the primary. An empty array removes them. Remote checks require an interval
  of at least 300 seconds, timeout of at most 8 seconds and available capacity.
  A busy location returns 409. Primary checks own alerts and published uptime.
- **History** reports actual observed source. The scoped
  `GET /v1/monitors/{id}/regions?range=live` read returns the current primary
  and configured sources. Each has up to 24 latest samples, coverage time and
  optional aligned buckets for 1h, 6h, 24h, 7d, 30d and 90d. A missing probe
  creates a gap. Old readings with unknown source stay in legacy history.
  Website findings continue to follow the primary and keep their own source
  and DNS baseline. Comparing timings cannot resolve a security finding.


History exposes the observed region, `httpStatus`, `durationMs` and `slowMs` when known. Duration covers URL validation, DNS, connect, TLS and response headers at the probe, excluding dispatch. A successful response at or above a positive threshold is degraded. Zero disables the warning. New HTTP checks also carry `phases`: `dnsMs`, `connectMs` and `tlsMs` are the durations of those phases and `firstByteMs` is cumulative from the start of the check, so it includes them and never exceeds `durationMs`. A phase is omitted when it does not apply (DNS for a literal IP, TLS for plain HTTP) or was not reached, for example after a timeout. Customer checks stop at headers. Only the three pinned apex checks for [first-party radar](radar.md) may include a bounded body prefix in their duration. Remote probes that predate this field, or report phases that do not fit the total, keep the observation without phases. Missing historical fields stay unknown. Failed requests retain the original null latency for aggregates. A target HTTP 503 counts under the existing failure policy. A probe transport error, capacity rejection, invalid receipt or wrong execution region advances the schedule and marks `coverageGap` without adding a check, advancing failure counters, resolving incidents or evaluating email rules. The next valid sample clears the marker. A target replacement clears history as before. Location edits preserve historical evidence.

## Deploy and verify

1. Review eligibility, current aggregate usage and headroom with the owner before enabling either region. [Hobby](https://vercel.com/docs/plans/hobby) is for personal, non-commercial use. [Fair use](https://vercel.com/docs/limits/fair-use-guidelines) applies. Use one independent single-region service per supported location, never a multi-region function, extra accounts or a generic forwarding service. See [function regions](https://vercel.com/docs/functions/configuring-functions/region) and [region codes](https://vercel.com/docs/regions). Stop if the intended use requires a paid plan.
2. From the reviewed API commit run `sh scripts/package-probe.sh bom1` and separately `sh scripts/package-probe.sh sin1`. Each prints a clean build directory for the Go preset. Deploy only those directories to separate team-owned probe projects. Give each a different random 32-byte or stronger secret through protected environment storage as `OVERLINE_PROBE_KEY`. Never link the API project, database, cron, agent or email credentials. Require Vercel system variables. Use a dedicated stable HTTPS project hostname under team control. Reject anonymous POST /v1/probe with 401. Disable request body/header capture and third-party drains.
3. For each candidate use a disposable QA API and test database. In its isolated environment only, set `OVERLINE_PROBE_BOM1_HOST` to the bare team project hostname, `OVERLINE_PROBE_BOM1_KEY` to the matching secret and `OVERLINE_PROBE_BOM1_VERIFIED` to the same hostname. Repeat independently with SIN1. Never share production secrets with previews. Set no region override on hosted functions. The probe authenticates the raw job and signs the result including a random correlation ID. The admission window is four seconds with one second of clock skew. The nonce cache is per instance. The durable central slot and lease protect scheduled dispatch and commit across instances. Rotate keys by disabling the region, replacing both secrets, then rechecking before reactivation.
4. Use a team-owned disposable public fixture with a 200 route, a delayed 200 and a 503. Create one HTTP monitor per location, interval 300, timeout 8, slowMs 500, failureThreshold 2. Run the existing authenticated tick. Match the stored observed region to runtime logs and compare HTTP status and duration. Confirm the delayed response degrades. In QA only, break the probe key and confirm a gap, no extra history, no alert. Restore it and verify two target 503s follow normal incident policy. Edit during a check and verify no stale writes. Run `PREVIOUS_API_REF=origin/master bash scripts/test-postgres.sh` for the local regression fixture.
5. Only after independent checks, configure verified host/key pairs and matching VERIFIED values in production. Deploy API with migration 020 before web. Check applied ledger, runtime preflight, exact deployments, normal smoke and advancing worker health beyond 90 seconds. Leave unverified regions disabled. Recheck the scoped UI and Copy for AI. No scheduler change.

## Changing the probe hostname

The API accepts `bom1.probe.pninefive.xyz` for Mumbai and `sin1.probe.pninefive.xyz` for Singapore. The original single-label Vercel host format remains supported for operator-verified deployments. The matching VERIFIED value is required on both paths. No scheme, port, wildcard or trailing dot is allowed.

1. Deploy the compatible dispatcher first. Match the existing working host to a team project, deployment revision, successful signed request and runtime region privately. Confirm the candidate is on that same deployment with managed TLS. An anonymous 401 tests routing only. Do not infer ownership from a project name.
2. Record the previous host pair securely. Compare a baseline of signed samples, gaps and phase timings. Change HOST and VERIFIED together for one region and redeploy the API. Leave the corresponding KEY unchanged. Never use a QA key in production.
3. Check the next scheduled result, actual region, timing breakdown, location selector and Copy for AI before advancing. If the region has no monitor, record that evidence as pending. Never move a customer monitor to generate evidence. On any gap, wrong region or regression, restore the old pair and redeploy before reverting dispatcher code. Keep both services and the existing scheduler running.

## Limits and rollback

One reservation per remote region across the installation, shared by primary, secondary and unexpired Auto candidates. Paused explicit reservations count. Minimum 300 seconds, maximum target timeout 8 seconds, dispatch timeout target plus 5 seconds, one in flight per instance, no immediate retries or manual remote checks. The durable per-region rate limit allows at most 17,280 scheduled remote requests per 30 days across both regions. At 2 GB and 8 seconds each, target wait alone could account for 76.8 GB-hours plus runtime overhead and central wait. CPU, traffic, builds, unauthorized requests and other team projects share the plan. Review actual usage regularly and disable remote dispatch if headroom drops.

Remove the affected VERIFIED binding and redeploy to stop dispatch without fallback. To revert the feature restore the previous web deployment first, then the previous API. Retain migration 049 and the selected primary. The previous API reads only primary checks. Secondary collection pauses and existing reservations still protect the regional budget. Existing selections then show gaps. For full rollback revert web first, pause remote monitors and drain in-flight work before restoring the earlier API, which ignores region. Keep those monitors paused until explicitly moved to US East or the compatible API returns. Retain migration 020. Retire probe deployments and revoke their dedicated keys only after dispatch stops.
