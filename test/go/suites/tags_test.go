// The tag suite: test/TagsTest.java. Every surviving tag of app/views/tags/ rendered on its own, so the
// branches no route reaches are covered:
//   - pluralize: the ###,### grouping of ${_size.format('###,###')} needs a count >= 1000, which no
//     fixture page renders (TagsCallersTest reaches it through the Members page).
//   - miniOpenTTDStatus: Application/index.html is its only caller and its five calls are commented out,
//     so the #{if _arg} side never runs there.
//   - showBestGames: PlayedGame.getBestPlayedGamesForScenarioId() returns a row per PlayedGameScore, so
//     PlayedGameScore.getWinner() is never null and the #{else} "Anonymous" cell is unreachable from
//     /openttd.
//
// showPost, showNews and attachments went with the forum feature, so their cases are gone.
//
// In Go the tags are templ components, so a case renders the component instead of TemplateLoader.load()
// with an args map: _arg becomes a typed parameter, _caller.pageSize the Ctx.PageSize of PageCtx, and
// request.path the path PageCtx's request carries. Dates keep Java's trick of seeding whole days in the
// past and comparing against the same helper the template calls (i18n.Since with the app clock).
//
// conf/messages defines no since.* keys, so the message lookup falls back to the raw arguments, which is
// what i18n.Since does too.
//
// Differences from the Java suite, recorded in MIGRATION_PLAN.md:
//   - OpenttdServer has no reflection in Go: views.ServerStatus is the struct the controller fills, so a
//     case builds it directly instead of invoking the private constructor of models.openttd.OpenttdServer.
//   - Play's raw bytes carry the template's indentation; h.Render collapses every whitespace run to one
//     space, which is what the parity comparator does. The needles below are the collapsed form, and the
//     ones Java wrote with \\s* keep that form.
package suites_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"com.openttd/util"
	"gorm.io/gorm"

	"strategyboard/src/i18n"
	"strategyboard/src/models"
	"strategyboard/src/views"
	"strategyboard/test/go/apptest"
)

// ~~~~~~~~~~~~ pluralize.html

func TestTagPluralizeFormatsGroupsAndPluralizes(t *testing.T) {
	assertText(t, i18n.Plural(1, "post"), "1 post")
	assertText(t, i18n.Plural(2, "post"), "2 posts")
	// Pluralize(0) returns "s", so a zero count takes the plural form
	assertText(t, i18n.Plural(0, "score"), "0 scores")
	// the ###,### grouping, which no page ever renders: the largest fixture count is 12
	assertText(t, i18n.Plural(1234, "user"), "1,234 users")
	assertText(t, i18n.Plural(1000000, "game"), "1,000,000 games")
}

// ~~~~~~~~~~~~ pagination.html

func TestTagPaginationRendersNothingForASinglePage(t *testing.T) {
	h := apptest.New(t)
	h.PageSize(10)
	out := h.Render(views.Pagination(h.PageCtx("anonymous@domain.com", "/scores/last_month", "openttd.Scores"), 1, 5))
	h.AssertNotContains("<nav class=\"pagination\">", out)
	assertText(t, out, "")
}

func TestTagPaginationListsEveryPageWhenThereAreFiveOrFewer(t *testing.T) {
	h := apptest.New(t)
	h.PageSize(3)
	out := h.Render(views.Pagination(h.PageCtx("anonymous@domain.com", "/scores/last_month", "openttd.Scores"), 1, 12))

	h.AssertContains("<nav class=\"pagination\">", out)
	h.AssertContains("<ul class=\"pagination-list\">", out)
	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">1</a></li>", out)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/scores/last_month?page=2\">2</a></li>", out)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/scores/last_month?page=3\">3</a></li>", out)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/scores/last_month?page=4\">4</a></li>", out)
	h.AssertNotContains("?page=5", out)
	assertCount(t, h.Count("is-current", out), 1)
}

