# pninefive API

Start with [current work](HANDOFF.md), [contributing](CONTRIBUTING.md) and the [API contracts](ai/README.md). Follow the relevant feature safeguards there before changing code. This is a Go 1.27.5 service with pgx and TLS PostgreSQL. Keep HTTP routing, workspace authorization and storage separate. Preserve deployed identifiers and client compatibility. Keep test data disposable.

## Local checks

- State which behavior could break. Use [the smallest matching test](README.md#testing) first. Exercise real database boundaries with disposable fixtures. Use the full CI path before merge and rehearse the previous executable for schema and compatibility changes.
- Reuse fixtures and keep tests beside their owner. Prefer behavior over wording unless exact output is a contract. Explain any new dependency or runner. Keep scratch files and build output in temporary directories.
- Format changed Go files with gofmt. Keep unrelated formatting out. Report commands, failures and skips, including missing OS or database coverage. Wait for the current checks. Pin Actions by commit and keep tests read-only.
- After deployment verify the approved SHA, migration preflight and both API and worker health beyond 90 seconds. Never run local polling against production.

## Team updates

When asked what's happening with pninefive, what needs attention or what to build next, start with a **live, read-only** check.

1. Read both [Sprint epics](https://github.com/orgs/shady-labs/projects/1/views/1) and [All issues](https://github.com/orgs/shady-labs/projects/1/views/2) on private GitHub Project 1. Use the GitHub connector or authenticated CLI. For a CLI read, run `gh project item-list 1 --owner shady-labs --limit 500 --format json` and compare the item count with `totalCount`. Fetch any remaining pages before claiming full coverage. Check In Progress, blockers and open P1 work, including standalone issues under Later.
2. Cross-check relevant issues, dependencies, comments and open PRs across downbad-interface, downbad-infra, downbad-agent and downbad-skills. Read the Parallel work section of open PRs for unmerged updates and work missing from the board. Verify merges on master and, where applicable, deployment or release evidence before calling work live.
3. Use the [dated handoff](HANDOFF.md#current-priorities-and-pending-decisions) and [roadmap](https://github.com/shady-labs/downbad-interface/blob/master/ai/roadmap.md) for context. Recheck [regional monitoring](https://github.com/shady-labs/downbad-infra/issues/125) while open. Priority alone does not schedule a sprint. Flag stale or conflicting records. If board access fails, say so, use accessible GitHub evidence and date any fallback. Never infer an empty backlog from a failed or partial read.
4. Brief the teammate on what shipped, what needs attention and the next decision. Group by outcome, link each relevant epic once and call out standalone decisions, blockers and failed or skipped checks. For roadmap questions, lead with the next relevant sprint and its goal. Keep detailed issue lists for explicit requests. Answer narrow questions directly. A status request authorizes no changes.

Keep acceptance evidence in issues and PRs. Brief summaries never reduce the verification required for delivery.

## Keep parallel work visible

The [documentation reminder](.github/workflows/docs.yml) warns on missing additions to the three root docs across the whole PR. Inspect the latest check summary. Review relevance and roadmap impact manually even when green.

- **Before starting**, check the live board, linked issue and open PRs across the four repos for overlapping work. Read the latest PR handoff and compare your branch with current master. Coordinate shared files and contracts. Preserve teammates’ edits when reconciling changes.
- **Before every push**, update this repo’s [handoff](HANDOFF.md), [README](README.md) and [Unreleased notes](CHANGELOG.md#unreleased) with the relevant changes. Date the handoff and record scope, checks, release state, pending decisions and next step. Refresh the top snapshot if priorities changed. Keep setup and component guidance accurate. Avoid duplicate entries or timestamp-only edits.
- **On every push**, keep one current “Parallel work” section in the PR description. Open a draft on the first authorized PR push if work is unfinished. Update that section in place, preserve other authors’ text and link the issue and companion PRs. Include scope, current evidence, blockers, next owner and any merge order. Mark pending checks honestly and update their outcome. Never copy secrets, customer targets or private board content into public updates.
- **Before merging**, reconcile new master and sibling changes. Keep the [shared roadmap](https://github.com/shady-labs/downbad-interface/blob/master/ai/roadmap.md) current when priorities, scope, decisions or delivery change. Coordinate one web edit per outcome and link it from sibling PRs. Distinguish proposed, merged and verified live work.
- **After merge**, verify deployment or release where applicable. Record evidence and remaining work on the PR or linked issue and reconcile the board. Keep an epic open until its full scope is verified. If a write is outside authorization or access fails, report the outstanding update. These instructions grant no additional permissions.

## Sprint delivery

[Sprint epics](https://github.com/orgs/shady-labs/projects/1/views/1) · [All issues](https://github.com/orgs/shady-labs/projects/1/views/2)

1. For a sprint request, filter both views by the Sprint field (for example `sprint:4.5`). Read every epic, its native sub-issues across repositories, acceptance criteria, blocking links and open PRs. Match milestones by title because numbers differ by repository. Flag missing cards or mismatched scope. Leave Later work unscheduled. A single issue request stays scoped to that issue.
2. Track outcomes, owners, release order and blockers in the delivery plan. Group compatible epics into one delivery plan. Work on independent tasks in parallel where authorized. Give each contributor a separate branch or worktree and avoid overlapping edits. Agree on shared contracts and fixtures first. Continue unblocked work when a prerequisite is pending.
3. Prefer one integrated PR per affected repository per sprint. Separate changes that require independent rollback, publication or review. Link the epic and each covered issue with fully qualified references. Include evidence against each criterion, skipped checks, launch order and rollback instructions. Use plain references for work that needs post-merge verification.
4. Run each repository's checks and a shared end-to-end scenario using disposable data. Refresh README, HANDOFF and Unreleased before pushing. A sprint request does not override release permissions, current checks, existing protections or publication rules. Ship compatible API changes before dependent clients. Verify each rollout before proceeding and stop dependent releases on regressions.
5. Move active cards to In Progress. After authorized delivery, record evidence on each completed issue, close it and verify Done on the board. Keep partial work open with an owner and next step. Close the epic only when all children and the integrated outcome are verified. Report PRs, deployed revisions and outstanding work across repositories.

Agree on the API contract and migration order with consumers. Test old clients against the new API and run database and worker tests with disposable fixtures. After an authorized rollout verify migration records, health and the worker heartbeat beyond 90 seconds. Correct committed schema changes with a forward migration.

## Shared workflow

1. Start a short-lived branch from the latest `origin/master`. Preserve local edits. Use a fork if needed. Open a PR into protected `master` for each affected repo. Never push directly to `master`.
2. Keep the existing stack and component boundaries. Use **pninefive** in product copy and docs. Preserve deployed URLs, passkey origins, cookies, configuration keys, agent identifiers and webhook headers. For a shared contract change, link the PRs, keep the old client working and deploy the compatible API first.
3. Add regression coverage for behavior changes. Run the local checks above. Report what ran, what skipped and any failures. Vercel previews do not run the full suite. Keep live credentials and customer data out of tests, previews, commits and logs.
4. Follow [Keep parallel work visible](#keep-parallel-work-visible) on each push.
5. Include test evidence and release considerations in the PR. Use ordinary branches by default. Choose `preview/<name>` for a hosted review, with one path segment after the prefix. Check the Vercel preview at the current head only for those branches. Every PR runs GitHub CI. Merge only when authorized and checks pass. Confirm GitHub removed the merged source branch. Leave unrelated branches alone.
6. Batch related changes and their documentation in one PR per repo. Check current master with `bash scripts/check-production.sh` before any manual retry. Stop on pending, unchanged or uncertain deployment state. The Production workflow requests a Vercel build on runtime changes to `master`. Docs and test skips can leave the live SHA behind. Check the workflow decision and diff before treating that as a failure. After release, verify the deployed SHA, affected pilot routes and [health](https://pninefive.xyz/health). Follow [RELEASING.md](RELEASING.md) for deployment and rollback. A ready preview alone does not confirm production.
