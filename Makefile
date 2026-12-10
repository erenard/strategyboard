# The StrategyBoard binary. Every target is plain Go (plus python3 for the gamescript tar).
#
# On this box the Go toolchain comes from tools/env.sh, so:
#   . /home/eric/www/tools/env.sh && make all

GO       ?= go
TEMPL    ?= github.com/a-h/templ/cmd/templ@v0.3.1118
# Not LINT: GNU make ships a built-in LINT (the C linter of the implicit rules), and ?= leaves a
# built-in in place, so the package would never reach the recipe.
LINTPKG  ?= github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
ENV      ?= /home/eric/www/tools/env.sh
BIN      ?= bin/strategyboard
LDFLAGS  := -s -w

.PHONY: all gen fmt lint vet test build gamescript staging ladder install nginx-test boot-test clean

all: gen lint vet test build

# templ's code generator: each *.templ becomes a *_templ.go. The generated files are committed, so
# building the binary never needs the generator; only view edits do.
gen:
	$(GO) run $(TEMPL) generate

# Format the tree in place: gofmt over every Go file, and templ fmt over src/views/*.templ. gofmt walks
# directories instead of package patterns, so one sweep reaches the nested src/openttd module too. The
# generated *_templ.go files come out of the generator gofmt-clean, so this never touches them.
#
# templ fmt re-indents template text and normalises attribute spacing, but the bytes it renders are the
# bytes it rendered before: `make fmt` then `make gen` leaves test/golden/ untouched, which is what the
# staging gate checks.
fmt:
	gofmt -w .
	$(GO) run $(TEMPL) fmt .

# Check the tree without changing it: gofmt's list of unformatted files, then golangci-lint's standard
# set (errcheck, govet, ineffassign, staticcheck, unused) on both modules — the rules and why they are
# that set are in .golangci.yml. gofmt -l is a file walk, so it covers both modules in one sweep;
# golangci-lint is package driven, and ./... never enters the nested src/openttd module, so that one
# runs twice with the same config file.
#
# LINTPKG is fetched rather than installed, the way TEMPL is: nothing lands in PATH, and the version is
# pinned here. First run downloads it into GOPATH (tools/gopath), later ones are local.
lint:
	@unformatted=$$(gofmt -l .); \
	if [ -n "$$unformatted" ]; then echo "not gofmt'd:"; echo "$$unformatted"; exit 1; fi
	$(GO) run $(LINTPKG) run ./...
	cd src/openttd && $(GO) run $(LINTPKG) run -c ../../.golangci.yml ./...

vet:
	$(GO) vet ./...
	cd src/openttd && $(GO) vet ./...

# Both modules. The vendored com.openttd library is nested (replace => ./src/openttd), so ./... from the root
# does not reach it: running only one ladder silently drops the protocol test coverage.
#
# -p 1 keeps the package test binaries from running at the same time. test/go/dbtest and test/go/suites
# share the one scratch database (dbtest.DefaultDB), whose tables Reset drops and recreates, so a second
# package rebuilding the schema while a suite is loading its fixtures raises Error 1050 and desyncs the ids
# the assertions pin. The vendored suites open sockets too, so serialization protects them as well.
test:
	$(GO) test -p 1 ./...
	cd src/openttd && $(GO) test ./...

# Static Linux binary: no cgo, no libc resolver, no build paths or debug info.
build:
	CGO_ENABLED=0 $(GO) build -trimpath -tags netgo -ldflags="$(LDFLAGS)" -o $(BIN) ./src/cmd/strategyboard

# The AdminCmd gamescript tar the gameserver loads (openttd/game/AdminCmd-v1.tar).
# make_tar.py moves the tar into ../../openttd/game, so that directory must exist first: without it
# mv renames the tar *to* openttd/game and the gameserver finds no gamescript.
gamescript:
	. $(ENV) && mkdir -p openttd/game && cd src/gamescript && python3 make_tar.py

# The golden parity gate, against the staging binary and scratch database (www_staging): the oracle is the
# committed test/golden/, captured from Play on 2026-11-29 before the retirement commit — see
# test/parity/README.md for what the comparator ignores and why. staging.sh starts the staging binary
# on :8081 when nothing is listening there, and stops it again on exit.
staging: build
	bash test/parity/staging.sh

# The nginx front-end: nginx -t on deploy/nginx.conf plus 25 checks driven through the proxy - pages, the
# embedded assets, the app's 404 page, /healthz naming the upstream's build, client_max_body_size, the
# redirect's host, the Secure flag over http and TLS, and gorilla's Origin/Referer rule for TLS POSTs.
# Needs nginx installed; privileged ports cannot be
# bound in this container, so the script derives a copy listening on :8090/:8443 (see its header).
nginx-test:
	bash test/nginx/nginx-test.sh

# Live integration ladder: the robot's leaderboard round trip against the scratch database, and the
# connection/degradation checks against a gameserver started from openttd/openttd.cfg. Skips are not
# allowed here: ladder.sh restores the dump, starts the gameserver it needs and fails when either is
# missing. See test/integration/ladder.sh.
ladder:
	bash test/integration/ladder.sh

# The unit's behaviour without systemd (offline in this container): launches the installed binary as ExecStart
# does and checks startup, the admin round trip, goroutine growth, RSS, and a clean SIGTERM. Needs a gameserver
# behind SB_ADMIN_PORT (4977) and SB_CONF - on this box /tmp/opencode/stg-go.conf.
boot-test:
	SB_CONF=$(or $(SB_CONF),/tmp/opencode/stg-go.conf) bash test/boot/boot-test.sh

# Deployment layout (run as root): the binary, then the unit. It does not write /etc/strategyboard.conf
# or /etc/strategyboard.env - those carry the secret key and the gameserver password and are never
# committed, so they are installed by hand from conf/strategyboard.conf.example.
install: build
	install -D -m 0755 $(BIN) /usr/local/bin/strategyboard
	install -D -m 0644 deploy/strategyboard.service /etc/systemd/system/strategyboard.service
	@test -e /etc/strategyboard.conf || echo 'warning: /etc/strategyboard.conf missing - copy conf/strategyboard.conf.example and fill in the two secrets'
	@echo 'then: systemctl daemon-reload && systemctl enable --now strategyboard'

clean:
	rm -rf bin
