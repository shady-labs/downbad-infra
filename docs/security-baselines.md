# Approved security settings

A baseline records one workspace member's decision about **one observed setting**. The identity is the workspace, asset ID, environment and rule. The response compares the latest reading directly with the last approval, even if several readings arrived in between. Each asset and rule has its own revision counter.

## Provide comparable observations

Use a dedicated, asset-bound writer following the [observation contract](security-observations.md). For a pass or failure, include one optional `setting` value from this table. Join the category and value with a dot, for example `authentication.mfa`. Use a consistent rule name for that setting. The writer cannot approve its own observations.

| Category | Allowed values |
| --- | --- |
| exposure | private, internal, public |
| authentication | none, password, mfa, passkey |
| encryption | none, transport, at-rest, both |
| permissions | read, write, admin |
| updates | manual, automatic, disabled |
| isolation | shared, dedicated |
| environment-boundaries | separate, connected |

A gap cannot include a setting. Existing observations without settings continue to work for coverage and findings. Their pass or failure alone cannot prove that a specific value matches a baseline.

[Website measurements](website-monitoring.md) have their own typed facts. Certificate validity and HTTPS settings use encryption, DNS and response headers use exposure, and domain validity and opt-in content use updates. DNS and content compare private fingerprints. For scheduled monitor DNS, approving a changed address set makes that fingerprint the reference. A matching subsequent pass does not count as another change merely because the previous outcome was a warning. Keep the same local fingerprint key and exclusion policy for comparable readings. A change of key or policy can also trigger a difference. No fingerprint, evidence reference, address, response body or unfiltered header is returned by the baseline endpoint.

## Review and accept

1. Read `GET /v1/baselines?assetId=UUID&environment=prod&rule=access` with a dedicated developer key carrying `findings:read`. A signed-in workspace member can use the same query at `/app/api/baselines`. Browser requests require the matching `X-Downbad-Workspace` header. Use the exact environment identifier including its case.
2. Review `current`, `differences` and the newest approval in `history`. Check the source independently, especially for opaque DNS and content differences. A pass may still differ from the approved value. Two observations with different source times and evidence IDs can still describe the same setting.
3. Only from the current member session, submit `POST /app/api/baselines` with the same workspace assertion, a matching origin and JSON like the example below. Use the exact `current.observationId`, category and revision returned by the review. Omit authorization headers. API keys, assistant grants and admin visits cannot approve changes.

```json
{
  "assetId": "d4cfad12-a93d-4a47-a041-fec98f339a9b",
  "environment": "prod",
  "category": "authentication",
  "rule": "access",
  "observationId": "ed3b4460-e0a7-401c-a43b-cbcaa386c460",
  "revision": 0
}
```

The first approval returns HTTP 201 and revision 1. The server locks the asset, checks that the observation is still current and fresh, then appends the approval. Another reading, an old revision, a changed category or a second approval of an unchanged setting returns HTTP 409. Read again before deciding. An asset outside the selected workspace or environment returns HTTP 404.

| State | Meaning |
| --- | --- |
| unapproved | A fresh typed setting awaits the first decision. |
| matched | The value, rule version and outcome match the most recent approval. |
| drift | One or more compared fields differ. Review the named differences. |
| pending, disabled, stale, gap, expired, disconnected | Coverage is insufficient. Restore a fresh, supported reading before accepting anything. |
| incomparable | The latest result lacks a typed setting or changes category. Keep distinct settings under distinct rule names. |

Only unapproved and drift states allow approval. An intended change creates another revision. A later reversal produces drift against that revision until explicitly reviewed. No approval rewrites the observation ledger, resolves a finding, silences delivery or changes uptime. A `matched` setting can still be a failing check.

## Retention and rollback

History includes the latest 100 decisions, newest first, with approver identity, acceptance time, observation ID and safe values. Approved values remain in decision history after the source evidence expires. They describe past decisions only. Current values are withheld when the source expires or disconnects. Earlier revisions remain stored with their asset. Deleting the workspace removes its history. Migration 035 grants the runtime only SELECT and INSERT on approvals. An API rollback leaves earlier rows and approvals intact. Older writers can continue sending untyped results, which restore no baseline coverage on their own.

Exercise `TestBaselineSettings`, `TestBaselineWebsiteDifferences` and the baseline steps of `TestDeveloperLifecycle` with the disposable TLS database via `bash scripts/test-postgres.sh`. Use synthetic observations only.
