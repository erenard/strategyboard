// Live integration ladder (migration plan, Phase 6 step 4): the robot, the rules, the leaderboard
// writes and the connection lifecycle, driven the way the game director drives them - packets on an
// admin connection - against a real database. Two tests, because the two halves need different servers:
//
//	SB_LADDER=1 go test ./website/test/integration/robot/                                   # both, fake server + live server
//	SB_LADDER=1 SB_LADDER_CONF=/tmp/opencode/ladder-go.conf go test ./website/test/integration/robot/
//
// Without SB_LADDER=1 both skip, like the library's integration suites skip when no admin port listens.
// The live half additionally needs a dedicated server, started from this repository's own config and
// with no `-t`, because the protocol suite pins the cfg's 1950 start year:
//
//	openttd -D -d 9,console=1,sprite=0,grf=0,sl=0 -c gameserver/openttd.cfg -x
//
// Why the round trip runs on the scripted fake server rather than the real one: chat that arrives on an
// admin connection is not relayed to admin connections as a ChatEvent - OpenTTD sends it as a console
// line (website/test/integration/ladder.sh proves it on a live server, the recorder sees ConsoleEvents and no ChatEvents) -
// so the rules cannot be driven from an admin connection. A real game client would be the other way in,
// but the vendored client does not answer OpenTTD 15.3's PACKET_SERVER_AUTHENTICATION_REQ, and Play never
// joined one either (OpenttdClientHandler is only referenced from a commented-out line in OpenttdService).
// So identity, company ownership, announcements and the saveGame/endGame round trip are driven through
// server.FakeAdminServer with the packets a server really sends, and the real server covers what an
// admin connection can actually observe.
package robot_test

import (
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"gorm.io/gorm"
	"openttd-admin/network/constant"
	"openttd-admin/robot/model"
	"openttd-admin/server"

	"website/config"
	"website/db"
	"website/models"
	"website/queries"
	"website/robot"
)

// The scenario under test is Artic (id 3), which is the first entry of RobotConfiguration and therefore
// the base admin port itself - on the fake server, the port the fake server bound.
const scenarioID = int64(3)

// CLIENT_ID and COMPANY_ID are the client and company the scripted game has: one player, one company.
const clientID = 7
const companyID = 6

// DAY_1951 is day number 712595, 8 January 1951: ISO week 1, so the first date packet is a new week for
// ExposeGameInfo and TimerObjective, which is what makes them publish immediately.
const DAY_1951 = 712595

func env(key, def string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return def
}

func listening(port string) bool {
	conn, err := net.DialTimeout("tcp", "localhost:"+port, 2*time.Second)
	if err != nil {
		return false
	}
	// The dial was only a probe: the answer is that the port accepts, and the
	// handshake socket carries nothing.
	_ = conn.Close()
	return true
}

func await(t *testing.T, what string, timeout time.Duration, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("timed out after %v waiting for %s", timeout, what)
}

// settle is the negative control: give the dispatcher time to answer, then check nothing was sent.
func settle() {
	time.Sleep(400 * time.Millisecond)
}

func hexHash(password string) string {
	sum := md5.Sum([]byte(password))
	return hex.EncodeToString(sum[:])
}

func pidInt(value string) int {
	pid, err := strconv.Atoi(value)
	if err != nil {
		panic(fmt.Sprintf("SB_LADDER_SERVER_PID is not a pid: %q", value))
	}
	return pid
}

// chatLines is the chat the robot sent, oldest first: ADMIN_PACKET_ADMIN_CHAT with the action and the
// destination skipped, which is what the server-side decoder skips too.
func chatLines(fake *server.FakeAdminServer) []string {
	var messages = []string{}
	for _, packet := range fake.Received() {
		if packet.GetWireTypeId() != int(constant.ADMIN_PACKET_ADMIN_CHAT) {
			continue
		}
		var payload = packet.GetPacket()
		payload.ReadUint8()  // action
		payload.ReadUint8()  // destination type
		payload.ReadUint32() // destination id
		messages = append(messages, payload.ReadString())
	}
	return messages
}

