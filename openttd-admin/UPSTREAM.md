# `openttd-admin` — imported OpenTTD admin/client library

This tree is **not** strategyboard's own code. It is a vendored copy of the Go port of the retired
`openttd-admin` repository, kept in-tree so the rewrite builds and tests without depending on a sibling
repository or on `openttd-admin.jar`.

## Provenance

- Source repository: `github.com/erenard/openttd-admin` (Java/Gradle project). Its local checkout under
  `/home/eric/www` was removed with the retirement commit; re-imports clone it from GitHub.
- Imported from branch `go-port`, commit `43528b15cda1f8a57395ba491bd1fd9287bac7dc`
  ("Add goVet and goPackage, and a changelog for the go-port branch", 2026-11-28).
- Method — `git archive` gives the tree at that commit with no history and no stray files. It emits
  upstream's own paths (`src/go`, `src/squirrel`, `openttd/`), so the pieces are placed by hand afterwards:
  ```
  git clone git@github.com:erenard/openttd-admin.git /tmp/opencode/openttd-admin
  git -C /tmp/opencode/openttd-admin archive 43528b1 \
      src/go src/squirrel openttd/openttd.cfg openttd/secrets.cfg \
    | tar -x -C /tmp/opencode/openttd-admin-out
  # src/go -> openttd-admin, src/squirrel -> openttd-admin/gamescript/admincmd, cfgs -> gameserver/
  ```
  Upstream declares `module com.openttd`, so the tree it emits is rewritten to `module openttd-admin`:
  the import paths in the vendored files, and every `com.openttd/…` the app imports.
- Protocol target: **OpenTTD 15.3** (`network/constant/GameVersion.OPENTTD`, mirrored by
  `libraryVersion` in the upstream `build.gradle`). See `CHANGELOG.md` for the port's history,
  the bugs it fixed against the Java original, and its deliberate deviations.

## What is vendored

| Path | Upstream content | Used by strategyboard |
|---|---|---|
| `openttd-admin/` | module `openttd-admin`, `go 1.27`, stdlib only | `website/robot` wires `admin`, `network/admin`, `gamescript`, `robot`, `robot/rule`, `robot/model`, `server` |
| `openttd-admin/gamescript/admincmd/` | the `AdminCmd` gamescript (`main.nut`, `info.nut`, `version.nut`) + `make_tar.py` | built into `gameserver/game/AdminCmd-v1.tar` by `make gamescript` |
| `gameserver/openttd.cfg`, `gameserver/secrets.cfg` | dedicated-server config for the live tests, kept at the repo root | the same two files the integration ladder reads |

`openttd-admin/client`, `openttd-admin/demo` and the UDP layer are vendored for completeness (the upstream
module ships as a whole); strategyboard does not use the client/game-connection path.

## How it is referenced

The repository is a monorepo of two packages, joined by the `go.work` at the repository root:
`openttd-admin` here and `website` beside it. `website/go.mod` points at this package:

```
require openttd-admin v0.0.0
replace openttd-admin => ../openttd-admin
```

The module path is `openttd-admin`, the package directory's own name, so the import paths inside the
vendored files read `openttd-admin/network/admin` and so on — a re-import from upstream's
`com.openttd` has to rewrite them. The workspace root is not a module, so a command run there names the
packages (`go vet ./website/... ./openttd-admin/...`); the Makefile does exactly that, which is what
keeps this package's protocol coverage in the ladder rather than silently dropped.

Import aliasing matters: `openttd-admin/admin` is the facade, `openttd-admin/network/admin` is the data
model, and both are named `admin` by default. Inject both services into
`robot.GetInstance()` before constructing rules — see `website/robot`.

## Where its tests live

The 20 unit tests are colocated in the package directories they test. `network/admin/model_test.go`
**must** stay in-tree: it is `package admin` and calls the unexported `NetworkAdminEvent` setters
(`setChatEvent`, `setPongEvent`, `setConsoleEvent`, ...), unreachable from outside the package.

The two live-server suites are the exception, and moving them has to be repeated after every
re-import:

- `admin/integration_test.go` and `admin/protocol_integration_test.go` → `openttd-admin/test/admin/`.
  They share `secretsOrDefault` / `tryAwait` / `awaitTrue` / `IntegrationFixture`, so they move together,
  and stay `package admin_test`.
