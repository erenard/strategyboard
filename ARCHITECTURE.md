# Architecture Overview

This document is the fast path to understanding StrategyBoard's architecture. Read it before
navigating the code, and update it as the codebase evolves — it exists so an agent (or a person) can
contribute from day one without reading every file.

The application is **one static Go binary**: an OpenTTD game leaderboard, the five server status boxes,
member accounts and an `/admin` CRUD console, serving the MariaDB database the legacy Play Framework
1.7.1 app used. Play is retired (commit `e121741`, branch `go-migration`); its final behaviour is pinned
byte-for-byte by `website/test/golden/`, and the accepted deviations are recorded in
`/home/eric/.opencode/plan/MIGRATION_PLAN.md`. The forum feature (categories, forums, topics, posts,
attachments, private messages) was removed on branch `forum-removal`: the routes, controllers, views,
queries and admin entities are gone, while the legacy schema keeps its forum tables as orphaned data
(no DDL runs here). Operational rules for working in this repo are in `AGENTS.md`; this file describes
*what the system is*.

## 1. Project Structure

Two packages, one repository: `website/` is the application, `openttd-admin/` is the vendored library, and
the `go.work` at the root joins them. Unit tests sit in-package beside the source they test; each package's
own suites live under its `test/`.

```
project_dir/
├── go.work                         # workspace: use ./website, use ./openttd-admin; the root is not a module
├── openttd-admin/                  # package 1: VENDORED library, module `openttd-admin` (see openttd-admin/UPSTREAM.md)
│   ├── admin/ network/{admin,client,constant,core}/ robot/{,model,rule,launcher}/ server/ gamescript/ util/ demo/
│   │                               #   the admin protocol, the events, the rules, the fake servers
│   ├── gamescript/admincmd/        # VENDORED AdminCmd gamescript (main/info/version.nut + make_tar.py)
│   ├── test/admin/                 # the library's two live-server suites + TestMain chdir to repo root
│   ├── UPSTREAM.md, CHANGELOG.md   # provenance, the edits a re-import must reapply
│   └── go.mod                      # module openttd-admin, stdlib only
├── website/                        # package 2: all application code, module `website`
│   ├── cmd/strategyboard/main.go   # entry point: config, MariaDB, routes, robot, signals, shutdown
│   ├── webserver/                  # Echo route table mirroring website/conf/routes, static mounts, catch-all
│   ├── web/                        # request pipeline: Ctx, profile checks, flash,
│   │                               #   validation, redirects, the 403/404/500 pages
│   ├── controllers/                # one handler per legacy action (Application, Users,
│   │                               #   Scores, Openttd, Secure)
│   ├── crud/                       # the /admin CRUD module: entity metadata, handler, hand-written cascades
│   ├── views/                      # templ templates (*.templ) + committed generated *_templ.go + data structs
│   ├── models/                     # the 6 mapped tables (User, UserGroup, Scenario, Game, PlayedGame,
│   │                               #   PlayedGameScore) with exact column tags, TableName(), the bit(1) type
│   ├── queries/                    # every SQL replacement for Play's HQL (leaderboard, active users, counts)
│   ├── db/                         # GORM open + pool caps + schema fingerprint; runs no DDL
│   ├── config/                     # key=value config file, %id.key framework ids, SB_<KEY> env overrides
│   ├── auth/                       # signed session cookie, profile names, rememberme, CSRF wiring
│   ├── i18n/                       # the merged message table (app + secure module + framework)
│   ├── validation/                 # @Required/@MaxSize/@Equals equivalents and their message keys
│   ├── mail/                       # notifier bodies as format strings; real SMTP or an in-memory mock
│   ├── captcha/                    # PNG captcha generator (the image /captcha answers)
│   ├── cache/                      # TTL cache: the leaderboard pages Play cached
│   ├── robot/                      # Supervisor (one admin connection per scenario) + the Service the rules call
│   ├── assets/                     # embed.go (`go:embed all:public`) + public/ + crud.css
│   ├── conf/                       # routes + messages, kept as REFERENCE; strategyboard.conf.example,
│   │                               #   and the filled-in strategyboard.conf (UNTRACKED: secret key +
│   │                               #   gameserver password)
│   ├── deploy/                     # deployment artifacts only: nginx.conf, strategyboard.service,
│   │                               #   cutover.md, README.md
│   └── test/                       # the app's test root
│       ├── suites/                 # 27 httptest suites (package suites_test), the ported Play suites
│       ├── apptest/                # the FunctionalTest replacement: request + cookie jar + markup asserts
│       ├── dbtest/                 # fixture loader + scratch database www_test + schema.sql
│       ├── robot/                  # the automatic connection: StartupAll + the watchdog, five fake admin servers
│       ├── integration/robot/      # the live robot ladder (opt-in, SB_LADDER=1)
│       ├── golden/                 # the response oracle: 39 captures, Play's pages re-baselined once
│       │                           #   by the forum removal, never edited to make a gate pass
│       ├── parity/                 # staging.sh, capture-go.sh, golden-diff.py — the golden parity gate
│       ├── nginx/                  # nginx-test.sh — proxy checks on derived unprivileged ports
│       ├── boot/                   # boot-test.sh — the systemd unit's behaviour without systemd
│       └── integration/            # ladder.sh — restores the dump, starts a gameserver, runs the robot ladder
├── gameserver/                     # gameserver rig, not a package: openttd.cfg + secrets.cfg are tracked;
│                                   #   game/ (the built gamescript tar), savegames and server logs are
│                                   #   generated and ignored
├── Makefile                        # the only build interface: gen, fmt, lint, vet, test, build, gamescript, the 4 gates
├── website/go.mod, website/go.sum  # module `website`, replace openttd-admin => ../openttd-admin
├── README.md, AGENTS.md, ARCHITECTURE.md, .gitignore, .golangci.yml
└── upload/                         # the legacy attachment directory (/home/eric/www/upload): untracked,
                                    #   and nothing reads it now that the forum feature is gone
```

