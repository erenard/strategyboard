#!/usr/bin/bash
# Staging gate: the Go binary alone, against www_staging and the scratch gameservers (admin ports
# 4977..5377). Play keeps compiling and serving production, so the oracle here is the committed
# test/golden/ rather than a fresh Play capture. Same rows: www_staging is a copy of the dump, and
# the comparator ignores cookies, dates and lengths.
#
# Needs the staging binary (SB_GO_BASE, default :8081) and a restored www_staging.
set -u
REPO=$(cd "$(dirname "$0")/.." && pwd)
DUMP=${SB_DUMP:-/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql}
export SB_DB=${SB_DB:-www_staging}
export SB_GO_BASE=${SB_GO_BASE:-http://localhost:8081}
# capture-go.sh reads GO_BASE; SB_GO_BASE is staging.sh's own knob.
export GO_BASE=$SB_GO_BASE
export SB_GO_OUT=${SB_GO_OUT:-/tmp/opencode/go-out-staging}
export SB_SCRATCH=${SB_SCRATCH:-/tmp/opencode}
# The scratch gameserver is live, so the OpenTTD status boxes cannot match the oracle's "Server is
# down :(". The comparator records them; the round trip itself is checked separately.
export SB_STAGING=1

restore() {
  mariadb -uplay -pplay -h 127.0.0.1 --protocol=tcp "$SB_DB" < "$DUMP"
}

restore
bash "$REPO/parity/capture-go.sh" > "$SB_SCRATCH/go-staging-capture.out" 2>&1
tail -3 "$SB_SCRATCH/go-staging-capture.out"

# Leave the staging database exactly as the dump has it.
restore

python3 "$REPO/parity/golden-diff.py"
