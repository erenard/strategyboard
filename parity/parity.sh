#!/usr/bin/bash
# One parity pass: reset the database to the production dump, capture Play's responses, reset again,
# capture the Go binary's responses, then diff against the committed oracle in test/golden/.
#
# Both sides must start from the same rows, because the pages read mutable data (Topic.views, the rolling
# one-month leaderboard window) and Play's own requests change some of it.
#
# Needs the Play dev server on :9000, the Go binary on :9001, and the production dump.
set -u
REPO=$(cd "$(dirname "$0")/.." && pwd)
DUMP=${SB_DUMP:-/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql}
SCRATCH=${SB_SCRATCH:-/tmp/opencode}
export SB_SCRATCH
export SB_PLAY_OUT=$SCRATCH/play-out
export SB_GO_OUT=$SCRATCH/go-out
# The database both passes read. Production gate: www. Staging gate: www_staging, so the gate never
# touches the rows Play serves.
export SB_DB=${SB_DB:-www}

restore() {
  mariadb -uplay -pplay -h 127.0.0.1 --protocol=tcp "$SB_DB" < "$DUMP"
}

restore
bash "$REPO/parity/capture-play.sh" > "$SCRATCH/play-capture.out" 2>&1
tail -3 "$SCRATCH/play-capture.out"

restore
bash "$REPO/parity/capture-go.sh" > "$SCRATCH/go-capture.out" 2>&1
tail -3 "$SCRATCH/go-capture.out"

# Leave the database exactly as the dump has it, so the next run starts clean.
restore

python3 "$REPO/parity/golden-diff.py"
