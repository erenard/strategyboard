# Architecture Overview

This document is the fast path to understanding StrategyBoard's architecture. Read it before
navigating the code, and update it as the codebase evolves — it exists so an agent (or a person) can
contribute from day one without reading every file.

The application is **one static Go binary**: forums + an OpenTTD game leaderboard, serving the
MariaDB database the legacy Play Framework 1.7.1 app used. Play is retired (commit `e121741`, branch
`go-migration`); its final behaviour is pinned byte-for-byte by `test/golden/`, and the accepted
deviations are recorded in `/home/eric/.opencode/plan/MIGRATION_PLAN.md`. Operational rules for
working in this repo are in `AGENTS.md`; this file describes *what the system is*.

## 1. Project Structure

One source root (`src/`), one test root (`test/`). Unit tests sit in-package beside the source they
test; app-level suites, harnesses and gate scripts live under `test/`. Paths below are relative to
`project_dir` — this repository's root, wherever it is checked out.

```
project_dir/
├── src/                            # all application code, one Go module (`strategyboard`)
│   ├── cmd/strategyboard/main.go   # entry point: config, MariaDB, routes, robot, signals, shutdown
│   ├── webserver/                  # Echo route table mirroring conf/routes, static mounts, catch-all
│   ├── web/                        # request pipeline: Ctx, profile/Permission checks, flash,
│   │                               #   validation, redirects, the 403/404/500 pages
│   ├── controllers/                # one handler per legacy action (Application, Forums, Topics,
│   │                               #   Users, Messages, Attachments, Scores, Openttd, Secure)
│   ├── crud/                       # the /admin CRUD module: entity metadata, handler, hand-written cascades
│   ├── views/                      # templ templates (*.templ) + committed generated *_templ.go + data structs
│   ├── models/                     # 13 entities with exact column tags, TableName(), the bit(1) type
│   ├── queries/                    # every SQL replacement for Play's HQL (leaderboard, visible topics, counts)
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
│   ├── openttd/                    # VENDORED library, nested module `com.openttd` (see src/openttd/UPSTREAM.md)
│   └── gamescript/                 # VENDORED AdminCmd gamescript (main/info/version.nut + make_tar.py)
├── test/
│   ├── go/                         # app-level suites and harnesses
│   │   ├── suites/                 # 44 httptest suites (package suites_test), the ported Play suites
│   │   ├── apptest/                # the FunctionalTest replacement: request + cookie jar + markup asserts
│   │   ├── dbtest/                 # fixture loader + scratch database www_test + schema.sql
│   │   ├── integration/robot/      # the live robot ladder (opt-in, SB_LADDER=1)
│   │   └── openttd/admin/          # the library's two live-server suites + TestMain chdir to repo root
│   ├── golden/                     # the frozen Play oracle: 62 captured responses, never edited
│   ├── parity/                     # staging.sh, capture-go.sh, golden-diff.py — the golden parity gate
│   ├── nginx/                      # nginx-test.sh — proxy checks on derived unprivileged ports
│   ├── boot/                       # boot-test.sh — the systemd unit's behaviour without systemd
│   └── integration/                # ladder.sh — restores the dump, starts a gameserver, runs the robot ladder
├── conf/
│   ├── routes                      # legacy routing table, kept as REFERENCE (src/webserver mirrors its order)
│   ├── messages                    # legacy message table, kept as REFERENCE (src/i18n holds the merged copy)
│   ├── strategyboard.conf.example  # committed template for the config file
│   └── strategyboard.conf          # the filled-in config: UNTRACKED (secret key + gameserver password)
├── deploy/                         # deployment artifacts only: nginx.conf, strategyboard.service,
│                                   #   cutover.md, README.md
├── openttd/                        # gameserver rig: openttd.cfg + secrets.cfg are tracked; game/ (the built
│                                   #   gamescript tar), savegames and server logs are generated and ignored
├── Makefile                        # the only build interface: gen, vet, test, build, gamescript, the 4 gates
├── go.mod, go.sum                  # module `strategyboard`, replace com.openttd => ./src/openttd
├── README.md, AGENTS.md, ARCHITECTURE.md, .gitignore
└── upload/                         # untracked scratch dir (empty); attachments are read from
                                    #   forum.attachments.path, which is /home/eric/www/upload
```

