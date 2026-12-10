#!/usr/bin/bash
# Live integration ladder (migration plan, Phase 6 step 4): the robot, the rules and the leaderboard
# against a real database, and against a real dedicated server when one can be started.
#
#   make ladder                          # both halves
#   SB_LADDER=1 go test ./website/test/integration/robot/   # the same tests, without this script
#
# The two halves are separate tests because they need different servers: the saveGame/endGame round trip
# is driven with the packets a server really sends on a scripted admin connection (chat that arrives from
# an admin connection is relayed to admins as console text, not as a ChatEvent, so the rules cannot be
# driven from one), and the live half checks the connection, the published game state and the "Server is
# down :(" degradation against a gameserver.
#
# Needs MariaDB running (sudo tools/start-mariadb.sh) and the scratch database www_staging. The dump is
# restored before and after, so the rows the ladder writes never outlive it. The gameserver is started
# from this repository's gameserver/openttd.cfg (admin 3977, game 3979) with no -t: the library's protocol
# suite pins the cfg's 1950 start year, and a server launched with -t 1900 fails TestJoinAndWelcome.
set -u
REPO=$(cd "$(dirname "$0")/../../.." && pwd)
ENV=${SB_ENV:-/home/eric/www/tools/env.sh}
DUMP=${SB_DUMP:-/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql}
SOCKET=${SB_SOCKET:-/var/run/mariadb/mariadb.sock}
SQL_DB=${SB_SQL_DB:-www_staging}
CONF=${SB_LADDER_CONF:-/tmp/opencode/ladder-go.conf}
ADMIN_PORT=${SB_LADDER_ADMIN_PORT:-3977}
SERVER_LOG=${SB_LADDER_SERVER_LOG:-/tmp/opencode/ladder-server.log}

mariadb_available() {
  mariadb-admin -uplay -pplay --socket="$SOCKET" ping >/dev/null 2>&1
}

database_exists() {
  mariadb -uplay -pplay --socket="$SOCKET" -e "show tables" "$SQL_DB" 2>/dev/null | grep -q '^User$'
}

restore() {
  mariadb -uplay -pplay --socket="$SOCKET" "$SQL_DB" < "$DUMP"
}

if ! mariadb_available; then
  echo "ladder: MariaDB is not answering on $SOCKET - start it with sudo tools/start-mariadb.sh" >&2
  exit 1
fi

# The scratch database is created by the staging gate; it needs root, so this only offers the command.
if ! database_exists; then
  echo "ladder: $SQL_DB has no schema. Create it with:" >&2
  echo "  sudo mariadb --socket=$SOCKET -e \"create database if not exists $SQL_DB character set utf8mb4; grant all privileges on $SQL_DB.* to 'play'@'localhost'; flush privileges\"" >&2
  echo "then restore the dump: mariadb -uplay -pplay --socket=$SOCKET $SQL_DB < $DUMP" >&2
  exit 1
fi

# The ladder's config is the staging config with the admin port base moved onto the gameserver this
# script starts, and the scratch database.
STAGING_CONF=${SB_STAGING_CONF:-/tmp/opencode/stg-go.conf}
if [ -e "$STAGING_CONF" ]; then
  sed -e "s/^openttd.adminport.base=.*/openttd.adminport.base=$ADMIN_PORT/" "$STAGING_CONF" > "$CONF"
else
  echo "ladder: $STAGING_CONF is missing; write SB_LADDER_CONF yourself (db=$SQL_DB, openttd.adminport.base=$ADMIN_PORT)" >&2
fi

restore

SERVER_PID=""
stop_server() {
  if [ -n "$SERVER_PID" ]; then kill "$SERVER_PID" 2>/dev/null; fi
}
trap stop_server EXIT

# The gamescript the server loads (openttd.cfg's [game_scripts] AdminCmd) must exist, or the announcements
# the rules send reach nothing.
mkdir -p "$REPO/gameserver/game"
if ! ls "$REPO"/gameserver/game/AdminCmd-*.tar >/dev/null 2>&1; then
  echo "ladder: no gamescript in gameserver/game - run make gamescript first" >&2
fi

if ! ss -ltn state listening 2>/dev/null | grep -q ":$ADMIN_PORT"; then
  (cd "$REPO" && openttd -D -d 9,console=1,sprite=0,grf=0,sl=0 -c gameserver/openttd.cfg -x) > "$SERVER_LOG" 2>&1 &
  SERVER_PID=$!
  for _ in 1 2 3 4 5 6 7 8; do
    if ss -ltn state listening 2>/dev/null | grep -q ":$ADMIN_PORT"; then break; fi
    sleep 2
  done
  if ! ss -ltn state listening 2>/dev/null | grep -q ":$ADMIN_PORT"; then
    echo "ladder: no gameserver came up on $ADMIN_PORT, see $SERVER_LOG" >&2
    exit 1
  fi
fi

. "$ENV"
SB_LADDER=1 SB_LADDER_CONF="$CONF" SB_LADDER_ADMIN_PORT="$ADMIN_PORT" \
  SB_LADDER_SERVER_PID="${SERVER_PID:-}" SB_LADDER_SERVER_LOG="$SERVER_LOG" \
  go test -count=1 ./website/test/integration/robot/

# Leave the scratch database as the dump has it.
restore
