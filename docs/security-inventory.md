# Security inventory and fresh coverage

Register a domain, service, host or identity that your team is authorized to track. No uptime monitor or agent is required. Registration makes no network requests to the asset and leaves [optional telemetry](optional-telemetry.md) off. The inventory combines manual check timestamps with [observations from asset-bound writers](security-observations.md). The newer source time wins, with an observation taking precedence on a tie. Expired evidence is stale and a gap or disconnected writer leaves the check pending. Coverage alone cannot establish health.

## Try one asset

Use a disposable workspace and a CLI built from this branch. A signed-in member can issue a scoped developer key through `POST /app/api/developers` with `{"name":"inventory","expiresInDays":1,"scopes":["assets:read","assets:write"]}`. Use `downbad login --key` to enter the key privately. Normal browser CLI login grants neither scope. Give readers only `assets:read`.

Save the following as `host.json`. Use simple labels, never secrets, raw observations or credentials.

```json
{
  "kind": "host",
  "name": "api.example.invalid",
  "owner": "platform",
  "environment": "stage",
  "source": "manual",
  "sourceId": "node-7",
  "checks": [
    {"name": "tls", "supported": true, "enabled": true, "freshForSeconds": 3600}
  ]
}
```

```sh
downbad assets record host.json
downbad assets list --json
```

The check is pending. The ratio is 0 because one check is eligible and none has a result. An empty `checks` array yields a null ratio. Both cases leave the last observation unknown.

## API contract

- `POST /v1/assets` requires `assets:write`. Supply a full snapshot as above. The response contains the stable asset `id`. The server binds the workspace. Environment, source and sourceId identify the record within it. These identifiers and check names are case sensitive, start with an ASCII letter or digit and allow letters, digits, dots, hyphens and underscores up to 64 characters. Name (253) and owner (80) also allow spaces and @. Kinds are `domain`, `service`, `host` and `identity`.
- Repeating a snapshot reuses its ID. An update replaces the owner and check list, including any omitted checks. Reusing an ID for another name or kind, or sending an older or missing observation after a known one, returns 409. Use separate IDs for different assets. Matching names never share evidence.
- Send optional `lastObservedAt` on the asset and `lastResultAt` on each check in Unix milliseconds. Both default to null. If omitted, the asset time takes the newest reported check time when available. Future timestamps, results after an explicit observation, repeated check names and unexpected fields return 400. Each check needs a freshness window of 1 to 2,592,000 seconds.
- `GET /v1/assets` requires `assets:read`. It returns `items` with per-check `state`, a common `asOf` timestamp and workspace-wide `coverage`. The first version bounds the complete response to 250 assets with up to 32 checks each. A new asset over the limit returns 409. Existing records can still be updated.
- Browser clients use the same methods on `/app/api/assets` with a member session and matching `X-Downbad-Workspace` header. Keep bearer credentials off this route. Legacy workspace keys, admin visits, public pages and MCP tools have no inventory access.

## Reading the result

Every check belongs to one group, evaluated in this order.

| State | Rule | Included in denominator |
| --- | --- | --- |
| unsupported | The capability does not apply to this asset | No |
| disabled | Supported but off | No |
| pending | Enabled with no result usable at the read time | Yes |
| stale | Result age has reached the freshness window | Yes |
| fresh | Result is within the window, even if the check failed | Yes |

`coverage.applicableEnabled` is the sum of fresh, stale and pending checks across all assets. `coverage.ratio` is fresh divided by that count. Display null as “No applicable enabled checks”. Show the gap counts alongside the ratio. Re-read to refresh the time calculation. Never infer that a finding was resolved from freshness.
