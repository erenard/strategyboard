// The automatic connection: openttd.autostart opens the five admin connections when the process starts,
// and the watchdog re-opens one whose listener loop ended. These suites drive that with five fake admin
// servers on the consecutive ports RobotConfiguration names (base + 100 per entry), so no gameserver and
// no database is needed: the scripted servers answer the handshake and the date packet, which is all the
// supervisor and ExposeGameInfo require. The rules' own round trip is the ladder's job
// (test/go/integration/robot).
package robot_test

import (
	"net"
	"runtime"
	"strconv"
	"sync"
	"testing"
	"time"

	"com.openttd/network/constant"
	"com.openttd/server"

	"strategyboard/src/queries"
	"strategyboard/src/robot"
)

// The five scenarios of RobotConfiguration declaration order: Artic, Desertic, HighSpeed, Steam, Toyland.
var scenarioIDs = []int64{3, 4, 1, 5, 2}

// autostartBase is a port set nobody else on this box holds: production is 3977..4377, staging 4977..5377.
const autostartBase = 5977

// DAY_1951 is day number 712595, 8 January 1951: ISO week 1, so the first date packet is a new week for
// ExposeGameInfo, which is what publishes the state the /openttd box renders.
const DAY_1951 = 712595

func await(t *testing.T, what string, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, what)
}

// adminListener is a fake admin server on an explicit port: FakeAdminServer binds an ephemeral one, so the
// consecutive ports the five entries map to need their own accept loop. It answers the join with the same
// protocol and welcome packets the C++ server sends, and can script any further packet.
type adminListener struct {
	port     int
	listener net.Listener

	mu       sync.Mutex
	conn     net.Conn
	accepted int
}

func newAdminListener(t *testing.T, port int) *adminListener {
	t.Helper()
	listener, err := net.Listen("tcp", "localhost:"+strconv.Itoa(port))
	if err != nil {
		t.Fatalf("fake admin server on %d: %v", port, err)
	}
	h := &adminListener{port: port, listener: listener}
	t.Cleanup(h.close)
	go h.acceptLoop()
	return h
}

func (h *adminListener) acceptLoop() {
	for {
		conn, err := h.listener.Accept()
		if err != nil {
			return // close() closed the listener
		}
		h.mu.Lock()
		h.conn = conn
		h.accepted++
		h.mu.Unlock()
		// Drain what the robot sends (join, ping, rcon): the fake server records nothing, but a socket
		// nobody reads would eventually stall the sender thread.
		go func(conn net.Conn) {
			buf := make([]byte, 4096)
			for {
				if _, err := conn.Read(buf); err != nil {
					return
				}
			}
		}(conn)
	}
}

func (h *adminListener) connections() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.accepted
}

func (h *adminListener) current() net.Conn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.conn
}

// handshake is FakeAdminServer.Handshake: wait for the admin client, then answer its join the way
// SendProtocol() + SendWelcome() do.
func (h *adminListener) handshake(t *testing.T) {
	t.Helper()
	await(t, "the robot's admin connection on "+strconv.Itoa(h.port), 15*time.Second, func() bool {
		return h.current() != nil
	})
	h.send(t, server.ProtocolPacket())
	h.send(t, server.WelcomePacket())
}

// date is ADMIN_PACKET_SERVER_DATE: the clock the rules tick on, and the packet that makes
// ExposeGameInfo publish the game state.
func (h *adminListener) date(t *testing.T, day int) {
	t.Helper()
	h.send(t, server.New(constant.ADMIN_PACKET_SERVER_DATE).WriteUint32(uint32(day)))
}

func (h *adminListener) send(t *testing.T, packet *server.PacketWriter) {
	t.Helper()
	conn := h.current()
	if conn == nil {
		t.Fatalf("no admin connection on %d to send %s", h.port, packet.ToString())
	}
	if _, err := conn.Write(packet.ToBytes()); err != nil {
		t.Fatalf("sending %s on %d: %v", packet.ToString(), h.port, err)
	}
}

func (h *adminListener) close() {
	h.mu.Lock()
	conn := h.conn
	h.conn = nil
	h.mu.Unlock()
	if conn != nil {
		conn.Close()
	}
	h.listener.Close()
}

