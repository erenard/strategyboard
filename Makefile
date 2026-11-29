# The Go rewrite. Every target is plain Go; Play's own ladder (`play check`, `play auto-test`) is
# unrelated to this file and keeps working until the Phase 6 cutover.
#
# On this box the Go toolchain, JDK and python 3.11 come from tools/env.sh, so:
#   . /home/eric/www/tools/env.sh && make all

GO      ?= go
TEMPL   ?= github.com/a-h/templ/cmd/templ@v0.3.1118
ENV     ?= /home/eric/www/tools/env.sh
BIN     ?= bin/strategyboard
LDFLAGS := -s -w

.PHONY: all gen vet test build gamescript parity check clean

all: gen vet test build

# templ's code generator: each *.templ becomes a *_templ.go. The generated files are committed, so
# building the binary never needs the generator; only view edits do.
gen:
	$(GO) run $(TEMPL) generate

vet:
	$(GO) vet ./...
	cd src/go && $(GO) vet ./...

# Both modules. The vendored com.openttd library is nested (replace => ./src/go), so ./... from the root
# does not reach it: running only one ladder silently drops the protocol test coverage.
test:
	$(GO) test ./...
	cd src/go && $(GO) test ./...

# Static Linux binary: no cgo, no libc resolver, no build paths or debug info.
build:
	CGO_ENABLED=0 $(GO) build -trimpath -tags netgo -ldflags="$(LDFLAGS)" -o $(BIN) ./cmd/strategyboard

# The AdminCmd gamescript tar the gameserver loads (openttd/game/AdminCmd-v1.tar).
# make_tar.py moves the tar into ../../openttd/game, so that directory must exist first: without it
# mv renames the tar *to* openttd/game and the gameserver finds no gamescript.
gamescript:
	. $(ENV) && mkdir -p openttd/game && cd src/squirrel && python make_tar.py

# Golden parity gate: Play on :9000 and the Go binary on :9001, each against a freshly restored dump.
# See parity/README.md for what the comparator ignores and why.
parity:
	bash parity/parity.sh

# The legacy app must keep compiling while it still serves production.
check:
	. $(ENV) && play check

clean:
	rm -rf bin
