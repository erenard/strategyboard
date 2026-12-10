// The automatic connection against a real dedicated server: StartupAll reaches the five admin ports the
// configuration names, the gameserver that is up answers, and the four ports nothing listens on disturb
// nothing. This is the deployment shape - the five openttd processes on 3977..4377, one of them started by
// website/test/integration/ladder.sh - so the same assertions the unit suite makes against fake servers are made
// here against the protocol a live server really sends.
package robot_test

import (
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	"website/robot"
)

// TestLiveStartupAllReachesTheFivePorts needs the gameserver ladder.sh starts (SB_LADDER_ADMIN_PORT, 3977
// by default). The remaining four ports of the set stay empty on purpose: production has a gameserver on
// each of them, this box runs one.
func TestLiveStartupAllReachesTheFivePorts(t *testing.T) {
	if os.Getenv("SB_LADDER") != "1" {
		t.Skip("opt-in: needs the scratch database and a dedicated server, see website/test/integration/ladder.sh")
	}
	adminPort := env("SB_LADDER_ADMIN_PORT", "3977")
	base, err := strconv.Atoi(adminPort)
	if err != nil {
		t.Fatalf("SB_LADDER_ADMIN_PORT is not a port number: %q", adminPort)
	}
	if !listening(adminPort) {
		t.Skipf("no dedicated server listening on admin port %s: start it with "+
			"openttd -D -d 9,console=1,sprite=0,grf=0,sl=0 -c gameserver/openttd.cfg -x", adminPort)
	}
	store, _, cfg := openStore(t)
	if cfg.AdminPortBase != base {
		t.Logf("using SB_LADDER_ADMIN_PORT %s instead of the config's %d", adminPort, cfg.AdminPortBase)
	}
	robot.SetAdminPortBase(base)
	t.Cleanup(func() { robot.SetAdminPortBase(cfg.AdminPortBase) })

	supervisor := robot.NewSupervisor(cfg.OpenttdPassword, store)
	t.Cleanup(supervisor.Stop)

	idle := runtime.NumGoroutine()
	started := supervisor.StartupAll()
	if len(started) != 5 {
		t.Fatalf("StartupAll opened %d connections, expected the five configured ports", len(started))
	}
	if started[0].ScenarioID != scenarioID || started[0].AdminPort != base {
		t.Errorf("the first entry is scenario %d on port %d, expected %d on %d",
			started[0].ScenarioID, started[0].AdminPort, scenarioID, base)
	}

	await(t, "the live server's admin connection", 30*time.Second, func() bool {
		return supervisor.IsRunning(scenarioID)
	})
	// A live server pushes dates on its own, so the state the boxes render arrives without scripting.
	await(t, "the game state the /openttd box renders", 30*time.Second, func() bool {
		info := supervisor.Service().GetGame(scenarioID)
		return info != nil && info.GetServerName() != ""
	})
	info := supervisor.Service().GetGame(scenarioID)
	t.Logf("live server: %q, %d companies, %d clients, date %d", info.GetServerName(),
		info.GetCompaniesCount(), info.GetClientsCount(), info.GetCurrentDate())

	// The four ports nothing listens on: the reconnect loop retries them every 5 s, publishes nothing, and
	// must not cost the scenario that is connected its state.
	for _, connection := range supervisor.Connections() {
		if connection.ScenarioID == scenarioID {
			if !connection.Running || !connection.Live {
				t.Errorf("scenario %d on port %d: running=%v live=%v, expected both",
					connection.ScenarioID, connection.Port, connection.Running, connection.Live)
			}
			continue
		}
		if connection.Live {
			t.Errorf("scenario %d reads live although nothing listens on %d",
				connection.ScenarioID, connection.Port)
		}
	}
	stale := supervisor.Service().GetGame(scenarioID)
	time.Sleep(6 * time.Second)
	if supervisor.Service().GetGame(scenarioID) == nil {
		t.Errorf("the connected scenario lost its state while the four refused ports were retried")
	}
	if got := supervisor.Service().GetGame(scenarioID).GetCurrentDate(); got < stale.GetCurrentDate() {
		t.Errorf("the game clock went backwards while the refused ports were retried: %d -> %d",
			stale.GetCurrentDate(), got)
	}

	// A tick that lands while every robot is in its loop opens nothing: the watchdog calls StartupAll on
	// the same guard, so an idle tick must not stack a second connection on the live server.
	before := supervisor.Connections()
	supervisor.StartupAll()
	supervisor.StartupAll()
	time.Sleep(2 * time.Second)
	after := supervisor.Connections()
	for i := range before {
		if before[i].ScenarioID != after[i].ScenarioID || before[i].Port != after[i].Port {
			t.Errorf("Connections() changed entry %d between the extra ticks: %v -> %v", i, before[i], after[i])
		}
	}

	for _, connection := range after {
		supervisor.Shutdown(connection.ScenarioID)
	}
	supervisor.Stop()
	if !supervisor.AwaitPendingWrites(5 * time.Second) {
		t.Errorf("the automatic connection's saveGame was still in flight when the supervisor stopped")
	}
	time.Sleep(2 * time.Second)
	if got := runtime.NumGoroutine(); got > idle+2 {
		t.Errorf("the automatic connection left goroutines behind: %d now, %d before any connection", got, idle)
	}
}