// fiveServers binds the five ports base + 100*i and points RobotConfiguration at that base for the test.
func fiveServers(t *testing.T) (int, []*adminListener) {
	t.Helper()
	base := autostartBase
	servers := make([]*adminListener, len(scenarioIDs))
	for i := range servers {
		servers[i] = newAdminListener(t, base+i*100)
	}
	robot.SetAdminPortBase(base)
	t.Cleanup(func() { robot.SetAdminPortBase(3977) })
	return base, servers
}

func newSupervisor() *robot.Supervisor {
	// No store: these suites script only the handshake and the date packet, so no rule reaches the database.
	return robot.NewSupervisor("test-password", queries.New(nil))
}

func TestStartupAllConnectsTheFiveServers(t *testing.T) {
	_, servers := fiveServers(t)
	supervisor := newSupervisor()
	t.Cleanup(supervisor.Stop)

	started := supervisor.StartupAll()
	if len(started) != len(scenarioIDs) {
		t.Fatalf("StartupAll opened %d connections, expected %d", len(started), len(scenarioIDs))
	}
	for i, entry := range started {
		if entry.ScenarioID != scenarioIDs[i] {
			t.Errorf("entry %d is scenario %d, expected %d", i, entry.ScenarioID, scenarioIDs[i])
		}
		if want := autostartBase + i*100; entry.AdminPort != want {
			t.Errorf("entry %d reaches port %d, expected %d", i, entry.AdminPort, want)
		}
	}

	// Every scenario must be speaking, not just scheduled: the accept count on its port is the proof.
	await(t, "the five admin connections", 15*time.Second, func() bool {
		for _, server := range servers {
			if server.connections() == 0 {
				return false
			}
		}
		return true
	})
	for _, server := range servers {
		server.handshake(t)
		server.date(t, DAY_1951)
	}

	// The state the /openttd boxes render arrives for all five, so none of them reads "Server is down :(".
	await(t, "the five published game states", 15*time.Second, func() bool {
		for _, scenarioID := range scenarioIDs {
			if supervisor.Service().GetGame(scenarioID) == nil {
				return false
			}
		}
		return true
	})
	connections := supervisor.Connections()
	if len(connections) != len(scenarioIDs) {
		t.Fatalf("Connections() reports %d entries, expected %d", len(connections), len(scenarioIDs))
	}
	for _, connection := range connections {
		if !connection.Running || !connection.Live {
			t.Errorf("scenario %d on port %d: running=%v live=%v, expected both",
				connection.ScenarioID, connection.Port, connection.Running, connection.Live)
		}
	}
}

// TestStartupAllDoesNotReplaceALiveConnection is the leak guard: a second StartupAll must not drop a map
// entry whose listener loop is still reconnecting, which would leave a socket nobody owns behind.
func TestStartupAllDoesNotReplaceALiveConnection(t *testing.T) {
	_, servers := fiveServers(t)
	supervisor := newSupervisor()
	t.Cleanup(supervisor.Stop)

	supervisor.StartupAll()
	await(t, "the five admin connections", 15*time.Second, func() bool {
		for _, server := range servers {
			if server.connections() == 0 {
				return false
			}
		}
		return true
	})
	before := make([]int, len(servers))
	for i, server := range servers {
		before[i] = server.connections()
	}

	// The watchdog tick is the thing that calls StartupAll repeatedly, so this is the same call at the
	// interval an operator would run it on.
	supervisor.StartupAll()
	supervisor.StartupAll()
	time.Sleep(2 * time.Second)
	for i, server := range servers {
		if got := server.connections(); got != before[i] {
			t.Errorf("port %d accepted %d connections after the extra StartupAll calls, expected %d",
				server.port, got, before[i])
		}
	}
}

