#!/usr/bin/bash
# Staging gate: the Go binary alone, against www_staging and the scratch gameservers (admin ports
# 4977..5377). Play keeps compiling and serving production, so the oracle here is the committed
# test/golden/ rather than a fresh Play capture. Same rows: www_staging is a copy of the dump, and
# the comparator ignores cookies, dates and lengths.
#
#
# Runs against SB_GO_BASE (default :8081) and a restored www_staging; the staging binary is started here when
# nothing listens on that port (SB_BIN, SB_GO_CONF name it).
set -u
REPO=$(cd "$(dirname "$0")/.." && pwd)
DUMP=${SB_DUMP:-/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql}
export SB_SQL_DB=${SB_SQL_DB:-www_staging}
export SB_GO_BASE=${SB_GO_BASE:-http://localhost:8081}
# capture-go.sh reads GO_BASE; SB_GO_BASE is staging.sh's own knob.
export GO_BASE=$SB_GO_BASE
export SB_GO_OUT=${SB_GO_OUT:-/tmp/opencode/go-out-staging}
export SB_SCRATCH=${SB_SCRATCH:-/tmp/opencode}
# The scratch gameserver is live, so the OpenTTD status boxes cannot match the oracle's "Server is
# down :(". The comparator records them; the round trip itself is checked separately.
export SB_STAGING=1

# The leaderboard is a function of the clock as much as of the rows: getLastMonthPlayerScores() asks for
# [now - 1 month, now). The oracle is a snapshot taken at one instant, so replaying it needs that instant -
# a live clock drifts a game out of the window and the totals differ. capture-play.sh wrote test/golden/ on
# 2026-11-29 at 06:34 (+01:00); pinning SB_NOW to it makes the gate reproducible at any later date. Play and
# Go read the same clock inside parity.sh, so the golden gate needs no knob.
export SB_NOW=${SB_NOW:-2026-11-29T06:34:34+01:00}

restore() {
  mariadb -uplay -pplay -h 127.0.0.1 --protocol=tcp "$SB_SQL_DB" < "$DUMP"
}

# The staging binary on SB_GO_BASE, started here when nothing listens on that port and stopped again only if
# this script started it. capture-go.sh talks to the server; it does not launch one, and running the gate with
# no server produces 000 responses for every golden. The default binary is the one make build just produced, so
# the gate always exercises the tree it is run from rather than whatever was installed last.
GO_PID=""
start_go() {
	EXIST=$(ss -ltnp state listening 2>/dev/null | grep ":${SB_GO_BASE##*:}" | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2)
	if [ -n "$EXIST" ]; then return; fi
	SB_CONFIG="${SB_GO_CONF:-/tmp/opencode/stg-go.conf}" "${SB_BIN:-$REPO/bin/strategyboard}" \
	  --port "${SB_GO_BASE##*:}" > "$SB_SCRATCH/go-staging-server.log" 2>&1 &
	GO_PID=$!
	sleep 3
}
stop_go() {
	if [ -n "$GO_PID" ]; then kill "$GO_PID" 2>/dev/null; fi
}
trap stop_go EXIT
start_go

restore
bash "$REPO/parity/capture-go.sh" > "$SB_SCRATCH/go-staging-capture.out" 2>&1
tail -3 "$SB_SCRATCH/go-staging-capture.out"

# Leave the staging database exactly as the dump has it.
restore

python3 "$REPO/parity/golden-diff.py"
