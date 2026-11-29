# Golden parity gate

`test/golden/*.golden` are Play 1.7.1's own responses (`status`, headers, body), captured with
`capture-play.sh`. The Go rewrite must answer the same requests with the same bytes. `parity.sh` runs both
servers against the same database state and diffs the captures; `golden-diff.py` is the comparator and exits
non-zero when anything but the recorded deviations differ.

    . /home/eric/www/tools/env.sh          # go, python3.11
    make parity                            # = bash parity/parity.sh

Requirements: the Play dev server on :9000 (`play run`), the Go binary on :9001, MariaDB `www`, and the
production dump at `/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql`.

## Why the database is reset twice

Play's requests mutate rows: `/forums/{id}/topics/{id}` increments `Topic.views`, and a lock or hide writes
`Topic.locked`/`Topic.hidden`. The leaderboard pages also read a rolling one-month window, so the rows they
show move as the clock moves. Resetting `www` to the dump before each capture makes Play and Go read the same
rows minutes apart, which is the only way those pages are comparable at all.

## What the comparator ignores, and why

By construction, never content:

| Ignored | Reason |
| --- | --- |
| status line, `Date`, `Server`, `Content-Length`, `Transfer-Encoding`, `Vary`, `Set-Cookie` | Play names its cookies `PLAY_SESSION`/`PLAY_FLASH`/`PLAY_ERRORS`, the Go binary names its own; lengths differ with indentation |
| `ETag`, `Last-Modified`, `Accept-Ranges`, `Cache-Control` | static assets come from `embed.FS`, which has no file time (recorded deviation) |
| whitespace inside HTML bodies | templ emits no indentation; rendering is identical either way |
| ` />` on void elements | Play writes XML-style `<input .../>`, templ writes `<input ...>` |
| the CSRF hidden input | Play's field is `authenticityToken`, Go's is `authenticity_token` (gorilla/csrf), and Play's `#{form}` tag emits its own token |
| `/captcha?id=<uuid>`, `!login <code>`, `name="uuid" value="..."` | regenerated per request by both sides (`Codec.UUID()` / `auth.UUID()`); compared as placeholders |
| `localhost:<port>` in headers and bodies | the same server seen from another port: Play on :9000, the Go binary on :9001, staging on :8081 |

Rewritten rather than ignored, because D-2 deliberately changed them:

- `<a href="/forums/{id}/lock">(Un)lock</a>` and `<a href="/openttd/{start|stop}/{id}">Start|Stop</a>` become
  POST forms; the legacy GET paths answer 405 (`Allow: POST`).
- Play's 500 pages where Go has no route or no file: `admin-users-edit` 500→404, `admin-categories-list`
  500→200, `attachments-logged` 500→404, and the four legacy GET mutations 403→405. Their bodies are not
  compared.
- `captcha` is a generated image in both implementations; only the shape is compared.
- the OpenTTD best-game tables (`Player` / `Score` / `Since`) are compared by their score sequence, and their
  rows apart. Play's query is `group by s.user order by ma desc` and never breaks a tie, so a `LIMIT 10`
  boundary landing inside a tied group decides which players appear — and that order changes when a dump
  restore rebuilds the tables. Go pins the tie with `s.user_id DESC` (see `BestGamesForScenario`). A wrong
  score sequence is a failure; rows sharing a score are compared as a set, and a set that differs at the
  boundary is recorded as a deviation, because Play's page is genuinely nondeterministic there.

Mutable columns (`Topic.views`) are pinned only because both passes start from the same dump; refreshing the
oracle after a restore keeps them at the dump's values.

Every one of these is listed in `MIGRATION_PLAN.md` (PART D, observed parity deviations).

## Refreshing the oracle

`parity.sh` captures Play into a scratch directory (`SB_PLAY_OUT`) and diffs the Go capture against the
committed `test/golden/`, so a verification run never dirties the oracle. Refreshing it is deliberate:
`bash parity/capture-play.sh` (without `SB_PLAY_OUT`) writes `test/golden/` after a dump restore. A refresh
normally changes only the `Date`/`Set-Cookie` timestamps; commit it when Play's output genuinely changed —
the rolling month window moving a leaderboard row is the usual reason.

## The staging gate

`parity/staging.sh` runs the Go binary alone — Play keeps compiling and serving production, so the oracle is
the committed `test/golden/` instead of a fresh capture. It starts the staging binary on `SB_GO_BASE` (:8081)
when nothing listens there and stops it again on exit, and restores a scratch database, `www_staging` by default
(`SB_SQL_DB`), from the same dump.

The staging gameservers sit on the parallel admin port set 4977..5377 (`openttd.adminport.base=4977`), so the
Go robot never opens a port the running Play robot holds. `SB_STAGING=1` tells the comparator the OpenTTD pages
cannot match the oracle: the oracle was captured with no server behind Play and says "Server is down :(", while
staging renders the live game's map, dates, companies and revision. The admin round trip itself is the staging
acceptance, checked separately: start/stop over the real admin protocol, and `/healthz` reporting goroutines.

The leaderboard is a function of the clock, not only of the rows: `getLastMonthPlayerScores()` reads
`[now - 1 month, now)`. The oracle is a snapshot of that window, so replaying it needs the instant it was taken,
and a live clock drifts a game out of the window minutes after the capture - the totals of `/`, `/scores` and
`/scores/exportCSV` then differ while nothing in the database moved. `staging.sh` exports `SB_NOW` (an RFC3339
instant, `2026-11-29T06:34:34+01:00`, the time `capture-play.sh` wrote `test/golden/`), which `config.Config.Clock`
turns into the app's clock. `parity.sh` needs no knob: Play and Go read their clocks in the same minute there.

    . /home/eric/www/tools/env.sh && make staging

Knobs: `SB_DUMP` (dump path), `SB_SCRATCH`, `SB_PLAY_OUT`, `SB_GO_OUT`, `SB_SQL_DB`, `SB_STAGING`, `SB_NOW`,
`PLAY_BASE`, `GO_BASE`, `SB_BIN`, `SB_GO_CONF`. `make staging` builds the binary first, and `SB_BIN` defaults to
it rather than to the installed one, so the gate always exercises the tree it is run from.

The database knob is `SB_SQL_DB`, not `SB_DB`: `SB_<KEY>` is how the binary overrides a config key, so `SB_DB`
would reach `db` and a bare database name is not a valid DSN (`invalid DSN: missing the slash separating the
database name`). An exported `SB_DB` therefore breaks the server the gate is testing. `SB_DB` as an override must
carry the whole `mysql://user:pass@host/name` URL.