Two module boundaries matter: the root module is `strategyboard`; `src/openttd/` is a **nested**
module (`com.openttd`), so `./...` from the root never enters it — `make vet` and `make test` run a
second ladder inside that directory.

## 2. High-Level System Diagram

```
[Browser] ── TLS ──▶ [nginx] ── proxy ──▶ [strategyboard: ONE Go binary] ── TCP ──▶ [MariaDB www]
  HTML in/out         X-Forwarded-Proto       │            GORM, reads/writes    13 tables, no DDL
                                              │
                                              │ OpenTTD admin protocol over TCP
                                              │ ports base + 100*i (3977..4377 prod; 4977..5377 staging)
                                              ▼
                                     [5 OpenTTD dedicated servers]
                                      └ AdminCmd gamescript (openttd/game/AdminCmd-v1.tar)

Side effects: filesystem reads (attachment files under forum.attachments.path), outbound SMTP (or
the in-memory mock), embedded static assets served from the binary. No SPA, no queue, no CDN API:
HTML is rendered server-side by templ, and the robot runs in-process.
```

Architectural boundaries worth respecting:

- **HTTP in, HTML out.** Every request goes through one route table (`src/webserver`) and one
  pipeline (`src/web`); handlers return a `Result` (render, redirect, 403, 404, binary) that the
  pipeline applies. There is no second entry point besides `/healthz`.
- **No DDL.** The binary never creates, alters or drops tables; `src/db` opens the legacy schema and
  hashes its column set (`SchemaFingerprint`) so an accidental migration shows up as a changed hash.
- **The robot is in-process, not a sidecar** (decision D-12). Protocol and rule code lives in the
  vendored library; `src/robot` is glue: the port table, the service implementations, the supervisor.
- **The gameserver is a separate process.** The robot speaks the OpenTTD *admin* protocol over TCP; it
  never joins a game as a client.

## 3. Core Components

### 3.1. Frontend

**Name:** Server-rendered web UI (no SPA)

**Description:** Bulma-styled HTML pages produced by templ: forums/categories/topics/posts, user
signup + profile, private messages, the leaderboard (`/scores`), the five OpenTTD server status boxes
(`/openttd`), and the `/admin` CRUD pages. Templates reproduce Play's markup byte-for-byte where the
goldens pin it (Bulma classes, `&nbsp;` literals, pagination slices). A few lines of inline vanilla JS
(navigation burger) and inline canvas/WebGL pages (`/html5/life`, `/html5/mandelbrot`, served through
the legacy catch-all — `conf/routes` never lists them explicitly) are kept verbatim. CSS/JS frameworks
are CDN links, not vendored.

**Technologies:** `a-h/templ` (generated `*_templ.go` committed; `make gen` regenerates), Bulma 1.0.4
+ Font Awesome 7.3.1 via CDN, embedded assets in `src/assets/public/`.

**Deployment:** Served by the same binary; nginx fronts it and adds no assets of its own (embedded
files have no mtime, so no `Last-Modified`/`ETag`).

### 3.2. HTTP service

**Name:** Route table + static file mount (`src/webserver`)

**Description:** Builds Echo's route table in the exact order `conf/routes` declares, because Play
resolved a request against the first matching route — that ordering is load-bearing (e.g.
`/scores/{period}` precedes `/scores/exportCSV`, so the export url renders a leaderboard page and
`controllers.ExportScoresCSV` stays unreachable, deviation D-4). Registers the CRUD module mounted at
`/admin`, the Secure actions (`/login`, `/logout`), static files (`/public`, `/images`,
`/favicon.ico`, `/robots.txt`, `/public/stylesheets/crud.css`), the Go-only `/healthz` probe, the
four legacy GETs that now answer 405 (`methodNotAllowed`), and the catch-all
`/{controller}` + `/{controller}/{action}` for every method Play's `*` routes accepted.