Two module boundaries matter: the packages are `website` and `openttd-admin`, joined by the `go.work` at the
root, and that root is not itself a module — so `./...` resolves nothing there, and `make lint`, `make vet`
and `make test` name both prefixes (lint additionally runs inside `openttd-admin` with `-c ../.golangci.yml`).
`website/go.mod` also carries `replace openttd-admin => ../openttd-admin`, so the app builds on its own
without the workspace.

## 2. High-Level System Diagram

```
[Browser] ── TLS ──▶ [nginx] ── proxy ──▶ [strategyboard: ONE Go binary] ── TCP ──▶ [MariaDB www]
  HTML in/out         X-Forwarded-Proto       │            GORM, reads/writes    13 tables, 6 mapped, no DDL
                                              │
                                              │ OpenTTD admin protocol over TCP
                                              │ ports base + 100*i (3977..4377 prod; 4977..5377 staging)
                                              ▼
                                     [5 OpenTTD dedicated servers]
                                      └ AdminCmd gamescript (gameserver/game/AdminCmd-v1.tar)

Side effects: outbound SMTP (or the in-memory mock), and embedded static assets served from the binary —
the app reads no directory of its own. No SPA, no queue, no CDN API: HTML is rendered server-side by
templ, and the robot runs in-process.
```

Architectural boundaries worth respecting:

- **HTTP in, HTML out.** Every request goes through one route table (`website/webserver`) and one
  pipeline (`website/web`); handlers return a `Result` (render, redirect, 403, 404, binary) that the
  pipeline applies. There is no second entry point besides the Go-only `/healthz` probe.
- **No DDL.** The binary never creates, alters or drops tables; `website/db` opens the legacy schema and
  hashes its column set (`SchemaFingerprint`) so an accidental migration shows up as a changed hash.
- **The forum tables stay in the schema as orphaned data.** Nothing maps or reads `Forum`, `Category`,
  `Topic`, `Post`, `Attachment`, `Permission` or `Message`, but production keeps their rows and their
  foreign keys: a `User` still cannot be deleted while a legacy `Post`, `Attachment` or `Message` points
  at it, and `website/crud` still clears a `UserGroup`'s `Permission` rows by hand. The scratch schema
  (`website/test/dbtest/schema.sql`) keeps all 13 tables for the same reason.
- **The robot is in-process, not a sidecar** (decision D-12). Protocol and rule code lives in the
  vendored library; `website/robot` is glue: the port table, the service implementations, the supervisor.
- **The gameserver is a separate process.** The robot speaks the OpenTTD *admin* protocol over TCP; it
  never joins a game as a client.
- **The connections open by themselves when the deployment says so.** `openttd.autostart=true` makes the
  process open the five admin connections at startup instead of waiting for a moderator to press the box's
  start button, and the watchdog tick re-opens one whose listener loop ended. Play had neither:
  `OpenttdAdminHandler.startup()` was reachable only from `openttd.Openttd.start()`. The default is off, so
  the goldens and the dev box keep the "Server is down :(" cells; `/etc/strategyboard.conf` turns it on.

## 3. Core Components

### 3.1. Frontend

**Name:** Server-rendered web UI (no SPA)

**Description:** Bulma-styled HTML pages produced by templ: the landing page (`/`, the OpenTTD server
page), the news page (`/news`, the leaderboard column), user
signup + profile, the Members list and page (`/users`), the leaderboard (`/scores`), the five OpenTTD
server status boxes (`/openttd`), the inline canvas pages, and the `/admin` CRUD pages. Templates
reproduce Play's markup byte-for-byte where the goldens pin it (Bulma classes, `&nbsp;` literals,
pagination slices). `/openttd` is a deliberate exception to that: its panels are laid out vertically — a
sidebar column beside a main column that stacks the games panels full width, with the five status cells
wrapped two-up by `columns.is-multiline` (Bulma 1.0.4 has no `columns.is-vertical`, and below 768px a
`.columns` container is a plain block, so everything stacks there). The parity gate never body-compares
that page or the landing page, which runs the same action (`STAGING_DYNAMIC` in
`website/test/parity/golden-diff.py`), and `OpenttdPageTest` pins its structure — including that `/` and
`/openttd` render identical markup. A few lines of inline vanilla JS (navigation burger) and inline canvas/WebGL pages
(`/html5/life`, `/html5/mandelbrot`, served through the legacy catch-all — `website/conf/routes` never lists them
explicitly) are kept verbatim. CSS/JS frameworks are CDN links, not vendored. The navbar carries News
(`/news`), OpenTTD (`/openttd`), Scores, Members, HTML5 and the login/signup or profile items;
`navbarClass` highlights by controller, so the landing page `/` highlights the OpenTTD item. The forum
and message items are gone with the feature.

