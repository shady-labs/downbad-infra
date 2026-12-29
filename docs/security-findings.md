# Security findings

A failed [observation](security-observations.md) opens one finding for the workspace, asset and rule. The same rule on another asset creates a separate finding. A site can respond successfully while its certificate is about to expire. Uptime, incident state and uptime alerts stay independent. A member may [opt a webhook into security events](security-notifications.md) for a specific environment.

## Start with a certificate check

Register a disposable domain with a supported, enabled `certificate-expiry` check and use an asset-bound reporter to record a failure. The reporter supplies the result. This change does not start a certificate scanner. Use the CLI built from source to review and manage the finding.

```sh
downbad findings list --json
downbad findings inspect "$id"
downbad findings acknowledge "$id"
downbad findings assign "$id" --owner web
downbad findings except "$id" --reason "Renewal scheduled" --until 2027-01-15T12:00:00Z
downbad findings reopen "$id"
```

Use a future RFC 3339 timestamp for an exception. Keep sensitive data out of owner labels and reasons, which appear in history and may be saved by your shell.

## Read and manage

Use explicit `findings:read` and `findings:write` developer key scopes for GET and PATCH respectively. The writer receives a receipt with the finding ID, effective status and revision. Only a reader can retrieve details. The browser equivalents use `/app/api/findings` with a signed-in workspace member, matching `X-Downbad-Workspace` and no bearer. Default CLI grants, observation writers, admin visits, MCP and legacy workspace keys have no findings access.

| Method and path | Result |
| --- | --- |
| `GET /v1/findings` | Up to 100 items ordered by most recent failure, then ID. Pass the returned `next` as `?after=ID` or `downbad findings list --after ID` for another page. |
| `GET /v1/findings/{id}` | One finding and up to 100 recent history entries with actor, time and relevant evidence or decision. |
| `PATCH /v1/findings/{id}` | Apply one of the actions below. |

| Request body | Effect |
| --- | --- |
| `{"action":"acknowledge"}` | Record that someone has seen an open finding. |
| `{"action":"assign","owner":"web"}` | Change the owner label without granting access or changing status. |
| `{"action":"except","reason":"Renewal scheduled","expiresAt":1800014400000}` | Accept an unresolved issue temporarily. Supply a nonblank reason up to 300 characters and a future Unix millisecond deadline. |
| `{"action":"reopen"}` | Cancel an exception or acknowledgement, or reopen a resolved finding for fresh verification. |

At the exception deadline the effective status is open immediately. No worker tick is needed. The reason, deadline and earlier decisions remain in history. Repeating an unchanged decision adds no duplicate history. There is no manual resolve action.

## Evidence and resolution

- Findings start with the inventory owner. The initial policy assigns high severity and certificate guidance to `tls`, `tls-expiry`, `certificate-expiry` and `certificate_expiry`. Other rules start at medium severity with general remediation guidance.
- First and last seen use failure source times. Repeated failures update the range without discarding the owner, acknowledgement or active exception. Source, environment, rule version, failure ID and evidence state come from the inventory and observation ledger. Expired or disconnected evidence references are withheld.
- Resolution requires a strictly newer passing result from the enabled check with both a fresh source timestamp and unexpired evidence. A newer observation or a collection gap at the same timestamp blocks it. A manual reopening also requires a pass observed after that decision. Missing data alone cannot resolve a finding.
- A failure at or after the verified time reopens the same ID. Older failures can extend the historical range. A gap arriving with the exact verification timestamp invalidates that verification. Replayed events never create a second transition.
- Migration 032 groups prior failed observations into open findings and requires new verification. It makes no assumptions about the check configuration when older passes arrived. The original observation ledger remains intact. The database updates the finding in the same transaction as the observation, including during an API rollback.

The resolution proof is identified by `verificationId` and `verifiedAt`. The history records opening, operator decisions, exception expiry, verified resolution and recurrence. A later expiry of the evidence reference does not erase a verified historical transition.
