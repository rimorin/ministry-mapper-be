---
name: release
description: Ship staging to production - prepare and open the "Staging -> Master" PR, then after the user merges it, check the production deploy and health and bring staging level with master. Use when the user says release, ship to production, "prep to merge to master", "raise the master PR", or says they merged a release PR.
---

# Release staging to production

Claude never merges the PR; the user does. Run part A when asked to prepare a release, part B when the user says the release PR is merged. When the front end (`../ministry-mapper-v2`) releases the same feature, this backend PR merges first.

## A. Prepare and open the PR

1. `git fetch origin`, then `git log --oneline origin/master..origin/staging`. If the list repeats work already on master (an earlier release was rebase-merged), staging needs a reset to master first: ask before that force-push.
2. Migrations: list new files in `migrations/` in the range; they run on production start, so name each one and whether it rewrites data.
3. Run the `tidy` skill on `origin/master..origin/staging` and push its fixes to `staging`.
4. Open the PR with `gh pr create --base master --head staging --title "Staging -> Master"`. Body: `## Summary` with changes grouped by area and their PR numbers, the migrations, and which front-end release depends on this one; then `## Testing`. Wait for CI with `gh pr checks --watch`.
5. Tell the user it is ready and to merge with **Create a merge commit** (a rebase leaves staging needing a force-push sync).

## B. After the user merges

1. `gh pr view <n> --json state,mergedAt,mergeCommit`.
2. Production deploy: in the Coolify MCP, the latest deployment of production "Backend Engine" (`search_resources` finds it) for the merge commit. If it failed, read `get_deployment` with the log summary and ask before redeploying.
3. Health: `curl -s https://be.ministry-mapper.com/api/health` answers 200 once the 60 s start period has passed.
4. Sentry: issues in `ministry-mapper-be` first seen since the deploy (Sentry MCP `search_issues`). Name any new one.
5. Staging: if `git merge-base --is-ancestor origin/staging origin/master`, fast-forward it with `git push origin origin/master:staging` (no force). If staging already has newer work, leave it.
6. Image scan: once Coolify has scanned the new production image (`get_vulnerabilities` with `action: resource` on production "Backend Engine", `data: {"severity": "critical,high"}`; wait until `checked_at` is after the deploy), name each critical or high finding and where it lives: our Go modules (`go.sum`), the Litestream binary the `Dockerfile` copies in, or Alpine (`apk`). The front end's `image-scan` skill has the full analysis.
7. Report: merged commit, deploy status, health, new Sentry issues, image scan.