func TestTagPaginationKeepsOnlyTheWindowAroundTheCurrentPage(t *testing.T) {
	h := apptest.New(t)
	h.PageSize(1)
	// nbPages = 12 > 5 -> only i == 1, i == nbPages, i % 5 == 0 and Math.abs(i - _page) <= 2
	out := h.Render(views.Pagination(h.PageCtx("anonymous@domain.com", "/scores/forever", "openttd.Scores"), 6, 12))

	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">6</a></li>", out)
	for _, kept := range []string{"?page=1", "?page=4", "?page=5", "?page=7", "?page=8", "?page=10", "?page=12"} {
		h.AssertContains(kept, out)
	}
	for _, dropped := range []string{"?page=2", "?page=3", "?page=9", "?page=11"} {
		h.AssertNotContains(dropped, out)
	}
}

func TestTagPaginationTakesBothSidesOfTheCallersPageExpression(t *testing.T) {
	h := apptest.New(t)
	h.PageSize(3)
	ctx := h.PageCtx("anonymous@domain.com", "/users", "forum.Users")

	// page ?: 1 -> Java hands a null page, which Go passes as 0: no item is the current one
	nullPage := h.Render(views.Pagination(ctx, 0, 12))
	h.AssertNotContains("is-current", nullPage)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=1\">1</a></li>", nullPage)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=2\">2</a></li>", nullPage)

	// page ?: 1 -> the caller hands a real page, which becomes the current item
	givenPage := h.Render(views.Pagination(ctx, 3, 12))
	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">3</a></li>", givenPage)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=2\">2</a></li>", givenPage)
	h.AssertNotContains("?page=3", givenPage)
}

func TestTagPaginationRoundsUpThePageCount(t *testing.T) {
	h := apptest.New(t)
	h.PageSize(10)
	ctx := h.PageCtx("anonymous@domain.com", "/users", "forum.Users")

	// nbPages = _size.page(_caller.pageSize): 10 / 10 = 1 renders nothing, 11 / 10 = 2 renders 1..2
	assertText(t, h.Render(views.Pagination(ctx, 1, 10)), "")
	out := h.Render(views.Pagination(ctx, 2, 11))
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=1\">1</a></li>", out)
	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">2</a></li>", out)
}

// ~~~~~~~~~~~~ ingameLogin.html

func TestTagIngameLoginShowsTheUuidOfTheConnectedUserOrTheLoginPage(t *testing.T) {
	h := apptest.New(t)
	// An account only gets its uuid on registration or on login (Profile.java), so it is set here.
	bob := seedUuid(t, h, "bob@domain.com")

	out := h.Render(views.IngameLogin(bob))
	h.AssertContains("<p>In game login</p>", out)
	h.AssertContains("!login abc-123", out)
	h.AssertNotContains("<a href=\"/login\">Login</a>", out)

	anonymous := h.Render(views.IngameLogin(nil))
	h.AssertContains("<a href=\"/login\">Login</a>", anonymous)
	h.AssertNotContains("!login", anonymous)
}

// ~~~~~~~~~~~~ miniLeaderBoard.html

func TestTagMiniLeaderBoardLinksPlayersAndPoints(t *testing.T) {
	h := apptest.New(t)
	scores := []models.PlayerScore{
		playerScoreRow(t, h, 1, "bob@domain.com", 12, 2),
		playerScoreRow(t, h, 2, "modo@domain.com", 7, 1),
	}

	out := h.Render(views.MiniLeaderBoard(scores))
	h.AssertContains("<a href=\"/scores\">This month scores</a>", out)
	h.AssertMatchesRaw(`<tr><td><a href="/users/3">Bob</a></td><td align="right">12</td></tr>`, out)
	h.AssertMatchesRaw(`<tr><td><a href="/users/2">Moderator</a></td><td align="right">7</td></tr>`, out)
}

func TestTagMiniLeaderBoardRendersThePanelWithoutRowsForAnEmptyList(t *testing.T) {
	h := apptest.New(t)

	out := h.Render(views.MiniLeaderBoard([]models.PlayerScore{}))
	h.AssertContains("<a href=\"/scores\">This month scores</a>", out)
	h.AssertNotContains("<tr>", out)
	h.AssertNotContains("/users/", out)
}

