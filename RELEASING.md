# Releasing pninefive API

## Production filter

GitHub CI runs on every PR. Pushes to master compare the complete before and after trees with `bash .github/deployment.sh BASE HEAD`. Only top-level Markdown, Markdown under docs, files under tests and Go _test.go files qualify for skipping. Renames check both paths. Missing history, configuration, scripts, unknown paths, mixed changes and migrations request a build. Recheck exclusions if build inputs change.

Direct Git production deployments are disabled to prevent duplicates. A separate job without checkout posts once to the project's master-only Vercel hook using the repository secret `VERCEL_MASTER_HOOK`. Keep the URL private. Rotate by creating a new master hook, replacing that single repo secret, verifying the next runtime deployment and deleting the old hook. To roll back, remove the Production workflow and restore the master flag and branch test together in one PR. Never run both triggers. Confirm the deployed revision before any manual recovery.

## Branches

Use a short-lived branch such as `fix/login` for routine work. For a hosted Vercel preview, start from `master` with `git switch -c preview/login` and push that branch. Use a single name after `preview/`. Each push to that branch requests a new build and shares the team deployment quota.

Keep related changes together. Before any manual retry, run `bash scripts/check-production.sh` on current master with authenticated Vercel CLI and jq. This only reads production metadata. Stop if already live, busy, unchanged or uncertain. Coordinate one release owner and check GitHub CI and Vercel immediately before retrying. Never retry blindly after a timeout or quota rejection. A deliberate environment-only redeploy needs a separate decision.

For a routine PR, wait for GitHub checks. For an opted-in preview, also verify the Vercel build matches the PR head. After merging, check the Production workflow decision first. A skip leaves the previous release live. A hook acknowledgment only confirms queuing. Check Vercel for completion and compare the deployed commit with master. If the team reaches its deployment limit, check capacity and the latest commit before retrying production.

The Production workflow requests a build of the latest `master` for runtime changes in `team-shady/cockblock-api`. Only `preview/*` branches request preview URLs. GitHub CI runs on every PR. Run the [local checks](CONTRIBUTING.md) before merging. Vercel builds do not run the full test suite. The [Go build](docs/go-migration.md) checks migrations and runs the compiled service in read-only preflight mode before publishing the API. The scheduler stays in place. Configure a separate preview database and app origin before testing authenticated requests.

Follow the [release safeguards](docs/release-safeguards.md) for every candidate.

## Supabase migrations on master

The pilot role and production secrets are configured. Run the one-time setup only for a new environment.

Add the next file under `supabase/migrations/`, starting with `011_short_description.sql`. Keep numbers contiguous and applied files immutable. Leave transaction control to the runner. Use backward-compatible SQL so the previous API can run during deployment. Grant only the runtime privileges needed for new objects. Run `go test -race ./...` before pushing. Preview builds validate file names and the frozen baseline without connecting to production.

On every production Git build, `cmd/build` checks repository, branch and deployment context. It uses the TLS session pooler on port 5432, acquires a transaction lock, checks the schema and verifies the hashes in `overline_release.applied`. Files 001–008 are already installed. Only pending SQL runs. A failure stops the build. A subsequent Vercel failure or application rollback cannot undo a committed migration. Fix forward with another file. Never run a second migration pipeline alongside this one.

For a new environment review `supabase/setup-migrator.sql` after installing 001–008. The bootstrap changes ownership of application tables and the admin function. Assign the role a generated login securely. Configure production-only SUPABASE_PROJECT_REF, SUPABASE_MIGRATION_URL (overline_migrator.<ref> session pooler), and OVERLINE_DATABASE_CA on the API project. Vercel project secrets are also available to server functions. Keep deploy access restricted. Application queries continue using OVERLINE_DATABASE_URL and the restricted runtime role.

## Live pilot routing

Use [pninefive.xyz](https://pninefive.xyz) for the website, dashboard, guides, /mcp and /v1. Keep the original Vercel router for earlier clients, passkeys and the scheduler. Send provider callbacks directly to the API. The existing internal tick reaches the API through the original router. See the [service cutover and rollback checks](docs/service-routing.md). Do not change the original RP ID or give previews production origins. After deploying, check the original RP’s `/.well-known/webauthn` for the single pninefive origin and test both passkey paths before retiring any compatibility routes.

The existing Supabase database and the single 30-second Cron job are unchanged. Cron still posts to the pilot's /internal/tick. Keep the original pilot origin for passkeys. The restricted database connection, CA and worker token are configured on the production API. Never put them in previews. After a release check /health for both services online, /app, /demo, /status/pilot and /install.sh. Verify the worker heartbeat advances.

For a service regression restore its previous working team deployment. For a routing failure promote the last compatible combined deployment from the personal project's history after checking schema compatibility. Keep one scheduler. The router source is in [the web repository](https://github.com/shady-labs/downbad-interface/blob/master/deploy/pilot/config.json). To rebuild it, copy only that file to .vercel/output/config.json in an empty directory linked to the personal pilot, set .vercel/output/builds.json to `{"target":"production"}`, stage with `vercel deploy --prebuilt --prod --skip-domain`, test the candidate, then promote it. No router deployment is needed for normal releases.