**Technologies:** `a-h/templ` (generated `*_templ.go` committed; `make gen` regenerates), Bulma 1.0.4
+ Font Awesome 7.3.1 via CDN, embedded assets in `website/assets/public/`.

**Deployment:** Served by the same binary; nginx fronts it and adds no assets of its own (embedded
files have no mtime, so no `Last-Modified`/`ETag`).

### 3.2. HTTP service

**Name:** Route table + static file mount (`website/webserver`)

**Description:** Builds Echo's route table in the exact order `website/conf/routes` declares, because Play
resolved a request against the first matching route — that ordering is load-bearing (e.g.
`/scores/{period}` precedes `/scores/exportCSV`, so the export url renders a leaderboard page and
`controllers.ExportScoresCSV` stays unreachable, deviation D-4). Registers the CRUD module mounted at
`/admin`, the Secure actions (`/login`, `/logout`), the landing page `/` bound to
`controllers.OpenttdIndex` and `/news` bound to `controllers.Index` (Play's home url moved, deviation
D-5), static files (`/public`, `/images`,
`/favicon.ico`, `/robots.txt`, `/public/stylesheets/crud.css`), the Go-only `/healthz` probe (its body
names the build beside the robot counters), the two legacy GETs that now answer 405 (`methodNotAllowed`),
and the catch-all
`/{controller}` + `/{controller}/{action}` for every method Play's `*` routes accepted.

**Technologies:** `labstack/echo/v4`, gorilla/csrf, Go stdlib `http.Server`
(`ReadHeaderTimeout` 10s, `Read`/`Write` 30s).

**Deployment:** `http.Server` behind systemd's `ExecStart`; nginx proxies :80/:443 to `http.port`
(8080 in production, 8081 on staging, 9001 for dev).

### 3.3. Request pipeline

**Name:** `website/web` — `App`, `Ctx`, `Result`, `Pages`

**Description:** The counterpart of Play's `ActionInvoker` + `Profile.Security` interceptors. Resolves
the session, the connected user, the profile check a route asks for (anonymous, logged in, or member of
an `admin` group — no category grants any more), flash keys and validation rejections; then renders,
redirects, or applies the 403/404/500 page. Also carries the shared services (`Cache`, `Captcha`,
`Mail`, `Robot`) so handlers never reach for globals, and the `Pages` interface so `web` does not import
`views` while `views` imports `web`. `Result` is the only shape a handler returns; `ResultBinary`
(`Content-Disposition: inline`) answers the captcha, and there is no streaming helper left, since
nothing served a file download.

**Technologies:** gorilla/sessions + gorilla/securecookie (signed cookie `strategyboard_session`),
gorilla/csrf, `website/i18n`, `website/validation`, `website/queries`.

### 3.4. Controllers

**Name:** `website/controllers` — one function per legacy action

**Description:** Application/user/scores/openttd/secure handlers, each declaring the profile its Play
`@Check` asked for. Behaviours the goldens pin live here: the anonymous bootstrap, flash translation
(D-3), the POST-only mutation routes, and the Members page whose subtitle counts the users that scored.
`controllers.Index` is the leaderboard-only page served at `/news`: Play's news column went with the
forum feature. The landing page `/` answers `controllers.OpenttdIndex`, so `/` and `/openttd` share one
action and the five-second cache keys it uses. Both urls are registered `open()`, so an anonymous
visitor gets them with no address in the session.

### 3.5. Admin CRUD module

**Name:** `website/crud` — generic `Handler` over entity metadata

**Description:** The Play CRUD module's replacement, mounted at `/admin`: 2 entities (`AdminUsers`,
`AdminUserGroups`), list + chooser index + show/edit/create/delete, field metadata
(text/longtext/password/number/date/boolean/relation-select), validation mirroring
`@Required`/`@MaxSize`, and legacy Hibernate naming. The chooser opens on the first type, which was
`AdminAttachments` under Play and is `AdminUsers` now. **`DeleteRow` replays Hibernate's cascades by
hand** (`cascadeSteps`, one transaction), because the legacy schema has no `ON DELETE CASCADE`: the only
chain left is `UserGroup`'s raw SQL `DELETE FROM Permission WHERE group_id = ?`, which keeps deleting a
group from failing on rows of the retired feature.

**Technologies:** GORM raw SQL for the cascades, templ views (`website/views/crud.templ`), `crud.css`
embedded from `website/assets`.

### 3.6. OpenTTD robot

**Name:** `website/robot` — `Supervisor` + `Service`