// ~~~~~~~~~~~~ miniOpenTTDStatus.html

func TestTagMiniOpenTTDStatusListsRevisionDatesAndCounts(t *testing.T) {
	h := apptest.New(t)
	// The #{if _arg} path: unreachable through Application/index.html, whose five calls are commented
	// out and whose controller never provides the status variables.
	out := h.Render(views.MiniOpenTTDStatus(serverStatus(models.ScenarioID(models.ScenarioArtic),
		"Artic server", "r7000", 512, 1024, 7, 4, 1000, 3650)))

	h.AssertContains("<a href=\"/openttd\">OpenTTD server</a>", out)
	h.AssertContains("<tr><td>Version</td><td><a href=\"http://www.openttd.org/en/download-stable\">r7000</a></td></tr>", out)
	h.AssertContains("<tr><td>Started</td><td>"+gameDayText(1000)+"</td></tr>", out)
	h.AssertContains("<tr><td>Current</td><td>"+gameDayText(3650)+"</td></tr>", out)
	h.AssertContains("<tr><td>Companies</td><td>7</td></tr>", out)
	h.AssertContains("<tr><td>Clients</td><td>4</td></tr>", out)
	h.AssertNotContains("Server is down :(", out)
}

func TestTagMiniOpenTTDStatusSaysTheServerIsDownWithoutAStatus(t *testing.T) {
	h := apptest.New(t)

	out := h.Render(views.MiniOpenTTDStatus(nil))
	h.AssertContains("<a href=\"/openttd\">OpenTTD server</a>", out)
	h.AssertMatchesRaw(`<tr><td colspan="2">\s*Server is down :\(\s*</td></tr>`, out)
	h.AssertNotContains("Version", out)
	h.AssertNotContains("download-stable", out)
}

// ~~~~~~~~~~~~ showOpenTTDStatus.html

func TestTagShowOpenTTDStatusRendersEveryCellOfARunningServer(t *testing.T) {
	h := apptest.New(t)
	out := h.Render(views.ShowOpenTTDStatus(serverStatus(models.ScenarioID(models.ScenarioHighSpeed),
		"High Speed server", "r7002", 800, 600, 9, 8, 1000, 3652)))

	h.AssertContains("<tr><td align=\"center\">High Speed server</td></tr>", out)
	h.AssertContains("<img src=\"/images/openttd/highSpeed_on.gif\" alt=\"mapIcon\">", out)
	h.AssertContains("800x600", out)
	h.AssertContains("Started: "+gameDayText(1000)+", current: "+gameDayText(3652), out)
	h.AssertContains("9&nbsp;Companies, 8&nbsp;Clients", out)
	h.AssertContains("<tr><td>Reach the best company performance in 10 years to win the game.</td></tr>", out)
	h.AssertContains("<a href=\"http://www.openttd.org/en/download-stable\">OpenTTD r7002</a>", out)
	h.AssertNotContains("Server is down :(", out)
}

func TestTagShowOpenTTDStatusSaysTheServerIsDownWithoutAStatus(t *testing.T) {
	h := apptest.New(t)

	out := h.Render(views.ShowOpenTTDStatus(nil))
	h.AssertContains("<tr><td>Server is down :(</td></tr>", out)
	h.AssertNotContains("Companies", out)
	h.AssertNotContains("download-stable", out)
}

// ~~~~~~~~~~~~ showRecentGames.html

