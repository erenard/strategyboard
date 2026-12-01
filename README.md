strategyboard
=============

www.strategyboard.net

Two implementations share this tree:

- **`go-migration`** (current branch) — the Go rewrite: one static binary (`cmd/strategyboard`) that
  serves the app (Echo + GORM on MariaDB, templ views in `internal/views/`) and holds the OpenTTD robot
  in process through the vendored `com.openttd` library (`src/go`, see `src/go/UPSTREAM.md`).
- **`master`** — the legacy Play Framework 1.7.1 (Java) app, still runnable until the Phase 6 cutover
  (see `deploy/cutover.md`). Its installation steps are at the bottom.

# Prerequisites (Go tree)

Everything goes through the `Makefile`. Source the toolchain env first: it puts Go 1.27
(`tools/go-1.27.4`) on PATH, along with the JDK/Gradle/Play toolchains for the legacy targets.

    . /home/eric/www/tools/env.sh

Then, from `strategyboard/`:

- **MariaDB** with a `www` database and a `play`/`play` user (`db=mysql://play:play@localhost/www`).
  No systemd in this container: start it with `sudo tools/start-mariadb.sh` (TCP 3306).
- **`conf/strategyboard.conf`** — copy `conf/strategyboard.conf.example` and fill in the two secrets
  (`application.secret`, `openttd.password`). Git-ignored like Play's `conf/application.conf`; in
  deployment it lives at `/etc/strategyboard.conf`.
- **`/home/eric/www/upload`** must exist (forum attachments), plus `/home/eric/www/upload/test` for
  `--framework-id test`.
- The gates restore the production dump
  `/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql`.

# Basic tasks

    make clean      # remove bin/
    make build      # static Linux binary bin/strategyboard — CGO_ENABLED=0, -tags netgo, stripped
    make test       # go test -p 1 ./... and the same in src/go; needs MariaDB running
    make gen        # regenerate *_templ.go from internal/views/*.templ — only needed after view
                    # edits; the generated files are committed, so build never runs the generator
    make vet        # go vet on both modules (the vendored library is nested, so ./... alone misses it)
    make all        # gen + vet + test + build

# Start

There is no `make start` target — the dev server is the built binary itself:

    SB_CONFIG=/home/eric/www/strategyboard/conf/strategyboard.conf bin/strategyboard --port 9001

`SB_CONFIG` must be set for dev runs: without it the binary prefers `/etc/strategyboard.conf` when
that file exists, so a deployment config left in `/etc/` silently points dev at the staging database.
Flags: `--conf <file>`, `--port <n>` (overrides `http.port`), `--framework-id test` (selects the
`%test.*` keys, like Play's framework id). `SB_<KEY>` environment variables override any config key
(dots become underscores); `SB_DB` must carry a whole `mysql://user:pass@host/name` URL, not just a
database name. `/healthz` answers `ok goroutines=<n>`; SIGTERM shuts down gracefully.

Deployment: `sudo make install` puts the binary in `/usr/local/bin/strategyboard` and
`deploy/strategyboard.service` in `/etc/systemd/system/`; then
`systemctl daemon-reload && systemctl enable --now strategyboard`. See `deploy/README.md` for the
file layout, the sandbox settings, and nginx (`deploy/nginx.conf` fronts :80/:443 onto `http.port`).

# Gates

    make gamescript # build openttd/game/AdminCmd-v1.tar for the gameserver (needs openttd/openttd.cfg)
    make parity     # Play on :9000 vs the Go binary on :9001, each against a freshly restored dump
    make staging    # Go alone against scratch db www_staging, diffed against committed test/golden/
    make ladder     # live integration: gameserver + robot round trip (deploy/ladder.sh)
    make boot-test  # systemd unit behaviour without systemd (deploy/boot-test.sh)
    make nginx-test # deploy/nginx.conf + 20 proxy checks on derived unprivileged ports
    make check      # legacy `play check` — the Java tree must keep compiling until the retirement commit

`parity/README.md` explains what the comparator ignores and why; `deploy/cutover.md` is the ordered
Phase 6 procedure.

# Legacy Play app (master branch)

- copy server's `conf/application.conf` to the `conf` directory
- install `MariaDB`, see (documentation)[https://wiki.archlinux.org/title/MariaDB]
- create a `www` database
- import the www datas.
- create a play user on the database
- unzip the play framework in `/opt`
- symlink the `crud` and `secure` modules from the framework zip into `modules/` — never run
  `play dependencies` (the modules repo no longer resolves; see AGENTS.md)
- build and add the openttd dependencies (`openttd-admin.jar` in `lib/`)
