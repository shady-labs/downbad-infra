# Website monitoring

Use an existing certificate manager, registrar export or HTTP monitor to report what it observed. A site can still answer HTTP 200 while its certificate nears expiry. Each website check contributes to the [security inventory](security-inventory.md) and [findings](security-findings.md) independently of uptime, public status and incident automation.

## Scheduled monitors

A public HTTP or HTTPS monitor joins automatically on a normal scheduled claim. It needs no additional agent, key or manual asset. The worker commits uptime first. It uses the original validated response and DNS lookup, without following more redirects or waiting for a body. Only the existing first-party radar exceptions read a bounded prefix. TCP, heartbeats, private checks, demo and community probes are excluded.

- **Evidence** · The worker records negotiated TLS, verified leaf expiry and three header-presence flags. Header presence says nothing about whether a policy is effective. Plain HTTP has no certificate coverage. An older regional probe, missing response or incorrect location gives a gap. A gap cannot resolve a finding.
- **DNS** · The worker compares a keyed digest of the sorted, deduplicated address set against an explicitly [approved baseline](security-baselines.md). No raw answers are stored. Before approval, the first set is only a reference candidate. Two matching changed samples in succession trigger a warning. A region change starts a new asset. Check CDN rotation before approving any change.
- **Registration** · Only the public registrable .com or .net domain goes to [Verisign RDAP](domain-expiry.md). No monitor path, workspace or subdomain is sent. IPs, private suffixes and unsupported registries show unsupported coverage. Waiting for budget can leave a check pending or stale. An unavailable result is a gap. The worker preserves the actual lookup time.
- **Content** · The worker does not compare bodies. Use the opt-in external converter below with locally authorized data and exclusions.

Use the [inventory](security-inventory.md) with `assets:read`. Match `environment=monitored` and `source=uptime:<region>`. The asset ID identifies the target revision and `sourceId` is `<monitor ID>:<asset ID>`. Read `GET /v1/observations?assetId=UUID` with `observations:read` and `GET /v1/findings` with `findings:read`. Source time determines age. Unchanged facts refresh at most twice hourly with a freshness window of at least one hour. Registration uses 26 hours. No subscription is created. Only an explicitly eligible [security route](security-notifications.md) can receive deliveries.

A signed-in project member can send `POST /app/api/monitor-security` with the selected session, matching browser origin and `X-Downbad-Workspace` header. Send `{"monitorId":"<UUID>","enabled":false}` or use `true` to resume. This is a browser API contract for the dashboard team. Developer keys and admin entry cannot toggle it. Pausing or opting out hides the asset from active inventory, cancels pending deliveries and retains approvals. Retargeting or deleting retires the asset. [History and retention](security-observations.md) still apply.

## Operator rollout and rollback

1. Build the two [regional packages](http-locations.md) from the reviewed revision. Older clients ignore the optional field. Ship migrations 044–046 with the API. The normal scheduler batches up to 12 claims per workspace, 24 overall. Each target starts in one of fifteen one-minute buckets from `overline.runtime.website_security_start` (UTC milliseconds). No parallel backfill.
2. Confirm the deployed revision, schema preflight, worker completion past 90 seconds and normal check cadence. Compare counts by region with the pre-release snapshot. Check for duplicate events and delivery openings without copying private evidence.
3. Set the `website_security_start` row in `overline.runtime` to `-1` to suspend new collection and managed sends. In-flight requests may finish. Review pending deliveries before setting a new start time because queued items can resume. Roll back binaries if needed and retain the additive schema.

**Local cost sample** · `TestWebsiteCost` used 12 identical synthetic HTTPS results per mode on loopback TLS PostgreSQL with race detection. Mean check recording was 3.43 ms off and 8.61 ms on, excluding network and registration. Both stored 12 uptime samples. Enabling added one asset and four observation/detail pairs, all on the first sample. This is a local measurement. Changes and findings add writes. [Registry bounds](domain-expiry.md) apply separately. Passive capture issued no extra website requests.

## External reporters

Schedule custom sources in the owner's environment. Keep outbound policy, credentials and raw evidence at the source. Use the following instructions for a separate asset, never a worker-managed one.

## Start with certificate expiry

1. Register a domain or service using the [asset API](security-inventory.md). Include an enabled check with the exact rule name, for example `{"name":"certificate-expiry","supported":true,"enabled":true,"freshForSeconds":86400}`. Keep the UUID. Choose a freshness window longer than the expected reporting interval.
2. Issue an asset-bound `observations:write` key and a separate `observations:read` key as in [source setup](security-observations.md). Store them privately. Use the writer only for this asset and the reader only where workspace-wide history is appropriate.
3. Submit one JSON object with `POST /v1/observations/website`, `Content-Type: application/json` and the writer as a bearer token. This synthetic example uses Unix milliseconds. Substitute your own IDs and timestamps.