- `openttd-admin/test/admin/main_test.go` chdirs the whole test binary to the repo root (`SB_REPO`, else
  walking up until `gameserver/secrets.cfg` exists). `openttd.ReadSecrets()` probes `./ ../ ../../ ../../..`
  relative to the test's working directory, and `openttd-admin/test/admin` is one level deeper than
  `openttd-admin/admin`; `server.NewDedicatedServer()` resolves `gameserver/openttd.cfg` the same way. The
  chdir fixes both without touching vendored code.

Both skip when nothing listens on 3977 — `make ladder` starts the server for them.

## Updating it

Upstream changes are re-imported, never edited here. To refresh, clone the upstream repository and
archive the wanted commit:

```
git clone git@github.com:erenard/openttd-admin.git /tmp/opencode/openttd-admin
git -C /tmp/opencode/openttd-admin archive <commit> src/go src/squirrel openttd/openttd.cfg openttd/secrets.cfg \
  | tar -x -C /tmp/opencode/openttd-admin-out
# place the pieces: src/go -> openttd-admin, src/squirrel -> openttd-admin/gamescript/admincmd, cfgs -> gameserver/
# rewrite the module path: com.openttd -> openttd-admin, in this tree and in website/'s imports
# relocate the live suites: admin/{integration,protocol_integration}_test.go -> openttd-admin/test/admin/
. /home/eric/www/tools/env.sh
make all
```

Vendored unit tests stay byte-for-byte with upstream except where the suite needs moving: only the two
live suites are relocated, plus the two files below that name this repository's paths:

- `test_utils.go`: the note about walking up from `openttd-admin/admin` and `openttd-admin/server`, and the
  candidate list, which names `gameserver/secrets.cfg`. The depth needs no change — `openttd-admin/test/admin`
  is as deep under the repository root as `src/openttd/admin` was.
- `gamescript/admincmd/make_tar.py`: the `mv` destination, `../../../gameserver/game` — upstream moves the
  tar into its own `openttd/game`, and the extra level is this tree's depth from `gamescript/admincmd`.

Other vendored comments still say `src/go` and `src/squirrel`: those are upstream's own paths, and they
are left alone. The mapping is the one above.

The tree is no longer byte-for-byte with upstream in one other way: `make lint` gates this module too,
so it carries a formatting and style pass — see "Normalized by `make lint`" below.

## Edits made in this repository

The tree is normally vendored untouched, but the six edits below are bug fixes and instrumentation
strategyboard needed in place. **A re-import has to reapply them**, and each one is commented at its call
site with `DEVIATION FROM JAVA`:

| File | Change | Why |
|---|---|---|
| `network/core/socket.go` | `IsOpen()` answers false once `Close()` ran (`closed` flag under a mutex) | Java asks the channel (`channel.isOpen()`), which answers false after `close()`; Go's `net.Conn` stays a live value after `Close()`, so a sender whose connection is gone kept writing, and the loop condition `socket.isOpen()` never ended it. |
| `network/core/network_sender.go` | `Run` drains the queue before the thread leaves (`drainQueue`), and `quitWritten` keeps QUIT the last packet | Java's loop stops at `shutdown()` and its queue is dropped; the embedding application queues its last command — the rcon `restart` — and then closes the connection, so the command reached the gameserver only if the sender thread won the race. This is why production games never restarted. |
| `network/admin/network_admin.go` | `Shutdown()` joins the sender (`AwaitStopped(RECONNECT_DELAY_MILLIS)`) before closing the socket, and warns when the sender is still stuck in a socket write after that join; `NetworkAdminSender.IsDone()` is the accessor it reads | The order the two threads run in is what makes the queued command land. Warning only on a stuck sender keeps a repeated `disconnect()` — which queues a QUIT nothing will ever send — out of the log. |
| `network/admin/network_admin.go` | INFO lines for a welcome (server name, game start date, map seed) and for a reconnect | The welcome says whether a restart happened; production reads these lines from journald. |
| `util/log.go` | every line carries an RFC3339 timestamp, and `LevelOf` parses a level name | log4j's pattern has a timestamp, and the moment a game ended or restarted is the question a log has to answer. `LevelOf` is what `log.level` (see `website/config`) feeds. |
| `robot/rule/timer_objective.go`, `robot/rule/expose_game_info.go` | INFO lines for the deadline, the end of a game, the restart date, `$end`, and a debug line for the weekly state publication | The major game events, without burying the log in the once-a-week broadcasts. |
| `robot/rule/timer_objective.go` | `endGame()` sends `setting min_active_clients 1` before handing the scenario to the application | `broadcastVictory` unpins the game with `min_active_clients 0` so the victory weeks run without players. An rcon setting lives in the server's `_settings_client`, survives the restart (OpenTTD re-reads `openttd.cfg` only when `network.reload_cfg` is true), and is written back to that file on exit, so the 0 would be the next game's value and a game set to 0 never pauses for lack of active clients. Queued before the application's `restart`, so the FIFO sender queue writes it first. |