// rconCommands is the rcon the robot sent, oldest first.
func rconCommands(fake *server.FakeAdminServer) []string {
	var commands = []string{}
	for _, packet := range fake.Received() {
		if packet.GetWireTypeId() != int(constant.ADMIN_PACKET_ADMIN_RCON) {
			continue
		}
		commands = append(commands, packet.GetPacket().ReadString())
	}
	return commands
}

// gameScriptMessages is the JSON the robot sent to the gamescript.
func gameScriptMessages(fake *server.FakeAdminServer) []string {
	var payloads = []string{}
	for _, packet := range fake.Received() {
		if packet.GetWireTypeId() != int(constant.ADMIN_PACKET_ADMIN_GAMESCRIPT) {
			continue
		}
		payloads = append(payloads, packet.GetPacket().ReadString())
	}
	return payloads
}

func sentChatContains(fake *server.FakeAdminServer, needle string) bool {
	return strings.Contains(strings.Join(chatLines(fake), "\n"), needle)
}

func sentRconContains(fake *server.FakeAdminServer, needle string) bool {
	return strings.Contains(strings.Join(rconCommands(fake), "\n"), needle)
}

// chatPacket is sendChat(NETWORK_ACTION_CHAT, DESTTYPE_BROADCAST, clientId, message): the packet a
// server relays when a player types in the game's chat window.
func chatPacket(clientId int, message string) *server.PacketWriter {
	return server.New(constant.ADMIN_PACKET_SERVER_CHAT).
		WriteUint8(int(constant.NETWORK_ACTION_CHAT)).
		WriteUint8(int(constant.DESTTYPE_BROADCAST)).
		WriteUint32(uint32(clientId)).
		WriteString(message).
		WriteUint64(uint64(0))
}

func datePacket(day int) *server.PacketWriter {
	return server.New(constant.ADMIN_PACKET_SERVER_DATE).WriteUint32(uint32(day))
}

func clientJoinPacket(clientId int) *server.PacketWriter {
	return server.New(constant.ADMIN_PACKET_SERVER_CLIENT_JOIN).WriteUint32(uint32(clientId))
}

func clientInfoPacket(clientId int, ip, name string, companyId int) *server.PacketWriter {
	return server.New(constant.ADMIN_PACKET_SERVER_CLIENT_INFO).
		WriteUint32(uint32(clientId)).WriteString(ip).WriteString(name).
		WriteUint8(0).WriteUint32(uint32(1)).WriteUint8(companyId)
}

func companyNewPacket(companyId int) *server.PacketWriter {
	return server.New(constant.ADMIN_PACKET_SERVER_COMPANY_NEW).WriteUint8(companyId)
}

func companyInfoPacket(companyId int, name string) *server.PacketWriter {
	return server.New(constant.ADMIN_PACKET_SERVER_COMPANY_INFO).
		WriteUint8(companyId).WriteString(name).WriteString("Manager").
		WriteUint8(1).WriteBool8(false).WriteUint32(uint32(1950)).
		WriteBool8(false).WriteUint8(0).WriteUint8(255).WriteUint8(255).
		WriteUint8(255).WriteUint8(255)
}

func companyEconomyPacket(companyId, lastPerformance, previousPerformance int) *server.PacketWriter {
	return server.New(constant.ADMIN_PACKET_SERVER_COMPANY_ECONOMY).
		WriteUint8(companyId).
		WriteInt64(0).WriteUint64(uint64(0)).WriteInt64(0).WriteUint16(0).
		WriteUint64(uint64(0)).WriteUint16(lastPerformance).WriteUint16(0).
		WriteUint64(uint64(0)).WriteUint16(previousPerformance).WriteUint16(0)
}

