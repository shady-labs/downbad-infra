# Security notifications

Security webhooks start **off**. Existing uptime rules, email recipients and previous findings receive no backfill. A signed-in workspace member can opt in an enabled workspace-wide webhook they trust. Use the browser session, workspace selection and same-origin protections of the app API. API keys, agent credentials, legacy sessions and God Mode visits cannot configure routes or read this history.

## Configure one environment per webhook

POST `/app/api/security-notifications` with the subscription ID of an existing workspace-wide webhook. Monitor-specific subscriptions are ineligible.

```json
{"subscriptionId":"00000000-0000-4000-8000-000000000001","environment":"prod","minimumSeverity":"high"}
```

Match the exact asset environment. Choose `high` for high severity only or `medium` for both medium and high. The API returns 201 for a new route and 409 if a route already exists. To withdraw consent, DELETE `/app/api/security-notifications?subscriptionId=<id>`. Remove and recreate the route to change a filter. Disabling, replacing, scoping to a monitor or deleting the webhook also retires the route. Re-enabling it requires fresh consent. Withdrawal cancels queued work, including retries. A request already in flight cannot be recalled.

GET `/app/api/security-notifications` returns `routes` and the latest 100 `history` events for the workspace, separately from uptime deliveries. Each event has a delivery ID, subscription ID, finding ID, revision, kind, severity, scheduled creation time in Unix milliseconds, state and attempt count. States are queued, delivered, failed and cancelled. Scheduled escalations appear only when their scheduled time arrives. Withdrawing consent preserves history.

## Handling deliveries

The default is **immediate** on each matching opening, reopening or recovery. An open finding gets one escalation after an hour without acknowledgement. Assignment leaves the timer running. Acknowledgement, an exception or resolution cancels the timer. Reopening starts a fresh one. Delivery follows the worker schedule and available capacity after uptime alerts. There is no new polling job.

```json
{"deliveryId":"00000000-0000-4000-8000-000000000002","event":"security.opened","severity":"high","time":"2026-01-01T12:00:00.000Z","evidencePath":"/v1/findings/00000000-0000-4000-8000-000000000003"}
```

Expect `security.opened`, `security.reopened`, `security.escalated` and `security.recovered`. Resolve the relative evidence path against your configured API origin with a workspace credential scoped to `findings:read`. The payload carries no credential, raw evidence, asset name or target. Keep credentials out of webhook messages.

Deduplicate by `deliveryId` before acting. Each transition and escalation has a distinct ID. Repeated observations do not create new deliveries for the same transition. Retries reuse that ID because a receiver may process a message before the sender sees a timeout. The normal webhook worker allows four attempts with delays of 30, 60 and 120 seconds. Delivery checks the route and destination again immediately before sending.

## Why immediate delivery

This illustrative fixture models six findings at minutes 1, 4, 6, 8, 11 and 32, each arriving three times under one ID. Assume a human acknowledges every finding two minutes after receiving its message. Batched modes send at the next fixed interval boundary. These are synthetic assumptions, not customer measurements. Only immediate delivery ships.

| Policy | Messages | Replays suppressed | Duplicate events shown | Acknowledged within 5 min |
| --- | ---: | ---: | ---: | ---: |
| Immediate | 6 | 12/18 | 0/6 | 6/6 (100%) |
| Grouped every 5 min | 4 | 12/18 | 0/6 | 3/6 (50%) |
| Hourly digest | 1 | 12/18 | 0/6 | 0/6 |

Immediate delivery preserves the most time for a response. Use severity and environment filters to control message volume. Reproduce the comparison with `go test ./internal/worker -run TestSecurityNotificationsPolicy -v`.