The four tests that pin this repository's edits are new here, not upstream ports:

- `network/core/network_sender_test.go` — a packet offered after `shutdown()` still reaches the wire; QUIT
  stays the last packet; `Socket.IsOpen()` is false after `Close()`.
- `network/admin/network_admin_shutdown_test.go` — an rcon offered immediately before `OpenttdAdmin.Shutdown()`
  arrives at the fake server, ahead of the QUIT packet, and the sender has left when shutdown returns.
- `util/log_test.go` — every line carries a timestamp, the threshold gates the levels, and `LevelOf` reads
  the names `log.level` can hold.
- `robot/rule/robot_objective_test.go` — `TestEndStopsTheGame` pins the endgame restore: `setting
  min_active_clients 1` reaches the fake gameserver once the victory month is over, and it is the only rcon
  that phase sends.

## Normalized by `make lint`

`make lint` gates this package as well as the app (the Makefile runs it in `openttd-admin` with
`-c ../.golangci.yml`, reading the repository's `.golangci.yml`). The tree therefore carries one
style pass on top of the edits above. **A re-import has to re-run `make fmt && make lint`** rather than
diff the tree against the clone. Nothing changes behaviour; the categories are:

| Change | Where |
|---|---|
| An ignored error written explicitly (`_ = …`, `defer func() { _ = … }()`) rather than left unchecked | `network/core/socket.go`, `server/dedicated_server.go`, `server/fake_admin_server.go`, `server/fake_game_server.go`, `util/log.go`, and the test harnesses |
| `for true {` → `for {`, and the unreachable `return nil` after those loops dropped | `gamescript/json.go`, `network/core/network_sender.go`, `admin/event/event_dispatcher.go` |
| An `if`/`else if` chain on one value → a tagged switch | `robot/rule/{company_economy_objective,company_life_cycle,server_announcer,timer_objective}.go`, `network/admin/network_admin_test.go` |
| `for id, _ := range` → `for id := range`, `s[a:len(s)]` → `s[a:]`, `strings.Index(…) != -1` → `strings.Contains`, an append loop → `append(dst, src…)`, an explicit type on a literal → inferred | `network/admin/network_model.go`, `network/core/packet_codec_test.go`, `util/format.go`, `robot/rule/timer_objective.go`, `robot/rule/robot_rule_test.go`, `test_utils.go` |
| A zero initial value no branch ever reads dropped (`var x = 0.0` → `var x float64`) | `robot/rule/company_economy_objective.go`, `robot/rule/timer_objective.go` |
| The UDP-port error text lowercased (`ST1005`) | `network/core/socket.go` — anything matching that sentence has to match the new text |
| Dead code removed | `network/admin/network_event.go`'s `setClientEvent`, `setCompanyEvent` and `setGameScriptEvent` (no packet reader builds a `NetworkEvent` with those payloads — `NetworkAdmin` fills `NetworkAdminEvent`), and `robot/rule/abstract_rule.go`'s unused `ruleLog` logger, which leaves its `util` import unused too |

The two live suites under `openttd-admin/test/admin/` are inside this package, so this package's
`make lint` run covers them — they were linted by the app's run when they sat under `test/go/`.

If the upstream bumps `GameVersion`, the ports here must be re-checked: the packet ids, the
frequency mask table and `tcp_game.go` are pinned to 15.3.
