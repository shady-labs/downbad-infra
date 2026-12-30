# Domain expiry for HTTP monitors

The worker can check registration expiry separately from an uptime request. A valid HTTPS certificate does not prove that a domain was renewed. The registry's expiration event is a warning signal. The owner should verify the registrar's actual renewal date and billing status. The [website rule](website-monitoring.md#website-checks) warns at 30 days remaining.

## Pilot coverage

Use [Verisign's published RDAP domain lookup](https://www1.verisign.com/news-insights/registration-data-access-protocol/help/) for `.com` and `.net` only. For `shop.example.com` the worker requests `example.com`. It skips IP literals, private hosting suffixes and unsupported registries. The worker records no success for missing dates, redirection, incomplete data, wrong domain, unavailable registry or expired cache. Registration gaps must never resolve findings.

The provider receives the public registrable domain and the worker's source address. Never send a monitor path, subdomain, cookies or account data. The request uses one fixed HTTPS origin, the existing public-address policy, no redirects or referrals, a 1.5-second deadline and a 128 KiB response limit. No API key or paid provider is required.

## Cost and safeguards

- Reserve one attempt per domain per rolling 24 hours across workspaces, including failures. Limit all registry traffic to one attempt every 15 minutes. Honor `Retry-After`, with a minimum one-hour cooldown after a transport failure, HTTP 429 or a server error.
- The ceiling is 96 attempts per day, at most 12 MiB of accepted response bodies and 144 seconds of network waiting across all attempts. Domains over budget must wait for a later scheduled check. Check the [registry terms](https://www1.verisign.com/legal-center/rdap-terms/) before enabling this pilot or expanding it. High-volume automated querying is restricted. These internal limits are not a provider quota or permission to increase volume.
- Each eligible cache lookup uses one database statement. A cache hit writes no rows and preserves the original observation time. A new attempt reserves the provider and domain in one transaction, then records the result in another. The shared cache stores a domain digest, time and expiry or gap. It contains no raw record, registration contacts, workspace or monitor references. A digest can still be matched against a known domain. Completed fetches prune entries older than seven days.
- Keep the existing [external reporter](website-monitoring.md) for registrar exports and domains without pilot support.

## Rehearsal

Use `go test -race ./internal/worker -run '^TestRegistration$'` and `bash scripts/test-postgres.sh ./internal/worker TestRegistrationCache`. Both use synthetic responses. The second checks concurrent claims, success reuse, failed renewal lookups and provider backoff on disposable TLS PostgreSQL.