**Description:** Holds one admin connection per scenario, keyed by scenario id (the five entries are
Artic/Desertic/HighSpeed/Steam/Toyland, ids `{3,4,1,5,2}`, ports `base + 100*i`). Installs the service
pair (`ExternalGameService`, `ExternalUserService`) into the library's process-wide holder before any
rule is built, then registers the rules: `ExternalUsers`, `CompanyLifeCycle`,
`CompanyPasswordRemainder`, `ServerAnnouncer`, `TimerObjective(10)`, `Administration`,
`ExposeGameInfo`. `Service.SaveGame` writes one `PlayedGame` row plus one `PlayedGameScore` per
player, in a single transaction (`Store.SavePlayedGame`) and through the `writes` wait group — the
leaderboard's only writer, and the reason `AwaitPendingWrites` has something to wait for. It refuses a
game whose start date and map seed match the game already on the leaderboard, which is what a gameserver
whose restart never landed would otherwise re-score every ten game years. `TimerObjective.endGame` queues
`setting min_active_clients 1` first — the victory broadcast had set it to 0 so the weeks could run, and an
rcon setting survives the restart — so the sender's queue, drained before the socket closes, writes the
restore before the restart.
`Service.EndGame` then queues the rcon `restart`, waits for the sender's queue to drain, disconnects,
reconnects and records the date the next game begins; it then logs whether the reconnected robot published
an earlier clock.
`Startup`/`Restart`/`Shutdown` answer the `/openttd` buttons;
`StartupAll` opens the five connections at once (`openttd.autostart`) and `Watchdog` re-opens a scenario
whose listener loop has ended, which is the automatic connection's second half — the library's own loop
keeps a live server connected and retries a refused port every 5 s, so the tick only acts on a loop that
is gone. `Connections()` reports each scenario's port, whether its loop is reaching for it (`Running`, the
flag Java's `isConnected()` reads) and whether a game state has been published on it (`Live`); `/healthz`
renders that as `robots=<live>/<configured> retrying=<n>`. `Stop` +
`AwaitPendingWrites(5s)` close connections and finish an in-flight `saveGame()` before the process exits.

**Technologies:** the vendored `openttd-admin` packages (`admin`, `network/admin`, `network/core`,
`robot`, `robot/rule`, `gamescript`, `server`), admin password from `openttd.password`.

### 3.7. Vendored library

**Name:** `openttd-admin` — module `openttd-admin`

**Description:** A vendored Go port of `github.com/erenard/openttd-admin` (branch `go-port`), targeting
OpenTTD **15.3**: admin protocol (packets, wire format, events), the game client layer, the rule set,
the launcher, and the test harnesses (`FakeAdminServer` etc.). Stdlib only. Its module path is
unchanged, so the tree moved without import rewrites. Its 20 unit tests stay in the package dirs they
test (`network/admin/model_test.go` **must** stay in-tree: it is `package admin` and calls unexported
setters); its two live-server suites are relocated to `openttd-admin/test/admin/`, and that relocation is
part of every re-import (`openttd-admin/UPSTREAM.md`). Six edits are this repository's own, re-applied on
every re-import and listed in `openttd-admin/UPSTREAM.md`: `Socket.IsOpen()` answering false after
`Close()`, `NetworkSender.Run` draining its queue before the thread leaves, `NetworkAdmin.Shutdown`
joining the sender before closing the socket, timestamped logger lines, the game-event lines in
`TimerObjective` and `ExposeGameInfo`, and `TimerObjective.endGame` restoring `min_active_clients` to 1
before the restart. Together they are the reason a queued command — the rcon `restart`, and the setting
that precedes it — reaches the gameserver instead of dying in the queue.

### 3.8. Gamescript

**Name:** `openttd-admin/gamescript/admincmd` — `AdminCmd`

**Description:** The Squirrel script the dedicated servers load so the robot can issue commands and
read game state. `make gamescript` tars it into `gameserver/game/AdminCmd-v1.tar`, which the gameserver
the live gates use picks up.

### 3.9. Supporting services

**Name:** `website/mail`, `website/captcha`, `website/cache`, `website/i18n`, `website/config`, `website/db`, `website/models`,
`website/queries`

**Description:**
- `mail`: notifier bodies (welcome, forgotten password) written as format strings byte-for-byte behind one
  `Sender`; `mail.provider` picks the transport — `mock` keeps them in memory, `resend` posts to the Resend
  Email API, `smtp` talks to `mail.smtp`'s host:port.
- `captcha`: generates the PNG `/captcha` answers; entries expire from a TTL cache (`website/cache`).
- `cache`: the leaderboard cache Play had (`playerScores_<period>_<page>`).
- `i18n`: one merged message table — Play merged framework, module and app messages; key lookup is
  locked behaviour (D-3).
- `config`: key=value file with Play's key names, `%<frameworkid>.<key>` variants, and `SB_<KEY>`
  environment overrides (dots → underscores). Defaults reproduce Play's `getProperty(key, default)`.
- `db`: pool capped at `db.pool.maxSize` (30), idle connections kept, `ConnMaxLifetime` 1h; no
  `AutoMigrate`, ever.
