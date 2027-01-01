<div align="center">

<img src="https://raw.githubusercontent.com/rimorin/ministry-mapper-v2/master/brand/logo.svg" alt="" width="96" />

# Ministry Mapper Backend

**The Go and PocketBase server behind [Ministry Mapper](https://github.com/rimorin/ministry-mapper-v2).**<br/>
Stores territories, enforces who may see and change them, and runs the scheduled jobs.

[![Go 1.27](https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![PocketBase 0.43](https://img.shields.io/badge/PocketBase-0.43-b8dbe4)](https://pocketbase.io/)
[![SQLite](https://img.shields.io/badge/SQLite-embedded-003B57?logo=sqlite&logoColor=white)](https://www.sqlite.org/)
[![Docker](https://img.shields.io/badge/Docker-ready-2496ED?logo=docker&logoColor=white)](Dockerfile)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

[Docs](https://doc.ministry-mapper.com/) · [Front end](https://github.com/rimorin/ministry-mapper-v2) · [PocketBase docs](https://pocketbase.io/docs/)

</div>

## What it does

| | |
|---|---|
| 🔐 **Access control** | Staff roles per congregation (administrator, conductor, read_only); publisher accounts see only the links given to them; share links open one map until they expire |
| 📍 **Quicklink** | Picks the next map for a conductor by workload, distance and work left |
| 📈 **Live progress** | Recalculates a map's and its territory's progress on every address change; clients get it over realtime (SSE) |
| 📧 **Emails** | Digests of messages, notes and new addresses through MailerSend, and a notice when a link is given to an account |
| 📑 **Reports** | Monthly and on-demand Excel reports, with the month's figures and to-do list in the email |
| 🤖 **Assistant** | Answers staff questions about their congregation and prepares changes for them to confirm |
| 👤 **Account lifecycle** | Warns, then disables, accounts that stay inactive or never get a role |
| 🔍 **Monitoring** | Sentry for errors, job panics and a daily database integrity check; PocketBase's `GET /api/health` for uptime checks |

## Architecture

```mermaid
flowchart LR
    App["Front end<br/>(React)"] -- "REST + realtime (SSE)" --> PB

    subgraph Server["This server"]
        PB["PocketBase<br/>auth, CRUD, realtime"]
        Routes["Custom routes<br/>/map/* /territory/* /address/*"]
        Hooks["Hooks<br/>access scope, progress, logs"]
        Jobs["Scheduler<br/>9 jobs"]
        DB[("SQLite<br/>pb_data/")]
        PB --> Routes & Hooks
        Routes & Hooks & Jobs --> DB
    end

    subgraph Ext["External services"]
        Mail["MailerSend<br/>emails"]
        AI["OpenAI<br/>messages summary, assistant"]
        LD["LaunchDarkly<br/>job flags"]
        Sentry["Sentry<br/>errors"]
    end
    Server --> Ext
    DB -. "Litestream backup" .-> R2[("Cloudflare R2")]
```

### Data model

```mermaid
erDiagram
    congregations ||--o{ territories : has
    territories ||--o{ maps : has
    maps ||--o{ addresses : has
    congregations ||--o{ options : "household types"
    congregations ||--o{ roles : grants
    users ||--o{ roles : holds
    congregations ||--o{ groups : has
    maps ||--o{ assignments : "share links"
    maps ||--o{ messages : has
```

### Two ways in

```mermaid
flowchart LR
    Req["Request"] --> Q{"Which credential?"}
    Q -- "Authorization: Bearer token" --> Staff["Account<br/>scoped to the congregations<br/>where it holds a role"]
    Q -- "link-id header" --> Link["Share link<br/>one map, until it expires"]
```

API rules stay basic. The real scoping lives in Go hooks (`internal/handlers/auth_hooks.go`), so list, view, realtime and expand all apply the same checks.

## Quick start

You need **Go 1.27**.

```bash
git clone https://github.com/rimorin/ministry-mapper-be.git
cd ministry-mapper-be
./scripts/install.sh
cp .env.sample .env      # set PB_ADMIN_EMAIL and PB_ADMIN_PASSWORD at least
./scripts/start.sh
```

The API runs at `http://localhost:8090` and the PocketBase dashboard at `http://localhost:8090/_/`.

> [!TIP]
> Without `LAUNCHDARKLY_SDK_KEY`, every job flag counts as on, so the jobs run locally.

## Docker

```bash
docker build -t ministry-mapper-be .
docker run -d -p 8080:8080 -v /path/to/pb_data:/app/pb_data --env-file .env ministry-mapper-be
```

The container serves on port **8080**.

> [!IMPORTANT]
> Mount `/app/pb_data` on a persistent volume. It holds the database, uploads and settings.

When `LITESTREAM_REPLICA_URL` is set and `pb_data/data.db` is missing, the container restores the database from that Litestream backup before it starts.

**Updating an older server:** the steps added between September 2026 and January 2027 are now part of the first migration, which an existing database skips. If the last version you ran is older than commit `9d48dfe`, start that commit once, then update to the latest. Skipping it leaves the database without newer fields, access rules and sign-in limits, and nothing warns you. The same goes for restoring an older backup.

**Passwords are gone:** from January 2027, people sign in with an emailed code, Google or Apple. Before updating an older server, check that its SMTP settings send email or that Google or Apple sign-in works, or nobody can sign in. There is no public sign-up either: an administrator invites people by email, and you create a congregation's first administrator in the dashboard. Superusers keep their password.

## Configuration

| Variable | What it is | Default |
|---|---|---|
| `PB_ADMIN_EMAIL`, `PB_ADMIN_PASSWORD` | First superuser, created if it does not exist | |
| `PB_APP_URL` | Front-end URL, used in emails and redirects | `http://localhost:3000` |
| `PB_APP_NAME` | App name | `Ministry Mapper` |
| `PB_ALLOW_ORIGINS` | CORS origins, comma-separated | `*` |
| `APP_ENV` | `development`, `staging` or `production`. Outside production, email subjects get a prefix such as `[STAGING]` and only `EMAIL_ALLOWLIST` is emailed | `production` |
| `EMAIL_ALLOWLIST` | Outside production, the only recipients: addresses or `@domain` entries. Empty means nobody. Sign-in emails always go out | |
| `MAILERSEND_API_KEY`, `MAILERSEND_FROM_EMAIL` | Sends digests, reports and notices | |
| `LAUNCHDARKLY_SDK_KEY`, `LAUNCHDARKLY_CONTEXT_KEY` | Feature flags | |
| `SENTRY_DSN` | Error tracking | |
| `VAPID_PRIVATE_KEY` | Signing key for push notifications; generate with `./ministry-mapper vapid-keys`. Without it the app offers no notifications | |
| `OPENAI_API_KEY` | The messages email summary and the assistant | |
| `ASSISTANT_ENABLED` | Turns the assistant on when LaunchDarkly is not set up; with LaunchDarkly, the `enable-admin-assistant` flag decides per congregation | `false` |
| `LITESTREAM_REPLICA_URL` | Docker only: the backup to restore from, e.g. `s3://bucket/path?endpoint=https://<account>.r2.cloudflarestorage.com&region=auto` | |
| `LITESTREAM_ACCESS_KEY_ID`, `LITESTREAM_SECRET_ACCESS_KEY` | Key for that backup | |

<details>
<summary>PocketBase settings applied at startup (SMTP, rate limits)</summary>

| Variable | Default |
|---|---|
| `PB_SMTP_HOST`, `PB_SMTP_USERNAME`, `PB_SMTP_PASSWORD` | empty |
| `PB_SMTP_PORT` | `587` |
| `PB_SMTP_SENDER_ADDRESS` | `support@ministry-mapper.com` |
| `PB_SMTP_SENDER_NAME` | `MM Support` |
| `PB_ENABLE_RATE_LIMITING` | `false` |
| `PB_HIDE_CONTROLS` | `false` |

Rate limits count per visitor address. Behind a proxy, also set **User IP proxy headers** under Settings → Application in the dashboard (`CF-Connecting-IP` for Cloudflare), or all visitors share one allowance.

</details>

## Scheduled jobs

Each job runs only while its LaunchDarkly flag is on. Start times are staggered, and the heavy jobs run at 02:00–04:15 Singapore time (18:00–20:15 UTC), outside the morning field-service hours.

| Job | Cron (UTC) | When (SGT) | Flag | What it does |
|---|---|---|---|---|
| `cleanUpAssignments` | `1,6,11,…,56 * * * *` | every 5 min | `enable-assignments-cleanup` | Removes expired share links |
| `processMessages` | `8,38 * * * *` | every 30 min | `enable-message-processing` | Emails administrators the unread messages from publishers and conductors that no digest has carried yet |
| `processNotes` | `28 * * * *` | hourly | `enable-note-processing` | Emails a digest of changed address notes |
| `generateMonthlyReport` | `0 18 1 * *` | 02:00 on the 1st | `enable-monthly-report` | Emails the Excel report to administrators |
| `processUnprovisionedUsers` | `0 18 * * *` | 02:00 daily | `enable-unprovisioned-user-processing` | Warns, then disables, accounts with no role |
| `processInactiveUsers` | `30 18 * * *` | 02:30 daily | `enable-inactive-user-processing` | Warns, then disables, inactive accounts |
| `expireInvites` | `45 18 * * *` | 02:45 daily | `enable-invite-expiry` | Ends invitations nobody signed in to accept within 14 days |
| `processNewAddresses` | `0 19 * * *` | 03:00 daily | `enable-new-addresses-notification` | Emails the addresses added in the app in the last 24 hours |
| `cleanUpAssistantQuestions` | `30 19 * * *` | 03:30 daily | `enable-assistant-cleanup` | Deletes assistant questions past their retention period |
| `cleanUpAuditLog` | `45 19 * * *` | 03:45 daily | `enable-audit-cleanup` | Deletes `audit_log` rows older than a year |
| `checkDatabaseIntegrity` | `15 20 * * *` | 04:15 daily | `enable-db-integrity-check` | Runs SQLite `PRAGMA quick_check` on `data.db` and reports damage to Sentry, while the 7-day Litestream backups still hold a clean copy |
| `pingRealtimeClients` | `* * * * *` | Every minute | `enable-realtime-ping` | Sends each open realtime connection a ping, so Cloudflare's 125 s limit doesn't drop it |

> [!NOTE]
> Map progress is not a job. An `OnRecordAfterUpdateSuccess` hook on `addresses` recalculates the map and its territory in the background whenever `status` or `not_home_tries` changes. A map or territory reset sets `bulk_reset:<mapID>` in the app store to skip the per-address hook, then recalculates once at the end.

## API

Standard CRUD, sign-in and realtime use the [PocketBase JS SDK](https://github.com/pocketbase/js-sdk). The custom routes below are all `POST` unless marked, and take a JSON body.

| Route | Who may call it | What it does |
|---|---|---|
| `/auth/apple/callback` | Apple's form post | Redirects Apple's sign-in reply to `PB_APP_URL/auth/callback` |
| `/link/map` | Share link | The link's map and territory |
| `/map/addresses` | Account or share link | All addresses and options of a map |
| `/address/update` | Account or share link | Updates an address's status or notes |
| `/address/add` | Account or share link | Adds an address to a map |
| `/assignments/mine` | Any account | The caller's open links, congregations and groups |
| `/push/key`, `/push/subscribe`, `/push/unsubscribe` | Any account | The push signing key; turns notifications on or off for this device |
| `/territory/link` | Staff | Quicklink: makes a share link to the best next map ([details](#quicklink)) |
| `/assistant/ask` | Staff, when the assistant is on | Answers a question or prepares a change |
| `/assistant/history`, `/assistant/feedback` | Staff, for their own questions | Past conversations; rating an answer |
| `/territory/reset`, `/territory/delete` | Administrator or conductor | Resets or deletes a territory and its maps |
| `/assignment/assignees` | Administrator or conductor | Changes which accounts an open link is given to |
| `/map/add` | Administrator | Creates a map with its addresses |
| `/map/reset` | Administrator | Sets every address on a map back to not done |
| `/map/codes` | Administrator | A map's address codes |
| `/map/code/add`, `/map/code/delete`, `/map/code/rename` | Administrator | Adds, deletes or renames address codes |
| `/map/codes/update` | Administrator | Reorders address codes |
| `/map/floor/add`, `/map/floor/remove` | Administrator | Adds or removes a floor (never the last one) |
| `/map/territory/update` | Administrator | Moves a map to another territory |
| `/maps/sequence` | Administrator | Reorders maps in a territory |
| `/options/update` | Administrator | Creates, updates and deletes household options |
| `/user/search` | Administrator | Finds accounts to add to the congregation |
| `/user/invite` | Administrator | Makes someone a member by their email, creating the account when there is none; 20 an hour per account. `emailed` in the answer says whether the invitation email went out |
| `/messages/inbox` | Administrator | Maps with unread messages from publishers and conductors |
| `/report/generate` | Administrator | Builds and emails a report now |

"Staff" means administrator, conductor or read_only in the congregation the record belongs to.

### Quicklink

<details>
<summary>How <code>/territory/link</code> picks a map</summary>

The caller needs a staff role in the territory's congregation, and only that congregation's maps are considered.

A map is **finished** when its progress reaches the congregation's `completion_threshold` (90 by default), or when it has nothing left to work (`total` minus `completed` is zero). Finished maps are used only when every map is finished, and then only those with addresses left. If no map has any left, the request fails with 409 "Every map in this territory is finished". A map whose counts were never calculated counts as having work.

The other maps are ranked in this order:

1. **Workload.** Fewest active links first. A link is active while it is unexpired and was created, or had an address worked, within the activity window: half the congregation's `expiry_hours`, at most 6 hours.
2. **Distance.** Haversine distance from the caller. Maps within 50 m of the closest one count as equally near.
3. **Work left.** Most addresses left to work.
4. **Progress.** Lowest completion.
5. **Map order.** First in the territory's sequence.

Only maps within 300 m of the nearest unfinished map are ranked. A map with no coordinates is exempt from that limit and ranks as the farthest.

The new link expires after the congregation's `expiry_hours` (fractions allowed; zero or less means 24). Its id is the returned `linkId`, which is also the publisher's `link-id`.

`already` lists open links in the territory that someone on the new link still holds. People are matched by account when `assignees` were given, otherwise by name. It is a notice for the conductor, never a refusal.

Request:

```json
{
  "territory": "<territory id>",
  "publisher": "Alice",
  "coordinates": { "lat": 1.23, "lng": 103.45 },
  "assignees": ["<user id>"]
}
```

`coordinates` and `assignees` are optional. Without coordinates, the map is picked by workload alone.

Response:

```json
{
  "linkId": "<assignment id>",
  "mapName": "Blk 100A",
  "progress": 40,
  "not_done": 3,
  "not_home": 1,
  "coordinates": { "lat": 1.23, "lng": 103.45 },
  "assignees": ["Alice"],
  "already": [{ "publisher": "Alice", "map": "Blk 102" }]
}
```

To check the ranking against a copy of a real database, without writing to it:

```bash
QUICKLINK_REPLAY_DB=path/to/data.db go test ./internal/handlers/ -run TestQuicklinkReplay -v
```

</details>

## Development

| Script | What it does |
|---|---|
| `./scripts/install.sh` | Downloads Go modules |
| `./scripts/start.sh` | Loads `.env` and runs the server on `:8090` |
| `./scripts/test.sh` | Builds a fresh test database and runs the integration tests |
| `./scripts/update.sh` | Updates Go dependencies |

```
main.go              wires Sentry, hooks, routes and the scheduler
internal/
├── handlers/        custom routes and the access-control hooks
├── setup/           route and hook registration, plus the integration tests
├── jobs/            scheduled jobs, emails and reports
├── assistant/       the admin assistant
├── llm/             OpenAI client and grounding rules
├── accounts/        account search for administrators
├── authz/           the staff roles every check agrees on
├── links/           share-link questions the routes and assistant share
├── commands/        CLI commands, such as fix-sequences
├── middleware/      Sentry and panic recovery
└── appenv/          reads APP_ENV
migrations/          schema migrations, plus the test seed data
templates/           email templates
```

## Testing

```bash
./scripts/test.sh
```

The script builds a fresh database in `test_pb_data/` from the seed data, then runs the integration tests with the `testdata` build tag. It clears the production env vars first, so no real credentials end up in the test database. The database is not committed.

The seed data is in `migrations/initial_test_data.go`, with fixed ids that are safe to use in tests:

| Kind | Ids |
|---|---|
| Congregations | `testcongalpha01`, `testcongbeta001` |
| Territories | `testterralpha01`, `testterralpha02`, `testterrbeta001` |
| Maps | `testmapalpha01a`, `testmapalpha01b`, `testmapalpha02a`, `testmapalpha02b`, `testmapbeta001a`, `testmapbeta001b` |
| Accounts | `admin@alpha.test`, `conductor@alpha.test`, `readonly@alpha.test`, `publisher@alpha.test`, `admin@beta.test`, `xcong@beta.test` |

## Security

Every change to congregation data, every sign-in (and refused sign-in) each job that disables or deletes an account, and each repair command run with `--apply` writes a row to `audit_log`: who did it, from where (app, assistant, link, dashboard or system), what changed and a plain summary. Superusers read it in the PocketBase dashboard. Notes and message text are never copied in, only that they changed. Address status taps stay in `addresses_log`, which also records the account or link behind each tap and whether the assistant made it. The front end sends `X-Source: assistant` on the assistant's writes.

Never commit `.env` files or keys. To report a vulnerability, see the [security policy](https://github.com/rimorin/ministry-mapper-v2/blob/master/SECURITY.md).

## License

[MIT](LICENSE)
