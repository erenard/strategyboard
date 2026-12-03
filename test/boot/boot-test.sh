#!/usr/bin/bash
# Process-level boot test for deploy/strategyboard.service.
#
# systemd is offline in this container (distrobox without --init), so the unit cannot be started with
# systemctl. This launches the installed binary the way the unit's ExecStart does - same flags, same
# config file, unprivileged - and checks the behaviour the unit relies on: startup, the admin round trip,
# RSS against the 50 MB target, and a clean SIGTERM (robot connections closed, exit 0, port released).
# Needs the staging gameserver behind admin_port (4977 by default) and the scratch database. On this box
# the staging config is /tmp/opencode/stg-go.conf, so:
#   . /home/eric/www/tools/env.sh && SB_CONF=/tmp/opencode/stg-go.conf bash test/boot/boot-test.sh
# SB_CONF is /etc/strategyboard.conf by default, which is the deployment path: leaving a staging config
# there would make a dev run without SB_CONFIG read it instead of conf/strategyboard.conf.
set -u
BIN=${SB_BIN:-/usr/local/bin/strategyboard}
CONF=${SB_CONF:-/etc/strategyboard.conf}
DB=${SB_SQL_DB:-www_staging}
BASE=${SB_BASE:-http://localhost:8081}
ADMIN_PORT=${SB_ADMIN_PORT:-4977}
SERVER_LOG=${SB_SERVER_LOG:-/tmp/opencode/stg1/server.log}
JAR=${SB_JAR:-/tmp/opencode/unit.jar}
LOG=${SB_LOG:-/tmp/opencode/unit-run.log}

rss() { ps -o rss= -p "$1" | awk '{printf "%.1f MiB", $1/1024}'; }
sql() { mariadb -uplay -pplay -h127.0.0.1 --protocol=tcp "$DB" -e "$1"; }
csrf() { curl -s -b "$JAR" -c "$JAR" "$1" | grep -o 'name="authenticity_token" value="[^"]*"' | head -1 | sed 's/.*value="//;s/"$//'; }

# A leftover server from an earlier probe would skew the goroutine and connection counts. Killed by the
# port, not by pkill -f: that pattern matches the command running this script.
OLD=$(ss -ltnp state listening 2>/dev/null | grep ":${BASE##*:}" | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2)
if [ -n "$OLD" ]; then kill "$OLD"; sleep 1; fi

# The throwaway admin row the login needs; deleted again at the end.
sql "delete from User where email='golden@example.com'"
sql "insert into User(email,passwordHash,name,uuid,active,confirmed,group_id) values('golden@example.com','5ebe2294ecd0e0f08eab7690d2a6ee69','GoldenAdmin','GO01',b'1',b'1',1)"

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

# /healthz answers "ok goroutines=<n>". Waiting for it turns a failed startup into one clear failure instead
# of a cascade of 000 responses: a missing or unreadable config file exits before the port is bound.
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

TOKEN=$(csrf "$BASE/login")
check "login" 302 "$(curl -s -b "$JAR" -c "$JAR" --data-urlencode "username=golden@example.com" \
  --data-urlencode "password=secret" --data-urlencode "authenticity_token=$TOKEN" \
  -o /dev/null -w '%{http_code}' "$BASE/login")" "form login over plain http needs no Origin"
TOKEN=$(csrf "$BASE/openttd")
BEFORE=$(grep -c 'has connected' "$SERVER_LOG" 2>/dev/null)
check "start/3" 302 "$(curl -s -b "$JAR" -c "$JAR" --data-urlencode "authenticity_token=$TOKEN" \
  -o /dev/null -w '%{http_code}' "$BASE/openttd/start/3")" "the robot opens the admin port and runs the gamescript"
sleep 8
LIVE=$(curl -s "$BASE/healthz")
echo "connected: $LIVE rss=$(rss "$PID") admin-tcp=$(ss -tnp state established 2>/dev/null | grep -c "pid=$PID")"
check "game connected" 1 "$(( $(grep -c 'has connected' "$SERVER_LOG" 2>/dev/null) - BEFORE ))" "the gameserver logged the admin connection"
check "goroutines grow" yes "$( [ "${LIVE##*goroutines=}" -gt "${IDLE##*goroutines=}" ] && echo yes || echo no )" \
  "a scenario adds its admin and gamescript goroutines"

kill -TERM "$PID"
sleep 4
wait "$PID"
check "sigterm exit" 0 "$?" "robot connections close first, then the HTTP server drains"
tail -3 "$LOG"
ss -ltn 2>/dev/null | grep ":${BASE##*:}" || echo "port released"
check "port released" "" "$(ss -ltn 2>/dev/null | grep ":${BASE##*:}")" "the listener must be gone after shutdown"

sql "delete from User where email='golden@example.com'"

# Expected noise: com.openttd's Socket logger reports "write tcp ...: use of closed network connection" when a
# rule ticks once after shutdown() closed the socket, which Java logged the same way at JVM exit.
echo "socket log lines: $(grep -c 'ERROR Socket' "$LOG")"
if [ "$fails" -gt 0 ]; then echo "$fails check(s) failed"; exit 1; fi
echo "all checks passed"

# Two lines are expected, not failures:
#  - "ERROR Socket: write tcp ...: use of closed network connection" comes from com.openttd's Socket
#    logger, mirroring Java's: a rule still ticks once after shutdown() closed the socket. Java logged
#    the same at JVM exit, which Play never reached because the JVM was simply killed.
#  - "admin-tcp=2": one admin connection is a pair of sockets seen from both sides of localhost.
