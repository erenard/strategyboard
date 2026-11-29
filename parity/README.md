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

Rewritten rather than ignored, because D-2 deliberately changed them:

- `<a href="/forums/{id}/lock">(Un)lock</a>` and `<a href="/openttd/{start|stop}/{id}">Start|Stop</a>` become
  POST forms; the legacy GET paths answer 405 (`Allow: POST`).
- Play's 500 pages where Go has no route or no file: `admin-users-edit` 500→404, `admin-categories-list`
  500→200, `attachments-logged` 500→404, and the four legacy GET mutations 403→405. Their bodies are not
  compared.
- `captcha` is a generated image in both implementations; only the shape is compared.
- the OpenTTD best-game tables (`Player` / `Score` / `Since`) are re-sorted before comparison, so rows that
  share a score are compared as a set. Play's query is `group by s.user order by ma desc` and never breaks a
  tie: MariaDB answers with whatever its group scan produced, and that order changes when a dump restore
  rebuilds the tables. Go pins the tie with `s.user_id DESC` (see `BestGamesForScenario`). Rows with
  different scores keep their order.

Mutable columns (`Topic.views`) are pinned only because both passes start from the same dump; refreshing the
oracle after a restore keeps them at the dump's values.

Every one of these is listed in `MIGRATION_PLAN.md` (PART D, observed parity deviations).

## Refreshing the oracle

`parity.sh` captures Play into a scratch directory (`SB_PLAY_OUT`) and diffs the Go capture against the
committed `test/golden/`, so a verification run never dirties the oracle. Refreshing it is deliberate:
`bash parity/capture-play.sh` (without `SB_PLAY_OUT`) writes `test/golden/` after a dump restore. A refresh
normally changes only the `Date`/`Set-Cookie` timestamps; commit it when Play's output genuinely changed —
the rolling month window moving a leaderboard row is the usual reason.

Knobs: `SB_DUMP` (dump path), `SB_SCRATCH`, `SB_PLAY_OUT`, `SB_GO_OUT`, `PLAY_BASE`, `GO_BASE`.
