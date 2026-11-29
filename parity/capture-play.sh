#!/usr/bin/bash
# Capture Play's own responses as the parity oracle. Run it after a dump restore (see parity.sh) so the
# goldens describe the production rows, not whatever the previous pass mutated.
set -u
REPO=$(cd "$(dirname "$0")/.." && pwd)
BASE=${PLAY_BASE:-http://localhost:9000}
# The oracle by default; parity.sh points it at a scratch directory so a verification run never dirties
# the committed goldens.
OUT=${SB_PLAY_OUT:-$REPO/test/golden}
# The database the logged-in captures insert their throwaway admin row into. Staging runs against
# www_staging so a gate never writes to the database Play serves.
DB=${SB_SQL_DB:-www}
SCRATCH=${SB_SCRATCH:-/tmp/opencode}
mkdir -p "$OUT"
JAR=$SCRATCH/golden-cookies.txt
rm -f "$JAR"

# name url [extra curl args...]
cap() {
  name="$1"; url="$2"; shift 2
  tmp=$SCRATCH/golden-body.$$
  code=$(curl -s -b "$JAR" -c "$JAR" -o "$tmp" -w '%{http_code}' "$BASE$url" "$@")
  {
    printf 'status: %s\n' "$code"
    curl -s -b "$JAR" -c "$JAR" -D - -o /dev/null "$BASE$url" "$@" | grep -iv '^server:' | tr -d '\r'
    printf '\n--- body ---\n'
    cat "$tmp"
  } > "$OUT/$name.golden"
  rm -f "$tmp"
  printf '%-34s %s -> %s\n' "$name" "$url" "$code"
}

# anonymous, no cookie first (the secure module redirects unauthenticated GETs to /login)
cap root                    /
cap forums-index            /forums
cap forum-special-403       /forums/1
cap forum-general-200       /forums/4
cap topic-show              /forums/4/topics/225
cap topic-show-forum1       /forums/1/topics/1
cap openttd                 /openttd
cap scores-index            /scores
cap scores-forever          /scores/forever
cap scores-export-anon      /scores/exportCSV
cap users-index             /users
cap user-show               /users/2
cap login                   /login
cap logout                  /logout
cap signup                  /signup
cap forgotten-password      /forgottenPassword
cap forgotten-email         /forgottenEmail
cap messages-inbox-nocookie /messages/inbox
cap messages-outbox-nocookie /messages/outbox
cap profile-nocookie        /profile
cap admin-nocookie          /admin
cap html5                   /html5
cap html5-life              /html5/life
cap html5-mandelbrot        /html5/mandelbrot
cap not-found               /no/such/page
cap legacy-catchall         /forum.messages/inbox
cap attachments-anon        /attachments/1
cap captcha                 /captcha?id=golden-uuid
cap app-css                 /public/stylesheets/app.css
cap theme-css               /public/stylesheets/theme-slate.css
cap robots                  /robots.txt
cap favicon                 /favicon.ico
cap logo                    /images/openttd/openttdLogo.png

# anonymous with a bootstrap session (the cookie jar now holds username="")
cap profile-anon-session    /profile
cap messages-inbox-session  /messages/inbox
cap messages-outbox-session /messages/outbox

# state-changing GETs still work on Play: captured as reference, Go turns them into 405 (D-2)
cap forum-lock-get          /forums/4/lock
cap topic-lock-get          /forums/4/topics/1/lock
cap openttd-start-get       /openttd/start/3
cap openttd-stop-get        /openttd/stop/3

# logged-in captures against a throwaway admin row, deleted afterwards: the dump has no account whose
# password is known, and the dev DB keeps the production hashes.
mariadb -uplay -pplay -h 127.0.0.1 --protocol=tcp "$DB" -e \
  "insert into User(email,passwordHash,name,uuid,active,confirmed,group_id) values('golden@example.com','5ebe2294ecd0e0f08eab7690d2a6ee69','GoldenAdmin','GO01',b'1',b'1',1)" >/dev/null 2>&1
rm -f "$JAR"
curl -s -b "$JAR" -c "$JAR" -d 'username=golden@example.com&password=secret&remember=false' "$BASE/login" -o /dev/null
cap admin-chooser           /admin/
cap admin-users-list        /admin/adminusers
cap admin-users-show        /admin/adminusers/2
cap admin-users-edit        /admin/adminusers/2/edit
cap admin-users-new         /admin/adminusers/new
cap admin-categories-list   /admin/admincategories
cap admin-forums-list       /admin/adminforums
cap admin-permissions-list  /admin/adminpermissions
cap admin-topics-list       /admin/admintopics
cap admin-usergroups-list   /admin/adminusergroups
cap admin-attachments-list  /admin/adminattachments
cap forums-moderator        /forums
cap forum-special-moderator /forums/1
cap topic-show-moderator    /forums/1/topics/1
cap users-index-logged      /users
cap user-show-logged        /users/2
cap profile-logged          /profile
cap messages-inbox-logged   /messages/inbox
cap messages-outbox-logged  /messages/outbox
cap scores-export-logged    /scores/exportCSV
cap openttd-logged          /openttd
cap attachments-logged      /attachments/1
mariadb -uplay -pplay -h 127.0.0.1 --protocol=tcp "$DB" -e "delete from User where email='golden@example.com'" >/dev/null 2>&1
