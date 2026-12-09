// Package robot is the in-process replacement for app/openttd/OpenttdAdminHandler and
// app/openttd/OpenttdService (migration plan, D-12): the robot runs inside the Go binary through the
// vendored com.openttd library, so no Java sidecar is needed.
//
// The supervisor holds one admin connection per scenario, keyed by scenario id, exactly as Java's
// robots map. The service is the pair of interfaces the rules call out to - the leaderboard side and
// the identity of the player behind a chat token - and is installed in com.openttd's process-wide
// ExternalServices holder before any rule is built, because every rule captures the service in its
// constructor.
//
// The five configurations are models.openttd.RobotConfiguration: scenario id to admin port. Their order
// is the order /openttd renders the five server boxes.
package robot

import (
	"fmt"
	"sync"
	"time"

	"com.openttd/admin"
	netadmin "com.openttd/network/admin"
	"com.openttd/network/core"
	"com.openttd/robot"
	robotmodel "com.openttd/robot/model"
	"com.openttd/robot/rule"
	"com.openttd/util"

	"strategyboard/src/models"
	"strategyboard/src/queries"
)

// robotLog is the supervisor's own logger: the game events the production box has to be able to answer
// from journald - who connected, when a game ended, what was written, whether the restart landed.
var robotLog = util.GetLogger("Robot")

// restartFlushTimeout bounds how long EndGame waits for the sender to write the rcon "restart" before
// closing the connection. The sender writes one packet per SEND_DELAY_MILLIS, so two queued packets
// land well inside it.
const restartFlushTimeout = 2 * time.Second

// restartCheckTimeout bounds how long EndGame waits for the reconnected robot to describe a different
// game - a welcome packet with a new map seed, or a clock back at the scenario's start. Longer than this
// is the gameserver generating a new map; the line stays a warning, not a verdict.
const restartCheckTimeout = 5 * time.Second

// RobotConfiguration is one entry of models.openttd.RobotConfiguration.
type RobotConfiguration struct {
	AdminPort  int
	ScenarioID int64
}

// The five entries in the Java declaration order: ARTIC, DESERTIC, HIGH_SPEED, STEAM, TOYLAND. Only the
// scenario ids are fixed; the ports move with the base, because staging runs its own gameservers beside
// Play's and must never open one of the ports Play's robot holds (migration plan, Phase 5 step 5).
var scenarioIDs = []int64{3, 4, 1, 5, 2}

// adminPortBase is config.AdminPortBase: 3977 in production (Artic 3977, Desertic 4077, HighSpeed 4177,
// Steam 4277, Toyland 4377), 4977 on staging.
var adminPortBase = 3977

// SetAdminPortBase moves the five admin ports to base + 100 per entry. It is called once at startup,
// before any configuration is read; a non-positive base is ignored.
func SetAdminPortBase(base int) {
	if base > 0 {
		adminPortBase = base
	}
}

// Configurations is RobotConfiguration.values(): the five entries in declaration order, which is what
// openttd.Openttd.index() reads to build its five status boxes.
func Configurations() []RobotConfiguration {
	configurations := make([]RobotConfiguration, len(scenarioIDs))
	for i, scenarioID := range scenarioIDs {
		configurations[i] = RobotConfiguration{AdminPort: adminPortBase + i*100, ScenarioID: scenarioID}
	}
	return configurations
}

// ConfigurationForScenario is RobotConfiguration.fromScenarioId(): nil for an id no server runs.
func ConfigurationForScenario(scenarioID int64) *RobotConfiguration {
	for _, c := range Configurations() {
		if c.ScenarioID == scenarioID {
			return &c
		}
	}
	return nil
}

// scenarioName is the scenario as an operator reads it in a log line: the enum name, or the bare id for
// a scenario the configuration does not name.
func scenarioName(scenarioID int64) string {
	name := models.ScenarioID(scenarioID).Name()
	if name == "" {
		return util.FormatInt(scenarioID)
	}
	return name
}

