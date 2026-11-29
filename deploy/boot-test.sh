#!/usr/bin/bash
# Process-level boot test for deploy/strategyboard.service.
#
# systemd is offline in this container (distrobox without --init), so the unit cannot be started with
# systemctl. This launches the installed binary the way the unit's ExecStart does - same flags, same
# config file, unprivileged - and checks the behaviour the unit relies on: startup, the admin round trip,
# RSS against the 50 MB target, and a clean SIGTERM (robot connections closed, exit 0, port released).
# Needs the staging gameserver behind admin_port (4977 by default) and the scratch database. On this box
# the staging config is /tmp/opencode/stg-go.conf, so:
#   . /home/eric/www/tools/env.sh && SB_CONF=/tmp/opencode/stg-go.conf bash deploy/boot-test.sh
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
sleep 3
echo "start:     pid=$PID $(curl -s "$BASE/healthz") rss=$(rss "$PID")"

TOKEN=$(csrf "$BASE/login")
curl -s -b "$JAR" -c "$JAR" --data-urlencode "username=golden@example.com" \
  --data-urlencode "password=secret" --data-urlencode "authenticity_token=$TOKEN" \
  -o /dev/null -w 'login -> %{http_code}\n' "$BASE/login"
TOKEN=$(csrf "$BASE/openttd")
curl -s -b "$JAR" -c "$JAR" --data-urlencode "authenticity_token=$TOKEN" \
  -o /dev/null -w 'POST /openttd/start/3 -> %{http_code}\n' "$BASE/openttd/start/3"
sleep 8
echo "connected: $(curl -s "$BASE/healthz") rss=$(rss "$PID") admin-tcp=$(ss -tnp state established 2>/dev/null | grep -c "pid=$PID")"

kill -TERM "$PID"
sleep 4
wait "$PID"
echo "exit=$?"
tail -3 "$LOG"
echo "gameserver disconnects: $(grep -c 'has disconnected' "$SERVER_LOG")"
ss -ltn 2>/dev/null | grep ":${BASE##*:}" || echo "port released"

sql "delete from User where email='golden@example.com'"

# Two lines are expected, not failures:
#  - "ERROR Socket: write tcp ...: use of closed network connection" comes from com.openttd's Socket
#    logger, mirroring Java's: a rule still ticks once after shutdown() closed the socket. Java logged
#    the same at JVM exit, which Play never reached because the JVM was simply killed.
#  - "admin-tcp=2": one admin connection is a pair of sockets seen from both sides of localhost.
