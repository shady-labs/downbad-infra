# Radar target cutover

Radar has its own publication list. Only exact, active HTTP monitors in the enabled `pilot` workspace can appear. Removing a matching monitor hides its entry, even when the previous host is healthy. The [catalog](../internal/postgres/radar.go) identifies the original monitors by ID and the [apex targets](../internal/radar/targets.go) pin the new ones. Both sets keep independent samples, incidents and timestamps under **pilot → Monitors** until normal retention. No existing target is edited. Gateway and API status-page components continue to measure the original deployment.

| Radar slug | New measurement | Required HTTP 200 response |
| --- | --- | --- |
| `down-bad` (public alias `pninefive`) | [Homepage](https://pninefive.xyz/) | HTML with the canonical homepage link |
| `api` | [Health](https://pninefive.xyz/health) | JSON with API and worker online |
| `status` | [Pilot page](https://pninefive.xyz/status/pilot) | HTML with the canonical pilot status link |

For these three monitors in US East, the worker explicitly requests HTML or JSON. A default GET of the root can return a JSON API index. Redirects, generic responses and unexpected content fail. Duration includes checking up to 4 KiB of the response under the existing timeout. No body is stored. Ordinary monitors and third-party radar checks retain their existing request and timing behavior.

## Operator procedure

Use a reviewed pilot database session. These are operator actions, never build migrations. Run each file individually from [scripts/radar](../scripts/radar) and stop if any guard fails.

1. Save the sanitized output of `inspect.sql`. Verify the original series and links, enabled page, checked times, regions, alerts and incidents. Leave monitor edits and new subscriptions on hold during comparison.
2. Deploy the API and worker first. Confirm the original series remain visible. Run `stage.sql` once. This creates three private comparison rows with the original intervals and thresholds. It refuses duplicate targets, insufficient capacity, conflicting active alerts and unexpected identities. No subscriptions are copied.
3. Let the normal scheduler run. Recheck `inspect.sql` for two advancing verified readings per new target, no incidents, alert rules or coverage gaps. Allow at least one full interval after the first sample. A plain HTTP 200 cannot activate publication.
4. Run `activate.sql`. This records the UTC cutover in epoch milliseconds under `overline.runtime.radar_apex_since` and switches all three radar identities together. Save the updated inspection output. After the eight-second API cache expires, verify one item per slug, the exact `measuredPath` values, advancing samples and all four radar windows. Comparison samples measured on the apex before publication remain valid. No old-host history is copied. Check both gateway links, the landing graph and the unchanged status page.
5. To roll back, inspect the original monitors first. Run `rollback.sql` before reverting the API. The sign of the stored timestamp changes, selecting the original mapping and omitting `measuredPath`. Both series remain intact and running. Recheck the public results. To resume after a rollback, confirm the current worker is active, wait for fresh verified samples, and rerun only the activation and verification steps.

`bash scripts/test-postgres.sh` rehearses the SQL scripts on disposable loopback TLS PostgreSQL, including rejected staging and activation, publication isolation, missing data, failure, recovery and rollback.
