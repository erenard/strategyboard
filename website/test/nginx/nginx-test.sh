#!/usr/bin/bash
# nginx test harness for website/deploy/nginx.conf.
#
# The canonical file is a bare server block listening on 80/443. Privileged ports cannot be bound in this
# container at all - root here lives in a non-init user namespace (SELinux is off, capabilities are full),
# so bind() to :80 answers EACCES even as root and `nginx -t` on the canonical file fails at bind() rather
# than on syntax. This derives a test copy from it: sed replaces the two listen lines with 127.0.0.1:8090
# and 127.0.0.1:8443 ssl plus a throwaway self-signed certificate, and the proxy_pass with the staging
# upstream. Nothing else in the server block changes, so the directives production relies on
# (proxy_set_header, client_max_body_size, proxy_redirect, Content-Security-Policy) are the ones
# exercised. Binding :80/:443 itself is the host's job.
#
#   . /home/eric/www/tools/env.sh && SB_CONF=/tmp/opencode/stg-go.conf bash website/test/nginx/nginx-test.sh
#
# Needs the staging config for the upstream (SB_CONF) and the scratch database (SB_SQL_DB). Exits non-zero when
# any expectation below fails.
set -u
REPO=$(cd "$(dirname "$0")/../../.." && pwd)
SRC="$REPO/website/deploy/nginx.conf"
SCRATCH=${SB_SCRATCH:-/tmp/opencode/nginx-test}
BIN=${SB_BIN:-/usr/local/bin/strategyboard}
CONF=${SB_CONF:-/tmp/opencode/stg-go.conf}
UPSTREAM_PORT=${SB_UPSTREAM_PORT:-8081}
HTTP_PORT=${SB_HTTP_PORT:-8090}
HTTPS_PORT=${SB_HTTPS_PORT:-8443}
DB=${SB_SQL_DB:-www_staging}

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

mkdir -p "$SCRATCH"
openssl req -x509 -newkey rsa:2048 -keyout "$SCRATCH/key.pem" -out "$SCRATCH/cert.pem" \
  -days 1 -nodes -subj '/CN=localhost' >/dev/null 2>&1

sed -e "s|listen 80;|listen 127.0.0.1:$HTTP_PORT;|" \
    -e "s|listen 443;|listen 127.0.0.1:$HTTPS_PORT ssl;\n\tssl_certificate $SCRATCH/cert.pem;\n\tssl_certificate_key $SCRATCH/key.pem;|" \
    -e "s|proxy_pass http://127.0.0.1:8080;|proxy_pass http://127.0.0.1:$UPSTREAM_PORT;|" \
    "$SRC" > "$SCRATCH/server.conf"

cat > "$SCRATCH/nginx.conf" <<EOF
# Wrapper: the canonical server block needs events/http around it. Workers run as eric so they can write
# the scratch log; the master runs as root.
user eric;
worker_processes 1;
error_log $SCRATCH/error.log warn;
pid $SCRATCH/nginx.pid;
events { worker_connections 128; }
http {
	access_log $SCRATCH/access.log;
	include $SCRATCH/server.conf;
}
EOF

sql() { mariadb -uplay -pplay -h127.0.0.1 --protocol=tcp "$DB" -e "$1"; }
# -k because the test certificate is self-signed; production's certificate is trusted by the client.
code() { curl -sk -o /dev/null -w '%{http_code}' "$@"; }

# The upstream: the Go binary on $UPSTREAM_PORT, restarted fresh so its counters are meaningful.
OLD=$(ss -ltnp state listening 2>/dev/null | grep ":$UPSTREAM_PORT" | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2)
if [ -n "$OLD" ]; then kill "$OLD"; sleep 1; fi
"$BIN" --conf "$CONF" > "$SCRATCH/go.log" 2>&1 &
GO=$!
sleep 3

# Free the test ports first: a master left over from an earlier run keeps them bound, and nginx then fails
# to bind while the old instance answers the checks with whatever upstream it happens to have.
if [ -f "$SCRATCH/nginx.pid" ]; then sudo nginx -s stop -c "$SCRATCH/nginx.conf" 2>/dev/null; fi
for port in "$HTTP_PORT" "$HTTPS_PORT"; do
	EXIST=$(ss -ltnp state listening 2>/dev/null | grep ":$port" | grep -o 'pid=[0-9]*' | head -1 | cut -d= -f2)
	[ -n "$EXIST" ] && sudo kill "$EXIST"
done
sleep 1

