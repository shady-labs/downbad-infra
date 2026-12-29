# GitHub monitoring

[Import from GitHub](https://pninefive.xyz/app#monitors?github) is available in regular signed-in workspaces. Authorize your GitHub account and install [pninefive-monitoring](https://github.com/apps/pninefive-monitoring) for selected repositories. An organization owner may need to approve. Each user sees only repositories shared with the installation and accessible to that user. Workspace access remains separate. A generated PR requires push access and review. No agent, MCP connection, Vercel token or hosting changes are required.

## Production URL suggestions

Discovery returns optional `suggestions` keyed by service root. For a single service, consider the current commit’s successful production environment URL and the GitHub **About → Website** field. For each service, also read `homepage` and optional `pninefive.productionUrl` from its existing `package.json`. For example, add `"pninefive": {"productionUrl": "https://shop.example.com"}` to a service manifest if your repository contains several apps. Workers get no suggestions.

Accept HTTPS origins or the exact health path. Drop credentials, queries, fragments, private IP literals, recognized temporary Vercel addresses and dashboard links. Normalize and deduplicate origins. A single match can be edited, several require a choice and zero leaves manual entry. A homepage may point to a different site. Always review the resolved endpoint.

No extra permissions, DNS queries or HTTP probes during discovery. Raw metadata stays out of the repository list and saved plan. The reviewed URL still passes normal target validation and network checks. A hint cannot prove a deployment. Test with a homepage alone, conflicting sources, a multi-service repository, and no hints. Roll back the web first, then the API. Older clients still receive `production` for one unambiguous deployment.

## Operator setup

1. The hosted app is public. [Public installation](https://docs.github.com/en/apps/creating-github-apps/setting-up-a-github-app/making-a-github-app-public-or-private) lets other owners install the app. It does not grant access to existing installations or require a Marketplace listing.
2. For a separate deployment, use a disposable repository and workspace first. Deploy migration 033 and check worker health. Keep import disabled until the callback, webhook and keys are ready.
3. Follow [GitHub's app guide](https://docs.github.com/en/apps/creating-github-apps/registering-a-github-app/registering-a-github-app). Use a unique app name, product homepage, numeric App ID and Client ID. Select public distribution for external installations.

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
| `PNINEFIVE_GITHUB_WORKSPACES` | Set exactly `*` for all signed-in member workspaces. Restrict rollout with a comma-separated list of exact workspace slugs without spaces. An empty list enables none. |
| `PNINEFIVE_GITHUB_IMPORT` | Set to `1` last. Missing or invalid configuration disables imports. |

Generate the last two secrets independently in a secure operator environment, for example with `openssl rand -hex 32` for the webhook and `openssl rand -base64 32` for the token key. Retain a protected backup of the encryption key. Changing it without a migration makes stored authorizations unreadable.

[Redeploy the API](https://vercel.com/docs/environment-variables) after changing production values. Check two independent member workspaces and reject nonmembers. For a restricted deployment, test an excluded workspace too. Direct API tokens, assistants and admin visits cannot authorize imports. Verify a signed webhook delivery in GitHub's **Recent Deliveries** without copying its payload. A failed delivery is never permission to change a monitor.

## Exercise the disposable fixture

- **Dry run.** Run `go test -race ./internal/githubimport ./internal/features` and the [disposable TLS database suite](go-migration.md). Keep provider credentials unset. Synthetic HTTP tests cover token rotation, permissions, pagination, changed revisions, lost responses, duplicate PR attempts and deployment filtering.
- **Prepare the live test.** Use a private Next.js App Router project with a Next dependency in `package.json`, `app/page.tsx`, no custom routing or middleware, no health endpoint and a controlled public HTTPS production deployment. Use a second service with an existing GET health route to exercise reuse. Keep deployment and CI credentials out of the fixture.
- **Connect.** In the disposable workspace choose **Add monitoring → Import from GitHub**. Authorize, select the account and repository, and choose one service. Repeat with a second member without GitHub access. Confirm the private project is absent for that member. Check cancellation, missing access and a workspace switch before authorizing again.
- **Review.** Confirm the target hostname, path, region, interval, existing coverage and alert impact. Reject the first plan and check that no branch or monitor appeared. Try a stale revision. Plans expire after 15 minutes. Existing compatible endpoints and manual URLs skip the PR.
- **Approve one PR.** Review exactly the proposed `api/health/route.js` and colocated test under the selected App Router directory. The dedicated `pninefive/health-…` branch must have the reviewed commit as its sole parent. Check the PR instructions and run the test in the fixture's isolated CI. Retry from the dashboard and verify there is still only one PR. Confirm a preview cannot activate a monitor.
- **Merge and deploy the fixture through its normal process.** Check that the merged SHA is the current default branch head. For a normal GitHub production deployment, require the same SHA and an environment URL matching the approved origin. For Vercel, use the build match below. Without a deployment record, check the route marker first. Use explicit dashboard verification only for missing evidence. A conflicting production origin or changed permission requires fresh review. After a failed deployment, redeploy the same revision and explicitly retry. The one-off route check expects HTTPS, no redirect, HTTP 200 and only `{"ok":true}` in at most 256 bytes. This check is separate from the scheduled monitor.

## Vercel production detection

1. Use the permanent HTTPS site address served by the default branch. Users keep existing Vercel settings. Review the generated route and test, then merge through normal repository checks.
2. The worker rereads membership, user permissions, the approved files, merged commit and current branch head. It checks only the approved URL over public HTTPS without redirects. The response must be HTTP 200 with a small `{"ok":true}` body. A production deployment that is pending, failed, inactive or inconsistent cannot authorize activation.
3. With no deployment records, the new route identifies the approved patch using `X-Pninefive-Setup`, a public digest derived from repository ID, base SHA, service root and framework. When the runtime supplies a commit SHA, the digest includes it and must match the merge. Without that variable, the marker confirms the reviewed route at the user-approved address. It cannot independently attest the hosting environment or the entire release. Use a permanent domain. Recognizable Vercel build and branch aliases and explicit preview responses are excluded.
4. If Vercel sends native GitHub deployments, verify the bot on both records and the production environment. Where available, compare `X-Pninefive-Build` to the deployment hostname and merge SHA. Never follow the provider URL. With system variables off, require the exact setup marker. Older approvals keep their reviewed bytes. A missing signal can offer explicit verification after two minutes. A mismatched marker never qualifies. Recheck the branch and access before creating or reusing the monitor.
5. Verify the next scheduled reading separately. If the job waits, check for a stale domain, stripped response headers, another release, or multiple deployments sharing a revision. Resume the same setup. Roll back availability by restoring a restricted workspace list and redeploying. Existing monitors keep running.

## Operational checks

Use a read-only operator connection to aggregate `overline.github_audit` by action and outcome for the selected workspace. Example with the workspace bound as parameter 1 follows.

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
