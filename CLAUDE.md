# CLAUDE.md

Go/PocketBase backend for Ministry Mapper (door-to-door ministry territory management): a congregation has territories, a territory has maps, a map has addresses (household units). Publishers work maps through time-limited link tokens; admins manage everything through custom routes.

`readme.md` was checked against the source on 2026-12-03. Trust the code where they differ, and update the readme when a route, job or env var changes.

## Working principles
From Andrej Karpathy's guidelines (github.com/multica-ai/andrej-karpathy-skills), reproduced verbatim.

**Tradeoff:** These guidelines bias toward caution over speed. For trivial tasks, use judgment.

### 1. Think Before Coding

**Don't assume. Don't hide confusion. Surface tradeoffs.**

Before implementing:
- State your assumptions explicitly. If uncertain, ask.
- If multiple interpretations exist, present them - don't pick silently.
- If a simpler approach exists, say so. Push back when warranted.
- If something is unclear, stop. Name what's confusing. Ask.
- When the choice depends on how a library or platform behaves (PocketBase, SQLite, Go, Litestream), check its docs, source or discussions before recommending, and name the source in one line.

### 2. Simplicity First

**Minimum code that solves the problem. Nothing speculative.**

- No features beyond what was asked.
- No abstractions for single-use code.
- No "flexibility" or "configurability" that wasn't requested.
- No error handling for impossible scenarios.
- If you write 200 lines and it could be 50, rewrite it.

Ask yourself: "Would a senior engineer say this is overcomplicated?" If yes, simplify.

### 3. Surgical Changes

**Touch only what you must. Clean up only your own mess.**

When editing existing code:
- Don't "improve" adjacent code, comments, or formatting.
- Don't refactor things that aren't broken.
- Match existing style, even if you'd do it differently.
- If you notice unrelated dead code, mention it - don't delete it.

When your changes create orphans:
- Remove imports/variables/functions that YOUR changes made unused.
- Don't remove pre-existing dead code unless asked.

The test: Every changed line should trace directly to the user's request.

### 4. Goal-Driven Execution

**Define success criteria. Loop until verified.**

Transform tasks into verifiable goals:
- "Add validation" → "Write tests for invalid inputs, then make them pass"
- "Fix the bug" → "Write a test that reproduces it, then make it pass"
- "Refactor X" → "Ensure tests pass before and after"

For multi-step tasks, state a brief plan:
```
1. [Step] → verify: [check]
2. [Step] → verify: [check]
3. [Step] → verify: [check]
```

Strong success criteria let you loop independently. Weak criteria ("make it work") require constant clarification.

**These guidelines are working if:** fewer unnecessary changes in diffs, fewer rewrites due to overcomplication, and clarifying questions come before implementation rather than after mistakes.
## Layout and bootstrap
- PocketBase v0.41.x (`core.App`, `*core.RequestEvent`, `e.Next()` chains). Bootstrap order in `main.go` matters: `RegisterAuthHooks` → `RegisterRoutes` → `RegisterDomainHooks` → `ConfigureScheduler`.
- Routes: `internal/setup/routes.go`. One handler file per endpoint in `internal/handlers/`. Cron jobs, email and the Excel report in `internal/jobs/`.
- `internal/llm` holds the shared OpenAI client, the grounding check `GroundedNumbers` and `PlainLanguageRules`. The report and notes emails are written by code from counted figures, not by the model (`summarize` in `internal/jobs/summary_data.go`, pinned by `testdata/*.golden.txt`); only the messages email has an AI summary. `internal/assistant` is the admin assistant behind `/assistant/ask`: the model only picks query functions (`Tools`) and their filters.
- `serve` applies pending migrations at startup in every environment. Only `Automigrate`, which generates migration files from admin-UI edits, is limited to `go run`.