**Technologies:** `labstack/echo/v4`, gorilla/csrf, Go stdlib `http.Server`
(`ReadHeaderTimeout` 10s, `Read`/`Write` 30s).

**Deployment:** `http.Server` behind systemd's `ExecStart`; nginx proxies :80/:443 to `http.port`
(8080 in production, 8081 on staging, 9001 for dev).

### 3.3. Request pipeline

**Name:** `src/web` — `App`, `Ctx`, `Result`, `Pages`

**Description:** The counterpart of Play's `ActionInvoker` + `Profile.Security` interceptors. Resolves
the session, the connected user, the forum/category row a route argument names, the profile checks a
route asks for, `accessLevel`, flash keys and validation rejections; then renders, redirects, or
applies the 403/404/500 page. Also carries the shared services (`Cache`, `Captcha`, `Mail`, `Robot`)
so handlers never reach for globals, and the `Pages` interface so `web` does not import `views` while
`views` imports `web`.

**Technologies:** gorilla/sessions + gorilla/securecookie (signed cookie `strategyboard_session`),
gorilla/csrf, `src/i18n`, `src/validation`, `src/queries`.

### 3.4. Controllers

**Name:** `src/controllers` — one function per legacy action

**Description:** Forum/topic/message/user/scores/openttd/secure handlers, each declaring the profiles
its Play `@Check` asked for. Behaviours the goldens pin live here: the anonymous bootstrap, flash
translation (D-3), topic title from `topic.firstPost.subject`, attachment download (which answers 500
for a missing file, the legacy defect reproduced deliberately), and the POST-only mutation routes.

### 3.5. Admin CRUD module

**Name:** `src/crud` — generic `Handler` over entity metadata

**Description:** The Play CRUD module's replacement, mounted at `/admin`: 7 entities
(`AdminAttachments`, `AdminCategories`, `AdminForums`, `AdminPermissions`, `AdminTopics`,
`AdminUserGroups`, `AdminUsers`), list + chooser index + show/edit/create/delete, field metadata
(text/longtext/password/number/date/boolean/relation-select), validation mirroring
`@Required`/`@MaxSize`, and legacy Hibernate naming. **`DeleteRow` replays Hibernate's cascades by
hand** (`cascadeSteps`, deepest first, one transaction), because the legacy schema has no
`ON DELETE CASCADE`.

**Technologies:** GORM raw SQL for the cascades, templ views (`src/views/crud.templ`), `crud.css`
embedded from `src/assets`.

### 3.6. OpenTTD robot

**Name:** `src/robot` — `Supervisor` + `Service`

**Description:** Holds one admin connection per scenario, keyed by scenario id (the five entries are
Artic/Desertic/HighSpeed/Steam/Toyland, ids `{3,4,1,5,2}`, ports `base + 100*i`). Installs the service
pair (`ExternalGameService`, `ExternalUserService`) into the library's process-wide holder before any
rule is built, then registers the rules: `ExternalUsers`, `CompanyLifeCycle`,
`CompanyPasswordRemainder`, `ServerAnnouncer`, `TimerObjective(10)`, `Administration`,
`ExposeGameInfo`. `Service.SaveGame` writes one `PlayedGame` row plus one `PlayedGameScore` per
player — the leaderboard's only writer. `Startup`/`Restart`/`Shutdown` answer the `/openttd` buttons;
`Stop` + `AwaitPendingWrites(5s)` close connections and finish an in-flight `saveGame()` before the
process exits.

