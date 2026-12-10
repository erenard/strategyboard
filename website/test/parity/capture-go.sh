#!/usr/bin/bash
# Capture the Go binary's responses in the golden format, for golden-diff.py against website/test/golden/.
# The parity gate captured Go on 9001 beside Play's 9000; staging runs on 8081 (SB_GO_BASE). The
# comparator normalizes the host in Location headers.
set -u
BASE=${GO_BASE:-http://localhost:9001}
OUT=${SB_GO_OUT:-/tmp/opencode/go-out}
SCRATCH=${SB_SCRATCH:-/tmp/opencode}
# The database the logged-in captures insert their throwaway admin row into. Staging runs against
# www_staging so the gate never writes to a served database.
DB=${SB_SQL_DB:-www}
mkdir -p "$OUT"
JAR=$SCRATCH/go-cookies.txt
rm -f "$JAR"

# name url [extra curl args...]
cap() {
  name="$1"; url="$2"; shift 2
  tmp=$SCRATCH/go-body.$$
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

# Anonymous, no cookie first. Both are open() routes, so neither bootstraps a session: / is the OpenTTD
# page, /news is the leaderboard page Application.index() now answers on.
cap root                    /
cap news                    /news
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
cap profile-nocookie        /profile
cap admin-nocookie          /admin
cap html5                   /html5
cap html5-life              /html5/life
cap html5-mandelbrot        /html5/mandelbrot
cap not-found               /no/such/page
# A bare url naming a controller class. forum.messages is gone with the forum feature, so the capture
# pins the legacy catch-all against forum.users, a controller the binary still knows.
cap legacy-catchall         /forum.users/index
cap captcha                 /captcha?id=golden-uuid
cap app-css                 /public/stylesheets/app.css
cap theme-css               /public/stylesheets/theme-slate.css
cap robots                  /robots.txt
cap favicon                 /favicon.ico
cap logo                    /images/openttd/openttdLogo.png

# Anonymous with a bootstrap session.
cap profile-anon-session    /profile

# State-changing GETs: Go answers 405 (D-2), so Play's goldens stay as reference. The forum (Un)lock
# urls went with the feature, so only the OpenTTD ones are captured here.
cap openttd-start-get       /openttd/start/3
cap openttd-stop-get        /openttd/stop/3

# Logged-in captures against the same throwaway admin row golden.sh inserts.
mariadb -uplay -pplay -h 127.0.0.1 --protocol=tcp "$DB" -e \
  "insert into User(email,passwordHash,name,uuid,active,confirmed,group_id) values('golden@example.com','5ebe2294ecd0e0f08eab7690d2a6ee69','GoldenAdmin','GO01',b'1',b'1',1)" >/dev/null 2>&1
rm -f "$JAR"
# gorilla/csrf checks every POST, so the login needs the token the form renders; Play had none. The
# token is base64, so it must be percent-encoded: a raw '+' in a urlencoded body decodes to a space.
TOKEN=$(curl -s -b "$JAR" -c "$JAR" "$BASE/login" | grep -o 'name="authenticity_token" value="[^"]*"' | head -1 | sed 's/.*value="//;s/"$//')
curl -s -b "$JAR" -c "$JAR" --data-urlencode "username=golden@example.com" --data-urlencode "password=secret" \
  --data-urlencode "remember=false" --data-urlencode "authenticity_token=$TOKEN" "$BASE/login" -o /dev/null
cap admin-chooser           /admin/
cap admin-users-list        /admin/adminusers
cap admin-users-show        /admin/adminusers/2
cap admin-users-edit        /admin/adminusers/2/edit
cap admin-users-new         /admin/adminusers/new
cap admin-usergroups-list   /admin/adminusergroups
cap users-index-logged      /users
cap user-show-logged        /users/2
cap profile-logged          /profile
cap scores-export-logged    /scores/exportCSV
cap openttd-logged          /openttd
mariadb -uplay -pplay -h 127.0.0.1 --protocol=tcp "$DB" -e "delete from User where email='golden@example.com'" >/dev/null 2>&1