func openStore(t *testing.T) (*queries.Store, *gorm.DB, *config.Config) {
	t.Helper()
	cfg, err := config.Load(env("SB_LADDER_CONF", "/tmp/opencode/ladder-go.conf"), "")
	if err != nil {
		t.Fatalf("ladder config: %v", err)
	}
	g, err := db.Open(cfg)
	if err != nil {
		t.Fatalf("ladder database: %v", err)
	}
	return queries.New(g), g, &cfg
}

// TestRoundTripThroughAdminPackets is the leaderboard round trip: a player logs in with a uuid the
// database really carries, starts a company, the objective's deadline is reached, the game is saved, and
// the server is restarted. Everything is observable on the wire the fake server recorded, plus the rows
// Service.SaveGame wrote.
func TestRoundTripThroughAdminPackets(t *testing.T) {
	if os.Getenv("SB_LADDER") != "1" {
		t.Skip("opt-in: needs the scratch database named by SB_LADDER_CONF, see website/test/integration/ladder.sh")
	}
	store, g, cfg := openStore(t)

	fake, err := server.NewFakeAdminServer()
	if err != nil {
		t.Fatalf("fake admin server: %v", err)
	}
	t.Cleanup(fake.Close)

	// Scenario 3 is the base port, so pointing the base at the fake server routes it there. The base is
	// process-wide state, like Java's RobotConfiguration, so it goes back afterwards.
	robot.SetAdminPortBase(fake.GetPort())
	t.Cleanup(func() { robot.SetAdminPortBase(cfg.AdminPortBase) })

	supervisor := robot.NewSupervisor(cfg.OpenttdPassword, store)
	t.Cleanup(supervisor.Stop)

	// The rows this test writes, cleaned up before the assertions that could fail: the score rows hold
	// the fixture user, so deleting the user first is a FK failure (SQL state 23000), which AGENTS.md
	// warns about. newestBefore is the id the scratch database had for this scenario when the test began.
	var newestBefore int64
	if err := g.Model(models.PlayedGame{}).Where("scenario_id = ?", scenarioID).
		Select("COALESCE(MAX(id), 0)").Scan(&newestBefore).Error; err != nil {
		t.Fatalf("reading the newest PlayedGame of scenario %d: %v", scenarioID, err)
	}

	// A confirmed administrator: group 1 carries the admin flag "$end" gates on, and the uuid is the
	// token "!login" resolves.
	user, err := store.CreateUser(fmt.Sprintf("ladder-%d@example.invalid", time.Now().UnixNano()),
		hexHash("ladder"), "LadderAdmin", 1)
	if err != nil {
		t.Fatalf("fixture user: %v", err)
	}
	t.Cleanup(func() {
		g.Where("user_id = ?", user.ID).Delete(models.PlayedGameScore{})
		g.Where("scenario_id = ? AND id > ?", scenarioID, newestBefore).Delete(models.PlayedGame{})
		g.Where("id = ?", user.ID).Delete(models.User{})
	})

	idle := runtime.NumGoroutine()

	supervisor.Startup(scenarioID)
	fake.Handshake()
	await(t, "the robot's admin connection", 15*time.Second, func() bool {
		return supervisor.IsRunning(scenarioID)
	})

	// The clock: ExposeGameInfo publishes once per week, and TimerObjective fixes its deadline from the
	// first date. This is the state the /openttd boxes read, so the empty box here is what would render
	// "Server is down :(".
	fake.Send(datePacket(DAY_1951))
	await(t, "ExposeGameInfo publishing the game state", 15*time.Second, func() bool {
		return supervisor.Service().GetGame(scenarioID) != nil
	})
	if supervisor.Service().GetGame(scenarioID).GetServerName() == "" {
		t.Errorf("the published game state carries no server name")
	}

	// A spectator joins, not yet in a company.
	fake.SendAll([]*server.PacketWriter{
		clientJoinPacket(clientID),
		clientInfoPacket(clientID, "10.0.0.7", "Spectator", 255),
	})

	// "!login <uuid>" resolves the row: the client is renamed through rcon, and the login line goes back.
	fake.Send(chatPacket(clientID, "!login "+user.UUID))
	await(t, "the login confirmation", 15*time.Second, func() bool {
		return sentChatContains(fake, "Login succeed.")
	})
	await(t, "the rename through rcon", 15*time.Second, func() bool {
		return sentRconContains(fake, "client_name "+strconv.Itoa(clientID)+" LadderAdmin")
	})

	// An unknown token must not register anybody: the rule answers "Login failed." and renames nothing.
	before := len(rconCommands(fake))
	fake.Send(chatPacket(clientID, "!login 00000000-0000-0000-0000-000000000000"))
	await(t, "the failed login line", 15*time.Second, func() bool {
		return sentChatContains(fake, "Login failed.")
	})
	settle()
	if len(rconCommands(fake)) != before {
		t.Errorf("a login with an unknown token issued rcon: %v", rconCommands(fake)[before:])
	}

	// The player starts a company, so CompanyLifeCycle registers the owner, and $companies prints the
	// CEO column from the database row rather than from a fake service.
	fake.Send(clientInfoPacket(clientID, "10.0.0.7", "LadderAdmin", companyID))
	fake.Send(companyNewPacket(companyID))
	fake.Send(companyInfoPacket(companyID, "Ladder Company"))
	fake.Send(companyEconomyPacket(companyID, 500, 0))
	fake.Send(chatPacket(clientID, "$companies"))
	await(t, "the company list naming the owner", 15*time.Second, func() bool {
		return sentChatContains(fake, "#Id, Name, CEO, Inauguration.") &&
			sentChatContains(fake, "Ladder Company") && sentChatContains(fake, "LadderAdmin")
	})

	// The objective's goal, and the admin-only end. A chat from a client ExternalUsers does not know
	// must not end the game, so that negative control runs before the logged-in client's "$end".
	fake.Send(chatPacket(clientID, "!goal"))
	await(t, "the goal announcement", 15*time.Second, func() bool {
		return sentChatContains(fake, "Goal ***")
	})
	fake.Send(chatPacket(clientID+1, "$end"))
	settle()
	if sentChatContains(fake, "Game ending now !") {
		t.Errorf("a $end from a client nobody logged in as ended the game")
	}
	fake.Send(chatPacket(clientID, "$end"))
	await(t, "the game ending now", 15*time.Second, func() bool {
		return sentChatContains(fake, "Game ending now !")
	})

	// The next week ends the game: broadcastVictory, then saveGame, which writes the leaderboard rows.
	fake.Send(datePacket(DAY_1951 + 8))
	await(t, "the victory broadcast", 15*time.Second, func() bool {
		return sentChatContains(fake, "Game Over ***") &&
			sentChatContains(fake, "LadderAdmin wins the game and get 500 points on the leaderboard.")
	})
	await(t, "the winner's news paper reaching the gamescript", 15*time.Second, func() bool {
		return strings.Contains(strings.Join(gameScriptMessages(fake), "\n"), "LadderAdmin wins the game")
	})
	await(t, "the restart announcement", 15*time.Second, func() bool {
		return sentChatContains(fake, "Server will restart the ")
	})

	var game models.PlayedGame
	await(t, "the PlayedGame row of the ended game", 15*time.Second, func() bool {
		if err := g.Where("scenario_id = ? AND id > ?", scenarioID, newestBefore).
			Order("id desc").First(&game).Error; err != nil {
			return false
		}
		return game.ID > 0 && !game.End.Before(game.Begin)
	})
	gameID := game.ID

	var score models.PlayedGameScore
	if err := g.Where("playedGame_id = ?", gameID).First(&score).Error; err != nil {
		t.Fatalf("the PlayedGameScore row of game %d: %v", gameID, err)
	}
	if score.UserID != user.ID {
		t.Errorf("score row points at user %d, expected %d", score.UserID, user.ID)
	}
	if score.Achivement != 500 {
		t.Errorf("score row carries accomplishment %v, expected the company performance 500", score.Achivement)
	}

	// endGame() runs a month later. TimerObjective first queues the rcon that puts min_active_clients back
	// to 1 — broadcastVictory had set it to 0 so the victory weeks could run, and an rcon setting survives
	// the restart unless the server reloads its cfg, so the next game would otherwise never pause — then the
	// application queues the "restart", and the sender writes the queue before the socket goes
	// (NetworkAdmin.shutdown joins the sender first). The observable trace through this fake server is the
	// two rcon lines in that order, then the quit packet, then a second connection. What endGame must do is
	// restore, restart, close, reconnect, and remember the date the next PlayedGame's begin column will carry.
	fake.Send(datePacket(DAY_1951 + 40))
	await(t, `the rcon "setting min_active_clients 1" ahead of "restart"`, 15*time.Second, func() bool {
		var commands = rconCommands(fake)
		var restore, restart = -1, -1
		for i, command := range commands {
			if restore < 0 && strings.Contains(command, "setting min_active_clients 1") {
				restore = i
			}
			if restart < 0 && strings.Contains(command, "restart") {
				restart = i
			}
		}
		return restore >= 0 && restart > restore
	})
	await(t, "the robot reconnecting after the restart", 15*time.Second, func() bool {
		return fake.GetConnectionCount() >= 2
	})
	fake.Handshake()
	await(t, "the reconnected robot publishing a game state again", 15*time.Second, func() bool {
		return supervisor.Service().GetGame(scenarioID) != nil
	})
	start, ok := supervisor.Service().StartingDate(scenarioID)
	if !ok {
		t.Errorf("endGame() did not record a starting date for scenario %d", scenarioID)
	} else if start.Before(game.Begin) {
		t.Errorf("the starting date %s endGame recorded is before the ended game's begin %s",
			start.Format(time.RFC3339), game.Begin.Format(time.RFC3339))
	}

	// Shutdown leaves no connection behind: the cards flip to "Server is down :(", and the goroutines the
	// connection threads ran with go back.
	supervisor.Shutdown(scenarioID)
	await(t, "the connection closing", 15*time.Second, func() bool {
		return !supervisor.IsRunning(scenarioID)
	})
	supervisor.Stop()
	if !supervisor.AwaitPendingWrites(5 * time.Second) {
		t.Errorf("the round trip's saveGame was still in flight when the supervisor stopped")
	}
	time.Sleep(2 * time.Second)
	if after := runtime.NumGoroutine(); after > idle+2 {
		t.Errorf("the round trip left goroutines behind: %d now, %d before any connection", after, idle)
	}
}