**Technologies:** the vendored `com.openttd` packages (`admin`, `network/admin`, `network/core`,
`robot`, `robot/rule`, `gamescript`, `server`), admin password from `openttd.password`.

### 3.7. Vendored library

**Name:** `src/openttd` — module `com.openttd`

**Description:** A vendored Go port of `github.com/erenard/openttd-admin` (branch `go-port`), targeting
OpenTTD **15.3**: admin protocol (packets, wire format, events), the game client layer, the rule set,
the launcher, and the test harnesses (`FakeAdminServer` etc.). Stdlib only. Its module path is
unchanged, so the tree moved without import rewrites. Its 20 unit tests stay in the package dirs they
test (`network/admin/model_test.go` **must** stay in-tree: it is `package admin` and calls unexported
setters); its two live-server suites are relocated to `test/go/openttd/admin/`, and that relocation is
part of every re-import (`src/openttd/UPSTREAM.md`).

### 3.8. Gamescript

**Name:** `src/gamescript` — `AdminCmd`

**Description:** The Squirrel script the dedicated servers load so the robot can issue commands and
read game state. `make gamescript` tars it into `openttd/game/AdminCmd-v1.tar`, which the gameserver
the live gates use picks up.

### 3.9. Supporting services

**Name:** `src/mail`, `src/captcha`, `src/cache`, `src/i18n`, `src/config`, `src/db`, `src/models`,
`src/queries`

**Description:**
- `mail`: notifier bodies (welcome, forgotten password) written as format strings byte-for-byte;
  `mail.smtp=mock` keeps them in memory, anything else is a real SMTP host:port.
- `captcha`: generates the PNG `/captcha` answers; entries expire from a TTL cache (`src/cache`).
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

**Key tables (13):** `User`, `UserGroup`, `Permission`, `Category`, `Forum`, `Topic`, `Post`,
`Attachment`, `Message`, `Scenario`, `Game`, `PlayedGame`, `PlayedGameScore`.

Notes that bite: `DATETIME` is stored to the second; `bit(1)` prints as a byte (`\0` false, `\x01`
true, a blank cell is *true*, `NULL` false for `hidden`/`locked`); `Topic` has no label column (pages
title a topic from `Post.subject`); no `ON DELETE CASCADE` anywhere.

### 4.2. Scratch databases

**Type:** MariaDB `www_test` (unit suites, loaded from `test/go/dbtest/schema.sql` + fixtures) and
`www_staging` (the golden parity, boot and ladder gates, restored from the production dump)

**Purpose:** Isolation for tests. `-p 1` in `make test` is required because `dbtest` and `suites`
share `www_test` and `Reset` drops/recreates its tables.

### 4.3. Filesystem — forum attachments

**Type:** Directory, read-only for the app (`forum.attachments.path`, production
`/home/eric/www/upload`)

**Purpose:** Attachment files opened by `/attachments/{id}`. The app never writes: `Attachment` rows
are entity rows written by the admin CRUD.

### 4.4. In-memory state

**Type:** Process memory (`src/cache`, captcha entries, `mail.Mock`, robot connections)

**Purpose:** Leaderboard caching, captcha answers with TTL, outbound mail when `mail.smtp=mock`, and
the five admin connections plus their listener goroutines (which `/healthz` reports).

### 4.5. Test fixtures and oracle

**Type:** Files — `test/golden/` (62 captured responses, frozen), `test/go/dbtest/schema.sql` +
`fixtures.go`, `openttd/openttd.cfg` + `openttd/secrets.cfg`, `/home/eric/backup/mysql_dump-www-*.sql`