// portOf is the admin port a scenario's entry maps to, for the log lines that say which gameserver an
// action reached.
func portOf(scenarioID int64) string {
	configuration := ConfigurationForScenario(scenarioID)
	if configuration == nil {
		return "no port"
	}
	return util.FormatInt(int64(configuration.AdminPort))
}

// Supervisor is OpenttdAdminHandler: the map of running robots, and the three operations the controllers
// call. Java guarded the whole class with synchronized; the same mutex covers every method here.
type Supervisor struct {
	mu       sync.Mutex
	robots   map[int64]*admin.OpenttdAdmin
	password string
	service  *Service
	stopped  bool
	// watchdog is closed by Stop(); nil until Watchdog() starts the tick.
	watchdog chan struct{}
}

// NewSupervisor builds the handler and wires the service into ExternalServices, as Java's private
// constructor does.
func NewSupervisor(password string, store *queries.Store) *Supervisor {
	s := &Supervisor{
		robots:   map[int64]*admin.OpenttdAdmin{},
		password: password,
		service:  NewService(store),
	}
	s.service.supervisor = s
	holder := robot.GetInstance()
	holder.SetExternalGameService(s.service)
	holder.SetExternalUserService(s.service)
	return s
}

// Service is the ExternalGameService/ExternalUserService the rules read.
func (s *Supervisor) Service() *Service { return s.service }

// IsRunning is isRunning(scenarioId): a robot that has made a connection.
func (s *Supervisor) IsRunning(scenarioID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.robots[scenarioID]
	return r != nil && r.IsConnected()
}

// Startup is startup(scenarioId): open the admin connection and install the six rules on it.
//
// Java builds the rules right after robot.startup() and keeps them only in local variables: each one
// registers itself as a listener on the facade's dispatcher, which is what keeps them alive. The same
// holds here - New* registers, so nothing else has to hold the rule.
func (s *Supervisor) Startup(scenarioID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.startupLocked(scenarioID)
}

// startupLocked is Startup's body, so StartupAll can open the five connections under one lock. Java's
// handler is synchronized and its startup() is called from the controller's single action, so the lock is
// held across both here too.
func (s *Supervisor) startupLocked(scenarioID int64) {
	configuration := ConfigurationForScenario(scenarioID)
	if configuration == nil {
		robotLog.Warn("Scenario " + scenarioName(scenarioID) + ": no admin port configured")
		return // fromScenarioId() answers null, and Java's c.adminPort would have raised NPE
	}
	if s.stopped {
		// Stop() is the process leaving: reopening a connection here would be a connection nobody owns,
		// so endGame()'s startup() call is refused while the binary shuts down.
		robotLog.Warn("Scenario " + scenarioName(scenarioID) + ": startup refused, the process is shutting down")
		return
	}
	c := core.NewConfiguration()
	c.AdminPort = configuration.AdminPort
	c.Password = s.password

	r := admin.NewOpenttdAdmin(c)
	s.robots[scenarioID] = r
	r.Startup()
	robotLog.Info("Scenario " + scenarioName(scenarioID) + " started on port " +
		util.FormatInt(int64(configuration.AdminPort)))

	externalUsers := rule.NewExternalUsers(r)
	lifeCycle := rule.NewCompanyLifeCycle(r, externalUsers)
	lifeCycle.SetCheckLogin(false)
	rule.NewCompanyPasswordRemainder(r)
	rule.NewServerAnnouncer(r)
	rule.NewTimerObjective(r, externalUsers, configuration.ScenarioID, 10)
	rule.NewAdministration(r, externalUsers)
	rule.NewExposeGameInfo(r, configuration.ScenarioID)
}