func TestTagShowRecentGamesShowsTheScenarioIconNameAndWinner(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	ctx := h.PageCtx("anonymous@domain.com", "/openttd", "openttd.Openttd")

	// The rows PlayedGame.findAll() hands the template: one game with a score, one without any.
	scored := seedGameWithScore(t, h, int64(models.ScenarioHighSpeed), "bob@domain.com", 12, 1, daysAgo(2))
	rows := []views.GameRow{
		{Game: *scored, Scenario: *scenarioRow(t, h.DB, scored.ScenarioID), Winner: winnerOfGame(t, h.Store, scored.ID)},
		// A game with no score row at all: playedGame.winner is nil -> the Anonymous cell
		{Game: playedGameRow(t, h.DB, newGame(t, h.DB, int64(models.ScenarioToyland), daysAgo(4))), Scenario: *scenarioRow(t, h.DB, int64(models.ScenarioToyland))},
	}

	out := h.Render(views.ShowRecentGames(ctx, rows))
	h.AssertContains("<th>Since</th>", out)
	h.AssertContains("<th>Scenario</th>", out)
	h.AssertContains("<th>Won by</th>", out)
	h.AssertMatchesRaw(`<img src="/images/openttd/high_speed_train.gif" alt="scenarioTrain" align="middle" class="train_icon"> HighSpeed Scenario`, out)
	h.AssertMatchesRaw(`<img src="/images/openttd/toyland_train.gif" alt="scenarioTrain" align="middle" class="train_icon"> Toyland Scenario`, out)
	h.AssertMatchesRaw(`<a href="/users/3">Bob</a> with 12 points`, out)
	h.AssertMatchesRaw(`Anonymous\s*</td>`, out)
	h.AssertContains(i18n.Since(daysAgo(2), h.Server.App.Now()), out)
	h.AssertContains(i18n.Since(daysAgo(4), h.Server.App.Now()), out)
	assertCount(t, h.Count("<tr>", tbodyOf(t, out)), 2)
}

func TestTagShowRecentGamesRendersHeadersOnlyForAnEmptyList(t *testing.T) {
	h := apptest.New(t)
	ctx := h.PageCtx("anonymous@domain.com", "/openttd", "openttd.Openttd")

	out := h.Render(views.ShowRecentGames(ctx, []views.GameRow{}))
	h.AssertContains("<th>Since</th>", out)
	h.AssertContains("<th>Scenario</th>", out)
	h.AssertContains("<th>Won by</th>", out)
	assertEmptyTbody(t, out)
}

// ~~~~~~~~~~~~ showBestGames.html

func TestTagShowBestGamesShowsPlayerScoreAndDateOfTheWinningRow(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	ctx := h.PageCtx("anonymous@domain.com", "/openttd", "openttd.Openttd")

	game := seedGameWithScore(t, h, int64(models.ScenarioArtic), "bob@domain.com", 12, 1, daysAgo(3))
	winner := winnerOfGame(t, h.Store, game.ID)
	if winner == nil {
		t.Fatalf("game %d has no winner", game.ID)
	}
	// the shape PlayedGame.getBestPlayedGamesForScenarioId() returns: the game and max(achivement)
	rows := []views.BestGameRow{{
		Game:   *game,
		Score:  12,
		Winner: winner,
	}}

	out := h.Render(views.ShowBestGames(ctx, rows))
	h.AssertContains("<th>Player</th>", out)
	h.AssertContains("<th>Score</th>", out)
	h.AssertContains("<th>Since</th>", out)
	h.AssertMatchesRaw(`<td>\s*<a href="/users/3">Bob</a>\s*</td>`, out)
	h.AssertMatchesRaw(`<td>\s*12\s*</td>`, out)
	h.AssertContains(i18n.Since(daysAgo(3), h.Server.App.Now()), out)
	h.AssertNotContains("Anonymous", out)
}

func TestTagShowBestGamesShowsAnAnonymousRowAndAnEmptyScoreCell(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	ctx := h.PageCtx("anonymous@domain.com", "/openttd", "openttd.Openttd")

	// The #{else} path: getBestPlayedGamesForScenarioId() selects from PlayedGameScore, so every row it
	// returns has at least one score and PlayedGameScore.getWinner() is never null. This row is built by
	// hand to cover the branch the application cannot produce.
	scoreless := newGame(t, h.DB, int64(models.ScenarioDesertic), daysAgo(6))
	rows := []views.BestGameRow{{Game: playedGameRow(t, h.DB, scoreless), Score: 42}}

	out := h.Render(views.ShowBestGames(ctx, rows))
	h.AssertMatchesRaw(`<td>\s*Anonymous\s*</td>`, out)
	h.AssertContains("<td></td>", out)
	h.AssertNotContains("42", out)
	h.AssertContains(i18n.Since(daysAgo(6), h.Server.App.Now()), out)
}

