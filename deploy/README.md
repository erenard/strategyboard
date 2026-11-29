# Deployment

The rewrite is one static Linux binary. `make build` produces it with `CGO_ENABLED=0`, `-tags netgo` and
`-s -w`, so it needs no libc, no runtime and no Go toolchain on the host; the `public/` assets are embedded
in it (`assets.go`), so there is no document root to keep in sync.

    . /home/eric/www/tools/env.sh
    make build            # bin/strategyboard, ~14 MB
    sudo make install     # /usr/local/bin/strategyboard + /etc/systemd/system/strategyboard.service

## Files on the host

| Path | Owner | What it is |
| --- | --- | --- |
| `/usr/local/bin/strategyboard` | root:root 0755 | the binary |
| `/etc/strategyboard.conf` | eric:eric 0600 | the key=value config; copy `conf/strategyboard.conf.example` and fill `application.secret` and `openttd.password`. The unit runs as `User=eric`, which is what makes a 0600 config readable |
| `/etc/strategyboard.env` | root:root 0600 | optional `SB_*` overrides (`EnvironmentFile=-/etc/strategyboard.env`: the `-` on the path, not the key, makes a missing one non-fatal) |
| `/home/eric/www/upload` | eric:eric, world-readable | forum attachments, read-only for the app |
| `/etc/systemd/system/strategyboard.service` | root:root 0644 | `deploy/strategyboard.service` |

Keys keep Play's names, so the values move from `conf/application.conf` unchanged. `SB_<KEY>` (dots become
underscores, upper case) overrides the file at runtime. `--framework-id test` selects the `%test.*` keys, the
way Play's framework id did. `SB_CONFIG` names the config file; without it the binary uses
`/etc/strategyboard.conf` when that exists, else `conf/strategyboard.conf`.

## The unit

The unit runs as `User=eric` / `Group=eric` with `ProtectSystem=strict` and `ProtectHome=read-only`: the whole
filesystem read-only, `/home/` visible but not writable. That is exactly what the binary needs, because it never
writes - its only file reads are the config file and `forum.attachments.path`. Play's `Attachment` rows are entity
rows written by the admin CRUD, and `internal/controllers/attachments.go` only opens files for download.
`MemoryMax=200M` makes a runaway visible; the measured figure with all five scenarios connected is 18.3 MiB.

`DynamicUser=yes` would be a stronger sandbox, but not usable with a 0600 config file: the dynamic uid cannot read
it. It becomes available if the two secrets move into `EnvironmentFile=/etc/strategyboard.env`, which systemd reads
as root before dropping privileges - then the config file may be world-readable.

Two settings that look right and are not:

- `ProtectHome=yes` makes `/home/` inaccessible rather than read-only, so the attachment directory and any config
  path under `/home/` disappears and every download 404s.
- `ReadWritePaths=/home/eric/www/upload` grants a write permission the service has no use for, and under
  `DynamicUser=yes` it could not work anyway: the dynamic uid cannot write into a directory owned by eric.

SIGTERM is handled - the robot's admin connections close first, then the HTTP server drains in-flight requests
with a 10 s budget, so `systemctl stop` finishes long before `TimeoutStopSec` (20 s) and never reaches SIGKILL.
`/healthz` answers `ok goroutines=<n>`, which is what the staging gate used to show that a start/stop cycle
leaves no orphan connections.

    bash deploy/boot-test.sh   # process-level version of `systemctl start` + `systemctl stop`

This container runs systemd offline (distrobox without `--init`), so the unit cannot be started with systemctl.
`deploy/boot-test.sh` launches the installed binary exactly as `ExecStart` does - same flags, same config file,
unprivileged - against the scratch gameserver and `www_staging`, and checks what the unit depends on: startup, the
admin round trip, RSS against the 50 MB target, and a clean SIGTERM (exit 0, admin connections closed, port
released). One line is expected noise: com.openttd's Socket logger reports `write tcp ...: use of closed network
connection` when a rule ticks once after `shutdown()` closed the socket, which Java logged the same way.

## nginx

`deploy/nginx.conf` fronts `:80`/`:443` and proxies to `http.port` (8080). TLS certificates and the http->https
redirect belong to the host's existing server block. `X-Forwarded-Proto` must carry the real scheme: the binary
reads it to decide whether the session, remember-me and CSRF cookies get the `Secure` flag. Static assets come
from the binary's embedded `public/`, so nginx has no files, no `Last-Modified` and no `ETag` to add.

## Cutover (Phase 6)

One step, one commit. nginx's upstream moves from Play's :9000 to the binary's :8080; every Play web session is
invalidated at the flip, because Play's `PLAY_SESSION` cookie and the Go `strategyboard_session` cookie are
different formats and Go ignores the Play one. Then the Java tree goes away: `lib/openttd-admin.jar`, the
`app/`, `conf/` Play sources and the framework under `tools/` (the jar can be rebuilt with `gradle jar` in
`@openttd-admin/` if ever needed again - see migration plan D-14).
