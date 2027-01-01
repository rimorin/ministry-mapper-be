---
name: tidy
description: Clean up finished work before it ships - simplify, strip AI slop and needless comments, remove dead code and redundancy, then review. Use when the user asks to clean up, tidy, polish, simplify, "remove AI slop" or "remove dead code", and before a staging to master PR.
---

# Tidy finished work

Scope: the user's target if they named one; otherwise the current branch against its base (`git diff origin/staging...HEAD` plus uncommitted changes), or `origin/master..origin/staging` when preparing a release. Only touch code in that scope; mention pre-existing problems outside it instead of fixing them.

## 1. Simplify
Run the `simplify` skill on the scope and keep what it applies.

## 2. Remove AI slop
Read every changed hunk and remove:
- Comments that restate the code, narrate the change or the investigation, or repeat a rule CLAUDE.md already states (the Conventions comment rule).
- Defensive code for impossible states: nil checks on values the caller guarantees, error wrapping that adds no context, logging an error and also returning it.
- Speculative shape: parameters, options or helpers with one caller and no request behind them; wrappers that only rename; constants used once.
- Re-implemented helpers: reuse what `internal/` already has (`authz` checks, `links`, `accounts`, shared handler code) and PocketBase's own (`routine.FireAndForget`) instead of a near copy.
- Leftovers: debug `log.Printf`, TODOs, commented-out code, unused test fixtures.

## 3. Remove dead code and redundancy
- Functions, types, fields, routes and migrations' helpers the scope made unused (`grep -rn` before deleting); `go vet ./...` catches some.
- Two code paths doing the same job: keep one.
- Tests that only covered removed code.

## 4. Check
`gofmt -l .`, `go vet ./...`, `go build ./...`, `go test ./...`, and `./scripts/test.sh` when routes, hooks, jobs or migrations changed. Then the `code-review` skill at medium on the scope; fix what it confirms.

## 5. Report
A short list by file: what was removed or simplified, and lines saved. Commit as `refactor:` (or fold into the work's own commit when it isn't pushed yet). During `/release`, commit but don't push: its fold step takes the clean-up in. Rewriting pushed history needs a force-push: ask first.