func TestTagShowBestGamesRendersHeadersOnlyForAnEmptyList(t *testing.T) {
	h := apptest.New(t)
	ctx := h.PageCtx("anonymous@domain.com", "/openttd", "openttd.Openttd")

	out := h.Render(views.ShowBestGames(ctx, []views.BestGameRow{}))
	h.AssertContains("<th>Player</th>", out)
	h.AssertContains("<th>Score</th>", out)
	h.AssertContains("<th>Since</th>", out)
	assertEmptyTbody(t, out)
}

// ~~~~~~~~~~~~ assertions

// assertEmptyTbody is Java's assertEquals("", outOf(out, "<tbody>", "</tbody>").trim()): the table body
// holds nothing but the indentation the template wrote.
func assertEmptyTbody(t *testing.T, out string) {
	t.Helper()
	if got := strings.TrimSpace(tbodyOf(t, out)); got != "<tbody>" {
		t.Errorf("expected an empty tbody, got %s", got)
	}
}

// ~~~~~~~~~~~~ fixtures

// seedGameWithScore is Java's newGameWithScore(): a finished game and one score for the given player.
func seedGameWithScore(t *testing.T, h *apptest.Harness, scenarioID int64, email string, achivement, presenceRatio float64, end time.Time) *models.PlayedGame {
	t.Helper()
	gameID := newGame(t, h.DB, scenarioID, end)
	newScore(t, h.DB, gameID, mustUser(t, h.Store, email).ID, presenceRatio, achivement)
	return mustRow[models.PlayedGame](t, h.DB, "PlayedGame", gameID)
}

// playedGameRow reads a PlayedGame back from the database, so Game.End carries the value MySQL stored.
func playedGameRow(t *testing.T, db *gorm.DB, id int64) models.PlayedGame {
	t.Helper()
	return *mustRow[models.PlayedGame](t, db, "PlayedGame", id)
}

// playerScoreRow is Java's playerScore(): a PlayerScore the mini leaderboard renders. The rows come from
// PlayedGameScore.getPlayerScores(), so they are built here rather than read from the database.
func playerScoreRow(t *testing.T, h *apptest.Harness, index int64, email string, points, gameCount int64) models.PlayerScore {
	t.Helper()
	return models.PlayerScore{
		Index:     index,
		Player:    *mustUser(t, h.Store, email),
		Points:    sql.NullInt64{Int64: points, Valid: true},
		GameCount: gameCount,
	}
}

// seedUuid is Java's seedUuid(): an account gets its uuid on registration or on login (Profile.java).
func seedUuid(t *testing.T, h *apptest.Harness, email string) *models.User {
	t.Helper()
	user := mustUser(t, h.Store, email)
	if err := h.DB.Model(user).Update("uuid", "abc-123").Error; err != nil {
		t.Fatalf("uuid of %s: %v", email, err)
	}
	user.UUID = "abc-123"
	return user
}

// serverStatus is Java's newServer(): an OpenttdServer of a running server. The Java suite invokes the
// private constructor by reflection because getStatus() reads the ExternalServices singleton; the Go
// view takes the struct openttd.Openttd.index() fills, so it is built here.
func serverStatus(id models.ScenarioID, name, revision string, width, height, companies, clients int, startDay, currentDay int64) *views.ServerStatus {
	return &views.ServerStatus{
		Name:        name,
		Image:       id.Image(),
		Width:       width,
		Height:      height,
		StartedDate: gameDayText(startDay),
		CurrentDate: gameDayText(currentDay),
		Companies:   companies,
		Clients:     clients,
		Goal:        "Reach the best company performance in 10 years to win the game.",
		Revision:    revision,
	}
}

// gameDayText is Java's day(): SimpleDateFormat("dd/MM/yyyy") over Convert.dayToCalendar(), the game day
// counter turned into a calendar date with zero-padded day and month.
func gameDayText(day int64) string {
	c := util.DayToCalendar(day)
	return fmt.Sprintf("%02d/%02d/%04d", c.DayOfMonth, c.Month+1, c.Year)
}