// StartupAll is the automatic connection: open one robot per scenario the configuration names, in the
// declaration order /openttd renders its five boxes. It returns the entries it opened, so the process can
// log the ports it is reaching for.
//
// A scenario whose robot is already in its loop is skipped, not replaced: Startup() would drop the map
// entry while the old listener thread keeps reconnecting, which leaks a connection nobody owns. A robot
// retrying a refused port counts as running - IsConnected() reads the loop's flag, as Java's isConnected()
// does - so the library's own 5 s reconnect stays the thing that brings a late gameserver up.
func (s *Supervisor) StartupAll() []RobotConfiguration {
	s.mu.Lock()
	defer s.mu.Unlock()

	started := []RobotConfiguration{}
	for _, configuration := range Configurations() {
		if s.stopped {
			return started
		}
		if r := s.robots[configuration.ScenarioID]; r != nil && r.IsConnected() {
			continue
		}
		s.startupLocked(configuration.ScenarioID)
		started = append(started, configuration)
	}
	return started
}

// Watchdog is the automatic connection's second half: re-open a scenario whose listener loop has ended -
// a moderator's stop button, or a shutdown() that raced the loop - so the five boxes stay live without
// anybody pressing start again. interval <= 0 means no watchdog: the startup connections are kept by the
// library's own reconnect loop and a stop stays stopped.
//
// It ticks rather than watches the socket: IsConnected() answers true while a refused port is being
// retried, so the only state the supervisor can act on is the loop being gone. StartupAll is the tick's
// body, and it skips every scenario still running.
func (s *Supervisor) Watchdog(interval time.Duration) {
	if interval <= 0 {
		return
	}
	s.mu.Lock()
	if s.stopped || s.watchdog != nil {
		s.mu.Unlock()
		return
	}
	watchdog := make(chan struct{})
	s.watchdog = watchdog
	s.mu.Unlock()

	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-watchdog:
				return
			case <-ticker.C:
				started := s.StartupAll()
				for _, configuration := range started {
					robotLog.Info("Watchdog re-opened scenario " + scenarioName(configuration.ScenarioID) +
						" on port " + util.FormatInt(int64(configuration.AdminPort)))
				}
			}
		}
	}()
}

// Connection is one scenario's automatic-connection state, as /healthz reports it. Running is the
// listener loop's flag, which Java's isConnected() reads too: it is true while a refused port is being
// retried, so it says "the robot is reaching for this port", not "the gameserver answered". Live is what
// the /openttd box shows: the loop is running and a game state has been published, which is the first date
// packet a joined admin gets. The gap between the two - running, nothing published - is a refused port.
type Connection struct {
	ScenarioID int64
	Port       int
	Running    bool
	Live       bool
}

// Connections is the five entries as the startup sees them. The published state is read after the
// supervisor's mutex is released: the service's map is guarded separately, and holding both locks in this
// order would invert the order a rule's saveGame() takes.
func (s *Supervisor) Connections() []Connection {
	s.mu.Lock()
	connections := make([]Connection, 0, len(scenarioIDs))
	for _, configuration := range Configurations() {
		r := s.robots[configuration.ScenarioID]
		connections = append(connections, Connection{
			ScenarioID: configuration.ScenarioID,
			Port:       configuration.AdminPort,
			Running:    r != nil && r.IsConnected(),
		})
	}
	s.mu.Unlock()
	for i := range connections {
		connections[i].Live = connections[i].Running && s.service.GetGame(connections[i].ScenarioID) != nil
	}
	return connections
}

// Restart is restart(scenarioId): the rcon "restart" command, when a connection is open. The command is
// queued, not written here: the sender thread writes it, and AwaitCommandSent is how a caller knows the
// queue is empty - see Service.EndGame, which must not close the socket before the gameserver has read it.
func (s *Supervisor) Restart(scenarioID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.robots[scenarioID]
	if r == nil {
		robotLog.Warn("Scenario " + scenarioName(scenarioID) + ": no robot to restart")
		return
	}
	send := r.GetSend()
	if send == nil {
		robotLog.Warn("Scenario " + scenarioName(scenarioID) + ": no sender on port " +
			portOf(scenarioID) + ", restart not queued")
		return
	}
	send.Rcon("restart")
}

