# Cutover (Phase 6)

One step, one commit: nginx's upstream moves from Play's `:9000` to the binary's `:8080`, and Play stops.
Everything else - MariaDB, the dump, the gameservers on 3977..4377 - is untouched by either side, so the flip has
no data migration. `/home/eric/www/upload` is left in place too: it is the removed forum feature's attachment data,
and the Go binary never opens it.

## Before the flip

1. Install the deployment files on the host: `make install` puts `/usr/local/bin/strategyboard` and
   `/etc/systemd/system/strategyboard.service`. Copy `website/conf/strategyboard.conf.example` to
   `/etc/strategyboard.conf` with the production values and the two secrets, owned by `eric` at 0600 (the unit
   runs as `eric`, which is what makes a 0600 config readable). `chown eric:eric /etc/strategyboard.conf`.
   Set `openttd.autostart=true` there: the five gameservers are already listening on 3977..4377, so the binary
   connects them at start instead of waiting for a moderator. Keep `openttd.watchdog.interval` (30) unless the
   gameservers are restarted by hand more often than that.
2. `systemctl daemon-reload` and `systemd-analyze verify strategyboard.service` - it must report nothing. Do
   **not** enable it yet: while Play serves, the two servers would fight over the gameserver admin ports.
3. Run the staging gates once more, on the same build that is going to be installed:
   `make staging` and `bash website/test/nginx/nginx-test.sh`.
4. Take a fresh dump of `www`. It is the data rollback point, not the code one - the leaderboard writes
   `PlayedGame` rows continuously, so the dump right before the flip is the one worth keeping.

## The flip

1. **Stop Play.** On the host, whatever unit or wrapper runs it. This is what releases admin ports
   3977..4377: Play's robot holds them and the Go robot takes
   the same five gameservers over, so the two must never run at once.
2. `systemctl enable --now strategyboard`, **only after Play is stopped**: with `openttd.autostart=true` the
   binary opens the five admin connections the moment it starts, so it takes 3977..4377 over from Play rather
   than waiting for a button. Until nginx points at it the port is idle, and the five boxes are already live
   when the first visitor arrives.
3. **Move nginx.** Replace the Play upstream in the `www.strategyboard.net` server block with
   `website/deploy/nginx.conf`'s `proxy_pass http://127.0.0.1:8080;`, then `nginx -t && nginx -s reload`. Keep the
   existing `ssl_certificate`/`ssl_certificate_key` and the http->https redirect; add
   `proxy_set_header X-Forwarded-Proto $scheme;` if the block does not already have it.
4. Smoke over the public hostname: `/` showing the OpenTTD status boxes, `/news` showing the leaderboard,
   `/scores`, `/scores/forever`, `/users`, `/openttd` with the status boxes
   live, `/html5`, `/login` with a real account, `/profile`, `/admin/` then `/admin/adminusers` and
   `/admin/adminusergroups`, then `POST /openttd/start/3` and `POST /openttd/stop/3` — after the stop the
   watchdog tick reconnects Artic on its own, so pressing start again is not needed to restore the box. The
   forum urls answer the 404 page on purpose - `/forums`, `/messages/inbox` and `/attachments/1` name no
   controller this binary has - so confirming that 404 is part of the smoke, not a failure. `/healthz` answers
   `ok revision=<hash> modified=<bool> built=<commit time> robots=<live>/<configured> retrying=<n> goroutines=<m>`:
   the revision beside the counters is the line that confirms the flip put the intended build behind nginx,
   and `modified=true` means `make install` ran on an uncommitted tree. With the five gameservers up and
   `openttd.autostart=true` it reads `robots=5/5 retrying=0` before anybody has pressed anything; `robots=0/5
   retrying=5` means the ports are being reached but nothing answers, and `retrying=0` with `robots=0/5` means
   autostart is off.

## Sessions

Every logged-in visitor is anonymous again after the flip and must log in. Play's `PLAY_SESSION` cookie is JSON
signed by `play.libs.Crypto`, and the Go cookie store is `gorilla/securecookie` under a different name
(`strategyboard_session`) with a different format, so a Play cookie does not parse and is treated as no cookie.
Plan decision D-15 accepts the forced re-login rather than trying to reproduce Play's encoding; the remember-me
cookie is Go-shaped too, for the same reason.

## Rollback

Revert the nginx upstream and restart Play. The legacy app survives in git history (`master` until the
merge, the retirement commit's parent thereafter), so rollback means checking that tree out and running
it; `lib/openttd-admin.jar` is gone and the Java toolchain with it — rebuilding the jar needs a clone of
`github.com/erenard/openttd-admin` (branch `go-port`) and its Gradle/JDK toolchains. Instant rollback was
accepted away when the retirement commit landed. Restore the dump only if the Go side corrupted rows - the
schema is the same tables, and the binary never runs a destructive migration (`jpa.ddl=none` equivalent).

## Retirement (after the flip is confirmed stable)

Done on the `go-migration` branch: the commit removed `lib/openttd-admin.jar` (gitignored), `app/`, the
Play sources under `website/conf/` (`dependencies.yml`, `initial-data.yml`, `log4j2.xml`), the Play suites under
`test/` (the goldens stay), `tmp/`, the `modules/crud` and `modules/secure` symlinks, and the Play/JDK/
Gradle toolchains under `tools/`. `website/conf/routes` and `website/conf/messages` stay as reference for
`website/webserver` and `website/i18n`. `conf/application.conf` was untracked and never committed.
