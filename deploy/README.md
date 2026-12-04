# Deployment

The rewrite is one static Linux binary. `make build` produces it with `CGO_ENABLED=0`, `-tags netgo` and
`-s -w`, so it needs no libc, no runtime and no Go toolchain on the host; the `src/assets/public/` assets are
embedded in it (`src/assets/embed.go`), so there is no document root to keep in sync.

    . /home/eric/www/tools/env.sh
    make build            # bin/strategyboard, ~14 MB
    sudo make install     # /usr/local/bin/strategyboard + /etc/systemd/system/strategyboard.service

## Files on the host

| Path | Owner | What it is |
| --- | --- | --- |
| `/usr/local/bin/strategyboard` | root:root 0755 | the binary |
| `/etc/strategyboard.conf` | eric:eric 0600 | the key=value config; copy `conf/strategyboard.conf.example` and fill `application.secret` and `openttd.password`. The unit runs as `User=eric`, which is what makes a 0600 config readable |
| `/etc/strategyboard.env` | root:root 0600 | optional `SB_*` overrides (`EnvironmentFile=-/etc/strategyboard.env`: the `-` on the path, not the key, makes a missing one non-fatal) |
| `/home/eric/www/upload` | eric:eric, world-readable | the legacy attachment directory: orphaned data of the removed forum feature, nothing reads it |
| `/etc/systemd/system/strategyboard.service` | root:root 0644 | `deploy/strategyboard.service` |
| `/etc/postfix/main.cf` + `/etc/postfix/sasl_passwd` | root:root 0644 / 0600 | the loopback mail relay: `mail.smtp=localhost:25` submits here, Postfix relays to Brevo over TLS (`deploy/postfix.md`) |

Keys keep Play's names, so the values move from `conf/application.conf` unchanged. `SB_<KEY>` (dots become
underscores, upper case) overrides the file at runtime - `SB_DB` must carry the whole `mysql://user:pass@host/name`
URL, not a database name, because it replaces the `db` key verbatim. `--framework-id test` selects the `%test.*`
keys, the way Play's framework id did. `SB_CONFIG` names the config file; without it the binary uses
`/etc/strategyboard.conf` when that exists, else `conf/strategyboard.conf`.

## The unit

The unit runs as `User=eric` / `Group=eric` with `ProtectSystem=strict` and `ProtectHome=read-only`: the whole
filesystem read-only, `/home/` visible but not writable. That is exactly what the binary needs, because it never
writes and its only file read is `/etc/strategyboard.conf` — the embedded assets come from the binary itself, and
the forum feature's attachment directory is orphaned data that no code opens.
`MemoryMax=200M` makes a runaway visible; the measured figure with all five scenarios connected is 18.3 MiB.

`DynamicUser=yes` would be a stronger sandbox, but not usable with a 0600 config file: the dynamic uid cannot read
it. It becomes available if the two secrets move into `EnvironmentFile=/etc/strategyboard.env`, which systemd reads
as root before dropping privileges - then the config file may be world-readable.

Two settings that look right and are not:

- `ProtectHome=yes` makes `/home/` inaccessible rather than read-only, so a config path under `/home/` (the dev
  config, and any future state stored there) disappears.
- `ReadWritePaths=/home/eric/www/upload` grants a write permission the service has no use for: the binary writes
  no files, and that directory is the removed forum feature's orphaned attachment data. Under `DynamicUser=yes` it
  could not work anyway: the dynamic uid cannot write into a directory owned by eric.

SIGTERM is handled - the robot's admin connections close first, then the HTTP server drains in-flight requests
with a 10 s budget, so `systemctl stop` finishes long before `TimeoutStopSec` (20 s) and never reaches SIGKILL.
`/healthz` answers `ok goroutines=<n>`, which is what the staging gate used to show that a start/stop cycle
leaves no orphan connections.

    make boot-test      # process-level version of `systemctl start` + `systemctl stop`
    make nginx-test     # nginx -t plus the proxy checks, on derived unprivileged ports