**Purpose:** The parity oracle and the deterministic fixtures the suites pin (ids restart at 1 per
test, like Play's fixtures). The clock is pinned with `SB_NOW` so leaderboard windows replay exactly.

## 5. External Integrations / APIs

| Service | Purpose | Integration method |
| --- | --- | --- |
| OpenTTD dedicated servers (5) | Game state, chat, leaderboard writes, start/stop | OpenTTD **admin** protocol over TCP (`base + 100` per scenario: 3977..4377 prod, 4977..5377 staging), password `openttd.password`, through `com.openttd` |
| AdminCmd gamescript | Command channel inside each game | gamescript events over the admin connection; tar built by `make gamescript` |
| SMTP | Welcome and forgotten-password mail | `mail.smtp` (host:port) or `mock` (in-memory) |
| Bulma 1.0.4, Font Awesome 7.3.1 | CSS/icon framework | CDN links in templates (no vendored copies) |
| nginx | TLS termination, proxying, body limit | `deploy/nginx.conf`; `X-Forwarded-Proto` drives the cookie `Secure` flag and gorilla/csrf's TLS rules |
| systemd | Process supervision | `deploy/strategyboard.service` (offline in this container — `test/boot/boot-test.sh` stands in for it) |
| `github.com/erenard/openttd-admin` | Upstream of the vendored library | re-import by `git archive` (recipe in `src/openttd/UPSTREAM.md`), never edited in-tree |

## 6. Deployment & Infrastructure

**Where:** On-premise host behind `www.strategyboard.net`. Everything in this workspace runs inside
the distrobox container `www` (Fedora 45); privileged ports (:80/:443) cannot be bound there, so the
nginx gate derives :8090/:8443 and binding the real ports is the host's job.

**Build:** `make build` → `CGO_ENABLED=0 go build -trimpath -tags netgo -ldflags="-s -w"` → a ~14 MB
static Linux binary with no libc, no runtime and no Go toolchain needed on the host. Assets are
embedded, so there is no document root to keep in sync.

**Install:** `sudo make install` puts the binary in `/usr/local/bin/strategyboard` and the unit in
`/etc/systemd/system/strategyboard.service`. Config at `/etc/strategyboard.conf` (0600, owned by
`eric`, because the unit runs as `User=eric`); optional `SB_*` overrides in `/etc/strategyboard.env`.

**Runtime limits:** `Restart=always`, `TimeoutStopSec=20`, `MemoryMax=200M`, `ProtectSystem=strict`,
`ProtectHome=read-only`, `PrivateTmp=yes`, `NoNewPrivileges=yes`, `RestrictAddressFamilies=AF_INET
AF_INET6`, `LimitNOFILE=4096`. Measured RSS with all five scenarios connected: 18.3 MiB.

**Shutdown:** SIGTERM closes the robot's admin connections, waits up to 5s for an in-flight
`saveGame()`, then drains the HTTP server with a 10s budget — so a stop never reaches SIGKILL.

**CI/CD:** No hosted pipeline in this repo. The gates are the ladder, run locally in a shell that
sourced `/home/eric/www/tools/env.sh`:

```
make all        # gen + vet (both modules) + test (-p 1) + build
make staging    # golden parity against www_staging
make nginx-test # nginx -t + 20 proxy checks
make boot-test  # installed binary + gameserver on 4977
make ladder     # dump restore + gameserver + robot round trip, dump restore again
```

**Monitoring & logging:** journald through systemd (`SyslogIdentifier=strategyboard`), `/healthz`
(`ok goroutines=<n>`) for nginx/liveness and for the goroutine-count assertions the gates make, GORM's
slow-query logger (500 ms threshold) on stderr.

## 7. Security Considerations

**Authentication:** Email + password login (`/login` → `SecureAuthenticate`), MD5 hashes from the
production dump verified for compatibility (a bcrypt rehash on success is a planned improvement, not
implemented). Registration is confirmed through a UUID link (`/signup/{uuid}`). A rememberme cookie is
HMAC-SHA1 signed with `application.secret` and valid for `secure.rememberme.duration` (30 days).

**Sessions:** Cookie `strategyboard_session`, gob-encoded and signed by gorilla/securecookie. Play's
`PLAY_SESSION` never parses here by design (D-15): every existing web session is invalidated at the
cutover. **An anonymous session is a real row** — a `VIEWER` GET puts `anonymous.email` (empty in
production) into the cookie, which resolves to User id 1.

**Authorization:** Per-route profiles (`anonymous`/`""`/`replyer`/`poster`/`moderator`/`administrator`)
resolved against a `Permission` row's `accessLevel` for the request's category (1 view, 2 reply, 3
post, 4 moderate, 5 administrate); a group with `admin` bypasses the table. A missing forum row answers
404 inside the check; a missing grant answers 403. Topic visibility is per category.

**CSRF:** gorilla/csrf on mutating requests. A TLS request needs an `Origin` or a same-origin `https`
`Referer`; plain http is exempted explicitly (`csrf.PlaintextHTTPRequest`). Templates put the token in
a hidden input, and `apptest.Post()` scrapes it — Play had no CSRF at all.

**Transport:** TLS at nginx. `X-Forwarded-Proto` decides whether session, remember-me and CSRF cookies
carry `Secure`. Static-file serving rejects paths that walk out of the embedded tree.

**Secrets:** `application.secret` and `openttd.password` live only in the untracked config file
(0600); `conf/strategyboard.conf.example` is the committed template. systemd sandboxing keeps the
process read-only over the filesystem except `/home/` reads.

## 8. Development & Testing Environment

**Local setup:**
1. `. /home/eric/www/tools/env.sh` — puts Go 1.27 (`tools/go-1.27.4`) on PATH. **Required before any
   build command.**
2. `sudo tools/start-mariadb.sh` (no systemd in the container) — TCP 3306, databases `www`,
   `www_staging`, `www_test`, user `play`/`play`.
3. `cp conf/strategyboard.conf.example conf/strategyboard.conf` and fill the two secrets.
4. Runtime dirs must exist: `/home/eric/www/upload` (and `/home/eric/www/upload/test` for
   `--framework-id test`).
5. Dev launch, from `project_dir`: `SB_CONFIG=./conf/strategyboard.conf bin/strategyboard --port 9001`
   (`SB_CONFIG` must be set, or `/etc/strategyboard.conf` wins when it exists).

**Testing frameworks:** Go's `go test`. Layout: in-package unit tests (`src/auth`, `src/captcha`,
`src/i18n`, the vendored packages), app-level suites in `test/go/suites` driven through `apptest`
(httptest + cookie jar + byte-level markup asserts against `test/golden/`), fixtures through `dbtest`,
live robot ladder in `test/go/integration/robot` (`SB_LADDER=1`), library live suites in
`test/go/openttd/admin` (skip without a gameserver on 3977, pass with one). `make test` runs
`go test -p 1 ./...` plus the nested module.

