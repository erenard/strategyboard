// openttd.Openttd: app/controllers/openttd/Openttd.java.
package controllers

import (
	"strconv"
	"time"

	"com.openttd/util"

	"strategyboard/src/cache"
	"strategyboard/src/models"
	"strategyboard/src/queries"
	"strategyboard/src/robot"
	"strategyboard/src/views"
	"strategyboard/src/web"
)

// statusTTL is Cache.set(..., "5s"): the leaderboard and the game lists are refreshed every five
// seconds, so a page burst reads the database once.
const statusTTL = 5 * time.Second

// serverStatus is models.openttd.OpenttdServer.getStatus(): nil when the robot has never published a
// game state for the scenario or the scenario row is missing, which renders "Server is down :(".
func serverStatus(ctx *web.Ctx, scenarioID int64) *views.ServerStatus {
	info := ctx.App.Services.Robot.Service().GetGame(scenarioID)
	if info == nil {
		return nil
	}
	scenario, err := ctx.Store.ScenarioByID(scenarioID)
	if err != nil || scenario == nil {
		return nil
	}
	return &views.ServerStatus{
		Name:        info.GetServerName(),
		Image:       models.ScenarioID(scenarioID).Image(),
		Width:       info.GetMapWidth(),
		Height:      info.GetMapHeight(),
		StartedDate: gameDate(info.GetStartDate()),
		CurrentDate: gameDate(info.GetCurrentDate()),
		Companies:   info.GetCompaniesCount(),
		Clients:     info.GetClientsCount(),
		Goal:        "Reach the best company performance in 10 years to win the game.",
		Revision:    info.GetServerRevision(),
	}
}

// gameDate is SimpleDateFormat("dd/MM/yyyy").format(Convert.dayToCalendar(day).getTime()): the game
// day counter turned into a calendar date, written with zero-padded day and month.
func gameDate(day int64) string {
	c := util.DayToCalendar(day)
	return pad2(c.DayOfMonth) + "/" + pad2(c.Month+1) + "/" + pad4(c.Year)
}

func pad2(v int) string {
	if v < 10 {
		return "0" + itoa(v)
	}
	return itoa(v)
}

func pad4(v int) string {
	if v < 10 {
		return "000" + itoa(v)
	}
	if v < 100 {
		return "00" + itoa(v)
	}
	if v < 1000 {
		return "0" + itoa(v)
	}
	return itoa(v)
}

// cached reads a key and reports whether it is fresh, with the value as one of the three list shapes
// Openttd.index() caches. A key holding a different shape is treated as a miss.
func cached(c *cache.Cache, key string) (any, bool) {
	v := c.Get(key)
	if v == nil {
		return nil, false
	}
	return v, true
}

func cachedPlayerScores(c *cache.Cache, key string) ([]models.PlayerScore, bool) {
	v, ok := cached(c, key)
	if !ok {
		return nil, false
	}
	scores, ok := v.([]models.PlayerScore)
	return scores, ok
}

func cachedPlayedGames(c *cache.Cache, key string) ([]models.PlayedGame, bool) {
	v, ok := cached(c, key)
	if !ok {
		return nil, false
	}
	games, ok := v.([]models.PlayedGame)
	return games, ok
}

func cachedBestGames(c *cache.Cache, key string) ([]queries.BestPlayedGame, bool) {
	v, ok := cached(c, key)
	if !ok {
		return nil, false
	}
	rows, ok := v.([]queries.BestPlayedGame)
	return rows, ok
}

// bestGameCacheKeys are the Cache keys openttd.Openttd.index() uses, in RobotConfiguration declaration
// order: ARTIC, DESERTIC, HIGH_SPEED, STEAM, TOYLAND.
var bestGameCacheKeys = [5]string{
	"bestArticGames",
	"bestDeserticGames",
	"bestHighSpeedGames",
	"bestSteamGames",
	"bestToylandGames",
}

// OpenttdIndex is openttd.Openttd.index(), @Check(value={Profile.VIEWER}). The landing page / is bound
// to it too, so / and /openttd render the same markup and share the five-second cache keys below.
func OpenttdIndex(ctx *web.Ctx) error {
	configurations := robot.Configurations()
	statuses := [5]*views.ServerStatus{}
	for i, configuration := range configurations {
		statuses[i] = serverStatus(ctx, configuration.ScenarioID)
	}

	c := ctx.App.Services.Cache

	scores, ok := cachedPlayerScores(c, "lastMonthPlayerScores")
	if !ok {
		var err error
		scores, err = ctx.Store.LastMonthPlayerScores(ctx.App.Now())
		if err != nil {
			return err
		}
		c.Set("lastMonthPlayerScores", scores, statusTTL)
	}

	lastGames, ok := cachedPlayedGames(c, "lastPlayedGames")
	if !ok {
		var err error
		lastGames, err = ctx.Store.LastPlayedGames()
		if err != nil {
			return err
		}
		c.Set("lastPlayedGames", lastGames, statusTTL)
	}

	// The five best-game lists are cached as the query rows; the winner of each game is resolved when
	// the page renders, as Play's playedGame[0].winner was.
	best := [5][]views.BestGameRow{}
	for i, configuration := range configurations {
		key := bestGameCacheKeys[i]
		rows, ok := cachedBestGames(c, key)
		if !ok {
			var err error
			rows, err = ctx.Store.BestGamesForScenario(configuration.ScenarioID)
			if err != nil {
				return err
			}
			c.Set(key, rows, statusTTL)
		}
		gameRows, err := bestGameRows(ctx, rows)
		if err != nil {
			return err
		}
		best[i] = gameRows
	}

	lastGameRows := make([]views.GameRow, 0, len(lastGames))
	for _, game := range lastGames {
		row, err := gameRow(ctx, game)
		if err != nil {
			return err
		}
		lastGameRows = append(lastGameRows, row)
	}

	return web.Render(views.OpenttdPage(views.OpenttdData{
		Ctx:       ctx,
		Scores:    scores,
		Statuses:  statuses,
		LastGames: lastGameRows,
		Best:      best,
	}))
}

// OpenttdStart is openttd.Openttd.start(Long scenarioId), @Check(value={Profile.MODERATOR}). D-2: the
// Play route was GET, the Go route table declares POST and the moderation box posts a form.
//
// The handler is nil-safe exactly as Java's adminHandler != null test: the supervisor always exists in
// the Go binary, so the guard is the is-running test only.
func OpenttdStart(ctx *web.Ctx) error {
	scenarioID, err := scenarioParam(ctx)
	if err != nil {
		return err
	}
	if !ctx.App.Services.Robot.IsRunning(scenarioID) {
		ctx.App.Services.Robot.Startup(scenarioID)
	}
	// index() is a nested call: redirect("openttd.Openttd.index") reverse-routes to GET /openttd.
	return web.Redirect("/openttd")
}

// OpenttdStop is openttd.Openttd.stop(Long scenarioId), @Check(value={Profile.MODERATOR}).
func OpenttdStop(ctx *web.Ctx) error {
	scenarioID, err := scenarioParam(ctx)
	if err != nil {
		return err
	}
	if ctx.App.Services.Robot.IsRunning(scenarioID) {
		ctx.App.Services.Robot.Shutdown(scenarioID)
	}
	return web.Redirect("/openttd")
}

func scenarioParam(ctx *web.Ctx) (int64, error) {
	return web.ParseID(ctx.RouteArg("scenarioId"))
}

func itoa(v int) string { return strconv.Itoa(v) }