```json
{
  "assetId": "287bb166-1af3-42bd-a2ce-47fa84ab42f2",
  "eventId": "run-85-cert",
  "rule": "certificate-expiry",
  "observedAt": 1767225600000,
  "expiresAt": 1767312000000,
  "evidenceRef": "e35e3e82-61b0-44a8-ae80-04c3f5e04744",
  "facts": {"validUntil": 1768089600000}
}
```

The certificate above had ten days left when collected. That is a failure even if delivered later. The separate `expiresAt` describes the lifetime of the evidence, from just after collection through at most 30 days. A daily poll should produce a new measurement each day. If a check cannot run, replace all three of `facts`, `evidenceRef` and `expiresAt` with `"gapReason":"unavailable"`, `"timeout"` or `"disconnected"`. A gap never confirms recovery.

Use a unique event ID per asset and rule invocation. Retain the whole submission for retry. A new observation returns 201 with `id`, `receivedAt`, `outcome` and `replayed:false`. An equivalent normalized retry returns 200 with the same receipt and `replayed:true`. A conflicting measurement for the same event ID returns 409. Use a new event after a certificate rotation or a reference change.

## Website checks

The server assigns rule version `website-v1`. No caller-supplied result is required. Enabled inventory checks determine eligibility.

| Rule | Required fields inside `facts` | How to interpret the result |
| --- | --- | --- |
| `certificate-expiry` | `validUntil` in Unix ms | Fails at 30 days remaining or less. Only the supplied leaf expiry is evaluated. |
| `domain-expiry` | `validUntil` in Unix ms | Same threshold for the registrar's expiry. Missing registration data is a gap. |
| `https-settings` | `tls` as `"none"`, `"1.0"`, `"1.1"`, `"1.2"` or `"1.3"` | Evaluates the observed connection only. TLS 1.2 or 1.3 passes. Use `none` only for known plaintext. |
| `response-headers` | Booleans `hsts`, `csp`, `noSniff` | Checks presence of Strict-Transport-Security, Content-Security-Policy and X-Content-Type-Options. All three must be present. No validation of their values. |
| `dns-change` | `expected`, `observed` | Compare opaque keyed fingerprints of the approved and observed address sets. DNS rotation can be intentional. |
| `content-change` | `expected`, `observed`, `optIn:true`, `excludedSections` from 0 to 8 | Compare the authorized page with a locally approved copy after excluding selected dynamic sections. |

## Local conversion

Run `go run ./cmd/website-facts < measurement.json` from the API source tree. Supply one local JSON object with the same metadata as above, replacing `facts` with the appropriate local input fields below. Submit only the converted JSON to the API. A conversion error exits nonzero and prints a generic message. Investigate the input and report a gap if no valid measurement is available. Keep the input files, output, comparison key and evidence out of logs and Git.

- Supply `certificatePEM` with the leaf certificate first, or `registrationExpiresAt` with an RFC 3339 registrar timestamp. Do not supply private keys. Parsing an expiry provides no assurance of domain ownership, chain validity or identity.
- Supply `tls` for the negotiated version or `headerNames` as a list of up to 128 names from a single response. An empty list means the source actually observed no headers.
- For comparisons, configure a locally stored random 32-byte key as 64 hex characters through `PNINEFIVE_COMPARISON_KEY`. The converter uses HMAC-SHA256 scoped to the asset ID, rule and exclusion policy. Use the same key and policy for the approved sample and subsequent observations. Changing either can require fresh approval. The API receives two lowercase hex digests and retains the observed digest for baseline comparison, the comparison outcome and the exclusion count where applicable. History never returns the digest.
- Supply `expectedDNS` and `observedDNS` as nonempty arrays of up to 64 IPv4 or IPv6 addresses each. The converter removes duplicate answers and ignores answer order. It does not compare other DNS records.
- For content, explicitly enable `content-change` in inventory and supply `optIn:true`, `expectedContent` and `observedContent` locally. An optional `exclude` array can contain up to eight pairs of literal delimiters, for example `[{"start":"<time>","end":"</time>"}]`. Each boundary must appear once in the specified order in both documents. Missing or overlapping sections and empty static content stop conversion. Each UTF-8 document is limited to 256 KiB. The entire local JSON input is limited to 1 MiB.

## Read and stop

With the reader, use `GET /v1/observations/website?assetId=UUID` to see the latest 100 website measurements, the server clock, source identity and evaluation limits. The source timestamp and evidence expiry remain distinct. Expired, disconnected and missing evidence has no visible facts. Check the inventory freshness window separately. A newer fresh passing measurement can resolve the corresponding finding.

To stop, disable the relevant inventory checks, revoke the writer in Developers and stop the local source. Revocation hides the stored evidence details from history. Metadata follows the asset's observation retention policy. The runtime cannot edit or delete individual records. Migration 034 is additive. Rolling back to the earlier API leaves history intact and removes the website endpoints.