- `models`/`queries`: exact legacy column names (PascalCase tables, camelCase columns, `<field>_id`
  foreign keys, the misspelled `achivement`), `bit(1)` scanned as a byte, and hand-written SQL for
  every aggregate Play expressed in HQL.

## 4. Data Stores

### 4.1. MariaDB `www` — primary database

**Type:** MariaDB (dump is 10.11, tables `utf8mb3`, connection `utf8mb4`; no ALTER anywhere)

**Purpose:** All application state. The binary reads and writes it through GORM and never runs DDL;
the schema belongs to the legacy database and the production dump owns the data.

**Key tables (13):** `User`, `UserGroup`, `Scenario`, `Game`, `PlayedGame` and `PlayedGameScore` are
mapped by `website/models`. `Permission`, `Category`, `Forum`, `Topic`, `Post`, `Attachment` and `Message`
are no longer mapped, but the database still holds them and their foreign keys, and no DDL removes them.

Notes that bite: `DATETIME` is stored to the second; `bit(1)` prints as a byte (`\0` false, `\x01`
true, a blank cell is *true*) — the mapped bit columns are `User.confirmed`, `User.active` and
`UserGroup.admin`; no `ON DELETE CASCADE` anywhere, so a `User` that legacy `Post`, `Attachment` or
`Message` rows point at cannot be deleted, and a `UserGroup` with members is refused through
`User.group_id`.

### 4.2. Scratch databases

**Type:** MariaDB `www_test` (unit suites, loaded from `website/test/dbtest/schema.sql` + fixtures) and
`www_staging` (the golden parity, boot and ladder gates, restored from the production dump)

**Purpose:** Isolation for tests. `-p 1` in `make test` is required because `dbtest` and `suites`
share `www_test` and `Reset` drops/recreates its tables. `schema.sql` still creates all 13 tables,
forum ones included, unmapped: the legacy `Permission` cascade and the refused deletes the CRUD suites
pin only exist while those tables do. Fixtures load no forum row; a suite that needs a legacy row writes
it with raw SQL (`legacyPostBy`, `legacyPermissionFor` in `website/test/suites`).

### 4.3. Filesystem — embedded assets only

**Type:** `website/assets/public/` embedded into the binary by `go:embed`; `/home/eric/www/upload` is the
legacy attachment directory, untracked and no longer read

**Purpose:** `/public/...` and `/images/...` are served from the embed (so there is no document root to
keep in sync, and no `Last-Modified`/`ETag`). The app writes no files: the forum feature's attachment
reads went with it, and `forum.attachments.path` is no longer a config key.

### 4.4. In-memory state

**Type:** Process memory (`website/cache`, captcha entries, `mail.Mock`, robot connections)

**Purpose:** Leaderboard caching, captcha answers with TTL, outbound mail when `mail.provider=mock`, and
the five admin connections plus their listener goroutines (which `/healthz` reports).

### 4.5. Test fixtures and oracle

**Type:** Files — `website/test/golden/` (39 captured responses), `website/test/dbtest/schema.sql` +
`fixtures.go`, `gameserver/openttd.cfg` + `gameserver/secrets.cfg`, `/home/eric/backup/mysql_dump-www-*.sql`