// AwaitCommandSent waits until the scenario's sender queue is empty, so a command queued through Restart
// has been written to the socket. false means the timeout ran out with packets still unwritten.
func (s *Supervisor) AwaitCommandSent(scenarioID int64, timeout time.Duration) bool {
	send := s.SenderOf(scenarioID)
	if send == nil {
		return false
	}
	deadline := time.Now().Add(timeout)
	for {
		if send.GetQueue().Size() == 0 {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// disconnect is shutdown(), asked again until the listener loop really ended. Java's run() sets the
// running flag on the listener thread itself, so a shutdown() that lands before that line leaves the
// loop reconnecting forever: join(5000) times out and isConnected() stays true. Go schedules the
// goroutine later than Thread.start() does, which makes the race easy to hit - Startup() followed by
// Shutdown() in the same breath is exactly what the moderation box's start/stop buttons do. A second
// shutdown lands after run() has passed its entry line, so the loop breaks; three rounds bound it.
func disconnect(r *admin.OpenttdAdmin) {
	for round := 0; round < 3 && r.IsConnected(); round++ {
		r.Shutdown()
	}
}

// Shutdown is shutdown(scenarioId). The robot stays in the map, as Java's does: isRunning() then reads
// its socket state, and startup() replaces the entry anyway. The mutex is held across the disconnect,
// as Java's synchronized handler holds it through shutdown(): a start and a stop issued together must
// not interleave, and Java's join(5000) blocks the readers for the same moment.
func (s *Supervisor) Shutdown(scenarioID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.robots[scenarioID]; r != nil {
		disconnect(r)
		robotLog.Info("Scenario " + scenarioName(scenarioID) + " disconnected from port " + portOf(scenarioID))
	}
}

// Stop closes every robot and refuses further connections: the process is leaving. Play had no such
// call - the JVM died with the server - so Go's shutdown has to be the one that leaves nothing behind.
//
// The robots are shut down outside the mutex: a rule goroutine mid-dispatch may still be asking for it
// (endGame() -> isRunning()), and a robot's shutdown waits for that thread's own loop to end. Java held
// the monitor through shutdown() and bounded the wait; releasing the mutex here keeps a stopping process
// from stalling one that is still serving requests.
func (s *Supervisor) Stop() {
	s.mu.Lock()
	s.stopped = true
	watchdog := s.watchdog
	s.watchdog = nil
	robots := make([]*admin.OpenttdAdmin, 0, len(s.robots))
	for _, r := range s.robots {
		robots = append(robots, r)
	}
	s.mu.Unlock()
	if watchdog != nil {
		close(watchdog)
	}
	for _, r := range robots {
		disconnect(r)
	}
	if len(robots) > 0 {
		robotLog.Info("Closed " + util.FormatInt(int64(len(robots))) + " admin connections")
	}
}

// AwaitPendingWrites blocks until the saveGame() calls in flight have written their rows, or until the
// timeout passes. A rule's saveGame runs on the connection's own goroutine, so SIGTERM can arrive while
// it is between the PlayedGame row and its PlayedGameScore rows; the graceful shutdown waits for it.
func (s *Supervisor) AwaitPendingWrites(timeout time.Duration) bool {
	done := make(chan struct{})
	go func() {
		s.service.writes.Wait()
		close(done)
	}()
	select {
	case <-done:
		return true
	case <-time.After(timeout):
		return false
	}
}

// SenderOf is the port's accessor for a robot's sender, nil when nothing is connected. It exists so a
// test can drive an rcon command without going through a real server.
func (s *Supervisor) SenderOf(scenarioID int64) *netadmin.NetworkAdminSender {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.robots[scenarioID]
	if r == nil {
		return nil
	}
	return r.GetSend()
}

// GameInfoOf is the game state a scenario's robot currently holds, nil before a connection has decoded
// anything. Unlike Service.GetGame, which is refreshed once a game week by ExposeGameInfo, this is the
// model the listener updates packet by packet: the welcome packet's server name, start date and map seed
// arrive on it the moment a connection is made, which is what tells a restart from a server that ignored
// the command.
func (s *Supervisor) GameInfoOf(scenarioID int64) *netadmin.GameInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.robots[scenarioID]
	if r == nil {
		return nil
	}
	g := r.GetGame()
	if g == nil {
		return nil
	}
	return g.GetGameInfo()
}

// Service is OpenttdService: the leaderboard half and the identity half the rules call.
//
// Java opened a JPA transaction of its own in identifyUser(), saveGame() and endGame(), so these methods
// must not be called from inside an ambient transaction; Go talks to the same database through the
// store, which is transaction-free.
type Service struct {
	store      *queries.Store
	supervisor *Supervisor

	mu        sync.Mutex
	gameInfo  map[int64]*netadmin.GameInfo
	startDate map[int64]time.Time

	// lastStamp is the game state each scenario's last saved game was recorded from. saveGame() compares
	// the published state against it to tell two games apart: a gameserver that restarted answers a fresh
	// welcome packet with a new map and a clock back at the scenario's start, while a server whose restart
	// never landed keeps the same map and keeps counting forward. Without this check the same game is
	// scored again every ten game years, as it was in production.
	lastStamp map[int64]gameStamp

	// writes counts the saveGame() calls in flight, so Supervisor.AwaitPendingWrites can hold the
	// process until the leaderboard rows of an ended game are all written.
	writes sync.WaitGroup
}

// gameStamp is what distinguishes two games of one scenario: the clock the server reports, the date it
// says the game began, and the map seed the welcome packet carried.
type gameStamp struct {
	currentDate int64
	startDate   int64
	mapSeed     int64
}

// sameGame is "the server is still playing the game that was already saved": an unchanged start date and
// map seed, with a clock that moved forward. A restart answers a fresh welcome packet with a new map and
// a clock back at the scenario's start, so it never matches.
func sameGame(current gameStamp, previous gameStamp) bool {
	return current.startDate == previous.startDate &&
		current.mapSeed == previous.mapSeed &&
		current.currentDate >= previous.currentDate
}

// liveStamp is the game the scenario is running right now: the listener's own model, whose welcome packet
// carries the start date and map seed. false means nothing has been decoded yet - a reconnect between two
// connections has an empty model, which must not be read as a new game.
func (s *Service) liveStamp(scenarioID int64) (gameStamp, bool) {
	var info *netadmin.GameInfo
	if s.supervisor != nil {
		info = s.supervisor.GameInfoOf(scenarioID)
	}
	if info == nil || info.GetServerName() == "" {
		// Fall back on the state ExposeGameInfo published, which lags by a game week but describes a
		// real game.
		s.mu.Lock()
		info = s.gameInfo[scenarioID]
		s.mu.Unlock()
	}
	if info == nil {
		return gameStamp{}, false
	}
	return stampOf(info), true
}

func stampOf(info *netadmin.GameInfo) gameStamp {
	return gameStamp{
		currentDate: info.GetCurrentDate(),
		startDate:   info.GetStartDate(),
		mapSeed:     info.GetMapSeed(),
	}
}

func NewService(store *queries.Store) *Service {
	return &Service{
		store:     store,
		gameInfo:  map[int64]*netadmin.GameInfo{},
		startDate: map[int64]time.Time{},
		lastStamp: map[int64]gameStamp{},
	}
}

// IdentifyUser is identifyUser(loginToken): User.findByUUID, then the ExternalUser the rules key their
// company ownership on. nil when no account carries the token.
func (s *Service) IdentifyUser(loginToken string) *robotmodel.ExternalUser {
	user, err := s.store.UserByUUID(loginToken)
	if err != nil {
		robotLog.Warn("Scenario lookup of token " + loginToken + ": " + err.Error())
		return nil
	}
	if user == nil {
		robotLog.Debug("Login token " + loginToken + " matches no user")
		return nil
	}
	group, err := s.store.UserGroupByID(user.GroupID)
	if err != nil {
		group = nil
	}
	external := robotmodel.NewExternalUser()
	external.SetAdmin(group != nil && bool(group.Admin))
	external.SetId(user.ID)
	external.SetName(user.Name)
	robotLog.Info("Player " + user.Name + " (id " + util.FormatInt(user.ID) + ") logged in as " +
		externalRole(external.IsAdmin()))
	return external
}

func externalRole(admin bool) string {
	if admin {
		return "admin"
	}
	return "player"
}

// GetGame is getGame(scenarioId): the last game state the robot published. nil before the first
// ExposeGameInfo event, which is why /openttd answers "Server is down :(" for a server nobody started.
func (s *Service) GetGame(scenarioID int64) *netadmin.GameInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gameInfo[scenarioID]
}

// ExposeGame is exposeGame(scenarioId, gameState).
func (s *Service) ExposeGame(scenarioID int64, gameState *netadmin.GameInfo) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.gameInfo[scenarioID] = gameState
}