sudo nginx -t -c "$SCRATCH/nginx.conf" 2>&1 | tail -2
# Truncated, not appended: the count at the end is this run's, and an earlier run's bind() failures or
# rejected POSTs would read as failures of the config being tested.
sudo truncate -s 0 "$SCRATCH/error.log"
sudo nginx -c "$SCRATCH/nginx.conf"

# nginx's listeners are ready a moment after the master forks; without waiting, the first TLS request
# arrives before ssl is bound and curl gets an empty body.
wait_for() {
	for _ in 1 2 3 4 5 6 7 8 9 10; do
		[ "$(code "$1")" = 200 ] && return 0
		sleep 1
	done
	return 1
}
check "http ready"   200 "$(wait_for "http://localhost:$HTTP_PORT/healthz"; code "http://localhost:$HTTP_PORT/healthz")" "nginx never answered /healthz over http"
check "tls ready"    200 "$(wait_for "https://localhost:$HTTPS_PORT/healthz"; code "https://localhost:$HTTPS_PORT/healthz")" "nginx never answered /healthz over tls"

sql "delete from User where email='golden@example.com'"
sql "insert into User(email,passwordHash,name,uuid,active,confirmed,group_id) values('golden@example.com','5ebe2294ecd0e0f08eab7690d2a6ee69','GoldenAdmin','GO01',b'1',b'1',1)"

HOST="www.strategyboard.net"
check "home"          200 "$(code -H "Host: $HOST" http://localhost:$HTTP_PORT/)"                       "rendered through the proxy"
# /users, not /scores: the leaderboard redirects anonymously (scores-index.golden is a 302), so only
# the members list proves that an anonymous page renders through the proxy.
check "users"         200 "$(code -H "Host: $HOST" http://localhost:$HTTP_PORT/users)"               "the members list answers anonymously behind nginx"
check "embedded css"  200 "$(code -H "Host: $HOST" http://localhost:$HTTP_PORT/public/stylesheets/app.css)" "the binary serves public/ from its embedded assets"
check "embedded gif"  200 "$(code -H "Host: $HOST" http://localhost:$HTTP_PORT/images/openttd/artic_on.gif)" "the /images/ route is served by the binary too"
check "404 page"      404 "$(code -H "Host: $HOST" http://localhost:$HTTP_PORT/no/controller/here)"     "nginx must not swallow the app's 404 page"
# /healthz names the build the upstream binary carries. Through the proxy the label must arrive unchanged,
# and a hash rather than "unknown" says the binary in use was built from this repository: a binary installed
# before the label existed answers /healthz without a revision, so this is also the check that the install
# is current.
check "healthz build" 1 "$(curl -sk -H "Host: $HOST" http://localhost:$HTTP_PORT/healthz | grep -c '^ok revision=[0-9a-f]\{40\}')" "the upstream binary must name its commit"

# CSP: nginx's header, not the binary's - nothing in website/ sets one, so the policy in website/deploy/nginx.conf
# is the only thing that decides whether the layout's two CDN stylesheets load. style-src must allow
# jsDelivr, and font-src too: Font Awesome's webfonts resolve against the CSS's own URL, and font-src
# falls back to default-src when undeclared. 'always' is what makes the 404 page carry the header.
# Both fetches are plain GETs that nginx answers, so they add no nginx error line and the count at
# the end of the script still expects the one client_max_body_size refusal.
curl -s -D "$SCRATCH/csp-200.txt" -o /dev/null -H "Host: $HOST" http://localhost:$HTTP_PORT/users
curl -s -D "$SCRATCH/csp-404.txt" -o /dev/null -H "Host: $HOST" http://localhost:$HTTP_PORT/no/controller/here
csp() { grep -m1 -i 'content-security-policy:' "$1" | tr -d '\r'; }
check "csp sent"      1 "$(grep -c -i 'content-security-policy:' "$SCRATCH/csp-200.txt")" "a rendered page must carry the policy"
check "csp on 404"    1 "$(grep -c -i 'content-security-policy:' "$SCRATCH/csp-404.txt")" "'always' must cover the app's 404 page too"
check "csp style-src" 1 "$(csp "$SCRATCH/csp-200.txt" | grep -c 'style-src[^;]*cdn\.jsdelivr\.net')" "Bulma and Font Awesome's CSS come from jsDelivr"
check "csp font-src"  1 "$(csp "$SCRATCH/csp-200.txt" | grep -c 'font-src[^;]*cdn\.jsdelivr\.net')" "and so do Font Awesome's webfonts"
# client_max_body_size 2M: nginx refuses before the binary sees the request. Streamed, because a 3 MB
# literal argument is too long for the shell's argument list.
check "body over 2M"  413 "$(head -c 3000000 /dev/zero | tr '\0' 'x' | curl -s -o /dev/null -w '%{http_code}' \
  -H "Host: $HOST" -H "Content-Type: application/x-www-form-urlencoded" --data-binary @- \
  http://localhost:$HTTP_PORT/login)" "the limit must apply at nginx, not at the binary"

