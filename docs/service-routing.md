# Service routing and compatibility

[Technical migration](https://github.com/shady-labs/downbad-interface/issues/125) · [API](https://github.com/shady-labs/downbad-infra/issues/156) · [Probes](http-locations.md) · [CLI](https://github.com/shady-labs/downbad-infra/issues/159)

## What stays and what moves

| Owner | Contract and consumers | Decision |
| --- | --- | --- |
| Web | `https://pninefive.xyz` for browsers, REST, MCP and setup | Keep. Route the web project's production `OVERLINE_API_ORIGIN` to `https://api.pninefive.xyz` only after validating the alias. Keep the previous API hostname for rollback. |
| API and DNS operators | `cockblock-api.vercel.app` and `api.pninefive.xyz` | Both serve the same production API. Keep the original endpoint indefinitely for existing direct integrations. Neither hostname becomes a new browser origin or passkey RP. |
| Identity | Original pilot, `OVERLINE_APP_ORIGIN`, session cookies, saved passkeys and grants | Preserve the pilot and apex origin pair. Keep host-only cookies, strict origin checks and existing IDs. Do not broaden CORS for the API alias. |
| Worker | Single Supabase Cron job and restricted runtime | One active job every 30 seconds confirmed during the migration. The original pilot routes `/internal/tick` to the old API hostname. Keep that chain independent of the web upstream. |
| Provider operators | Signed `/hooks/deployments/{github,vercel}` | Keep existing direct API destinations. For a separate move, test signatures and duplicate delivery with [disposable bindings](provider-events.md) before changing one callback at a time. |
| Integrations | `/v1`, `/openapi.json`, `/heartbeat/*`, `/v1/agent/*`, `/mcp` | Keep methods, raw bodies, signed reports, URLs and origin-bound credentials. Preserve `X-Overline-Delivery`, `X-Downbad-Workspace`, `X-Downbad-Correlation` and `DOWNBAD_REPORT_RELAY_KEY`. No redirects or cross-host retries. |
| CLI | `downbad`, `downbad.yaml`, JSON output, `DOWNBAD_URL`, `DOWNBAD_TOKEN`, `DOWNBAD_WEBHOOK_*` | Keep command, file formats and explicit self-hosted overrides. No additional command or package name is reserved or installed. |
| CLI and MCP | OS config directory under `downbad/credentials` and `credentials.mcp` | Keep issuer and scopes separate. `downbad login` and `downbad login --mcp` explicitly reconnect. Each logout clears only its local file. Revoke remote grants in Developers. Installing the machine agent grants neither session. |
| Release maintainers | `/cli/install.sh`, `/cli/install.ps1`, `cli-v*`, `downbad-<os>-<arch>`, checksums and provenance | Keep apex and pilot paths. Require the existing GitHub-hosted `shady-labs/downbad-infra/.github/workflows/cli-release.yml` workflow on `refs/heads/master`. Keep historical releases available. |
| API maintainers | Vercel Git integration, production migration guard, Go imports, schema and secrets | Keep GitHub `shady-labs/downbad-infra` on `master` and Go module `github.com/shady-labs/cockblock-api`. The module name does not authorize a publisher. Keep `overline` schema, existing `OVERLINE_*`, `DOWNBAD_*` and `SUPABASE_*` configuration. |

## Cutover checks

1. Record the DNS owner, current TTL, team project ID, production revision, previous upstream and certificate renewal status privately. Confirm no conflicting DNS records, wildcard aliases or preview bindings. Keep the former routes until a separate retirement review. Never give a preview the production database, scheduler secret or signing keys.
2. From a checkout matching the served pin run `sh scripts/check-service-routes.sh`. Once bound, repeat with `--include-api`. These GETs compare both CLI installers byte for byte without executing them. Separately run `RELEASE_ORIGIN=https://api.pninefive.xyz go run ./cmd/smoke` for worker health, anonymous access and admin routing. A valid certificate or a redirect alone is insufficient.
3. Switch only the web upstream and redeploy. Check the public and direct health endpoints independently. On disposable fixtures test a signed-in workspace, wrong workspace, exact forwarded Origin, cookie scope, ordinary and unauthorized MCP access, signed agent reports and provider replay. The public web gateway must not expose scheduler or provider routes. On failure restore the prior upstream and redeploy web. Restore a callback independently at the provider.
4. Compare worker timestamps across several ticks. Count one scheduled job and one controlled failure transition with one incident and alert in the disposable database. Do not run an extra production tick. If a future scheduler move is needed, preserve the prior private job definition, change that job in place and restore it in place on failure. Never print its command or headers.

Read-only operations query for a private console. Check for one active schedule and increasing worker timestamps. The grouped output omits credentials.

```sql
SELECT active, schedule, count(*) AS jobs
FROM cron.job
WHERE jobname = 'overline-pilot-worker' OR command LIKE '%/internal/tick%'
GROUP BY active, schedule;

SELECT key, value FROM overline.runtime WHERE key IN ('worker', 'worker_completed');
```

## CLI rehearsal

The old v1.1.4 client could construct its first authenticated URL before resolving the saved pilot session. Upgrade to [v1.1.5](https://github.com/shady-labs/downbad-infra/releases/tag/cli-v1.1.5) or [use the explicit origin](cli.md) on v1.1.4. No stored files need conversion.

Sanitized local checks during the migration, 27 Dec 2026 UTC. All grant and transport fixtures used disposable data.

```text
TestFirstRequestUsesSavedIssuer   before fix  wrong pilot destination on call 1
TestFirstRequestUsesSavedIssuer   after fix   PASS  CLI and MCP, pilot and apex
TestOriginBoundUpgrade                       PASS  explicit conflicting override rejected
TestNoCredentialReplay                       PASS  HTTP 307 not followed
TestBrowserGrantAndStdio                     PASS  scoped login, 401, logout
sh scripts/test-cli.sh                       PASS  rejected publisher and checksum mismatch retained prior install
check-service-routes.sh --include-api       PASS  apex, pilot, previous and direct API, both v1.1.5 scripts
```

Run `bash scripts/test-postgres.sh` for hosted grant, expiry, revocation, workspace, receipt and worker fixtures. For a pin change, the opt-in `test/published-cli-*` PR matrix reads the previous promoted version from Git, verifies each release with the production installer and tests a clean install, upgrade, identical reinstall and rollback on disposable Windows, Linux and macOS runners. Check all three results before recording native verification. For rollback restore the verified `.previous` executable without touching credentials. Revert any served pin change independently. Do not retag existing artifacts.