// TestStartupAllOnRefusedPortsIsNotAFailure covers the autostart-with-no-gameserver case: the startup
// returns immediately, nothing publishes, and the boxes stay "Server is down :(". Ports 6000..6300 are
// inside the five mapped ports (5977+100*i) and nothing listens on them.
func TestStartupAllOnRefusedPortsIsNotAFailure(t *testing.T) {
	robot.SetAdminPortBase(autostartBase)
	t.Cleanup(func() { robot.SetAdminPortBase(3977) })
	supervisor := newSupervisor()

	idle := runtime.NumGoroutine()
	begin := time.Now()
	started := supervisor.StartupAll()
	if len(started) != len(scenarioIDs) {
		t.Fatalf("StartupAll opened %d connections, expected the five configured ports", len(started))
	}
	if elapsed := time.Since(begin); elapsed > time.Second {
		t.Errorf("StartupAll blocked for %v on refused ports; the reconnect loop must run on its own thread", elapsed)
	}
	settle()
	for _, connection := range supervisor.Connections() {
		if connection.Live {
			t.Errorf("scenario %d reads live although nothing listens on %d",
				connection.ScenarioID, connection.Port)
		}
		if !connection.Running {
			t.Errorf("scenario %d is not reaching for port %d: the reconnect loop should be running, as Java's isConnected() reports",
				connection.ScenarioID, connection.Port)
		}
	}
	for _, scenarioID := range scenarioIDs {
		if supervisor.Service().GetGame(scenarioID) != nil {
			t.Errorf("scenario %d published a game state although nothing listens on its port", scenarioID)
		}
	}

	supervisor.Stop()
	supervisor.AwaitPendingWrites(5 * time.Second)
	time.Sleep(2 * time.Second)
	if after := runtime.NumGoroutine(); after > idle+2 {
		t.Errorf("the refused-port startup left goroutines behind: %d now, %d before any connection", after, idle)
	}
}

// TestStartupAllAfterStopIsRefused is the shutdown guard: a tick landing after Stop() must not leave a
// connection nobody owns, like endGame()'s startup() call during a SIGTERM.
func TestStartupAllAfterStopIsRefused(t *testing.T) {
	_, servers := fiveServers(t)
	supervisor := newSupervisor()

	supervisor.Stop()
	started := supervisor.StartupAll()
	if len(started) != 0 {
		t.Fatalf("StartupAll opened %d connections after Stop()", len(started))
	}
	settle()
	for _, server := range servers {
		if server.connections() != 0 {
			t.Errorf("port %d accepted a connection after Stop()", server.port)
		}
	}
}

// TestWatchdogReopensAStoppedScenario is the reconnect half: a moderator's stop button ends the listener
// loop, and the tick opens a fresh admin connection without anybody pressing start again.
func TestWatchdogReopensAStoppedScenario(t *testing.T) {
	_, servers := fiveServers(t)
	supervisor := newSupervisor()
	t.Cleanup(supervisor.Stop)

	supervisor.StartupAll()
	await(t, "the five admin connections", 15*time.Second, func() bool {
		for _, server := range servers {
			if server.connections() == 0 {
				return false
			}
		}
		return true
	})
	for _, server := range servers {
		server.handshake(t)
		server.date(t, DAY_1951)
	}
	await(t, "the five published game states", 15*time.Second, func() bool {
		for _, scenarioID := range scenarioIDs {
			if supervisor.Service().GetGame(scenarioID) != nil {
				return false
			}
		}
		return true
	})

	artic := servers[0]
	before := artic.connections()
	supervisor.Shutdown(scenarioIDs[0])
	await(t, "scenario 3 disconnecting", 15*time.Second, func() bool {
		return !supervisor.IsRunning(scenarioIDs[0])
	})

	supervisor.Watchdog(200 * time.Millisecond)
	await(t, "the watchdog reopening scenario 3", 15*time.Second, func() bool {
		return artic.connections() > before && supervisor.IsRunning(scenarioIDs[0])
	})
	artic.handshake(t)
	artic.date(t, DAY_1951+8)
	await(t, "the reopened connection publishing again", 15*time.Second, func() bool {
		info := supervisor.Service().GetGame(scenarioIDs[0])
		return info != nil && info.GetCurrentDate() == DAY_1951+8
	})

	// The tick must not disturb the four scenarios that stayed connected.
	for i := 1; i < len(servers); i++ {
		if got := servers[i].connections(); got != 1 {
			t.Errorf("port %d accepted %d connections, expected the single live one", servers[i].port, got)
		}
	}

	// Stop ends the tick: no further connection is accepted afterwards.
	supervisor.Stop()
	after := artic.connections()
	time.Sleep(1500 * time.Millisecond)
	if got := artic.connections(); got != after {
		t.Errorf("port %d accepted %d connections after Stop(), expected %d", artic.port, got, after)
	}
}

// settle gives the dispatcher time to answer, so a negative control reads "nothing happened".
func settle() {
	time.Sleep(400 * time.Millisecond)
}