// SaveGame is saveGame(scenarioId, gamePlayers): one PlayedGame row, then one PlayedGameScore per
// logged-in CEO. Java filtered the players whose ExternalUser was set (a company with no owner is
// "Pas de CEO") and dropped a user id that no longer resolves; both filters are kept.
//
// DEVIATION FROM JAVA, WHICH IS ALSO A FIX: Java's JPA transaction covered the game row and its score
// rows together, and its rollback on a failure was silent. The store has no ambient transaction, so the
// write goes through Store.SavePlayedGame, and a failure is logged instead of swallowed - a game that
// never reached the leaderboard is otherwise invisible in production.
//
// The restart check below is the same fix's other half: a gameserver whose restart never landed keeps
// playing the game that was already saved, and re-ending it every ten game years would add a row per
// cycle for a game nobody played.
func (s *Service) SaveGame(scenarioID int64, gamePlayers []robotmodel.GamePlayer) {
	type scored struct {
		userID     int64
		accomplish float64
		duration   float64
	}
	kept := make([]scored, 0, len(gamePlayers))
	for _, player := range gamePlayers {
		external := player.GetExternalUser()
		if external == nil {
			continue
		}
		if external.GetId() == 0 {
			continue
		}
		user, err := s.store.UserByID(external.GetId())
		if err != nil || user == nil {
			continue
		}
		kept = append(kept, scored{
			userID:     user.ID,
			accomplish: player.GetAccomplishment(),
			duration:   player.GetDuration(),
		})
	}

	s.writes.Add(1)
	defer s.writes.Done()

	s.mu.Lock()
	begin, ok := s.startDate[scenarioID]
	previous, hasPrevious := s.lastStamp[scenarioID]
	s.mu.Unlock()
	if !ok {
		begin = time.Now()
	}

	name := scenarioName(scenarioID)
	current, hasCurrent := s.liveStamp(scenarioID)
	if !hasCurrent {
		robotLog.Warn("Scenario " + name + ": no game state to check the restart against")
	} else if hasPrevious && sameGame(current, previous) {
		robotLog.Warn("Scenario " + name + ": gameserver never restarted (same map seed " +
			util.FormatInt(current.mapSeed) + ", clock at " + gameDateText(current.currentDate) +
			", previous game saved at " + gameDateText(previous.currentDate) +
			"), leaderboard row not written")
		return
	}

	scores := make([]queries.GameScore, 0, len(kept))
	for _, row := range kept {
		scores = append(scores, queries.GameScore{
			UserID:        row.userID,
			Achievement:   row.accomplish,
			PresenceRatio: row.duration,
		})
	}

	game, err := s.store.SavePlayedGame(scenarioID, begin, time.Now(), scores)
	if err != nil {
		robotLog.Error("Scenario " + name + ": PlayedGame not written: " + err.Error())
		return
	}
	if hasCurrent {
		s.mu.Lock()
		s.lastStamp[scenarioID] = current
		s.mu.Unlock()
	}
	robotLog.Info("Scenario " + name + ": PlayedGame " + util.FormatInt(game.ID) + " saved (" +
		begin.Format(time.RFC3339) + " -> " + game.End.Format(time.RFC3339) + "), " +
		util.FormatInt(int64(len(scores))) + " score row(s)" + gameClockSuffix(current, hasCurrent))
}