// TestShutdownWaitsForAnInFlightSaveGame is the graceful shutdown's second half: SIGTERM closes the
// robots while saveGame() is still writing, and the process must not exit before the leaderboard rows
// are all there. Play never had this problem - the JVM's exit killed the thread with the transaction,
// which rolled back - so Go's shutdown adds the wait.
func TestShutdownWaitsForAnInFlightSaveGame(t *testing.T) {
	if os.Getenv("SB_LADDER") != "1" {
		t.Skip("opt-in: needs the scratch database named by SB_LADDER_CONF, see website/test/integration/ladder.sh")
	}
	store, g, cfg := openStore(t)
	supervisor := robot.NewSupervisor(cfg.OpenttdPassword, store)

	owned := func(userID int64, accomplishment float64) model.GamePlayer {
		player := model.NewGamePlayer()
		external := model.NewExternalUser()
		external.SetId(userID)
		external.SetName("LadderAdmin")
		player.SetExternalUser(external)
		player.SetAccomplishment(accomplishment)
		player.SetDuration(1)
		// GamePlayer travels by value, as TimerObjective's saveGame() appends it.
		return *player
	}

	var newestBefore int64
	if err := g.Model(models.PlayedGame{}).Where("scenario_id = ?", scenarioID).
		Select("COALESCE(MAX(id), 0)").Scan(&newestBefore).Error; err != nil {
		t.Fatalf("reading the newest PlayedGame of scenario %d: %v", scenarioID, err)
	}
	var ids []int64
	for _, name := range []string{"LadderAdmin", "LadderSecond"} {
		user, err := store.CreateUser(fmt.Sprintf("ladder-%s@example.invalid", name),
			hexHash("ladder"), name, 3)
		if err != nil {
			t.Fatalf("fixture user %s: %v", name, err)
		}
		ids = append(ids, user.ID)
	}
	// Registered before the assertions: the score rows hold the fixture users, so they go first.
	t.Cleanup(func() {
		g.Where("user_id IN ?", ids).Delete(models.PlayedGameScore{})
		g.Where("scenario_id = ? AND id > ?", scenarioID, newestBefore).Delete(models.PlayedGame{})
		for _, id := range ids {
			g.Where("id = ?", id).Delete(models.User{})
		}
	})

	started := time.Now()

	saved := make(chan struct{})
	go func() {
		supervisor.Service().SaveGame(scenarioID, []model.GamePlayer{
			owned(ids[0], 400), owned(ids[1], 250),
		})
		close(saved)
	}()

	// The order main.go's SIGTERM path uses: close the connections, then wait for the writes.
	supervisor.Stop()
	if !supervisor.AwaitPendingWrites(10 * time.Second) {
		t.Fatalf("the shutdown gave up on an in-flight saveGame: the rows may be half written")
	}
	<-saved

	var game models.PlayedGame
	await(t, "the PlayedGame row of the save that crossed the shutdown", 10*time.Second, func() bool {
		return g.Where("scenario_id = ? AND id > ?", scenarioID, newestBefore).
			Order("id desc").First(&game).Error == nil
	})
	var scores []models.PlayedGameScore
	if err := g.Where("playedGame_id = ?", game.ID).Find(&scores).Error; err != nil {
		t.Fatalf("the PlayedGameScore rows of game %d: %v", game.ID, err)
	}
	if len(scores) != 2 {
		t.Fatalf("game %d carries %d score rows, expected one per logged-in CEO", game.ID, len(scores))
	}
	// MariaDB keeps DATETIME to the second, so the row's begin is the second the write landed in.
	if game.End.Before(game.Begin) || game.Begin.Before(started.Add(-2*time.Second)) {
		t.Errorf("the game row spans %s -> %s, started at %s",
			game.Begin.Format(time.RFC3339), game.End.Format(time.RFC3339), started.Format(time.RFC3339))
	}

	// A connection opened after Stop() is refused: endGame()'s startup() must not leave a robot nobody
	// owns behind while the process is leaving.
	supervisor.Startup(scenarioID)
	settle()
	if supervisor.IsRunning(scenarioID) {
		t.Errorf("Startup() opened a connection after Stop()")
	}
}

