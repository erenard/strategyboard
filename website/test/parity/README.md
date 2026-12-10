# Golden parity gate

`website/test/golden/*.golden` are Play 1.7.1's own responses (`status`, headers, body), captured with
`capture-play.sh` on 2026-11-29 and committed. The Go binary answers the same requests with the same
bytes; `golden-diff.py` is the comparator and exits non-zero when anything but the recorded deviations
differ. Play is retired, so the goldens are **frozen**: nothing captures them automatically anymore.

Removing the forum feature re-baselined them once by hand: the 23 captures of forum, topic, message and
attachment urls were deleted, and 21 others whose markup or routing the feature touched (the navbar, the
`DESCRIPTION`/`KEYWORDS`/`SUBJECT` metas, the `Forbidden` subtitle, the Members count, the CRUD chooser,
`app.css`, the legacy catch-all url) were replaced with the Go binary's own response. The rest are still
Play's bytes, and they still pin the legacy markup.

Moving the landing page onto `openttd.Openttd.index()` re-baselined them a second time: `root.golden` is
now the OpenTTD page (byte-identical with `openttd.golden`'s body), `news.golden` is the leaderboard page
that moved to `/news`, and 21 captures re-baseline on the navbar's News anchor (`href="/"` →
`href="/news"`). `openttd-{start,stop}-get` keep Play's 403 bodies, whose navbar line the comparator never
compares because those pages are recorded status deviations.

    . /home/eric/www/tools/env.sh          # go, python3
    make staging                           # = bash website/test/parity/staging.sh

Requirements: the Go binary on :8081 (started by `staging.sh` when nothing listens there), MariaDB, and
the production dump at `/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql`.

## Why the database is reset twice

The leaderboard pages read a rolling one-month window, so the rows they show move as the clock moves, and
the logged-in captures insert and delete a throwaway admin row. Restoring `www_staging` to the dump before
and after the capture keeps the gate reproducible against the oracle.

## What the comparator ignores, and why

By construction, never content:

| Ignored | Reason |
| --- | --- |
| status line, `Date`, `Server`, `Content-Length`, `Transfer-Encoding`, `Vary`, `Set-Cookie` | Play named its cookies `PLAY_SESSION`/`PLAY_FLASH`/`PLAY_ERRORS`, the Go binary names its own; lengths differ with indentation |
| `ETag`, `Last-Modified`, `Accept-Ranges`, `Cache-Control` | static assets come from `embed.FS`, which has no file time (recorded deviation) |
| whitespace inside HTML bodies | templ emits no indentation; rendering is identical either way |
| ` />` on void elements | Play wrote XML-style `<input .../>`, templ writes `<input ...>` |
| the CSRF hidden input | Play's field was `authenticityToken`, Go's is `authenticity_token` (gorilla/csrf) |
| `/captcha?id=<uuid>`, `!login <code>`, `name="uuid" value="..."` | regenerated per request; compared as placeholders |
| `localhost:<port>` in headers and bodies | the same server seen from another port: Play on :9000 then, staging on :8081 |

Rewritten rather than ignored, because D-2 deliberately changed them:

- `<a href="/openttd/{start|stop}/{id}">Start|Stop</a>` becomes a POST form; the legacy GET paths answer
  405 (`Allow: POST`). The forum (Un)lock anchors of the same rule went with the feature, and their
  captures are gone.
- Play's 500 pages where Go has no route or no file: `admin-users-edit` 500→404, and the two legacy GET
  mutations 403→405. Their bodies are not compared. The `admin-categories-list` 500→200 and
  `attachments-logged` 500→404 pairs went with the entities they pinned.