## Auth
- Two worlds: admin JWT (`apis.RequireAuth()` via `authRoute` plus `AuthorizeByRole`) and the publisher `link-id` header. A link token is an unexpired `assignments` record id, validated in SQL (`expiry_date > datetime('now')`).
- A link with `accounts_only` opens only for its `assignees` and the congregation's staff, so every link check goes through `openLink` / the `linkOpensTo` condition (`common.go`) with the caller's `authID`; a new route or query that accepts `link-id` must too. `/link/map` answers 403 "Accounts only" for such a link, which the front end turns into its sign-in screen. Its end date is capped at creation (`links.MaxNormalHours`, `links.MaxPersonalDays`).
- When both JWT and link-id are present, link-id takes precedence and must be valid (`AuthorizeMapAccess`, `internal/handlers/common.go`).
- IMPORTANT: a `roles` row is not access. A `publisher` only sees the links whose `assignees` include its account (`POST /assignments/mine`). "Has a role" in an access check means staff: `AuthorizeByRole` with no roles listed, or `staffRoleSQL` in a query that joins `roles` (the list lives once, in `internal/authz`); `holdsAnyRole` only answers membership. Add each new surface to `TestPublisher_StaffSurfacesAreRefused`. Deleting a role takes the account off the links it held in that congregation (`RemoveFromHeldLinks`); `assignees` changes after creation go through `POST /assignment/assignees`, since `assignments` has no update rule. Both then call `nudgeMyMaps`: a realtime update no longer reaches an account taken off a link, so the backend sends that account's sessions a message on the `my-maps/*` topic, which is not a collection.
- Header naming: Go reads `link-id` (hyphen); PocketBase API-rule strings see `@request.headers.link_id` (underscore).
- List/view authorization is post-query filtering: `OnRecordsListRequest` hooks extract ids from the client filter, authorize, then prune results via `filterListResults` (`scope_filters.go`). New list endpoints follow this pattern.
- IMPORTANT: API rules stay basic (logged in, link-id present); any scope that needs a join lives in Go hooks. Request hooks never see `?expand=` or realtime broadcasts, so a scoped collection also needs an `OnRecordEnrich` hook built on `scopeEnrich`. `maps`, `territories`, `congregations`, `users`, `assignments`, `roles`, `groups`, `addresses`, `address_options` and `messages` have one.

## Writes
- `addresses`, `address_options` and `messages` have superuser-only create/update/delete API rules by design; every mutation goes through a custom route (`/address/update`, `/address/add`, ...). A hook on `OnRecordUpdateRequest("addresses")` never fires. Find the route that owns a write path before designing a mutation.
- `SaveNoValidate` is a trusted server-side write that fires hooks and realtime; `Save` is for when validation matters. The raw SQL `DELETE` in `delete_territory.go` deliberately suppresses cascade realtime events; `txApp.Delete` in `assignment_cleanup.go` deliberately fires them. Changing one changes what the frontend receives.
- Multi-record writes go inside `app.RunInTransaction`.
- Bulk address writes: set `app.Store().Set("bulk_reset:"+mapId, true)` before the transaction, `defer` its removal, then call `ProcessMapAggregates` once. Otherwise the per-address hook fires N async recalcs (`aggregate_hook.go`, `reset_map.go`).
- `ProcessTerritoryAggregates` reads `completed`/`total` from `maps.aggregates` JSON. Changing the map aggregate shape silently breaks territory progress.
- Every created address gets an `address_options` row with the congregation's default option; map create, code add and floor add all maintain this.
- Audit logs (`addresses_log`, `assignments_log`, `roles_log`): superuser actors map to `""` in `changed_by` via `authID()`, because there is no users record to relate to. `roles_log`, `assignments_log` and `territories_log` also copy each user relation's email into `<field>_email` (superusers included): deleting a user, which a job does automatically, blanks every relation to them.
- `audit_log` gets a row for every change. Record writes are covered by the request hooks in `internal/setup/audit_hooks.go`, bound last so their transaction holds only the save and its row; other request hooks run outside it, before and after. Each custom write route calls `audit.Write` itself, inside its transaction; `TestAudit_EveryPostRouteIsAccountedFor` fails for a new POST route until it writes a row or is listed as exempt with a reason. Never copy notes or message text into it.
- Error returns control Sentry noise: `apis.New*Error` for expected 4xx; `newServerError(err)` or `wrapTransactionError(err)` for infrastructure failures. Never return a bare `err` from a handler.
- New handlers parse bodies with `e.BindBody(&struct{...})` plus explicit validation (see `update_address.go`). Older handlers use unchecked `data["x"].(string)` assertions; don't copy that style and don't fix them incidentally.
- Query with `app.FindRecordById` / `FindFirstRecordByFilter` and `{:param}` placeholders; raw SQL via `app.DB().NewQuery` is the norm for aggregates and auth checks. Use `FindCachedCollectionByNameOrId` in loops.

## Realtime
- IMPORTANT: subscription strings in `OnRealtimeSubscribeRequest` are SSE channel names. Validate and drop, never rewrite. A rewritten string publishes to a channel nobody listens on and every event is silently lost. Scope is enforced by refusing over-broad filters (`filterEscapesMapScope`); see `internal/setup/realtime_subscribe_test.go`.
- Async recalcs use `routine.FireAndForget`, not bare goroutines.

