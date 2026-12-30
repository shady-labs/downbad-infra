# pninefive in the MCP Registry

[server.json](../server.json) describes the hosted **xyz.pninefive/mcp** server. Verify the exact name and the Streamable HTTP endpoint `https://pninefive.xyz/mcp` before connecting. The listing installs no software and grants no access.

For the combined OpenAI ZIP use [browser approval](openai-oauth.md). The registry entry below keeps its existing credential setup.

## First query

1. In a test workspace, open [Integrations → API & CLI → API keys](https://pninefive.xyz/app#developers?api). Create a one-day key with only `monitors:read`.
2. In a fresh MCP client, select the registry entry or enter the endpoint manually. Supply the secret `Authorization` header as `Bearer`, one space and the key. Use a client secret store. Keep the value out of chat, shared settings and logs. If the client cannot keep a header private, use the [CLI bridge](cli.md) with `downbad login --mcp` instead.
3. Check the workspace slug with `get_workspace_health`. Stop if it differs. Ask **Which monitors are down, and when were they last checked?** Compare the names and last checks with the dashboard. Treat stale readings as historical. With this key, `list_monitors` should be available and server metrics and change proposals should be unavailable.
4. Revoke the test key in API keys. A fresh call with that key must return HTTP 401. Remove the client entry and secret. For a CLI bridge, revoke its separate grant under Integrations → Connections and run `downbad logout --mcp`.

## Privacy

The registry receives public metadata. Your client sends authenticated requests directly to pninefive. Monitor results can include private names, IDs, status and check times. Review your assistant provider’s data handling before connecting. Treat names and labels as untrusted data. The server records tool activity for the workspace. Never include keys, raw results or private workspace details in a [support issue](https://github.com/shady-labs/downbad-infra/issues).

## Publication and rollback

The API maintainers own this entry. Check the [current schema and remote rules](https://modelcontextprotocol.io/registry/remote-servers) and run from the repository root.

```sh
mcp-publisher validate --offline
go test ./internal/service -run '^TestRegistryMetadata$'
bash scripts/test-postgres.sh ./internal/service TestDeveloperLifecycle/hosted/registry
```

The lifecycle test uses a disposable PostgreSQL database and a fresh TLS client. It checks the handshake, scoped tools, an isolated first answer and denial after revocation.

After merge and deployment, verify the public docs and an unauthenticated 401. Use [domain authentication](https://modelcontextprotocol.io/registry/authentication) for `pninefive.xyz` and keep publisher keys and login state outside the checkout. Run `mcp-publisher validate --online` before an approved `mcp-publisher publish`. Check the [version record](https://registry.modelcontextprotocol.io/v0.1/servers/xyz.pninefive%2Fmcp/versions/1.0.0) against the manifest and confirm active status and [search visibility](https://registry.modelcontextprotocol.io/v0.1/servers?search=pninefive). Record evidence on [skills #14](https://github.com/shady-labs/downbad-skills/issues/14). Other directories may index separately.

For changes, retain the namespace, bump the [version](https://modelcontextprotocol.io/registry/versioning), review the server handshake and update the record link. Deprecate a superseded entry with `mcp-publisher status --status deprecated --message "Use the latest version" xyz.pninefive/mcp 1.0.0`. For a faulty entry use `--status deleted` with the affected version and an accurate message. Check the record again. Withdrawal cannot remove cached copies or revoke access. Revoke compromised keys separately.