// TestLiveServerConnectionAndDegradation is the same wiring against a real dedicated server: the admin
// connection, the game state the boxes render, the clock the rules tick on, and what happens on a port
// nothing listens on - which is the "Server is down :(" cell.
func TestLiveServerConnectionAndDegradation(t *testing.T) {
	if os.Getenv("SB_LADDER") != "1" {
		t.Skip("opt-in: needs a dedicated server, see website/test/integration/ladder.sh")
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
	supervisor.Startup(scenarioID)
	await(t, "the robot's admin connection", 30*time.Second, func() bool {
		return supervisor.IsRunning(scenarioID)
	})

	// A live server pushes dates on its own, so the published state arrives without scripting anything.
	await(t, "the game state the /openttd box renders", 30*time.Second, func() bool {
		info := supervisor.Service().GetGame(scenarioID)
		return info != nil && info.GetServerName() != ""
	})
	info := supervisor.Service().GetGame(scenarioID)
	if info.GetServerName() == "" {
		t.Errorf("published state carries no server name: %v", info.ToString())
	}
	t.Logf("live server: %q, %d companies, %d clients, date %d", info.GetServerName(),
		info.GetCompaniesCount(), info.GetClientsCount(), info.GetCurrentDate())

	// The scenario whose server is not running: the connection loop retries every 5 s, so isRunning stays
	// true exactly as Play's reports it, and what the page shows is the empty game state - the
	// "Server is down :(" cell. A refused connection must not disturb the scenario that is connected.
	downScenario := int64(4)
	supervisor.Startup(downScenario)
	settle()
	if supervisor.Service().GetGame(downScenario) != nil {
		t.Errorf("scenario %d published a game state although nothing listens on %d", downScenario, base+100)
	}
	if supervisor.Service().GetGame(scenarioID) == nil {
		t.Errorf("scenario %d lost its game state while scenario %d was retrying a refused port",
			scenarioID, downScenario)
	}
	if supervisor.IsRunning(downScenario) {
		t.Logf("scenario %d reports running while retrying the refused port %d, as Play's isConnected() does",
			downScenario, base+100)
	}

	// Repeated start/stop cycles: the supervisor is what the moderation box drives, so the cost of a
	// click must not accumulate. Three cycles, then the baseline again.
	for cycle := 1; cycle <= 3; cycle++ {
		supervisor.Startup(scenarioID)
		await(t, fmt.Sprintf("scenario %d connecting again (cycle %d)", scenarioID, cycle), 30*time.Second,
			func() bool { return supervisor.IsRunning(scenarioID) && supervisor.SenderOf(scenarioID) != nil })
		supervisor.Shutdown(scenarioID)
		// The sender object stays in the robot after shutdown(), as Java's send field does; only the
		// listener loop ends, which is what isRunning() reports.
		await(t, fmt.Sprintf("scenario %d disconnecting (cycle %d)", scenarioID, cycle), 30*time.Second,
			func() bool { return !supervisor.IsRunning(scenarioID) })
	}

	// The gameserver dies mid-game, last: after it there is nothing to reconnect to. isRunning() stays
	// true while the loop retries the dead port - Java's isConnected() reads the loop's running flag too -
	// and the last state the robot published stays in the service's map, as Play's gameInfoByScenario
	// keeps its entry: the /openttd box keeps showing the last known numbers until a server answers again.
	// What must stop is the clock: no new date arrives.
	if pid := os.Getenv("SB_LADDER_SERVER_PID"); pid != "" {
		if err := syscall.Kill(pidInt(pid), syscall.SIGTERM); err != nil {
			t.Fatalf("killing the gameserver %s: %v", pid, err)
		}
		// A dedicated server answers SIGTERM with an emergency save before it closes the listener, so the
		// port goes away a moment later.
		await(t, "the gameserver's admin port closing", 30*time.Second, func() bool {
			return !listening(strconv.Itoa(base))
		})
		if supervisor.IsRunning(scenarioID) {
			t.Logf("gameserver killed: isRunning stays %v while the loop retries port %d, as Java's isConnected() does",
				supervisor.IsRunning(scenarioID), base)
		}
		stale := supervisor.Service().GetGame(scenarioID)
		if stale == nil {
			t.Fatalf("the published state vanished when the gameserver died; Play keeps it in gameInfoByScenario")
		}
		time.Sleep(4 * time.Second)
		after := supervisor.Service().GetGame(scenarioID)
		if after.GetCurrentDate() != stale.GetCurrentDate() {
			t.Errorf("the game state still moved after the gameserver died: %d -> %d",
				stale.GetCurrentDate(), after.GetCurrentDate())
		}
	} else {
		t.Log("SB_LADDER_SERVER_PID not set (the server was started outside website/test/integration/ladder.sh): the kill is skipped")
	}

	supervisor.Shutdown(scenarioID)
	supervisor.Shutdown(downScenario)
	supervisor.Stop()
	// The reconnect loop sleeps 5 s between attempts; Shutdown interrupts it, and the threads it ran with
	// go back within a moment.
	time.Sleep(2 * time.Second)
	if after := runtime.NumGoroutine(); after > idle+2 {
		t.Errorf("start/stop cycles left goroutines behind: %d now, %d before any connection", after, idle)
	}
}