## Domain semantics
- Address `sequence` is per map and shared across floors for the same code; new codes get `MAX+1`. Map `sequence` is per territory; `/maps/sequence` requires every map id in the territory and renumbers 1..N.
- Adding a floor copies the codes of the current highest or lowest floor; going below floor 1 skips 0 and jumps to -1. Removing the last floor or deleting the last code is refused.
- Map and territory reset flip only `not_home`/`done` back to `not_done`; DNC and invalid are untouched.

## Admin assistant
- IMPORTANT: a photo sent to the assistant goes only to the reader call in `internal/assistant/reader.go`, which has no functions. The main loop gets the reading as text, so the figure check, name masking and history apply to it. Never pass the image to the main loop. `TestLiveReader` scores readings against `testdata/photos/expected.json`; `OPENAI_LIVE_PHOTOS=1` runs only the photo questions of `TestLiveEval`.
- IMPORTANT: an assistant function's congregation comes from `Scope`, never from the model's arguments; arguments are filters inside that scope. Every new function must be added to the table in `TestTools_NeverReturnAnotherCongregation` (`internal/assistant/tools_test.go`), which fails otherwise.
- Every new function also needs an entry in `toolGuides` (`internal/assistant/guide.go`), which `assistant_guide` reads to answer "what can you do"; `TestToolGuides_CoverEveryFunction` fails otherwise. The user docs' Mapper Assistant page lists the same request types; the front end's `update-docs` skill brings it up to date after a release.
- Functions read with fixed, parameterised SQL. Return `badArgs(...)` for mistakes in the model's arguments (they go back to the model to correct); any other error fails the request.
- Columns holding people's names go in `PersonColumns`, so the model sees tokens like "Person QXWB" and never names. Keys ending in `_id` are for the frontend's links and are hidden from the model.
- A share link's names are matched to member accounts in `member_match.go`, only when the browser sends `memberLinks` (its publisher-role flag). The model gets how each name fared, in the order it listed them (`matched`, `choose_on_card`, `none`), never which account is whose; the card gets user ids. An account is picked for a pairing the admin confirmed before (`assistant_name_links`, written through `/assistant/feedback`, dropped again when the link is undone) or when it is the only member the name fits; several members, or a fit that is only a likely typo, are suggested. Picking a first name rests on the card showing who each name was taken to be before anything is made, so keep that line if the card changes. The quick-link card works the same way and calls `/territory/link`, which the Quick Link screen also uses with one name and a position: keep that request valid. Its `assignees` and a missing `coordinates` are the card's additions (a map planned ahead is picked by workload alone), and several cards confirmed in turn spread over the maps because each link is counted by the next request. `OPENAI_LIVE_LINKS=1` runs only the give-a-map questions and `OPENAI_LIVE_MEMBER_LINKS=1` asks every question with matching on.
- The model learns about people only as tokens: `members` lists the accounts a link can be given to with the open links each holds (nobody when `memberLinks` is off), and its tokens go straight back into a link function. `assignments` has `by_me` for the asker's own links, `person` and `group` filters, and `accounts`, each link's accounts as tokens. A confirmed quick link's map reaches the next question through `Card.Note`, since it is picked after the answer was written.
- The flag `enable-admin-assistant` is evaluated per congregation and defaults to off; without LaunchDarkly only `ASSISTANT_ENABLED=true` turns it on. Questions (never answers) go to `assistant_questions`, kept 90 days.