// gameClockSuffix names the game's clock in the save line when a game state describes it.
func gameClockSuffix(current gameStamp, hasCurrent bool) string {
	if !hasCurrent {
		return ""
	}
	return ", game clock " + gameDateText(current.currentDate)
}

// gameDateText is the ingame day counter as the /openttd box prints it, so a log line names the game
// the same way the page does.
func gameDateText(day int64) string {
	c := util.DayToCalendar(day)
	return util.FormatDateLongUK(c)
}

// EndGame is endGame(scenarioId): restart the connection, shut it down if the restart left it running,
// start a fresh one, and record the date the new game began.
//
// DEVIATION FROM JAVA, WHICH IS ALSO THE FIX FOR PRODUCTION: Java queues the rcon "restart" and closes
// the connection in the same breath, so whether the gameserver ever reads the command is a race with its
// sender thread. Here the queue is drained first (Supervisor.AwaitCommandSent, and NetworkAdmin.shutdown
// joins the sender before closing the socket), so the command reaches the server. The check afterwards
// says whether the gameserver actually restarted.
func (s *Service) EndGame(scenarioID int64) {
	sup := s.supervisor
	if sup == nil {
		robotLog.Warn("Scenario " + scenarioName(scenarioID) + ": no supervisor, game not ended")
		return
	}
	name := scenarioName(scenarioID)
	ended, hasEnded := s.liveStamp(scenarioID)
	if hasEnded {
		robotLog.Info("Scenario " + name + ": game over at " + gameDateText(ended.currentDate) +
			", restarting port " + portOf(scenarioID))
	}

	if sup.IsRunning(scenarioID) {
		sup.Restart(scenarioID)
		if sup.AwaitCommandSent(scenarioID, restartFlushTimeout) {
			robotLog.Info("Scenario " + name + ": rcon \"restart\" written on port " + portOf(scenarioID))
		} else {
			robotLog.Error("Scenario " + name + ": rcon \"restart\" still queued after " +
				restartFlushTimeout.String() + " on port " + portOf(scenarioID) + ", the gameserver will not restart")
		}
	}
	if sup.IsRunning(scenarioID) {
		sup.Shutdown(scenarioID)
	}
	if !sup.IsRunning(scenarioID) {
		sup.Startup(scenarioID)
	}
	s.mu.Lock()
	s.startDate[scenarioID] = time.Now()
	s.mu.Unlock()

	if hasEnded {
		next, restarted := s.awaitNewGame(scenarioID, ended)
		if restarted {
			robotLog.Info("Scenario " + name + ": gameserver restarted, clock back to " +
				gameDateText(next.currentDate) + ", map seed " + util.FormatInt(next.mapSeed))
		} else {
			robotLog.Warn("Scenario " + name + ": still the game at " + gameDateText(ended.currentDate) +
				" (map seed " + util.FormatInt(ended.mapSeed) + ") after " +
				restartCheckTimeout.String() + " on port " + portOf(scenarioID) +
				", the gameserver did not restart; saveGame() will skip its next game")
		}
	}
}

// awaitNewGame waits for the reconnected robot to describe a different game than `before`: a welcome
// packet with a new map seed, or a clock back at the scenario's start. false is the verdict that the
// gameserver ignored the restart, and the stamp it answered with is the one that line reports.
func (s *Service) awaitNewGame(scenarioID int64, before gameStamp) (gameStamp, bool) {
	var deadline = time.Now().Add(restartCheckTimeout)
	var last gameStamp
	var seen bool
	for {
		var current, ok = s.liveStamp(scenarioID)
		if ok {
			last = current
			seen = true
			if !sameGame(current, before) {
				return current, true
			}
		}
		if !time.Now().Before(deadline) {
			return last, seen
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// StartingDate is the date saveGame() uses as the begin date of the next PlayedGame: the moment
// endGame() restarted the server, or "" of the map before that.
func (s *Service) StartingDate(scenarioID int64) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.startDate[scenarioID]
	return t, ok
}

// String names the supervisor in logs and error messages.
func (s *Supervisor) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return fmt.Sprintf("robot supervisor: %d robots", len(s.robots))
}