**Code quality:** `gofmt` (must be clean), `go vet` on both modules, `templ generate` after view
edits (generated files are committed, so `make build` never runs the generator), the golden parity
diff as the behavioural quality gate. Python is stdlib-only (`golden-diff.py`, `make_tar.py`).

**Rules that must not be broken:** never edit a golden to make a test pass; `-p 1` stays required; the
nested module needs its own vet/test run; `src/assets/public/` must stay beside `src/assets/embed.go`
(`go:embed` cannot reach upward).

## 9. Future Considerations / Roadmap

- **Password hashing:** transparent rehash from MD5 to bcrypt on successful login (non-destructive
  column reuse). Not implemented.
- **Attachment downloads:** the dump's 96 `Attachment` rows point at files that do not exist, and the
  handler never checks — `/attachments/{id}` answers 500 (the legacy defect, kept on purpose). Fixing
  it changes golden responses and needs a recorded deviation.
- **Unreachable handler:** `controllers.ExportScoresCSV` is dead code kept for parity (route order,
  D-4). It can be removed only together with the golden that pins the url's behaviour.
- **Schema cascades:** the legacy schema has no `ON DELETE CASCADE`; `src/crud` replays them by hand.
  Adding real cascades would be a schema change and is out of scope until the dump is migrated.