**Purpose:** The parity oracle and the deterministic fixtures the suites pin (ids restart at 1 per
test, like Play's fixtures). The clock is pinned with `SB_NOW` so leaderboard windows replay exactly.

## 5. External Integrations / APIs

| Service | Purpose | Integration method |
| --- | --- | --- |
| OpenTTD dedicated servers (5) | Game state, chat, leaderboard writes, start/stop | OpenTTD **admin** protocol over TCP (`base + 100` per scenario: 3977..4377 prod, 4977..5377 staging), password `openttd.password`, through `openttd-admin`. `openttd.autostart=true` opens all five at process start; `openttd.watchdog.interval` re-opens a connection whose loop ended |
| AdminCmd gamescript | Command channel inside each game | gamescript events over the admin connection; tar built by `make gamescript` |
| Resend Email API | Welcome and forgotten-password mail | `mail.provider`: `mock` (in-memory, dev/staging/gates), `smtp` (`mail.smtp`'s host:port), or `resend` — one HTTPS POST to `api.resend.com/emails` with `mail.api.key` as a Bearer credential and an `Idempotency-Key` per request (`website/deploy/mail.md`) |
| Bulma 1.0.4, Font Awesome 7.3.1 | CSS/icon framework | CDN links in templates (no vendored copies), so nginx's CSP must list `cdn.jsdelivr.net` in `style-src` and `font-src` |
| nginx | TLS termination, proxying, body limit, security headers | `website/deploy/nginx.conf`; `X-Forwarded-Proto` drives the cookie `Secure` flag and gorilla/csrf's TLS rules; `Content-Security-Policy` is set here, not by the binary |
| systemd | Process supervision | `website/deploy/strategyboard.service` (offline in this container — `website/test/boot/boot-test.sh` stands in for it) |
| `github.com/erenard/openttd-admin` | Upstream of the vendored library | re-import by `git archive` (recipe in `openttd-admin/UPSTREAM.md`), never edited in-tree |

## 6. Deployment & Infrastructure

**Where:** An OVH VPS running Debian 12, behind `www.strategyboard.net`. Its DNS zone lives at Gandi, where the
Resend DKIM/SPF/DMARC records are published for `account.strategyboard.net`, the sending domain (`website/deploy/mail.md`).
Development happens on this box inside the distrobox container `www` (Fedora 45); privileged ports (:80/:443)
cannot be bound there, so the nginx gate derives :8090/:8443 and binding the real ports is the host's job.

**Build:** `make build` → `CGO_ENABLED=0 go build -trimpath -tags netgo -ldflags="-s -w"` → a ~14 MB
static Linux binary with no libc, no runtime and no Go toolchain needed on the host. Assets are
embedded, so there is no document root to keep in sync.

**Install:** `sudo make install` puts the binary in `/usr/local/bin/strategyboard` and the unit in
`/etc/systemd/system/strategyboard.service`. Config at `/etc/strategyboard.conf` (0600, owned by
`eric`, because the unit runs as `User=eric`); optional `SB_*` overrides in `/etc/strategyboard.env`.
The deployment config carries `openttd.autostart=true`, where the five gameservers are already listening
on 3977..4377; leaving it off restores Play's behaviour, where only a moderator's start button connects.

**Mail:** the two notifier mails go to `mail.provider` — `mock` everywhere except production, where `resend`
posts each mail to the Resend Email API from `noreply@account.strategyboard.net`. The api key is `mail.api.key`
in `/etc/strategyboard.conf`, the same untracked 0600 file that carries the two secrets, so no credential lives
elsewhere and no mail service runs on the host. A send is one request with a 5s budget and no retry inside
`website/mail`; startup refuses `mail.provider=resend` without a key. `website/deploy/mail.md` covers the verified sending
domain, the quota and the failure mapping.

**Runtime limits:** `Restart=always`, `TimeoutStopSec=20`, `MemoryMax=200M`, `ProtectSystem=strict`,
`ProtectHome=read-only`, `PrivateTmp=yes`, `NoNewPrivileges=yes`, `RestrictAddressFamilies=AF_INET
AF_INET6`, `LimitNOFILE=4096`. Measured RSS with all five scenarios connected: 18.3 MiB.

**Shutdown:** SIGTERM ends the watchdog tick, closes the robot's admin connections — each one joins its
sender thread first, so a command still in the queue is written before its socket closes — waits up to 5s
for an in-flight `saveGame()`, then drains the HTTP server with a 10s budget — so a stop never reaches
SIGKILL, and no connection or tick survives the process.

**CI/CD:** No hosted pipeline in this repo. The gates are the ladder, run locally in a shell that
sourced `/home/eric/www/tools/env.sh`:

```
make all        # gen + lint (both modules) + vet (both modules) + test (-p 1) + build
make staging    # golden parity against www_staging
make nginx-test # nginx -t + 25 proxy checks
make boot-test  # installed binary + gameserver on 4977
make ladder     # dump restore + gameserver + robot round trip, dump restore again
```

**Monitoring & logging:** journald through systemd (`SyslogIdentifier=strategyboard`), `/healthz`
(`ok revision=<hash> modified=<bool> built=<commit time> robots=<live>/<configured> retrying=<n>
goroutines=<m>`) for nginx/liveness, for the goroutine-count assertions the gates make, and for naming the
commit a deployed binary was built from, and GORM's slow-query logger (500 ms threshold) on stderr.

## 7. Security Considerations

**Authentication:** Email + password login (`/login` → `SecureAuthenticate`), MD5 hashes from the
production dump verified for compatibility (a bcrypt rehash on success is a planned improvement, not
implemented). Registration is confirmed through a UUID link (`/signup/{uuid}`). A rememberme cookie is
HMAC-SHA1 signed with `application.secret` and valid for `secure.rememberme.duration` (30 days).

**Sessions:** Cookie `strategyboard_session`, gob-encoded and signed by gorilla/securecookie. Play's
`PLAY_SESSION` never parses here by design (D-15): every existing web session is invalidated at the
cutover. **An anonymous session is a real row** — a `VIEWER` GET puts `anonymous.email` (empty in
production) into the cookie, which resolves to User id 1.

**Authorization:** Per-route profiles, collapsed to three states by the forum removal: `VIEWER` passes
for any resolved address (the anonymous bootstrap included), `LOGGED` requires a session user, and
`administrator` requires membership of a group with `admin`. No `Permission` row is consulted any more —
the category grants (`accessLevel` 1..5) belonged to the forum feature — so `moderator` and
`administrator` in a non-admin group answer 403, and a route with no resolved user answers 403.
`ProfileReplyer` and `ProfilePoster` are gone; `ProfileModerator` and `ProfileAdministrator` remain
because the `/admin` mount and the legacy Secure checks still name them.

**CSRF:** gorilla/csrf on mutating requests. A TLS request needs an `Origin` or a same-origin `https`
`Referer`; plain http is exempted explicitly (`csrf.PlaintextHTTPRequest`). Templates put the token in
a hidden input, and `apptest.Post()` scrapes it — Play had no CSRF at all.

**Public probe:** `/healthz` sits outside the Secure pipeline, so it answers anonymously and sets no
session cookie. It reads no database; its build label publishes the commit the binary was built from
(`vcs.revision`, plus its dirty flag and time), which is a build detail rather than a secret.

**Transport:** TLS at nginx. `X-Forwarded-Proto` decides whether session, remember-me and CSRF cookies
carry `Secure`. Static-file serving rejects paths that walk out of the embedded tree.

**Response headers:** The binary sends none of its own — `website/web` and `website/webserver` write only
Content-Type, Location and Cache-Control — so the security headers are nginx's, in the host's server
block recorded by `website/deploy/nginx.conf`. Its `Content-Security-Policy` is what decides whether the
layout's Bulma and Font Awesome stylesheets load: `default-src 'self'` alone refuses them, and refuses
Font Awesome's webfonts too, since `font-src` falls back to `default-src` when undeclared. `style-src`
and `script-src` carry `'unsafe-inline'` because the burger toggle is an inline `<script>`
(`website/views/layout.go`) and a status row carries a `style="float: left;"` attribute
(`website/views/views.go`); images stay `'self'` — every icon is `/images/` from the embed and the captcha
is `/captcha`. `website/test/nginx/nginx-test.sh` pins the header, its presence on the 404 page (`always`), and
the jsDelivr entry in both directives. Vendoring the frameworks would drop `'unsafe-inline'` and the
third-party host, at the cost of re-capturing the goldens that pin the two CDN `<link>` lines.

**Secrets:** `application.secret` and `openttd.password` live only in the untracked config file
(0600); `website/conf/strategyboard.conf.example` is the committed template. systemd sandboxing keeps the
process read-only over the filesystem except `/home/` reads.

## 8. Development & Testing Environment

**Local setup:**
1. `. /home/eric/www/tools/env.sh` — puts Go 1.27 (`tools/go-1.27.4`) on PATH. **Required before any
   build command.**
2. `sudo tools/start-mariadb.sh` (no systemd in the container) — TCP 3306, databases `www`,
   `www_staging`, `www_test`, user `play`/`play`.
3. `cp website/conf/strategyboard.conf.example website/conf/strategyboard.conf` and fill the two secrets.
4. No runtime directory: the app reads no file of its own (`/home/eric/www/upload` is the legacy
   attachment dir and nothing opens it).
5. Dev launch: `SB_CONFIG=website/conf/strategyboard.conf bin/strategyboard --port 9001`
   (`SB_CONFIG` must be set, or `/etc/strategyboard.conf` wins when it exists). The dev config leaves
   `openttd.autostart` off, because no gameserver runs on this box; `SB_OPENTTD_AUTOSTART=1` plus a
   gameserver on the base port makes the process connect on its own.

**Testing frameworks:** Go's `go test`. Layout: in-package unit tests (`website/auth`, `website/captcha`,
`website/i18n`, `website/config`, the vendored packages), app-level suites in `website/test/suites` driven through
`apptest` (httptest + cookie jar + byte-level markup asserts against `website/test/golden/`), fixtures through
`dbtest`, the automatic connection in `website/test/robot` (five fake admin servers on the consecutive ports,
no database), live robot ladder in `website/test/integration/robot` (`SB_LADDER=1`), library live suites in
`openttd-admin/test/admin` (skip without a gameserver on 3977, pass with one). `make test` runs
`go test -p 1 ./website/... ./openttd-admin/...` — both prefixes, since the workspace root is not a module.

**Code quality:** `make fmt` (gofmt over every Go file, `templ fmt` over `website/views/*.templ`) and
`make lint` (gofmt's own check plus golangci-lint's standard set — errcheck, govet, ineffassign,
staticcheck, unused — on both modules, rules in `.golangci.yml`, the linter fetched by `go run` and
pinned in the Makefile), `go vet` on both modules, `templ generate` after view
edits (generated files are committed, so `make build` never runs the generator), the golden parity
diff as the behavioural quality gate. Python is stdlib-only (`golden-diff.py`, `make_tar.py`).

**Rules that must not be broken:** never edit a golden to make a test pass; `-p 1` stays required; every
lint/vet/test run names both packages (the workspace root resolves no `./...`, and skipping
`openttd-admin` drops the protocol coverage); `website/assets/public/` must stay beside
`website/assets/embed.go` (`go:embed` cannot reach upward).

## 9. Future Considerations / Roadmap

- **Password hashing:** transparent rehash from MD5 to bcrypt on successful login (non-destructive
  column reuse). Not implemented.
- **Orphaned forum rows:** the dump's `Forum`, `Category`, `Topic`, `Post`, `Attachment`, `Permission`
  and `Message` rows are untouched data of a feature the app no longer serves. They are visible only as
  refused deletes: a `User` carrying a legacy `Post`, `Attachment` or `Message` cannot be removed from
  `/admin/adminusers`. Dropping the tables would be a schema change, and `website/db` runs no DDL.
- **Unreachable handler:** `controllers.ExportScoresCSV` is dead code kept for parity (route order,
  D-4). It can be removed only together with the golden that pins the url's behaviour.
- **Schema cascades:** the legacy schema has no `ON DELETE CASCADE`; `website/crud` replays the one chain
  that survives by hand (`UserGroup` → `Permission`). Adding real cascades would be a schema change and
  is out of scope until the dump is migrated.
- **Systemd sandbox:** `DynamicUser=yes` becomes possible if the two secrets move out of the config
  file into `EnvironmentFile=/etc/strategyboard.env`.
- **Vendored library:** re-imports are deliberate syncs (`openttd-admin/UPSTREAM.md`), and the live-suite
  relocation must be repeated each time. An OpenTTD upgrade changes `network/constant/GameVersion`, so
  packet ids, the frequency mask table and `tcp_game.go` must be re-checked against the new version.
- **Cutover (Phase 6):** `website/deploy/cutover.md` is the ordered procedure — install, stop Play, start the
  unit, move nginx's upstream, smoke the public hostname.

## 10. Project Identification

**Project Name:** StrategyBoard (www.strategyboard.net)

**Repository URL:** `git@github.com:erenard/strategyboard.git` (checked out at `project_dir`, branch
`go-migration`)

**Primary Contact/Team:** Éric Renard

**Date of Last Update:** 2026-12-02

## 11. Glossary / Acronyms

| Term | Meaning |
| --- | --- |
| **Profile** | Play's role name a route's `@Check` asks for. Only `VIEWER` (anonymous allowed), `""` (LOGGED), `moderator` and `administrator` remain; `REPLYER` and `POSTER` went with the forum feature. |
| **accessLevel** | The `Permission` row's level for a (group, category) pair: 1 view, 2 reply, 3 post, 4 moderate, 5 administrate. Retired — nothing reads the table; authorization is anonymous / logged in / `UserGroup.admin`. |
| **Anonymous row** | User id 1 with an empty email. `anonymous.email` is put in the cookie on a `VIEWER` GET, which resolves to that row; production keeps the address empty, so an anonymous visitor reaches only the pages that allow `VIEWER`. |
| **Golden** | A captured response in `website/test/golden/`, the oracle the parity gate diffs against. Play's bytes wherever the forum feature never touched the page; the Go binary's own capture where the removal re-baselined it. Never edited to make a gate pass. |
| **Deviation** | An accepted difference from Play's behaviour, recorded in MIGRATION_PLAN.md and printed by `golden-diff.py` (e.g. D-4 route order, D-2 GET→405, D-3 flash translation, D-12 in-process robot, D-15 session format). |
| **Ladder** | The ordered gate sequence: `make all` → `staging` → `nginx-test` → `boot-test` → `ladder`. Also the robot's live integration test (`website/test/integration/robot`). |
| **Staging** | The gate run against `www_staging` on :8081 with gameservers on the parallel admin port set (4977..5377), so the Go robot never shares a port with Play's. |
| **Scenario** | An OpenTTD game the robot tracks: ids `{3,4,1,5,2}` = Artic, Desertic, HighSpeed, Steam, Toyland. Ports are `openttd.adminport.base + 100*i`. |
| **Admin connection** | The OpenTTD admin TCP connection the robot opens per scenario. Chat typed on it is relayed to admins as console text, **not** as a `ChatEvent` — so the rules cannot be driven from a live admin connection. |
| **AdminCmd** | The vendored gamescript that lets the robot issue commands and read game state. |
| **Supervisor** | `website/robot`: the map of scenario id → admin connection, with `Startup`/`Restart`/`Shutdown`/`Stop`, `AwaitPendingWrites`, and the automatic half — `StartupAll`/`Watchdog`. |
| **Autostart** | `openttd.autostart`: the process opens the five admin connections at startup instead of waiting for a moderator's start button. Off by default (Play never auto-started), on in `/etc/strategyboard.conf`. |
| **Watchdog** | `openttd.watchdog.interval`: how often the supervisor re-opens an automatic connection whose listener loop has ended. 0 means no tick; the library's own loop still keeps a live server connected and retries a refused port every 5 s. |
| **PlayedGame / PlayedGameScore** | One finished game and one score row per player — the leaderboard's data, written by `Service.SaveGame`. |
| **Bit** | `models.Bit`, the `bit(1)` column type: MariaDB returns `\0`/`\x01` (a blank cell is true); compare millis or order, never the string form. |
| **SB_<KEY>** | Environment override for a config key (dots → underscores). Must be a **full** value: `SB_DB` needs a whole `mysql://user:pass@host/name` URL. The harness's database knob is `SB_SQL_DB`, never `SB_DB`. |
| **SB_NOW** | Pins the clock the app reads, so leaderboard windows replay a golden captured at an instant. |
| **Framework id** | `--framework-id` selects the `%<id>.<key>` config variants (like Play's application mode); `dev` by default, `test` for the fixtures. |
| **Catch-all** | Legacy `* /{controller}` and `* /{controller}/{action}` routes Go still answers for every method Play accepted; unknown urls answer the 404 page. The two mutations Play declared as GET (`/openttd/start`, `/openttd/stop`) answer 405, and a POST-only route the catch-all cannot match (three segments) answers 404 to a GET — probe with `-X POST`. |
