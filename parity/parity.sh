#!/usr/bin/bash
# One parity pass: reset the database to the production dump, capture Play's responses, reset again,
# capture the Go binary's responses, then diff against the committed oracle in test/golden/.
#
# Both sides must start from the same rows, because the pages read mutable data (Topic.views, the rolling
# one-month leaderboard window) and Play's own requests change some of it.
#
# Needs the Play dev server on :9000 and the production dump. The Go binary on GO_BASE (:9001) is started here
# when nothing listens on that port and stopped again on exit: capture-go.sh talks to a server, it does not launch
# one, and running the gate without a server answers 000 for every golden.
set -u
REPO=$(cd "$(dirname "$0")/.." && pwd)
DUMP=${SB_DUMP:-/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql}
SCRATCH=${SB_SCRATCH:-/tmp/opencode}
export SB_SCRATCH
export SB_PLAY_OUT=$SCRATCH/play-out
export SB_GO_OUT=$SCRATCH/go-out
# The database both passes read. Production gate: www. Staging gate: www_staging, so the gate never
# touches the rows Play serves.
export SB_SQL_DB=${SB_SQL_DB:-www}

restore() {
  mariadb -uplay -pplay -h 127.0.0.1 --protocol=tcp "$SB_SQL_DB" < "$DUMP"
}

GO_PID=""
start_go() {
	GO_BASE=${GO_BASE:-http://localhost:9001}
	EXIST=$(ss -ltnp state listening 2>/dev/null | grep ":${GO_BASE##*:}" | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2)
	if [ -n "$EXIST" ]; then return; fi
	SB_CONFIG="${SB_GO_CONF:-$REPO/conf/strategyboard.conf}" "${SB_BIN:-$REPO/bin/strategyboard}" \
	  --port "${GO_BASE##*:}" > "$SCRATCH/go-server.log" 2>&1 &
	GO_PID=$!
	sleep 3
}
stop_go() {
	if [ -n "$GO_PID" ]; then kill "$GO_PID" 2>/dev/null; fi
}
trap stop_go EXIT
start_go

restore
bash "$REPO/parity/capture-play.sh" > "$SCRATCH/play-capture.out" 2>&1
tail -3 "$SCRATCH/play-capture.out"

restore
bash "$REPO/parity/capture-go.sh" > "$SCRATCH/go-capture.out" 2>&1
tail -3 "$SCRATCH/go-capture.out"

# Leave the database exactly as the dump has it, so the next run starts clean.
restore

python3 "$REPO/parity/golden-diff.py"