- **Systemd sandbox:** `DynamicUser=yes` becomes possible if the two secrets move out of the config
  file into `EnvironmentFile=/etc/strategyboard.env`.
- **Vendored library:** re-imports are deliberate syncs (`src/openttd/UPSTREAM.md`), and the live-suite
  relocation must be repeated each time. An OpenTTD upgrade changes `network/constant/GameVersion`, so
  packet ids, the frequency mask table and `tcp_game.go` must be re-checked against the new version.
- **Cutover (Phase 6):** `deploy/cutover.md` is the ordered procedure — install, stop Play, start the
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
| **Profile** | Play's role name a route's `@Check` asks for: `VIEWER` (anonymous allowed), `""` (LOGGED), `REPLYER`, `POSTER`, `moderator`, `administrator`. |
| **accessLevel** | A `Permission` row's level for a (group, category) pair: 1 view, 2 reply, 3 post, 4 moderate, 5 administrate. `UserGroup.admin` bypasses the table. |
| **Anonymous row** | User id 1 with an empty email. `anonymous.email` is put in the cookie on a `VIEWER` GET; production keeps it empty, which is why anonymous visitors only reach pages their group's `Permission` grants. |
| **Golden** | A response Play produced before retirement, captured in `test/golden/`. The oracle the parity gate diffs against; frozen, never edited. |
| **Deviation** | An accepted difference from Play's behaviour, recorded in MIGRATION_PLAN.md and printed by `golden-diff.py` (e.g. D-4 route order, D-2 GET→405, D-3 flash translation, D-12 in-process robot, D-15 session format). |
| **Ladder** | The ordered gate sequence: `make all` → `staging` → `nginx-test` → `boot-test` → `ladder`. Also the robot's live integration test (`test/go/integration/robot`). |
| **Staging** | The gate run against `www_staging` on :8081 with gameservers on the parallel admin port set (4977..5377), so the Go robot never shares a port with Play's. |
| **Scenario** | An OpenTTD game the robot tracks: ids `{3,4,1,5,2}` = Artic, Desertic, HighSpeed, Steam, Toyland. Ports are `openttd.adminport.base + 100*i`. |
| **Admin connection** | The OpenTTD admin TCP connection the robot opens per scenario. Chat typed on it is relayed to admins as console text, **not** as a `ChatEvent` — so the rules cannot be driven from a live admin connection. |
| **AdminCmd** | The vendored gamescript that lets the robot issue commands and read game state. |
| **Supervisor** | `src/robot`: the map of scenario id → admin connection, with `Startup`/`Restart`/`Shutdown`/`Stop` and `AwaitPendingWrites`. |
| **PlayedGame / PlayedGameScore** | One finished game and one score row per player — the leaderboard's data, written by `Service.SaveGame`. |
| **Bit** | `models.Bit`, the `bit(1)` column type: MariaDB returns `\0`/`\x01` (a blank cell is true); compare millis or order, never the string form. |
| **SB_<KEY>** | Environment override for a config key (dots → underscores). Must be a **full** value: `SB_DB` needs a whole `mysql://user:pass@host/name` URL. The harness's database knob is `SB_SQL_DB`, never `SB_DB`. |
| **SB_NOW** | Pins the clock the app reads, so leaderboard windows replay a golden captured at an instant. |
| **Framework id** | `--framework-id` selects the `%<id>.<key>` config variants (like Play's application mode); `dev` by default, `test` for the fixtures. |
| **Catch-all** | Legacy `* /{controller}` and `* /{controller}/{action}` routes Go still answers for every method Play accepted; unknown urls answer the 404 page. The four mutations Play declared as GET answer 405, and a POST-only route the catch-all cannot match (three segments) answers 404 to a GET — probe with `-X POST`. |
