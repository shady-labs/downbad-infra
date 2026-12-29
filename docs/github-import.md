# GitHub monitoring pilot

[Issue #122](https://github.com/shady-labs/downbad-interface/issues/122) covers one service at a time. The pilot starts disabled. Installing the app grants repository access. Each pninefive member still authorizes their own GitHub account and approves a plan in one workspace. No agent, MCP connection, paid AI, automatic merge or hosting change is involved.

## Prepare a private pilot

1. Choose a disposable pninefive workspace without live alert destinations and a disposable repository you control. Use a GitHub account or organization that owns that repository. A private app can only be installed on its owner's account. Keep other organizations and customer repositories out of the trial.
2. Deploy the compatible API with migration `033_github_import.sql` and verify the worker heartbeat. Deploy the dashboard. Keep the flag off until the callback, webhook and secrets are ready.
3. Follow [GitHub's app registration guide](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/registering-a-github-app). Under the owner's **Settings → Developer settings → GitHub Apps → New GitHub App**, choose a unique pilot name, homepage `https://pninefive.xyz`, and **Only on this account**. Record the actual app slug, numeric App ID and Client ID separately.
4. Set **Callback URL** to exactly `https://pninefive.xyz/app`. Leave user authorization token expiration enabled. Leave **Request user authorization during installation** and **Device Flow** off and the setup URL empty. Start OAuth from the dashboard so PKCE and the ten-minute state are bound to the initiating browser session, user and workspace.
5. Configure repository permissions below. Leave organization and account permissions unset. Enable the webhook with TLS verification and a dedicated secret. Set `https://api.pninefive.xyz/github/events` as the webhook URL. Subscribe to **Pull request**, **Deployment** and **Deployment status** when available. GitHub sends installation and installation repository events automatically. Keep [deployment history bindings](provider-events.md) separate.
6. Generate a client secret and RSA private key in the app settings. Store them in the operator's secrets manager. Under **Install App**, choose the owner and **Only select repositories**, then select just the disposable repository. Confirm the actual permission grant. GitHub may require an owner to approve changes.

| Repository permission | Pilot use |
| --- | --- |
| Metadata · read | GitHub's required minimum. List the intersection of user and installation access. |
| Contents · read | Inspect a bounded tree at one revision and selected regular blobs. |
| Deployments · read | Read production evidence for the exact merged commit. Required for proposed changes, even when no production status is available. |
| Contents · write and Pull requests · write | Optional for discovery. Both are necessary for generated PRs, together with the member's own push rights. |

For a read-only trial, keep Contents at read and omit Pull requests. Upgrade and accept both write permissions only for a controlled PR trial. The installation grants GitHub-level write capability even while the dashboard is idle. The API limits each [installation token](https://docs.github.com/en/apps/creating-github-apps/authenticating-with-a-github-app/generating-an-installation-access-token-for-a-github-app) request to one repository ID and the operation's permissions. Protect the app key accordingly. No Actions or Workflows permission is needed.

## Configure the API

In [Vercel project settings](https://vercel.com/team-shady/cockblock-api/settings/environment-variables) select **Production** only. Use secret storage for all rows marked secret. Keep all values out of the frontend, preview builds, CI fixtures, pull requests and logs.

| Variable | Value |
| --- | --- |
| `PNINEFIVE_GITHUB_APP_ID` | Numeric App ID |
| `PNINEFIVE_GITHUB_APP_SLUG` | Lowercase slug after `github.com/apps/` |
| `PNINEFIVE_GITHUB_CLIENT_ID` | GitHub App Client ID |
| `PNINEFIVE_GITHUB_CLIENT_SECRET` | Secret · OAuth client secret |
| `PNINEFIVE_GITHUB_PRIVATE_KEY` | Secret · full RSA PEM, 2048 bits or larger, with real newlines or literal `\n` |
| `PNINEFIVE_GITHUB_WEBHOOK_SECRET` | Secret · dedicated random value shared only with this app's webhook, at least 32 characters |
| `PNINEFIVE_GITHUB_TOKEN_KEY` | Secret · a separate random 32-byte key in standard base64 with padding, used for stored OAuth credentials and challenges |
| `PNINEFIVE_GITHUB_WORKSPACES` | Exact internal workspace slug. For multiple approved pilots, separate slugs by commas without spaces. |
| `PNINEFIVE_GITHUB_IMPORT` | Set to `1` last. Missing or invalid configuration disables imports. |

Generate the last two secrets independently in a secure operator environment, for example with `openssl rand -hex 32` for the webhook and `openssl rand -base64 32` for the token key. Retain a protected backup of the encryption key. Changing it without a migration makes stored authorizations unreadable.

[Redeploy the API](https://vercel.com/docs/environment-variables) after changing production values. Check a signed-in allowlisted workspace and a non-allowlisted workspace. Direct API tokens, assistants and admin visits cannot authorize imports. Verify a signed webhook delivery in GitHub's **Recent Deliveries** without copying its payload. A failed delivery is never permission to change a monitor.

## Exercise the disposable fixture

- **Dry run.** Run `go test -race ./internal/githubimport ./internal/features` and the [disposable TLS database suite](go-migration.md). Keep provider credentials unset. Synthetic HTTP tests cover token rotation, permissions, pagination, changed revisions, lost responses, duplicate PR attempts and deployment filtering.
- **Prepare the live test.** Use a private Next.js App Router project with a Next dependency in `package.json`, `app/page.tsx`, no custom routing or middleware, no health endpoint and a controlled public HTTPS production deployment. Use a second service with an existing GET health route to exercise reuse. Keep deployment and CI credentials out of the fixture.
- **Connect.** In the pilot workspace choose **Add monitoring → Import from GitHub**. Authorize, select the account and repository, and choose one service. Repeat with a second member without GitHub access. Confirm the private project is absent for that member. Check cancellation, missing access and a workspace switch before authorizing again.
- **Review.** Confirm the target hostname, path, region, interval, existing coverage and alert impact. Reject the first plan and check that no branch or monitor appeared. Try a stale revision. Plans expire after 15 minutes. Existing compatible endpoints and manual URLs skip the PR.
- **Approve one PR.** Review exactly the proposed `api/health/route.js` and colocated test under the selected App Router directory. The dedicated `pninefive/health-…` branch must have the reviewed commit as its sole parent. Check the PR instructions and run the test in the fixture's isolated CI. Retry from the dashboard and verify there is still only one PR. Confirm a preview cannot activate a monitor.
- **Merge and deploy the fixture through its normal process.** Check that the merged SHA is the current default branch head. For a normal GitHub production deployment, require the same SHA and an environment URL matching the approved origin. For Vercel, use the build match below. If evidence is missing, explicitly verify the reviewed live target from the dashboard. A conflicting production origin or changed permission requires fresh review. After a failed deployment, redeploy the same revision and explicitly retry. The one-off route check expects HTTPS, no redirect, HTTP 200 and only `{"ok":true}` in at most 256 bytes. This check is separate from the scheduled monitor.

## Vercel production detection

1. Connect the repository to Vercel and check that its production branch matches the default branch. Enable GitHub deployments for that project in the Git integration. The [project API](https://vercel.com/docs/rest-api/projects/update-an-existing-project) calls this `gitProviderOptions.createDeployments` with value `enabled`. A commit status or preview comment alone is insufficient. Leave unrelated settings intact.
2. Enable [system environment variables](https://vercel.com/docs/environment-variables/system-environment-variables) before deployment. Use the stable production URL in setup. No Vercel credentials, extra GitHub permissions or Actions workflow are needed.
3. Review and merge the generated Next.js PR. The signed webhook wakes the worker. It rereads permissions, the reviewed files, default branch head and newest production deployment for the merge SHA. Vercel reports `Production` even when `production_environment` is false. That exception requires the pinned Vercel bot on both the deployment and latest status. The original environment must be Production and the successful status must identify an HTTPS build hostname under `vercel.app`.
4. On production only, the route returns `X-Pninefive-Build`, a SHA-256 fingerprint of `pninefive:<VERCEL_URL>:<VERCEL_GIT_COMMIT_SHA>`. The API computes the expected value from GitHub evidence and checks the response at the approved URL. This is a release correlation check. It does not authenticate a service. Never follow a build URL, store the fingerprint as a credential or use a preview as a target.

Allow two minutes from the observed merge for late deployment records. Missing evidence can then offer explicit verification. A failed deployment needs a successful redeploy and retry. For a known native release, a stale or missing fingerprint keeps new templates waiting. Check the production alias, system variables, response headers and latest deployment for this SHA. Multiple projects on one revision can be ambiguous. Never choose an older success. Previously approved templates keep their original two files and can require manual verification. Existing monitors continue unchanged.
- **Check the result.** Confirm one workspace-private monitor, its first scheduled result, timestamp, location and HTTP status or failure. A failed reading still counts as a result. Repeat the import and confirm the same monitor and history remain. Test a closed PR and removed access on separate disposable attempts. Confirm only authorized users can resume. Record the fixture result before widening access.

## Measure and stop

Use a read-only operator connection to aggregate `overline.github_audit` by action and outcome for the pilot workspace. Example with the workspace bound as parameter 1 follows.

```sql
SELECT action, outcome, count(*) AS events, sum(requests) AS provider_requests,
       round(avg(elapsed_ms)) AS mean_action_ms, count(first_ms) AS first_results,
       round(avg(first_ms)) AS mean_first_result_ms
FROM overline.github_audit
WHERE workspace = $1
  AND created >= extract(epoch FROM now() - interval '24 hours') * 1000
GROUP BY action, outcome
ORDER BY action, outcome;
```

Count calls across retries and background refreshes. Events can include repeated reads of the same job. Use distinct job IDs for lifecycle counts. Track empty picker outcomes followed by successful refreshes, duplicates, failures and time to first result. Never export rows containing personal identifiers, repository names, URLs, source, credential data or diffs. Compare calls with [GitHub rate limits](https://docs.github.com/en/rest/using-the-rest-api/rate-limits-for-the-rest-api) and Vercel runtime usage before expanding. User and installation tokens consume different budgets. Provider request count alone cannot predict billing.

The picker reads up to 100 pages of 100 results. Recursive trees are limited to 10,000 entries and 4 MiB per response. Discovery limits text reads to 24 files of up to 64 KiB. Use manual URL setup for oversized or unsupported projects. On rate limiting, pause retries and check quotas before resuming.

**Disconnect** removes the user's workspace connection and associated import jobs. It leaves audit events, previously created branches, PRs, monitors and history in place. Let an in-flight action finish, then confirm the result. To revoke the underlying GitHub authorization, use **Settings → Applications → Authorized GitHub Apps** on GitHub. To revoke installation access, the owner can deselect repositories, suspend or uninstall the app. These changes may affect other members. Cancel pending jobs before reinstalling.

**Rollback** by setting `PNINEFIVE_GITHUB_IMPORT=0` and redeploying the API. For urgent containment suspend the app on GitHub as well. Disabling the flag pauses pending automation. Only status and disconnect remain available while disabled. Disconnect pending work before re-enabling it if it should not resume. Keep the additive schema in place on application rollback. Close fixture PRs, revert merged changes and pause or remove test monitors separately. Verify unrelated monitors and the worker heartbeat after cleanup.
