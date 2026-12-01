# `com.openttd` — imported OpenTTD admin/client library

This tree is **not** strategyboard's own code. It is a vendored copy of the Go port of
`../openttd-admin`, kept in-tree so the rewrite builds and tests without depending on a sibling
repository or on `openttd-admin.jar`.

## Provenance

- Source repository: `github.com/erenard/openttd-admin` (Java/Gradle project). Its local checkout under
  `/home/eric/www` was removed with the retirement commit; re-imports clone it from GitHub.
- Imported from branch `go-port`, commit `43528b15cda1f8a57395ba491bd1fd9287bac7dc`
  ("Add goVet and goPackage, and a changelog for the go-port branch", 2026-11-28).
- Method — `git archive` gives the tree at that commit with no history and no stray files:
  ```
  git -C /home/eric/www/openttd-admin archive 43528b1 \
      src/go src/squirrel openttd/openttd.cfg openttd/secrets.cfg | tar -x -C /home/eric/www/strategyboard
  ```
- Protocol target: **OpenTTD 15.3** (`network/constant/GameVersion.OPENTTD`, mirrored by
  `libraryVersion` in the upstream `build.gradle`). See `CHANGELOG.md` for the port's history,
  the bugs it fixed against the Java original, and its deliberate deviations.

## What is vendored

| Path | Upstream content | Used by strategyboard |
|---|---|---|
| `src/go/` | module `com.openttd`, `go 1.27`, stdlib only | `internal/openttd` wires `admin`, `network/admin`, `gamescript`, `robot`, `robot/rule`, `robot/model`, `server` |
| `src/squirrel/` | the `AdminCmd` gamescript (`main.nut`, `info.nut`, `version.nut`) + `make_tar.py` | built into `openttd/game/AdminCmd-v1.tar` by `make gamescript` |
| `openttd/openttd.cfg`, `openttd/secrets.cfg` | dedicated-server config for the live tests | the same two files the integration ladder reads |

`src/go/client`, `src/go/demo` and the UDP layer are vendored for completeness (the upstream
module ships as a whole); strategyboard does not use the client/game-connection path.

## How it is referenced

The repository has two modules. The root `go.mod` (module `strategyboard`) points at the vendored
one:

```
require com.openttd v0.0.0
replace com.openttd => ./src/go
```

`./...` from the root does **not** enter `src/go` — a nested module is excluded from the parent's
package pattern. The Makefile therefore runs both ladders (`go vet ./...` plus `go vet ./...` inside
`src/go`).

Import aliasing matters: `com.openttd/admin` is the facade, `com.openttd/network/admin` is the data
model, and both are named `admin` by default. Inject both services into
`robot.GetInstance()` before constructing rules — see `internal/openttd`.

## Updating it

Upstream changes are re-imported, never edited here. To refresh, clone the upstream repository and
archive the wanted commit:

```
git clone git@github.com:erenard/openttd-admin.git /tmp/opencode/openttd-admin
git -C /tmp/opencode/openttd-admin archive <commit> src/go src/squirrel openttd/openttd.cfg openttd/secrets.cfg \
  | tar -x -C /home/eric/www/strategyboard
. /home/eric/www/tools/env.sh
go vet ./... && go test ./... && (cd src/go && go vet ./... && go test ./...)
```

If the upstream bumps `GameVersion`, the ports here must be re-checked: the packet ids, the
frequency mask table and `tcp_game.go` are pinned to 15.3.
