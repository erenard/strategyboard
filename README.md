strategyboard
=============

www.strategyboard.net

One static binary (`src/cmd/strategyboard`): serves the app (Echo + GORM on MariaDB, templ views in
`src/views/`, static assets embedded from `src/assets/public/`) and holds the OpenTTD robot in process
through the vendored `com.openttd` library (`src/openttd`, see `src/openttd/UPSTREAM.md`). The gamescript
is `src/gamescript/`. One source root (`src/`), one test root (`test/`). The legacy Play
Framework app was retired in the retirement commit; its behaviour is pinned by `test/golden/`. The forum
feature (categories, forums, topics, posts, attachments, private messages) was removed on
`forum-removal`: the leaderboard, the server status boxes, member accounts and `/admin` remain, and the
database keeps the forum tables as orphaned data (no DDL runs here).
`ARCHITECTURE.md` describes the system — structure, components, data stores, integrations, deployment,
glossary; `AGENTS.md` carries the operational rules.

# Prerequisites

Everything goes through the `Makefile`. Source the toolchain env first: it puts Go 1.27
(`tools/go-1.27.4`) and python3 on PATH.

    . /home/eric/www/tools/env.sh

Then, from `strategyboard/`:

- **MariaDB** with a `www` database and a `play`/`play` user (`db=mysql://play:play@localhost/www`).
  No systemd in this container: start it with `sudo tools/start-mariadb.sh` (TCP 3306).
- **`conf/strategyboard.conf`** — copy `conf/strategyboard.conf.example` and fill in the two secrets
  (`application.secret`, `openttd.password`). Git-ignored; in deployment it lives at
  `/etc/strategyboard.conf`.
- No runtime directory: the binary reads no file besides its config. `/home/eric/www/upload` is the
  removed forum feature's attachment data and nothing opens it.
- The gates restore the production dump
  `/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql`.

# Basic tasks

    make clean      # remove bin/
    make build      # static Linux binary bin/strategyboard — CGO_ENABLED=0, -tags netgo, stripped
    make test       # go test -p 1 ./... and the same in src/openttd; needs MariaDB running
    make gen        # regenerate *_templ.go from src/views/*.templ — only needed after view
                    # edits; the generated files are committed, so build never runs the generator
    make fmt        # gofmt -w over every Go file (the nested src/openttd included, gofmt walks
                    # directories) and templ fmt over src/views/*.templ
    make lint       # gofmt -l, then golangci-lint's standard set on both modules — rules in
                    # .golangci.yml, the linter fetched by `go run` the way gen fetches templ
    make vet        # go vet on both modules (the vendored library is nested, so ./... alone misses it)
    make all        # gen + lint + vet + test + build

# Start

There is no `make start` target — the dev server is the built binary itself:

    SB_CONFIG=conf/strategyboard.conf bin/strategyboard --port 9001

`SB_CONFIG` must be set for dev runs: without it the binary prefers `/etc/strategyboard.conf` when
that file exists, so a deployment config left in `/etc/` silently points dev at the staging database.
Flags: `--conf <file>`, `--port <n>` (overrides `http.port`), `--framework-id test` (selects the
`%test.*` keys). `SB_<KEY>` environment variables override any config key (dots become underscores);
`SB_DB` must carry a whole `mysql://user:pass@host/name` URL, not just a database name. `/healthz`
answers `ok revision=<hash> modified=<bool> built=<commit time> robots=<live>/<configured> retrying=<n>
goroutines=<m>` (the commit Go recorded at build time); SIGTERM shuts down gracefully.

Deployment: `sudo make install` puts the binary in `/usr/local/bin/strategyboard` and
`deploy/strategyboard.service` in `/etc/systemd/system/`; then
`systemctl daemon-reload && systemctl enable --now strategyboard`. See `deploy/README.md` for the
file layout, the sandbox settings, and nginx (`deploy/nginx.conf` fronts :80/:443 onto `http.port`).
`deploy/cutover.md` is the cutover procedure and the rollback notes.

# Gates

    make gamescript # build openttd/game/AdminCmd-v1.tar for the gameserver (needs openttd/openttd.cfg)
    make staging    # Go alone against scratch db www_staging, diffed against committed test/golden/
    make ladder     # live integration: gameserver + robot round trip (test/integration/ladder.sh)
    make boot-test  # systemd unit behaviour without systemd (test/boot/boot-test.sh)
    make nginx-test # deploy/nginx.conf + 25 proxy checks on derived unprivileged ports

`test/parity/README.md` explains what the comparator ignores and why: the goldens are Play's responses
captured on 2026-11-29, re-baselined once by the forum removal (23 forum captures deleted, 21 replaced by
the Go binary's own response), and nothing refreshes them automatically. Never edit a golden to make the
gate pass — re-capture, review, copy the intended files.