## Infrastructure and services
- Coolify runs one project, "Ministry Mapper", with `staging` and `production` environments, each with Backend Engine, Frontend Assets, Litestream and Umami. Coolify builds this repo from the `Dockerfile`: branch `staging` → `staging-be.ministry-mapper.com`, `master` → `be.ministry-mapper.com`. The container serves :8080; the health check is PocketBase's `/api/health`, with a 60 s start period; database damage is caught by the daily `checkDatabaseIntegrity` job.
- The new container starts before the old one stops, so for about a minute two PocketBase processes share the data volume. Keep startup migrations safe to run while the old process is still serving.
- Secrets are runtime env vars set in Coolify, never Dockerfile `ARG`s or build args: built images go to public Docker Hub repos. `APP_ENV` (`production` when unset) names the Sentry environment; outside production, email subjects get a prefix and only `EMAIL_ALLOWLIST` receives mail.
- PocketBase settings live in the database. `PB_APP_URL` seeds the Application URL only when the database is first created, while jobs and the Apple callback read the env directly. So if auth email links point at the wrong host, check Settings → Application in that environment's dashboard. Google and Apple OAuth are also set per environment there; the Apple client secret lapses after six months.
- Data is SQLite in `pb_data`; there are no Coolify-managed databases. Litestream (repo `rimorin/ministry-mapper-litestream`, one Coolify app per environment) replicates `data.db` to the Cloudflare R2 bucket `mm-pb-backups`, with daily snapshots. Restoring is this image's job: `docker-entrypoint.sh` restores `data.db` before PocketBase starts when it is missing and `LITESTREAM_REPLICA_URL` is set. Litestream must not restore too: two restores write the same temp file.
- Services: OpenAI (the assistant and the messages summary), MailerSend for app email plus SMTP for PocketBase's own auth mail, LaunchDarkly (server SDK), Sentry project `ministry-mapper-be` (the front end's is `ministry-mapper-fe`).
- Look things up instead of guessing: the Coolify MCP (deployments, logs, env key names; every change asks first) and the Sentry MCP. The repo is public, so keep server IPs, tokens and env values out of commits, PRs and docs.

## Tests and CI
- Unit tests: `go test ./...`. Integration tests sit behind the `testdata` build tag in `internal/setup/` and `internal/jobs/`; run `./scripts/test.sh` (needs the `sqlite3` CLI). It builds with `-tags testdata`, generates `test_pb_data/` from migrations plus seed, runs the tagged tests and removes the DB afterwards.
- Seed ids are stable and meant to be hard-coded: `testcongalpha01`, `testmapalpha01a`, `admin@alpha.test` / `Test1234!`. Endpoint tests use `tests.ApiScenario`; `setupTestApp` re-registers routes and hooks per test app. A new guarded action gets a row in `TestRefusals` for each caller it turns away (another congregation's administrator, a lower role, another link); a collection rule changed on purpose changes in `TestRulesStayClosed` too.
- CI on PRs to master/staging: `go mod tidy -diff && go mod verify`, `gofmt -l`, `go build`, `go vet`, `deadcode -test -tags testdata` (fails on a function nothing calls, tests included), unit tests, plus the integration job. `go vet` is the only linter (staticcheck was measured 2026-12-19 and found only a naming nit); a PostToolUse hook runs `gofmt -l` and `go vet` after each Go edit.
- Run locally with `./scripts/start.sh` (exports `.env`, serves on :8090).
- Releases: `/release` prepares the staging → master PR and, once the user merges it, checks the production deploy, health and Sentry. Merge release PRs with a merge commit, never rebase, so staging stays a plain ancestor of master.

## Conventions
- Conventional Commits (`fix:`, `feat:`, `chore:`). No AI co-author trailers. Keep messages simple: a subject plus at most one short paragraph or a few bullets.
- One commit per feature or fix a user would name. Put follow-ups (review fixes, tests, wording) into that commit with `--amend` while it is unpushed. Once it is on `staging`, add a normal commit; `/release` folds similar commits together before the PR.
- Finish what was asked: when the user asks to build, fix or apply something, or approves a plan, carry it through (implement, run the checks above and `code-review`, then commit and push to the branch in use, a feature branch or `staging`) without asking again. Pushing to `staging` is part of finishing, so never end with "Shall I push?". Run `code-review` at medium on the change's own diff (its commits or files, not the whole branch), once the change is finished. Re-check a fix with the checks above, adding `code-review` at low on the fix's diff only if it changes behaviour. After two review rounds that each bring new findings, stop and report. List findings in older work for the user rather than fixing them in the same loop. Ask first only for force-pushes, anything on `master`, Coolify or production changes, deleting branches or data, and choices the request leaves open.
- Write it lean the first time (Simplicity First, the comment rule below); `/tidy` is the clean-up pass for finished work.
- Comments record what the code cannot show — the constraint that forced this shape — not the investigation that found it, and not a restatement of the diff. Explain a thing once: a general rule belongs in this file, not repeated in every file that obeys it.
- The README is tracked as `readme.md`; on this case-insensitive filesystem `git add README.md` stages nothing.
- Migration and jobs conventions live in `.claude/rules/` and load when you touch `migrations/` or `internal/jobs/`.

Maintaining this file: treat it like code. If Claude makes a mistake this file should have prevented, add the rule; if a rule is always followed without being stated, delete it.
