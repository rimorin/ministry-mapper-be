---
name: release
description: Ship staging to production - prepare and open the "Staging -> Master" PR, then after the user merges it, check the production deploy and health and bring staging level with master. Use when the user says release, ship to production, "prep to merge to master", "raise the master PR", says they merged a release PR, or asks to clean up, fold, combine or consolidate the commits on staging or in a release PR.
---

# Release staging to production

Claude never merges the PR; the user does. Run part A when asked to prepare a release, part B when the user says the release PR is merged. When the front end (`../ministry-mapper-v2`) releases the same feature, this backend PR merges first.

## A. Prepare and open the PR

1. `git fetch origin`, then `git log --oneline origin/master..origin/staging`. If the list repeats work already on master (an earlier release was rebase-merged), staging needs a reset to master first: ask before that force-push.
2. Migrations: list new files in `migrations/` in the range; they run on production start, so name each one and whether it rewrites data.
3. Run the `tidy` skill on `origin/master..origin/staging` and commit its fixes without pushing; step 4 pushes them.
4. Fold the commits (section below), so the PR lists finished work, not the steps to it.
5. Open the PR with `gh pr create --base master --head staging --title "Staging -> Master"`. Body: `## Summary` with changes grouped by area and their PR numbers, the migrations, and which front-end release depends on this one; then `## Testing`. Wait for CI with `gh pr checks --watch`.
6. Tell the user it is ready and to merge with **Create a merge commit** (a rebase leaves staging needing a force-push sync).

## Fold the commits

Also used on its own when the user asks to clean up, fold or consolidate the commits, with or without an open PR.

Aim for one commit per feature or fix a user would name, not one per step. The 2027-01-01 release went from 8 commits to one: `feat: invite a member by email and sign in with a 6-digit code`.

- Fold together: a feature with its follow-up fixes, refactors, tests and wording, and small fixes to the same screen or area. A fix for something not yet on `master` always folds into the commit that introduced it.
- Keep apart: unrelated fixes, dependency upgrades, and one `chore:` for Claude config.
- Type: the strongest in the group (`feat` over `fix` over the rest). Subject: what the user gets, in plain words. Body: a few short bullets for a feature, nothing when the subject says it all.

1. Start on `staging` with a clean tree and `origin/staging` merged in. Note three hashes: `<tip>` (`git rev-parse staging`), `<pushed>` (`git rev-parse origin/staging`) and `<base>` (`git merge-base origin/master staging`). Note merged PR numbers for the PR body, as their merge commits go.
2. List the work with `git log --reverse --no-merges --oneline <base>..<tip>` and group it. If nothing folds, push any local commits and stop here.
3. `git switch -c fold <base>`, then for each group `git cherry-pick -n <hashes, oldest first>` and `git commit`. If a pick conflicts, the order is wrong: regroup rather than resolving by hand.
4. `git diff --stat <tip> fold` must print nothing.
5. Show the user the new commits with the old ones each replaces, and ask once for the force-push. If they say no, go back to `staging`, delete `fold` and push as normal.
6. `git switch -C staging`, `git branch -d fold`, `git push --force-with-lease=staging:<pushed> origin staging`. The old commits stay in the reflog, so no backup branch. Never fold anything already on `master`.

## B. After the user merges

1. `gh pr view <n> --json state,mergedAt,mergeCommit`.
2. Production deploy: in the Coolify MCP, the latest deployment of production "Backend Engine" (`search_resources` finds it) for the merge commit. If it failed, read `get_deployment` with the log summary and ask before redeploying.
3. Health: `curl -s https://be.ministry-mapper.com/api/health` answers 200 once the 60 s start period has passed.
4. Sentry: issues in `ministry-mapper-be` first seen since the deploy (Sentry MCP `search_issues`). Name any new one.
5. Staging: if `git merge-base --is-ancestor origin/staging origin/master`, fast-forward it with `git push origin origin/master:staging` (no force). If staging already has newer work, leave it.
6. Image scan: once Coolify has scanned the new production image (`get_vulnerabilities` with `action: resource` on production "Backend Engine", `data: {"severity": "critical,high"}`; wait until `checked_at` is after the deploy), name each critical or high finding and where it lives: our Go modules (`go.sum`), the Litestream binary the `Dockerfile` copies in, or Alpine (`apk`). The front end's `image-scan` skill has the full analysis.
7. Report: merged commit, deploy status, health, new Sentry issues, image scan.
