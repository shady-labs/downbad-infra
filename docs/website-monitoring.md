# Website monitoring from an authorized source

Use an existing certificate manager, registrar export or HTTP monitor to report what it observed. A site can still answer HTTP 200 while its certificate nears expiry. Each website check contributes to the [security inventory](security-inventory.md) and [findings](security-findings.md) independently of uptime, public status and incident automation.

This release uses **source-reported measurements**. Schedule the source in the owner's environment. Neither the API nor the local converter contacts a website, resolves a domain, accepts a target URL or schedules a second network probe. Use only measurements your organization is authorized to collect. Keep outbound policy, credentials and raw evidence at the source.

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
