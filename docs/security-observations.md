# Security observations

Use this API to report one authorized inventory check at a time. The server verifies the writer's permission for that asset. It does not independently verify that the measurement is accurate. Failed observations now open [security findings](security-findings.md). To submit measurements instead of a verdict, use the [website endpoint](website-monitoring.md). Other reporters can add a [typed setting](security-baselines.md) to a pass or failure for later comparison. A member can opt into [security webhooks](security-notifications.md) separately. No collector, MCP tool or [optional posture signal](optional-telemetry.md) is enabled by ingestion.

## Connect a source

1. [Register an asset](security-inventory.md) with a supported, enabled check. Keep its returned UUID. The inventory already identifies the source, source ID, environment and workspace.
2. As a signed-in member, use `POST /app/api/developers` with the session, expected browser origin, matching `X-Downbad-Workspace` header and a request like the one below. Substitute the asset UUID. Store the returned credential privately with the intended reporter.
3. Issue a separate key with `observations:read` and no binding for authorized readers. This scope reads history across the key's workspace. Default browser CLI grants, legacy workspace keys and MCP cannot access the history.

```json
{
  "name": "Stage certificate reporter",
  "scopes": ["observations:write"],
  "expiresInDays": 7,
  "observationAssetId": "287bb166-1af3-42bd-a2ce-47fa84ab42f2"
}
```

The writer can only post observations for this asset. It cannot include other scopes or edit the inventory. Revoke it in Developers to disconnect the reporter. Give its replacement a new key for the same asset. Keep event IDs stable across retries and rotation.

## Record a result

Use the assigned writer with `POST /v1/observations`, or run `downbad observations record event.json` with a CLI built from source. This synthetic example uses historical timestamps. Replace them with the actual source time and evidence expiry in Unix milliseconds. Keep the referenced evidence in its own authorized store.

```json
{
  "version": 1,
  "assetId": "287bb166-1af3-42bd-a2ce-47fa84ab42f2",
  "eventId": "run-85-tls",
  "rule": "tls",
  "ruleVersion": "2.1",
  "observedAt": 1767225600000,
  "outcome": "fail",
  "evidenceRef": "e35e3e82-61b0-44a8-ae80-04c3f5e04744",
  "expiresAt": 1767229200000
}
```

- Use a distinct event ID for each observation of the asset. The rule must match an enabled, supported check name. Use the same identifier format as inventory checks for event ID, rule and rule version.
- Supply a canonical lowercase UUID for each reference. Results (`pass` or `fail`) require an evidence reference and expiry after observation, at most 30 days later. Delayed results can already be expired. Future observation times are rejected.
- For a collection gap, use `"outcome":"gap"` and `"gapReason":"disconnected"`, `"timeout"` or `"unavailable"`. Omit both evidence fields. A gap carries no result.
- The server assigns the internal ID and receipt time. Never send tokens, URLs, raw evidence, a workspace or source override, or receipt fields in an event. All fields outside the contract are rejected.

The first submission returns 201 with `id`, `receivedAt` and `replayed:false`. An identical retry returns 200 with the original ID and receipt time and `replayed:true`. Reusing an event ID with different content returns 409. The key must still be authorized on retry. The event history is append-only for the runtime role. Metadata and the opaque reference remain with the asset for replay and provenance. No evidence content is stored.

## Review the history

Use the reader with `GET /v1/observations?assetId=UUID` or `downbad observations list UUID --json`. The response includes the asset identity, the server's `asOf` time and up to 100 events by descending observation time. Ties favor a gap, then a failure, then a pass, then descending event ID. The latest check for coverage is selected independently of this page.

| History state | Effect on coverage when this is the latest observation |
| --- | --- |
| available | Follow the check's freshness window even for a failed result |
| expired | Mark the check stale even inside the freshness window |
| gap | Mark the check pending until there is a newer result |
| disconnected | Mark the check pending when the issuing key is revoked, missing or expired, or the issuer is suspended |

Only available results expose their evidence reference. An available reference alone does not prove freshness. Inventory shows timing and coverage without the evidence or outcome. A strictly newer manual check time takes precedence over older observations. Neither retries nor delayed observations refresh the source time. Never resolve a finding from a gap, expired evidence or missing data.