- `captcha` is a generated image in both implementations; only the shape is compared.
- the OpenTTD best-game tables (`Player` / `Score` / `Since`) are compared by their score sequence, and their
  rows apart. Play's query was `group by s.user order by ma desc` and never broke a tie, so a `LIMIT 10`
  boundary landing inside a tied group decides which players appear — and that order changed when a dump
  restore rebuilt the tables. Go pins the tie with `s.user_id DESC` (see `BestGamesForScenario`). A wrong
  score sequence is a failure; rows sharing a score are compared as a set, and a set that differs at the
  boundary is recorded as a deviation, because Play's page was genuinely nondeterministic there.

The leaderboard window and the game dates are pinned only because the gate starts from the dump and pins
the clock (`SB_NOW`); the goldens carry the dump's values as captured.

Every one of these is listed in `MIGRATION_PLAN.md` (PART D, observed parity deviations).

## The staging gate

`website/test/parity/staging.sh` runs the Go binary alone against a scratch database, `www_staging` by default
(`SB_SQL_DB`), restored from the dump, and diffs the capture against the committed `website/test/golden/`. It
starts the staging binary on `SB_GO_BASE` (:8081) when nothing listens there and stops it again on exit.

The staging gameservers sit on the parallel admin port set 4977..5377 (`openttd.adminport.base=4977`).
`SB_STAGING=1` tells the comparator the OpenTTD pages cannot match the oracle: the oracle was captured
with no server behind Play and says "Server is down :(", while staging renders the live game's map, dates,
companies and revision. Three captures are exempt this way — `root` (the landing page, which runs
`openttd.Openttd.index()`), `openttd` and `openttd-logged`. The admin round trip itself is the staging
acceptance, checked separately: start/stop over the real admin protocol, and `/healthz` reporting goroutines.

The leaderboard is a function of the clock, not only of the rows: `getLastMonthPlayerScores()` reads
`[now - 1 month, now)`. The oracle is a snapshot of that window, so replaying it needs the instant it was
taken, and a live clock drifts a game out of the window. `staging.sh` exports `SB_NOW` (an RFC3339 instant,
`2026-11-29T06:34:34+01:00`, the time `capture-play.sh` wrote `website/test/golden/`), which `config.Config.Clock`
turns into the app's clock.

    . /home/eric/www/tools/env.sh && make staging

Knobs: `SB_DUMP` (dump path), `SB_SCRATCH`, `SB_GO_OUT`, `SB_SQL_DB`, `SB_STAGING`, `SB_NOW`,
`GO_BASE`, `SB_BIN`, `SB_GO_CONF`. `make staging` builds the binary first, and `SB_BIN` defaults to
it rather than to the installed one, so the gate always exercises the tree it is run from.

The database knob is `SB_SQL_DB`, not `SB_DB`: `SB_<KEY>` is how the binary overrides a config key, so
`SB_DB` would reach `db` and a bare database name is not a valid DSN (`invalid DSN: missing the slash
separating the database name`). An exported `SB_DB` therefore breaks the server the gate is testing. `SB_DB`
as an override must carry the whole `mysql://user:pass@host/name` URL.

## Re-baselining the goldens

A golden is never edited to make the gate pass. When a change to the app is *meant* to change a response,
its golden is re-captured and reviewed:

    . /home/eric/www/tools/env.sh
    SB_SQL_DB=www_staging SB_STAGING=1 SB_NOW=2026-11-29T06:34:34+01:00 \
      GO_BASE=http://localhost:8081 SB_GO_OUT=/tmp/opencode/go-out-staging bash website/test/parity/capture-go.sh
    SB_STAGING=1 SB_GO_OUT=/tmp/opencode/go-out-staging python3 website/test/parity/golden-diff.py

The capture lands in `SB_GO_OUT`, not in `website/test/golden/`, so the comparator shows what would change before
anything is committed. Only the reviewed files are copied over, and the deletion of a golden whose url no
longer exists is part of the same commit as the code that removed the url. The clock stays pinned to
`2026-11-29T06:34:34+01:00`: the leaderboard window the goldens carry is that instant's, and a live clock
captures a different set of games.
