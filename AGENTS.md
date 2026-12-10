# AGENTS.md

## What this is

**StrategyBoard** (www.strategyboard.net) — OpenTTD game leaderboard, server status boxes, member
accounts and an `/admin` CRUD console, in Go. One static
binary (`website/cmd/strategyboard`): Echo + GORM on MariaDB, templ views (`website/views/*.templ`), static
assets embedded from `website/assets/public/`, and the OpenTTD robot in process through the vendored
`openttd-admin` library (`openttd-admin/`, its own module — see `openttd-admin/UPSTREAM.md`). The gamescript
is `openttd-admin/gamescript/admincmd/`.

The repository is a **monorepo of two packages**, `openttd-admin/` and `website/`, each its own Go module
and joined by the `go.work` at the root; the workspace root is not a module, so a command run there names
the packages (`go test ./website/... ./openttd-admin/...`). Tests sit where the code is: unit tests
in-package beside the source they test (including in the vendored library), each package's own suites under
its `test/` (`website/test/` holds the app suites, harnesses, gate scripts and the golden oracle;
`openttd-admin/test/admin/` the library's two live-server suites). `gameserver/` at the root is the
dedicated server's home, not a package. The legacy Play Framework 1.7.1 app
was retired here; `website/test/golden/` pins its final behaviour and `MIGRATION_PLAN.md`
(`/home/eric/.opencode/plan/MIGRATION_PLAN.md`) records the plan and the accepted deviations. The forum
feature (categories, forums, topics, posts, attachments, private messages) was removed on branch
`forum-removal`: its routes, controllers, views, queries, message keys and admin entities are gone, and
the database keeps its forum tables as orphaned data — **no DDL, anywhere**.
`ARCHITECTURE.md` (repo root) is the architecture overview — structure, components, data stores,
integrations, deployment, security, glossary; read it before navigating the code, and update it as the
code evolves.

## Setup (things that are gitignored but required)

- **Source the toolchain env before any build command**: `. /home/eric/www/tools/env.sh` — puts Go 1.27
  (`tools/go-1.27.4`, `GOPATH=/home/eric/www/tools/gopath`) on PATH.
- **`website/conf/strategyboard.conf` is not committed** — copy `website/conf/strategyboard.conf.example` and fill in
  `application.secret` and `openttd.password`. Without it nothing starts. In deployment the file lives at
  `/etc/strategyboard.conf`.
- Requires MariaDB with a `www` database and a `play` user (`db=mysql://play:play@localhost/www`). No
  systemd in the container: start it with `sudo tools/start-mariadb.sh` (TCP 3306). The gates restore
  the production dump `/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql` (MariaDB 10.11,
  `utf8mb3`, 13 tables — 6 of them mapped, the forum ones orphaned — 1558 users, 227 topics, 711 posts,
  33429 `PlayedGame`; the dump carries `DROP TABLE` + `CREATE TABLE`, so a restore rebuilds the schema).
  Scratch databases: `www_test` (unit suites), `www_staging` (gates). `website/test/dbtest/schema.sql` creates
  the same 13 tables, forum ones included: the legacy `Permission` cascade and the refused deletes the
  CRUD suites pin only exist while those tables do, and fixtures load no forum row — a suite needing one
  writes it with raw SQL (`legacyPostBy`, `legacyPermissionFor`).
- No runtime directory is needed: the app reads no file of its own. `/home/eric/www/upload` is the
  legacy attachment directory and nothing opens it.
- `website/assets/public/` is the embedded asset tree (`website/assets/embed.go`, `go:embed all:public`) —
  **never delete it**, the build breaks. It sits beside the Go file that embeds it because `go:embed`
  cannot reach upward; the embedded FS keys stay `public/images/...` and `public/robots.txt`, so the
  `/public/...` urls pinned by the goldens are unaffected. `website/assets/crud.css` is the CRUD module's
  stylesheet, copied because `go:embed` refuses symlinked files.
- `gameserver/` at the repository root is the dedicated server's home: `gameserver/openttd.cfg` +
  `gameserver/secrets.cfg` are the config the live tests use and the only tracked files there; the gamescript
  tar, savegames and server logs under it are generated. The library package is `openttd-admin/`, so this
  directory is named `gameserver/` and not `openttd/`.

## Commands

Always from `strategyboard/` in a shell that sourced `tools/env.sh`. The ladder is
`make all` (gen lint vet test build) → `make staging` → `make nginx-test` → `make boot-test` → `make ladder`.

- **`make lint` checks the tree, `make fmt` fixes it.** `lint` is `gofmt -l` plus golangci-lint's
  standard set (errcheck, govet, ineffassign, staticcheck, unused) on both packages; the rules and why
  the set stays narrow are in `.golangci.yml`, which needs its `!.golangci.yml` exception in `.gitignore`
  (the repo ignores every dotfile). `fmt` is `gofmt -w` over every Go file and `templ fmt` over
  `website/views/*.templ`. Two things to keep in mind:
  - gofmt and `templ fmt` walk directories, so one run from the root covers `openttd-admin` too, but
    golangci-lint is package driven and the workspace root resolves no `./...`: it runs once per package,
    the second inside `openttd-admin` with `-c ../.golangci.yml` so the two ladders cannot drift.
    `make vet` and `make test` name both prefixes for the same reason.
  - The linter is fetched with `go run $(LINTPKG)` (pinned in the Makefile, cached under
    `tools/gopath`), never installed — same pattern as `TEMPL`. The variable is `LINTPKG`, not `LINT`:
    GNU make defines a built-in `LINT` for the C implicit rules, and `?=` leaves a built-in in place.
  - An ignored error is written as `_ = …` or `defer func() { _ = … }()`, not `//nolint`: errcheck
    accepts the blank assignment, and the comment says why the failure is not actionable.
  - `templ fmt` re-indents template text and normalises attribute spacing, but what it renders is what
    it rendered before: `make fmt && make gen` leaves `website/test/golden/` byte-identical (checked by
    `make staging`).
- Dev launch: `SB_CONFIG=website/conf/strategyboard.conf bin/strategyboard --port 9001`.
  **`SB_CONFIG` must be set**: without it `defaultConfPath()` uses `/etc/strategyboard.conf` when that
  file exists, so a deployment config left in `/etc/` silently points the dev server at the staging
  database and staging admin ports. `/etc/strategyboard.conf` is deliberately absent on this box.
  Flags: `--conf`, `--port`, `--framework-id test` (selects the `%test.*` keys). `/healthz` answers
  `ok revision=<hash> modified=<bool> built=<commit time> robots=<live>/<configured> retrying=<n> goroutines=<m>`:
  the build label after `ok` is the commit Go records in the binary's buildinfo at build time, so `make
  build` names HEAD and an uncommitted tree says `modified=true`, while a binary built outside a repository
  (and every test binary) answers `revision=unknown`. `goroutines=` stays the last field, which is what
  boot-test.sh extracts with `${...##*goroutines=}`. SIGTERM shuts down gracefully.
- **`SB_<KEY>` overrides must be full values.** `SB_DB` replaces the `db` key verbatim, so it must carry
  a whole `mysql://user:pass@host/name` URL; a bare database name fails at startup with `invalid DSN:
  missing the slash separating the database name`. The harness database knob is therefore `SB_SQL_DB`
  (scripts restore that scratch database), never `SB_DB`.
- **TLS POSTs need an `Origin` or a same-origin `https` `Referer`.** gorilla/csrf enforces that on a
  mutating request whose forwarded scheme is https; plain http is exempted by `auth.Manager.Middleware`
  marking the request with `csrf.PlaintextHTTPRequest`. A bare curl POST over TLS answers 403, and the
  app log carries gorilla's reason (`referer not supplied`, `referer invalid`). Cookies carry `Secure`
  only when `X-Forwarded-Proto` (or `r.TLS`) says https.
- `make gamescript` must run with `gameserver/game/` existing (the Makefile creates it): `openttd-admin/gamescript/admincmd/`'s
  `make_tar.py` `mv`s the tar into that directory, and without it `mv` renames the tar *to*
  `gameserver/game` and the gameserver finds no script.
- `openttd.adminport.base` (default 3977) sets the robot's five admin ports, base + 100 per entry.
  Staging uses 4977 so the Go robot never opens a port another server holds.
- `openttd.autostart` (default false) makes the process open those five admin connections at startup
  instead of waiting for a moderator's `/openttd/start` button; `openttd.watchdog.interval` (default 30s,
  0 = off) re-opens a connection whose listener loop ended. Play had neither. `/etc/strategyboard.conf`
  turns autostart on, where the five gameservers already listen; the dev config leaves it off, so a dev run
  on this box retries no refused port. `/healthz` answers `ok revision=<hash> robots=<live>/<configured> retrying=<n> goroutines=<m>`:
  `<live>` is the gameservers that published a state (so their box is not "Server is down :("), `retrying` is
  the loops reaching for ports nothing answers.
- `log.level` (Go-only, `SB_LOG_LEVEL`: "trace", "debug", "info", "warn", "error", "off") is the threshold
  of the robot's logger (`openttd-admin/util`), applied in `main.go` through `util.SetLevel`; an
  unrecognised value keeps INFO and an empty key keeps the library's default. Play configured log4j in
  `application.conf` instead of through a property, and the port's logger lines now carry a timestamp, so
  a game that ended or restarted can be read off journald without rebuilding the binary.
- nginx is installed here (1.30.7). **Privileged ports cannot be bound in this container**: root lives
  in a non-init user namespace, so `bind(:80)` answers EACCES even as root. `make nginx-test` runs
  `website/test/nginx/nginx-test.sh`, which derives a copy listening on :8090/:8443 (throwaway certificate) and
  drives 25 checks through the proxy; binding :80/:443 is the host's job.
- **The CSP is nginx's, not the binary's**: the app sends no security header at all, so `website/deploy/nginx.conf` is
  where `Content-Security-Policy` lives. It must list `cdn.jsdelivr.net` in `style-src` **and** `font-src`, or
  the layout's Bulma and Font Awesome stylesheets are refused in the browser (`font-src` falls back to
  `default-src`, and the webfonts resolve against the CSS's own URL). `style-src` and `script-src` need
  `'unsafe-inline'` for the inline burger toggle and the `style="float: left;"` attribute. Needs `always` to
  cover the app's 403/404 pages, and must stay at server level: nginx does not merge `add_header` across levels.
- **`make staging` is the golden parity gate** (`website/test/parity/staging.sh`): Go alone against `www_staging`,
  diffed against the committed `website/test/golden/` — Play's responses captured 2026-11-29, now frozen. It
  starts the binary on :8081 when nothing listens there (`SB_BIN`, `SB_GO_CONF` name it — default
  `/tmp/opencode/stg-go.conf`) and stops it again on exit. `SB_NOW` pins the clock the oracle was
  captured at; `SB_STAGING=1` records the live gameserver's OpenTTD pages as deviations.
- **`make ladder` is the live integration ladder** (`website/test/integration/ladder.sh`): restores the dump, derives its
  config from the staging one with `openttd.adminport.base` on the gameserver it starts from
  `gameserver/openttd.cfg` (**no `-t`**: the library's protocol suite pins the cfg's 1950 start year), runs
  `go test ./website/test/integration/robot/`, restores again. `TestRoundTripThroughAdminPackets` drives the leaderboard
  round trip through `server.FakeAdminServer` — **chat typed on an admin connection is relayed to admins
  as console text, not as a `ChatEvent`**, so the rules cannot be driven from a live admin connection; a
  real game client is out of reach (the vendored client does not answer OpenTTD 15.3's
  `PACKET_SERVER_AUTHENTICATION_REQ`, and the app never joined one).
  `TestLiveServerConnectionAndDegradation` covers the live half: connection, published state, a refused
  port, the gameserver dying (`SB_LADDER_SERVER_PID`), and goroutines returning to baseline.
- `website/test/boot/boot-test.sh` is the process-level stand-in for `systemctl start`/`stop` (systemd runs offline
  in this container); it launches the *installed* binary (`sudo make install` first) with `SB_CONF` and
  needs a gameserver behind `SB_ADMIN_PORT` (4977) whose console log shows `has connected`. It runs the
  automatic connection by default (`SB_AUTOSTART=1`, `SB_WATCHDOG_INTERVAL=2`): the gameserver must log the
  admin connection **before any request is made**, `/healthz` must read `robots=1/5`, a `stop/3` must drop it
  to `0/5`, and the tick must bring it back to `1/5` and log a second `has connected`. `SB_AUTOSTART=0`
  checks the legacy path, where only the start button connects.
  `website/deploy/cutover.md` is the ordered Phase 6 procedure — install, stop Play on the production host,
  start the unit, move nginx's upstream, smoke the public hostname.
- `tags` at the repo root is generated ctags output, untracked and gitignored — do not read or edit it.

## Tests

- Unit tests are colocated with the source they test, **in-package** (`package auth`, `package captcha`,
  `package i18n`, and the vendored packages): `website/auth/auth_test.go`, `website/captcha/captcha_test.go`,
  `website/i18n/i18n_test.go`. App-level suites and harnesses are flat under `website/test/`: `website/test/suites`
  (httptest, `package suites_test`), `website/test/apptest` (the harness), `website/test/dbtest` (fixture loader +
  scratch database `www_test`), `website/test/integration/robot` (the ladder, `SB_LADDER=1`),
  `openttd-admin/test/admin` (the library's two live-server suites), and `website/test/robot` (the automatic
  connection: `StartupAll`, the leak guard, the refused-port case, the watchdog's reconnect, and the
  endgame's rcon `restart` reaching the wire — driven by five fake admin servers on
  5977/6077/6177/6277/6377, no database and no gameserver; the listener decodes the frames it read, so
  the command is observable).
- `make test` runs `go test -p 1 ./website/... ./openttd-admin/...`: both prefixes are needed, because
  the workspace root is not a module and resolves no `./...` of its own.
  **-p 1 is required** — `website/test/dbtest` and `website/test/suites` share the one scratch database, whose
  tables `Reset` drops and recreates; a second package rebuilding the schema while another is mid-`Load`
  raises Error 1050 and desyncs the ids the assertions pin. A ladder naming only `website/` silently drops
  the library's protocol coverage, and the vendored suites open sockets too, so serialization protects them
  as well.
- The vendored library keeps its 20 unit tests in the package dirs they test.
  `openttd-admin/network/admin/model_test.go` must stay there — it is `package admin` and calls the
  unexported `NetworkAdminEvent` setters. Its two live-server suites live in `openttd-admin/test/admin`,
  and that directory's `main_test.go` chdirs the binary to the repo root so `openttd.ReadSecrets()`
  finds `gameserver/secrets.cfg`; repeating the relocation is part of every re-import
  (`openttd-admin/UPSTREAM.md`). Three files are this repository's own, not upstream ports:
  `openttd-admin/network/core/network_sender_test.go` (the queue is drained before the thread leaves, QUIT
  stays the last packet, `IsOpen()` is false after `Close()`),
  `openttd-admin/network/admin/network_admin_shutdown_test.go` (a command queued just before `Shutdown()`
  reaches the fake server, ahead of the QUIT packet), and `openttd-admin/util/log_test.go` (timestamped
  lines, level gating, `LevelOf`). They pin the fixes listed in
  `openttd-admin/UPSTREAM.md`, which a re-import has to reapply.
- **`dbtest.insert` needs a pointer.** GORM writes the primary key back into the row, so passing a
  struct value panics inside `reflect` (`SetInt using unaddressable value`); the helper fails with that
  message instead. Fixture dates inherit the machine's zone from the MySQL driver, so a January fixture
  date reads back as `01:00:00` (the same skew Play printed) while `Unix()` still carries the intended
  instant. Fixture ids restart at 1 per test, like Play's fixtures.
- The former Play suites are ported; `website/test/golden/` is the byte-level oracle of the markup
  (Bulma classes, `&nbsp;` literals, pagination slices). Play's bytes for the pages the forum feature
  never touched, the Go binary's own capture for the pages the removal re-baselined. Never edit a golden
  to make a test pass: re-capture and review, then copy the intended files (see `website/test/parity/README.md`).
- MariaDB keeps `DATETIME` to the second, and prints `bit(1)` as a byte: `\0` false, `\x01` true (a
  blank cell is *true*). Compare millis or relative order, never the string form.

## Architecture

- `website/conf/routes` is the legacy routing table, kept as reference: `website/webserver/server.go` mirrors
  its route order (Play resolved against the first matching route), including the CRUD module mounted at
  `/admin`, the static files, and the catch-all. Two urls break that mirroring: `/` runs
  `controllers.OpenttdIndex` (Play's home page was `Application.index()`), and the leaderboard page moved
  to `/news`, a url Play never had. `website/conf/messages` is likewise reference; the merged
  message table is in `website/i18n/i18n.go` (Play merged framework, module and app messages). The Go-only
  probe `/healthz` has no entry in website/conf/routes at all: it is a plain Echo route outside the Secure
  pipeline, registered before the catch-all so it answers instead of the catch-all's 404 page, and its body
  carries the build label beside the robot counters.
- Security: role checks per route (`VIEWER`, `LOGGED`, `moderator`, `administrator`), collapsed by the
  forum removal to anonymous / logged in / `UserGroup.admin`: `VIEWER` passes for any resolved address
  (the anonymous bootstrap included), `LOGGED` needs a session user, `administrator` needs a group with
  `admin`, and anything else answers 403. No `Permission` row is read any more. gorilla/csrf on POSTs,
  session cookie `strategyboard_session` (gorilla/securecookie — Play's `PLAY_SESSION` never parses here
  by design). The landing page `/` (which runs `controllers.OpenttdIndex`) and `/news` (which runs
  `controllers.Index`) are registered `open()`, so they resolve with no role check.
- **`crud.Handler.DeleteRow` replays Hibernate's cascade by hand.** The legacy schema has no
  `ON DELETE CASCADE`, so `UserGroup.permissions` is cleared by the raw SQL statement in `cascadeSteps`
  inside one transaction — `Permission` is a table of the retired feature, so the statement is not
  mapped. The parent's own foreign keys still refuse: a group with members fails through `User.group_id`
  and rolls the `Permission` DELETE back, and a `User` that a legacy `Post`, `Attachment` or `Message`
  row points at cannot be deleted at all (Play refused the same way).
- **Graceful shutdown waits for an in-flight `saveGame()`.** The rule writes the leaderboard rows on the
  robot's own goroutine, so SIGTERM can land between the `PlayedGame` row and its score rows;
  `Supervisor.Stop()` closes the connections, `AwaitPendingWrites(5s)` waits for the writes, and
  `Startup()` is refused afterwards. This wait is a Go-only addition (Play's JVM exit rolled the
  transaction back), and `Service.SaveGame` is what arms it: it takes the `writes` wait group around the
  single `Store.SavePlayedGame` transaction, which writes the game row and its score rows together and
  logs the failure instead of returning silently.
- **`Supervisor.Shutdown()` re-shuts the robot down until its listener loop ends** (`disconnect()`).
  Java's `run()` set the running flag on the listener thread, so a `shutdown()` that landed before that
  line left the loop reconnecting forever. Go schedules the goroutine later than `Thread.start()`, so
  start-then-stop in the same breath hits the race; a second shutdown lands after `run()` has passed its
  entry line, so the loop breaks.
- **A queued command is written before the socket closes.** `NetworkSender.Run` drains the queue when its
  loop ends, `NetworkAdmin.Shutdown` joins the sender before closing the socket, and `Socket.IsOpen()`
  answers false after `Close()`. This is the invariant `Service.EndGame` depends on: it queues the rcon
  `restart`, waits for the queue to drain (`Supervisor.AwaitCommandSent`, 2 s), then disconnects and
  reconnects. Java dropped the queue instead, and the gameservers on production ran past their deadline
  for years. `Service.EndGame` afterwards checks that the reconnected robot publishes an earlier clock,
  and `Service.SaveGame` refuses to score a game whose start date and map seed match the game already on
  the leaderboard — a server whose restart never landed would otherwise add a row per cycle.
- **Game events are logged.** `openttd-admin/util` prefixes every line with an RFC3339 timestamp, and
  `log.level` (`SB_LOG_LEVEL`) sets the threshold; empty keeps INFO. The lines worth reading from
  journald: `NetworkAdmin`'s welcome (server name, game start date, map seed) and reconnect, `Robot`'s
  start/disconnect/watchdog/`restart written`, `TimerObjective`'s deadline, game over and restart date,
  `SaveGame`'s row id, score count and game clock.
- Static assets: `website/assets/embed.go` embeds `website/assets/public/` plus `crud.css` (Bulma/Font Awesome
  are CDN links in the templates); `/public/` and `/images/` are answered from the embed. `/captcha`
  generates its image in Go (`website/captcha`).
- The app talks to live OpenTTD servers as an admin bot (`website/robot`, which wires the vendored
  `openttd-admin` services); the scenario→admin-port mapping comes from `openttd.adminport.base`, and
  `openttd.autostart` decides whether `main.go` opens the five connections itself (`StartupAll` +
  `Watchdog`) or leaves it to the `/openttd/start` button.

## Gotchas

- **A POST-only route answers 404 to a GET** (legacy behaviour kept): the mutation routes are POST-only
  and the catch-all cannot match three segments; probing with curl needs `-X POST` or a `-d` body.
- **An anonymous session is a real row** (User id 1 with an empty email in the dump). A `VIEWER` GET
  puts `anonymous.email` in the cookie, so the page that bootstraps it resolves to that row: every page
  a visitor reaches without logging in (`/`, `/news`, `/scores`, `/users`, `/openttd`, `/html5`) answers
  200 anonymously. `/` and `/news` are `open()` routes, so they never put the anonymous address in the
  session. Dev must keep
  `anonymous.email=` empty; `%test.anonymous.email=anonymous@domain.com` matches the fixture row. Once a
  cookie carries the anonymous address, `/profile` redirects to `/` rather than `/login`, so an assertion
  that expects the login redirect needs a fresh harness.
- **The forum urls are gone and answer the 404 page** through the catch-all: `/forums`,
  `/forums/{id}/topics/{id}`, `/messages/{inbox,outbox}` and `/attachments/{id}` name no controller this
  app has. Their tables still hold the dump's rows (227 topics, 711 posts, 96 attachments) and stay
  invisible; the only visible effect is `/admin/adminusers`, where a user those rows point at cannot be
  deleted.
- **The Members page counts scored users only.** `activeUsersSQL` has no `Post` branch any more, so the
  dump reads 765 users where Play said 776, and every listed row carries at least one game — a `0 games`
  row is impossible there.
- The dev database `www` holds the production dump; browsing it anonymously needs the empty
  `anonymous.email` as above. Dev passwords are the dump's own hashes, not the MD5 of `secret`.
