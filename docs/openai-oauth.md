# Connect ChatGPT to pninefive

The [combined plugin](https://github.com/shady-labs/downbad-skills/blob/master/docs/plugins.md#openai-package) contains seven skills and a remote MCP connection. The plugin is pending directory review. The [registry connection](mcp-registry.md) and CLI continue to work separately.

1. Start **Connect** from the plugin. Sign in at `pninefive.xyz` if prompted. Choose the project in the dashboard and return to the review.
2. Check the project name, slug and requested permissions. Choose **Allow read access** or **Deny**. Switch projects before approving if needed and reload the review.
3. Ask “Which monitors are down and when were they last checked?” Compare the project and timestamps with the dashboard. Revoke **pninefive OpenAI** in Connections to end access. Removing a plugin alone may leave the grant active.

## OAuth 2.1 contract

Use the [OpenAI authentication guide](https://developers.openai.com/plugins/build/auth). This integration supports a single registered public client, `pninefive-openai`, with token authentication `none`. No client secret, dynamic registration, implicit flow or password grant.

| Purpose | Exact address |
| --- | --- |
| Issuer | `https://api.pninefive.xyz` |
| Resource | `https://api.pninefive.xyz/mcp` |
| Resource metadata | [Protected resource](https://api.pninefive.xyz/.well-known/oauth-protected-resource/mcp) |
| Authorization server | [Discovery](https://api.pninefive.xyz/.well-known/oauth-authorization-server) |
| Consent | `https://pninefive.xyz/app/auth/oauth/authorize` |
| Registered callback | `https://chatgpt.com/connector_platform_oauth_redirect` |
| Exchange and refresh | `POST https://api.pninefive.xyz/oauth/token` |
| Revoke | `POST https://api.pninefive.xyz/oauth/revoke` |

Request an authorization code with state, the exact resource, callback and S256 PKCE. The browser reviews one project for five minutes. Responses to the callback include state and the exact issuer. Never log or share the request URL, callback, cookies, verifier or tokens. A stale project or session requires a new review.

The ZIP requests `monitors:read`, `incidents:read`, `servers:read`, `status:read`, `alerts:read` and `deployments:read`. Scope omission defaults to monitors only. OAuth credentials only work on the indicated MCP resource. They cannot call REST, submit proposals or write. Existing consent limits, member checks and audit history apply.

Send form-encoded token requests with the client ID. Exchange the code once within 60 seconds with the verifier and resource. Access lasts up to 15 minutes. Refresh serially and replace both tokens upon success. The grant ends within seven days of approval. Reuse of an exchanged ticket with matching proof revokes the family. If disconnected, restart from the plugin. Do not retry old refresh tokens.

## Rollout and recovery

- Run `bash scripts/test-postgres.sh ./internal/service TestDeveloperLifecycle/hosted/oauth` and the full release rehearsal. Migration 043 adds a separate access expiry and two tables for decision and ticket digests. Spent tickets allow replay detection. A later decision removes expired records.
- Deploy the API first. Check migration preflight, SHA and [health](https://pninefive.xyz/health) again after 90 seconds. Confirm both discovery documents, anonymous MCP challenge, the signed-out consent screen, and denial of invalid token exchanges without using production accounts.
- For publisher verification, the release owner can set `PNINEFIVE_OPENAI_CHALLENGE` to the public dashboard challenge in API production, then redeploy. Check the exact plain text at `https://api.pninefive.xyz/.well-known/openai-apps-challenge`. The route returns 404 when unset. Never put a credential there. Confirm the dashboard callback matches exactly. Stop on any mismatch.
- Before public submission test connection, denial, one real tool call and revocation with a disposable project via the OpenAI dashboard. Track results, policy links, reviewer access and walkthrough on [skills #14](https://github.com/shady-labs/downbad-skills/issues/14).
- For regressions, pause submission and restore the previous ready API, which rejects OAuth bearer tokens. Revoke affected grants before resuming. Keep migration 043 in place and correct schema problems with a forward migration. The registry manifest and existing keys need no changes.
