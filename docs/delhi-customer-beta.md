# New Delhi customer beta

[Delivery epic](https://github.com/shady-labs/downbad-infra/issues/204) · [Matched validation](https://github.com/shady-labs/downbad-infra/issues/164) · [Existing pilot](community-pilot.md)

The beta ships closed. New Delhi is an explicit diagnostic location. Managed
primary selection, alerts, billing and public uptime use the managed check.
The existing pairing can continue the first-party health check.

## Admission and consent

1. Complete the matched trial and verify stop, recovery, removal and resource
   use on the existing paired PC. Use equivalent timing at all three locations.
   Record missing windows and keep the volunteer's identity and logs private.
2. Verify the signed beta update for the host’s operating system. In God Mode, admit an eligible
   project and exact public DNS HTTPS URL ending in `/health`, `/healthz` or
   `/readyz` at the default port. The owner publishes the generated TXT record
   at `_pninefive-delhi.<target host>`. Its value is `pninefive-delhi=` followed
   by unpadded base64url SHA-256 of the UTF-8 project slug, a newline and the
   exact endpoint. The API checks this proof before admission. Reverify in
   seven days. A different destination needs new admission and host consent.
3. Under **Community probes** in God Mode, select an approved host and confirm
   the exact endpoint and rate limit. Send the unique offer link to their
   verified account email. The signed-in host can accept or decline on that
   offer page. Resend keeps the same pending offer and expires on the original
   schedule. Changing the offer scope requires a fresh decision.
   An existing pilot host can use the paired-device review command once to link
   a signed-in account with a verified email. Past consent and pairing remain
   usable through the original pilot controls.
4. After matched validation, independent review, host consent and the cohort
   decision, an operator can set `P95_COMMUNITY_CUSTOMER_BETA=1` on production
   only and redeploy. An admitted project owner opts in from Monitors and
   explicitly selects Delhi for the matching endpoint.

## Limits and stop

Delivery and consent are shown separately and audited. The worker checks the
pending offer, current target, device and verified account address before
sending. It reuses the delivery key for retries and clears the recipient after
provider acceptance, failure or cancellation. Customer dispatch stays behind
its separate release switch.

One enrolled monitor can receive up to two customer checks per hour. A job
replaces one opportunity within the existing global five-minute floor.
The worker verifies HTTPS, validates all DNS answers and dials a checked
public address. It uses a credential-free GET and stops reading at headers.
The destination is visible to the volunteer device and its network.

History shows that connection's timing, coverage and provisional certificate,
TLS, header presence and DNS comparison. The DNS comparison uses a prior
reading within the same target and consent revision. It does not approve a
baseline or modify a finding. Raw headers, bodies, addresses and DNS digests
are absent from the API response. Typed website evidence stays in the
dashboard session. Missing observations are gaps.

Readings expire after 48 hours. Minimal consent action records expire after
90 days. Target changes and withdrawal invalidate pending work. An issued
request can finish within its 45-second lease. Withdraw scope, remove admission
or remove the production switch to stop customer dispatch. Restore web then
API for rollback and retain the existing pairing and additive schema.
