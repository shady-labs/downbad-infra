# Go service and cutover checks

The PostgreSQL HTTP service and worker share a bounded pgx pool and the existing schema. The single API entry point in `main.go` calls `internal/service.Main`. The browser origin, workspace keys, agent token hashes, public page URLs, Cron URL and owner function stay in place.

## Request boundaries

- `internal/service` resolves workspace keys, dispatches browser requests, protects scheduled endpoints and serves the bundled installer.
- `internal/identity` handles passkeys, sessions, membership, workspace changes and audited admin access. Preserve the browser RP ID, challenge consumption, user verification, counters and visit expiry. Use go-webauthn v0.18.2 with Go 1.27.5 for all ceremonies, including stored ML-DSA-44 assertions. Continue requiring browser origins, user presence and verification. Keep the signature policy at its strict default.
- `internal/features` owns monitor, status, incident and webhook routes for the authorized workspace. `internal/monitorapi` and `internal/postgres` implement monitor reads. `internal/publicapi` serves readiness, public pages and heartbeat ingestion.
- `internal/agents` enforces the enrollment deadline, quotas and reporting cadence. Keep all operating systems compatible and exclude private targets from storage.
- `internal/worker` claims bounded work. Check completion requires a valid lease and commits state, incidents and queued notifications together. `internal/outbox` preserves delivery IDs across retries. `internal/network` validates the destination and resolved addresses and pins the connection. Redirects are never followed.

## Verification

From the API root use Go 1.27.5, Docker, OpenSSL 3 and jq. For a focused run, supply a package and an exact test path. A parent test can still run shared setup. A selected child must pass, even when its parent passes.

~~~sh
bash scripts/test-postgres.sh ./internal/service TestDeveloperLifecycle/local/findings
bash scripts/test-postgres.sh ./internal/worker TestScheduledCycle
~~~

For full verification, use a temporary build directory. Run the PowerShell installer on Windows in CI.

~~~sh
(
  set -e
  out=$(mktemp -d)
  trap 'rm -rf "$out"' EXIT
  bash .github/test-deployment.sh
  go mod verify
  go vet ./...
  bash scripts/test-postgres.sh
  VERCEL_ENV=preview VERCEL_OUTPUT_FILE="$out/server" go run -buildvcs=false ./cmd/build
  sh scripts/build-cli.sh "$out/cli"
  sh scripts/test-cli.sh
)
~~~

Use `PREVIOUS_API_REF=<reviewed-local-commit> bash scripts/test-postgres.sh` for a rollback rehearsal. Choose a trusted revision since its code will run locally. The runner creates a loopback TLS cluster, applies the shared baseline and grants, verifies the ledger, runs the serial race suite and isolates the three scheduler tests. It checks the old binary against the migrated schema when requested. The optional TestRadarHTTPBaseline requires RADAR_HTTP_SAMPLE=1. Any other skipped test fails the disposable run.

`go test -race -count=1 -p 1 ./...` alone skips integration tests without database settings. The [native PostgreSQL option](../README.md#disposable-localhost-setup-without-docker) uses the same role bootstrap for interactive debugging. Leave hosted secrets and production endpoints out of both paths.

Run `go test ./internal/identity -run TestStoredMLDSA44Assertion` for the standalone legacy credential fixture. It checks the saved COSE format, origin, relying party, challenge, user verification, presence and signature handling. Also rehearse sign-in, backup registration, cancellation and sign-in using the backup in a disposable browser workspace.

The suite checks 39 normalized feature responses and status codes, passkey registration and login with a synthetic ES256 credential, admin access, key rotation, agent claims, reporting and revocation, public visibility, worker leases and migration rollback. Webhook tests use synthetic transports. For deployment verification see [the operator guide](../DEPLOY.md).

## Deployment and rollback

The Vercel Go build compiles the Linux server and embeds the signed install.sh from the [agent release](https://github.com/shady-labs/downbad-agent/releases/tag/v1.6.1). Verify the release signature and each SHA-256 entry. Compare the script with the tagged module output before replacing the three files in internal/service/agentrelease and updating the expected tag and digest test. The agent release owns its Docker build toolchain. Run `go mod verify` and compare the served /install.sh with the reviewed release. Exercise claim and report tests against the local fixture before deployment. `go run -buildvcs=false ./cmd/build` runs the existing guarded migration hook after compilation. Production runs the compiled server with `--check-runtime` to verify the configured origin, verified TLS and role privileges without starting a worker or modifying data. Any failure blocks promotion. A preview without an isolated database serves discovery and the installer and returns 503 for database routes. Never copy production credentials into a preview.

Keep a single Supabase Cron posting to the same protected endpoint every 30 seconds. Do not set `OVERLINE_LOCAL_WORKER` on Vercel. Verify the preview build and installer, then check the production Git SHA, migration log, runtime preflight, signed-out session, admin redirect, public status feed and health over at least 90 seconds. For a regression restore the previous ready API deployment using Vercel rollback. Preserve the existing database, pilot router and scheduler. See [release instructions](../RELEASING.md).
