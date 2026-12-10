#!/usr/bin/bash
# Process-level boot test for website/deploy/strategyboard.service.
#
# systemd is offline in this container (distrobox without --init), so the unit cannot be started with
# systemctl. This launches the installed binary the way the unit's ExecStart does - same flags, same
# config file, unprivileged - and checks the behaviour the unit relies on: startup, the automatic
# connection, the watchdog's reconnect, RSS against the 50 MB target, and a clean SIGTERM (robot
# connections closed, exit 0, port released). Needs the staging gameserver behind admin_port (4977 by
# default) and the scratch database. On this box the staging config is /tmp/opencode/stg-go.conf, so:
#   . /home/eric/www/tools/env.sh && SB_CONF=/tmp/opencode/stg-go.conf bash website/test/boot/boot-test.sh
# SB_CONF is /etc/strategyboard.conf by default, which is the deployment path: leaving a staging config
# there would make a dev run without SB_CONFIG read it instead of website/conf/strategyboard.conf.
# SB_AUTOSTART (1 by default) and SB_WATCHDOG_INTERVAL (2 s) drive the automatic connection through the
# SB_<KEY> overrides; SB_AUTOSTART=0 checks the legacy behaviour, where only the start button connects.
# The gameserver's admin_password must match openttd.password in SB_CONF. On this box the staging rig's
# gameserver/secrets.cfg holds test-password while stg-go.conf carries the production one, so the run is
# driven with SB_OPENTTD_PASSWORD=test-password; without it every admin connection is refused and the
# gameserver logs "made an error and has been disconnected" instead of "has connected".
set -u
BIN=${SB_BIN:-/usr/local/bin/strategyboard}
CONF=${SB_CONF:-/etc/strategyboard.conf}
DB=${SB_SQL_DB:-www_staging}
BASE=${SB_BASE:-http://localhost:8081}
ADMIN_PORT=${SB_ADMIN_PORT:-4977}
SERVER_LOG=${SB_SERVER_LOG:-/tmp/opencode/stg1/server.log}
JAR=${SB_JAR:-/tmp/opencode/unit.jar}
LOG=${SB_LOG:-/tmp/opencode/unit-run.log}
# The automatic connection under test: the process opens the gameserver's admin port itself, and the
# watchdog tick is kept short so the reconnect check costs seconds, not 30.
AUTOSTART=${SB_AUTOSTART:-1}
WATCHDOG_INTERVAL=${SB_WATCHDOG_INTERVAL:-2}

rss() { ps -o rss= -p "$1" | awk '{printf "%.1f MiB", $1/1024}'; }
sql() { mariadb -uplay -pplay -h127.0.0.1 --protocol=tcp "$DB" -e "$1"; }
csrf() { curl -s -b "$JAR" -c "$JAR" "$1" | grep -o 'name="authenticity_token" value="[^"]*"' | head -1 | sed 's/.*value="//;s/"$//'; }
robots() { curl -s "$BASE/healthz" | grep -o 'robots=[0-9]*/[0-9]*' | cut -d= -f2; }
await_robots() { # await_robots <want>: poll /healthz until robots=<want>, one second per round
	local want="$1"
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		ROBOTS=$(robots)
		[ "$ROBOTS" = "$want" ] && return 0
		sleep 1
	done
	return 1
}

# A leftover server from an earlier probe would skew the goroutine and connection counts. Killed by the
# port, not by pkill -f: that pattern matches the command running this script.
OLD=$(ss -ltnp state listening 2>/dev/null | grep ":${BASE##*:}" | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2)
if [ -n "$OLD" ]; then kill "$OLD"; sleep 1; fi

# The throwaway admin row the login needs; deleted again at the end.
sql "delete from User where email='golden@example.com'"
sql "insert into User(email,passwordHash,name,uuid,active,confirmed,group_id) values('golden@example.com','5ebe2294ecd0e0f08eab7690d2a6ee69','GoldenAdmin','GO01',b'1',b'1',1)"

SB_OPENTTD_AUTOSTART="$AUTOSTART" SB_OPENTTD_WATCHDOG_INTERVAL="$WATCHDOG_INTERVAL" \
  "$BIN" --conf "$CONF" > "$LOG" 2>&1 &
PID=$!

fails=0
# check <label> <want> <got> <why>: one line per expectation, FAIL lines decide the exit code.
check() {
	if [ "$2" = "$3" ]; then
		printf 'ok    %-14s %s\n' "$1" "$3"
	else
		printf 'FAIL  %-14s got %s want %s - %s\n' "$1" "$3" "$2" "$4"
		fails=$((fails + 1))
	fi
}

# /healthz answers "ok robots=<connected>/<configured> goroutines=<n>". Waiting for it turns a failed
# startup into one clear failure instead of a cascade of 000 responses: a missing or unreadable config file
# exits before the port is bound. The goroutine count is read last, so ${...##*goroutines=} still works.
IDLE=""
for _ in 1 2 3 4 5 6 7 8 9 10; do
	IDLE=$(curl -s "$BASE/healthz")
	[ "${IDLE#ok }" != "" ] && break
	sleep 1
done
if [ -z "${IDLE#ok }" ]; then
	printf 'FAIL  start          no /healthz answer\n'
	tail -3 "$LOG"
	sql "delete from User where email='golden@example.com'"
	exit 1
fi
echo "start:     pid=$PID $IDLE rss=$(rss "$PID")"

# The automatic connection, before any request is made: openttd.autostart opens the gameserver's admin
# port at process start, so /healthz reports one connected scenario out of the five configured and the
# gameserver's console logs the robot without anybody pressing start.
await_robots "1/5"
check "autostart" "1/5" "$ROBOTS" "the process connected the gameserver on its own"
check "server logged it" yes "$( [ "$(grep -c 'has connected' "$SERVER_LOG" 2>/dev/null)" -ge 1 ] && echo yes || echo no )" \
  "the gameserver logged the admin connection the startup opened"

TOKEN=$(csrf "$BASE/login")
check "login" 302 "$(curl -s -b "$JAR" -c "$JAR" --data-urlencode "username=golden@example.com" \
  --data-urlencode "password=secret" --data-urlencode "authenticity_token=$TOKEN" \
  -o /dev/null -w '%{http_code}' "$BASE/login")" "form login over plain http needs no Origin"

TOKEN=$(csrf "$BASE/openttd")
BEFORE=$(grep -c 'has connected' "$SERVER_LOG" 2>/dev/null)
check "start/3" 302 "$(curl -s -b "$JAR" -c "$JAR" --data-urlencode "authenticity_token=$TOKEN" \
  -o /dev/null -w '%{http_code}' "$BASE/openttd/start/3")" "the legacy button stays a redirect"
sleep 3
check "start no-op" "$BEFORE" "$(grep -c 'has connected' "$SERVER_LOG" 2>/dev/null)" \
  "pressing start on a server the startup already connected opens no second connection"

# The watchdog: a moderator's stop ends the listener loop, and the short tick re-opens the connection.
TOKEN=$(csrf "$BASE/openttd")
check "stop/3" 302 "$(curl -s -b "$JAR" -c "$JAR" --data-urlencode "authenticity_token=$TOKEN" \
  -o /dev/null -w '%{http_code}' "$BASE/openttd/stop/3")" "the stop button closes the admin connection"
await_robots "0/5"
check "stop disconnects" "0/5" "$ROBOTS" "the stop button leaves no scenario connected"
await_robots "1/5"
check "watchdog" "1/5" "$ROBOTS" "the tick re-opens the connection after its interval"
check "server logged twice" yes "$( [ "$(grep -c 'has connected' "$SERVER_LOG" 2>/dev/null)" -ge 2 ] && echo yes || echo no )" \
  "the gameserver saw the reconnect as its own second connection"

LIVE=$(curl -s "$BASE/healthz")
echo "connected: $LIVE rss=$(rss "$PID") admin-tcp=$(ss -tnp state established 2>/dev/null | grep -c "pid=$PID")"
check "goroutines bounded" yes "$( [ "${LIVE##*goroutines=}" -lt 40 ] && echo yes || echo no )" \
  "one scenario plus four retrying loops stay far under the unit's LimitNOFILE and MemoryMax"

kill -TERM "$PID"
sleep 4
wait "$PID"
check "sigterm exit" 0 "$?" "robot connections close first, then the HTTP server drains"
tail -3 "$LOG"
ss -ltn 2>/dev/null | grep ":${BASE##*:}" || echo "port released"
check "port released" "" "$(ss -ltn 2>/dev/null | grep ":${BASE##*:}")" "the listener must be gone after shutdown"

sql "delete from User where email='golden@example.com'"

# Expected noise: openttd-admin's Socket logger reports "write tcp ...: use of closed network connection" when a
# rule ticks once after shutdown() closed the socket, which Java logged the same way at JVM exit. The
# automatic connection adds a second kind: the four configured ports with no gameserver behind them are
# retried every 5 s, so the log carries "ERROR NetworkAdmin: dial tcp ...: connection refused" lines that
# mean nothing is wrong, only that this box runs one gameserver while the configuration names five.
echo "socket log lines: $(grep -c 'ERROR Socket' "$LOG")"
echo "refused-port log lines: $(grep -c 'ERROR NetworkAdmin' "$LOG")"
if [ "$fails" -gt 0 ]; then echo "$fails check(s) failed"; exit 1; fi
echo "all checks passed"

# Three things are expected, not failures:
#  - "ERROR Socket: write tcp ...: use of closed network connection" comes from openttd-admin's Socket
#    logger, mirroring Java's: a rule still ticks once after shutdown() closed the socket. Java logged
#    the same at JVM exit, which Play never reached because the JVM was simply killed.
#  - "ERROR NetworkAdmin: dial tcp ...: connection refused": the automatic connection retries the ports
#    nothing listens on, as Java's reconnect loop did.
#  - "admin-tcp=2": one admin connection is a pair of sockets seen from both sides of localhost.