# Plain http: the redirect's Location must name the proxied host, not the upstream address, and no cookie
# may carry Secure - a flag set on a cleartext response makes the browser stop sending the session back.
JAR=$SCRATCH/plain.jar; rm -f "$JAR"
TOKEN=$(curl -s -b "$JAR" -c "$JAR" "http://localhost:$HTTP_PORT/login" | grep -o 'name="authenticity_token" value="[^"]*"' | head -1 | sed 's/.*value="//;s/"$//')
curl -s -b "$JAR" -c "$JAR" --data-urlencode "username=golden@example.com" \
  --data-urlencode "password=secret" --data-urlencode "authenticity_token=$TOKEN" \
  -o /dev/null -D "$SCRATCH/http-headers.txt" -w '%{http_code}' \
  "http://localhost:$HTTP_PORT/login" > "$SCRATCH/http-code.txt"
check "http login"    302 "$(cat "$SCRATCH/http-code.txt")"       "login through the proxy"
check "http location" "http://localhost/" "$(grep -m1 '^Location:' "$SCRATCH/http-headers.txt" | tr -d '\r' | sed 's/^Location: //')" "Location must carry the proxied host"
check "http secure"   0 "$(grep -c 'Secure' "$SCRATCH/http-headers.txt")" "X-Forwarded-Proto: http must not set Secure"

# TLS. gorilla/csrf adds a second requirement on a mutating request served over TLS: an Origin header, or a
# same-origin https Referer. A browser sends both (Origin on POST, Referer under the default policy) and
# nginx forwards them untouched; curl sends neither, so the cases are checked one by one. Host is overridden
# to "localhost" because nginx's $host drops the port, and gorilla compares Origin/Referer against the Host
# the binary sees.
TLS="https://localhost:$HTTPS_PORT"
JAR=$SCRATCH/tls.jar; rm -f "$JAR"
curl -sk -H "Host: localhost" -c "$JAR" -o "$SCRATCH/tls-page.html" -D "$SCRATCH/tls-get-headers.txt" "$TLS/login"
TOKEN=$(grep -o 'name="authenticity_token" value="[^"]*"' "$SCRATCH/tls-page.html" | sed 's/.*value="//;s/"$//')
check "tls cookies"   2 "$(grep -c 'Secure' "$SCRATCH/tls-get-headers.txt")" "session + csrf must both carry Secure over TLS"
tls_post() {
	curl -sk -b "$JAR" -c "$JAR" -H "Host: localhost" -o /dev/null -D "$SCRATCH/tls-headers.txt" \
	  --data-urlencode "username=golden@example.com" --data-urlencode "password=secret" \
	  --data-urlencode "authenticity_token=$TOKEN" -w '%{http_code}' "$@" "$TLS/login"
}
check "tls no origin"  403 "$(tls_post)"                                                              "gorilla rejects a TLS POST with neither Origin nor Referer"
check "tls origin"     302 "$(tls_post -H "Origin: https://localhost")"                               "Origin matching the proxied Host is accepted"
check "tls bad referer" 403 "$(tls_post -H "Referer: https://www.strategyboard.net/login")"          "a referer from another host is refused"
check "tls referer"    302 "$(tls_post -H "Referer: https://localhost/login")"                        "a same-origin https referer is accepted"
check "tls location"  "https://localhost/" "$(grep -m1 '^Location:' "$SCRATCH/tls-headers.txt" | tr -d '\r' | sed 's/^Location: //')" "absoluteURL must use the forwarded scheme"
check "tls secure"     1 "$(grep -c 'Secure' "$SCRATCH/tls-headers.txt")" "the session cookie the login writes must carry Secure"

kill "$GO" 2>/dev/null
sudo nginx -s stop -c "$SCRATCH/nginx.conf" 2>/dev/null
sleep 1
sql "delete from User where email='golden@example.com'"

# Expected log entries: the app records the two TLS rejections with gorilla's reason ("referer not
# supplied", "referer invalid"), and nginx logs exactly one line - the client_max_body_size refusal.
check "app csrf log"  2 "$(grep -c 'csrf:' "$SCRATCH/go.log")" "the two TLS rejections above, each with its reason"
check "nginx errors"  1 "$(grep -c '' "$SCRATCH/error.log")" "only the client_max_body_size refusal is expected"
if [ "$fails" -gt 0 ]; then echo "$fails check(s) failed"; exit 1; fi
echo "all checks passed"