This container runs systemd offline (distrobox without `--init`), so the unit cannot be started with systemctl.
`test/boot/boot-test.sh` launches the installed binary exactly as `ExecStart` does - same flags, same config file,
unprivileged - against the scratch gameserver and `www_staging`, and checks what the unit depends on: startup, the
admin round trip, RSS against the 50 MB target, and a clean SIGTERM (exit 0, admin connections closed, port
released). One line is expected noise: com.openttd's Socket logger reports `write tcp ...: use of closed network
connection` when a rule ticks once after `shutdown()` closed the socket, which Java logged the same way.

## nginx

`deploy/nginx.conf` fronts `:80`/`:443` and proxies to `http.port` (8080). TLS certificates and the http->https
redirect belong to the host's existing server block. `X-Forwarded-Proto` must carry the real scheme: the binary
reads it to decide whether the session, remember-me and CSRF cookies get the `Secure` flag, and gorilla/csrf only
applies its TLS rules when it sees that header. Static assets come from the binary's embedded
`src/assets/public/`, so nginx has no files, no `Last-Modified` and no `ETag` to add.

One consequence of forwarding the scheme: gorilla/csrf requires an `Origin` header, or a same-origin `https`
`Referer`, on a **mutating request served over TLS**. Browsers send both (Origin on POST, Referer under the
default policy) and nginx forwards them untouched, so real traffic passes; a bare curl POST over TLS is refused
with 403, and the app log names the reason (`referer not supplied`, `referer invalid`) rather than blaming the
token. Plain http is exempted explicitly - `auth.Manager.Middleware` marks the request with
`csrf.PlaintextHTTPRequest` only when the scheme really is cleartext.

    bash test/nginx/nginx-test.sh   # nginx -t plus 20 checks through the proxy

nginx is installed in this container (1.30.7), but privileged ports cannot be bound here: root lives in a
non-init user namespace, so bind() to `:80` answers EACCES even as root and `nginx -t` on the canonical file fails
at bind(), not on syntax. `test/nginx/nginx-test.sh` derives a copy of the server block with `listen
127.0.0.1:8090` and `listen 127.0.0.1:8443 ssl` plus a throwaway certificate, and drives that: page rendering,
embedded assets, the app's 404 page, `client_max_body_size` (413 before the binary sees the body), the redirect
`Location` naming the proxied host, `Secure` absent over http and present over TLS, and the four Origin/Referer
cases. Nothing else in the block is altered, so the directives production relies on are the ones exercised.
Binding `:80`/`:443` remains the host's job.

## Outbound mail

`mail.smtp=mock` keeps the notifier's two messages in process memory, which is what dev, staging and every gate
use. Production sets `mail.smtp=localhost:25`: the binary submits to a Postfix listener bound to loopback, and
Postfix relays to Brevo on 587 with TLS and its own SASL credentials. The app cannot talk to Brevo directly —
`mail.SMTP.Send` dials plain TCP and never issues `STARTTLS`, and `net/smtp`'s `PlainAuth` refuses credentials
unless the connection is TLS or the host is loopback — and OVH blocks outbound port 25 on VPS. `deploy/postfix.md`
is the ordered procedure: install, credentials typed on the host, `main.cf`, the app's `mail.*` keys, and the
verification ladder. `SB_MAIL_USER` / `SB_MAIL_PASSWORD` stay unset, because the loopback submission carries no AUTH.

## Cutover (Phase 6)

`deploy/cutover.md` is the ordered procedure: install, stop Play (which releases admin ports 3977..4377 for the
Go robot), start the unit, move nginx's upstream, smoke the public hostname. Sessions are invalidated at the flip
because Play's `PLAY_SESSION` cookie and the Go `strategyboard_session` cookie are different formats and Go ignores
the Play one (D-15). The retirement commit removed the Java tree from this branch (`app/`, the Play `conf/` sources,
`test/` suites, `lib/openttd-admin.jar`, the toolchains under `tools/`); the legacy code survives only in git history
and in `github.com/erenard/openttd-admin` (branch `go-port`), which is where a jar would have to be rebuilt from.
