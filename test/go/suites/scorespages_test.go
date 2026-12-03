// The leaderboard page suite: test/ScoresPageTest.java and app/views/openttd/Scores/show.html, in both
// directions of every conditional.
//
// nbScores is PlayedGameScore.count(from, to), the number of DISTINCT players in the period, not the
// number of score rows: a player with two rows is counted once in the subtitle and twice in the Games
// column. nbPages is nbScores / pageSize rounded up, so the pagination block needs 11 distinct players at
// the configured forum.pageSize of 10 - the pagination cases lower it through apptest.PageSize, which is
// what Java's reflection on controllers.Application.pageSize did.
//
// Ratios are integers (achivement / presenceRatio), so the CAST of the sum is exact, and presenceRatio is
// never 0: MariaDB runs with ERROR_FOR_DIVISION_BY_ZERO.
//
// Scores.exportAsCSV() is unreachable in both branches: conf/routes declares GET /scores/{period} before
// GET /scores/exportCSV, so the export link lands in show("exportCSV", null), which normalizes the period
// to last_month and renders this template as text/html. The @Check(MODERATOR) never runs, and the suite
// asserts that observed behaviour instead of a CSV body (decision D-4).
//
// Java's seedScore() leaves PlayedGame.scenario unset, which the legacy schema allows because the column is
// nullable. Go's model keeps scenario_id non-null, so each seeded game carries its own Game and Scenario
// rows - the same stand-in IndexPageTest uses. No assertion pins their ids.
//
// The regular expressions go through AssertMatchesRaw, not AssertMatches: they are copied verbatim and
// contain literal spaces between attributes, and AssertMatches applies them to markup with whitespace
// removed entirely, which would erase `<a href=` into `<ahref=`. AssertMatchesRaw applies them to the
// whitespace-collapsed body, where a run of whitespace is one space and `\s*` still matches.
package suites_test

import (
	"fmt"
	"strings"
	"testing"

	"strategyboard/src/models"
	"strategyboard/test/go/apptest"
)

const (
	lastMonthPath = "/scores/last_month"
	foreverPath   = "/scores/forever"
)

// ~~~~~~~~~~~~ anonymous, empty leaderboard

func TestAnonymousScoresPageShowsTitleActiveNavZeroScoresAndNoExportButton(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()

	response := showScores(t, h, lastMonthPath)

	// #{extends 'main.html' /} and #{set title: 'Scores'/}
	h.AssertContains("<title>Strategyboard - Scores</title>", response)
	h.AssertContains("<h1 class=\"title is-3\">Scores</h1>", response)
	// main.html nav: Scores is-active for controller openttd.Scores, News and OpenTTD not
	h.AssertContains("<a class=\"navbar-item is-active\" href=\"/scores\">Scores</a>", response)
	h.AssertNotContains("<a class=\"navbar-item is-active\" href=\"/news\">News</a>", response)
	h.AssertNotContains("<a class=\"navbar-item is-active\" href=\"/openttd\">OpenTTD</a>", response)
	// main.html #{else} branch, and secure.check('administrator') denying an anonymous visitor
	h.AssertContains(">Login</a>", response)
	h.AssertContains(">Signup</a>", response)
	h.AssertNotContains("href=\"/admin\"", response)
	h.AssertNotContains("notification is-success", response)
	h.AssertNotContains("notification is-danger", response)

	// #{pluralize} with nbScores == 0: plural form
	h.AssertContains("<p class=\"subtitle is-6\">0 scores</p>", response)

	// #{secure.check 'moderator'} false path
	h.AssertNotContains("Export as CSV", response)
	h.AssertNotContains("/scores/exportCSV", response)

	// the message wrapper of the table
	h.AssertContains("<div class=\"message\">", response)
	if got := h.Count("<div class=\"message\">", response); got != 1 {
		t.Errorf("expected 1 message wrapper, got %d", got)
	}

	// #{pagination} with nbPages == 1: no block at all
	h.AssertNotContains("<nav class=\"pagination\">", response)

	// #{list items:playerScores} over an empty list: headers only, no rows
	table := usersTable(t, response)
	h.AssertContains("<table id=\"users-list\" class=\"table is-striped is-fullwidth is-bordered\">", table)
	h.AssertContains("<th>#</th>", table)
	h.AssertContains("<th>Name</th>", table)
	h.AssertContains("<th>Points</th>", table)
	h.AssertContains("<th>Games</th>", table)
	h.AssertNotContains("<tr>", tbodyOf(t, table))
	h.AssertNotContains("/users/", table)
}

func TestSubtitlePluralizesOneAndManyScores(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()

	seedScore(t, h, "player01@domain.com", 10, 1, 2)
	h.AssertContains("<p class=\"subtitle is-6\">1 score</p>", showScores(t, h, lastMonthPath))
	h.AssertNotContains("<p class=\"subtitle is-6\">1 scores</p>", showScores(t, h, lastMonthPath))

	seedScore(t, h, "player02@domain.com", 20, 2, 2) // ratio 10, so two players now
	h.AssertContains("<p class=\"subtitle is-6\">2 scores</p>", showScores(t, h, lastMonthPath))
	h.AssertNotContains("<p class=\"subtitle is-6\">2 score</p>", showScores(t, h, lastMonthPath))
}

// ~~~~~~~~~~~~ period buttons

func TestPeriodButtonsMarkTheCurrentPeriodAsActive(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()

	lastMonth := buttonGroup(t, showScores(t, h, lastMonthPath))
	h.AssertContains("<div class=\"buttons\">", lastMonth)
	h.AssertMatchesRaw(`<a href="/scores/last_month\?page=1" class="button\s*is-active">last month</a>`, lastMonth)
	h.AssertMatchesRaw(`<a href="/scores/forever\?page=1" class="button\s*">forever</a>`, lastMonth)
	if got := h.Count("active", lastMonth); got != 1 {
		t.Errorf("expected 1 active button on the last month page, got %d", got)
	}

	forever := buttonGroup(t, showScores(t, h, foreverPath))
	h.AssertMatchesRaw(`<a href="/scores/forever\?page=1" class="button\s*is-active">forever</a>`, forever)
	h.AssertMatchesRaw(`<a href="/scores/last_month\?page=1" class="button\s*">last month</a>`, forever)
	if got := h.Count("active", forever); got != 1 {
		t.Errorf("expected 1 active button on the forever page, got %d", got)
	}
}

func TestUnknownPeriodIsNormalizedToLastMonth(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()

	seedScore(t, h, "player01@domain.com", 10, 1, 2)
	body := showScores(t, h, "/scores/whatever")
	h.AssertContains("<title>Strategyboard - Scores</title>", body)
	// openttd.Scores.show() reassigns period to period_last_month when it is not 'forever'
	h.AssertMatchesRaw(`<a href="/scores/last_month\?page=1" class="button\s*is-active">last month</a>`, buttonGroup(t, body))
	h.AssertContains("<p class=\"subtitle is-6\">1 score</p>", body)
	h.AssertContains("Score Player 01", usersTable(t, body))
}

func TestForeverIncludesScoresOlderThanTheLastMonth(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()

	seedScore(t, h, "player01@domain.com", 12, 1, 2)  // inside the last month
	seedScore(t, h, "player02@domain.com", 30, 1, 40) // outside it

	lastMonth := showScores(t, h, lastMonthPath)
	h.AssertContains("<p class=\"subtitle is-6\">1 score</p>", lastMonth)
	h.AssertContains("Score Player 01", usersTable(t, lastMonth))
	h.AssertNotContains("Score Player 02", usersTable(t, lastMonth))

	forever := showScores(t, h, foreverPath)
	h.AssertContains("<p class=\"subtitle is-6\">2 scores</p>", forever)
	tbody := tbodyOf(t, usersTable(t, forever))
	// 30 points outranks 12, and the older player is listed first with index 1
	h.AssertMatchesRaw(`<td>\s*1\s*</td>\s*<td>\s*<a href="/users/\d+">Score Player 02</a>\s*</td>\s*<td>\s*30</td>`, tbody)
	h.AssertMatchesRaw(`<td>\s*2\s*</td>\s*<td>\s*<a href="/users/\d+">Score Player 01</a>\s*</td>\s*<td>\s*12</td>`, tbody)
	if strings.Index(tbody, "Score Player 02") >= strings.Index(tbody, "Score Player 01") {
		t.Errorf("the older player must come first:\n%s", tbody)
	}
}

// ~~~~~~~~~~~~ rows

func TestTableRowsShowIndexPlayerLinkPointsAndGameCount(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()

	// Two ties on points: gameCount decides the order, then the user id ascending.
	seedScore(t, h, "player01@domain.com", 60, 10, 2) // 6 points
	seedScore(t, h, "player01@domain.com", 60, 10, 3) // 6 points -> 12 total, gameCount 2
	seedScore(t, h, "player02@domain.com", 12, 1, 2)  // 12 points, gameCount 1
	seedScore(t, h, "player03@domain.com", 12, 1, 2)  // 12 points, gameCount 1, id 7 > id 6

	tbody := tbodyOf(t, usersTable(t, showScores(t, h, lastMonthPath)))
	h.AssertMatchesRaw(`<td>\s*1\s*</td>\s*<td>\s*<a href="/users/\d+">Score Player 01</a>\s*</td>\s*<td>\s*12</td>\s*<td>\s*2</td>`, tbody)
	h.AssertMatchesRaw(`<td>\s*2\s*</td>\s*<td>\s*<a href="/users/\d+">Score Player 02</a>\s*</td>\s*<td>\s*12</td>\s*<td>\s*1</td>`, tbody)
	h.AssertMatchesRaw(`<td>\s*3\s*</td>\s*<td>\s*<a href="/users/\d+">Score Player 03</a>\s*</td>\s*<td>\s*12</td>\s*<td>\s*1</td>`, tbody)
	if got := h.Count("<tr>", tbody); got != 3 {
		t.Errorf("expected 3 rows, got %d:\n%s", got, tbody)
	}
	// PlayedGameScore.count() counts distinct players, so three players -> "3 scores"
	h.AssertContains("<p class=\"subtitle is-6\">3 scores</p>", showScores(t, h, lastMonthPath))
}

// ~~~~~~~~~~~~ pagination

func TestPaginationIsAbsentWhenThereIsASinglePage(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()

	// forum.pageSize is 10, so five players give nbPages == 1 -> #{if nbPages > 1} false
	seedPlayers(t, h, 5)
	body := showScores(t, h, lastMonthPath)
	h.AssertContains("<p class=\"subtitle is-6\">5 scores</p>", body)
	h.AssertNotContains("<nav class=\"pagination\">", body)
	// the pagination tag renders nothing, so its <p> wrapper is empty
	h.AssertMatchesRaw(`<p>\s*</p>`, body)
	if got := h.Count("<tr>", tbodyOf(t, usersTable(t, body))); got != 5 {
		t.Errorf("expected 5 rows, got %d", got)
	}
}

func TestPaginationListsEveryPageWhenThereAreFiveOrFewer(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.PageSize(3) // nbPages = 12 / 3 = 4 -> nbPages <= 5 true
	seedPlayers(t, h, 12)

	body := showScores(t, h, lastMonthPath)
	// the block sits inside the <p> wrapper of #{pagination ...}
	h.AssertMatchesRaw(`<p>\s*<nav class="pagination">`, body)

	block := h.PaginationBlock(body)
	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">1</a></li>", block)
	if got := h.Count("is-current", block); got != 1 {
		t.Errorf("expected 1 current link, got %d", got)
	}
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/scores/last_month?page=2\">2</a></li>", block)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/scores/last_month?page=3\">3</a></li>", block)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/scores/last_month?page=4\">4</a></li>", block)
	h.AssertNotContains("?page=5", block)
	if got := h.Count("<li>", block); got != 4 {
		t.Errorf("expected 4 pagination links, got %d:\n%s", got, block)
	}

	// page 1 holds the first three players
	tbody := tbodyOf(t, usersTable(t, body))
	if got := h.Count("<tr>", tbody); got != 3 {
		t.Errorf("expected 3 rows on page 1, got %d", got)
	}
	h.AssertContains("Score Player 03", tbody)
	h.AssertNotContains("Score Player 04", tbody)
}

func TestPaginationHonoursThePageParameter(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.PageSize(3) // nbPages = 4, and page ?: 1 takes its right side
	seedPlayers(t, h, 12)

	body := showScores(t, h, "/scores/last_month?page=3")
	block := h.PaginationBlock(body)

	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">3</a></li>", block)
	h.AssertContains("?page=1", block)
	h.AssertContains("?page=2", block)
	h.AssertContains("?page=4", block)
	if got := h.Count("is-current", block); got != 1 {
		t.Errorf("expected 1 current link, got %d", got)
	}
	// PlayerScore.index starts at 1 + (page - 1) * pageSize -> 7..9
	tbody := tbodyOf(t, usersTable(t, body))
	if got := h.Count("<tr>", tbody); got != 3 {
		t.Errorf("expected 3 rows on page 3, got %d", got)
	}
	h.AssertMatchesRaw(`<td>\s*7\s*</td>`, tbody)
	h.AssertMatchesRaw(`<td>\s*9\s*</td>`, tbody)
	h.AssertContains("Score Player 07", tbody)
	h.AssertNotContains("Score Player 06", tbody)
}

func TestPaginationSkipsPagesOutsideTheWindowOfTheCurrentOne(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.PageSize(1) // nbPages = 12 / 1 = 12 -> nbPages <= 5 false
	seedPlayers(t, h, 12)

	block := h.PaginationBlock(showScores(t, h, "/scores/last_month?page=6"))

	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">6</a></li>", block)
	h.AssertContains("?page=1", block) // i == 1
	h.AssertContains("?page=4", block) // Math.abs(i - _page) <= 2
	h.AssertContains("?page=5", block) // Math.abs(i - _page) <= 2 and i % 5 == 0
	h.AssertContains("?page=7", block)
	h.AssertContains("?page=8", block)
	h.AssertContains("?page=10", block) // i % 5 == 0
	h.AssertContains("?page=12", block) // i == nbPages
	h.AssertNotContains("?page=2", block)
	h.AssertNotContains("?page=3", block)
	h.AssertNotContains("?page=9", block)
	h.AssertNotContains("?page=11", block)

	// one row on this page, carrying index 6
	tbody := tbodyOf(t, usersTable(t, showScores(t, h, "/scores/last_month?page=6")))
	if got := h.Count("<tr>", tbody); got != 1 {
		t.Errorf("expected 1 row on page 6, got %d:\n%s", got, tbody)
	}
	h.AssertContains("Score Player 06", tbody)
	h.AssertMatchesRaw(`<td>\s*6\s*</td>`, tbody)
}

func TestPaginationLinksCarryThePathOfTheCurrentPeriod(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.PageSize(1) // nbPages = 12
	seedPlayers(t, h, 12)

	block := h.PaginationBlock(showScores(t, h, "/scores/forever?page=6"))
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/scores/forever?page=4\">4</a></li>", block)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/scores/forever?page=12\">12</a></li>", block)
	h.AssertNotContains("/scores/last_month?page=", block)
}

// ~~~~~~~~~~~~ the entry route

func TestScoresIndexRedirectsToTheLastMonthPage(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	seedScore(t, h, "player01@domain.com", 10, 1, 2)

	// openttd.Scores.index() calls show() directly, which Play turns into the framework redirect for
	// the nested action's url (same shape as Openttd.stop() -> index()). Java only pinned that the
	// target starts with /scores/last_month; the exact url is asserted here because Go's reverse router
	// is deterministic.
	h.ClearCache()
	response := h.Get("/scores")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/scores/last_month?page=1")

	// The harness does not follow redirects, so Java's GET(url, true) is re-issued on the target.
	h.ClearCache()
	followed := h.Get("/scores/last_month?page=1")
	h.AssertStatus(followed, 200)
	body := h.Markup(followed)
	h.AssertContains("<title>Strategyboard - Scores</title>", body)
	h.AssertContains("<p class=\"subtitle is-6\">1 score</p>", body)
	h.AssertMatchesRaw(`<a href="/scores/last_month\?page=1" class="button\s*is-active">last month</a>`, buttonGroup(t, body))
}

// ~~~~~~~~~~~~ moderator, user, admin

// The account named "Moderator" sits in the Moderators group, which has no admin flag. Under Play it saw the
// export button through Permission.moderate on the fallback category; that row is forum data and the check
// no longer reads it, so the button is absent - exactly what the dump answers, where group 2 has no
// Permission row at all.
func TestModeratorOutsideTheAdminGroupSeesNoExportButtonAndExportCsvIsShadowedByThePeriodRoute(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.Login("modo@domain.com", "secret")

	body := showScores(t, h, lastMonthPath)
	h.AssertNotContains("Export as CSV", body)
	h.AssertNotContains("/scores/exportCSV", body)
	// logged in: main.html #{if connectedUser} true path, flash.success branch
	h.AssertContains("<a class=\"navbar-link\">Moderator</a>", body)
	h.AssertSuccessAlert("Welcome back Moderator !", body)
	h.AssertNotContains(">Signup</a>", body)

	// conf/routes declares GET /scores/{period} before GET /scores/exportCSV, so the export link is
	// handled by show("exportCSV", null): this template, as text/html, with the period normalized to
	// last_month. @Check(MODERATOR) never runs, so the page is not forbidden either.
	export := showScores(t, h, "/scores/exportCSV")
	h.AssertContains("<p class=\"subtitle is-6\">0 scores</p>", export)
	h.AssertMatchesRaw(`<a href="/scores/last_month\?page=1" class="button\s*is-active">last month</a>`, buttonGroup(t, export))
	h.AssertNotContains("Export as CSV", export)
}

func TestUserDoesNotSeeTheExportButtonAndExportCsvIsNeverForbidden(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.Login("bob@domain.com", "secret")

	// secure.check 'moderator' false path: the General group carries no admin flag.
	body := showScores(t, h, lastMonthPath)
	h.AssertNotContains("Export as CSV", body)
	h.AssertNotContains("/scores/exportCSV", body)
	h.AssertContains("<a class=\"navbar-link\">Bob</a>", body)

	// the shadowed route reaches show(), not exportAsCSV(), so @Check(MODERATOR) never runs
	export := showScores(t, h, "/scores/exportCSV")
	h.AssertNotContains("Export as CSV", export)
}

func TestAdminSeesTheExportButtonAndTheAdministrationLink(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.Login("admin@domain.com", "secret")

	// Profile.Security.check() short-circuits on group.admin
	body := showScores(t, h, lastMonthPath)
	h.AssertContains("<a class=\"button is-danger\" href=\"/scores/exportCSV\">Export as CSV</a>", body)
	h.AssertContains("href=\"/admin/\"", body)
	h.AssertContains(">Administration</a>", body)
	h.AssertNotContains("tag is-primary", body)
	h.AssertNotContains("notification is-danger", body)
}

// ~~~~~~~~~~~~ fixture helpers

// seedScore is ScoresPageTest.seedScore(): one PlayedGameScore whose game ended the given number of days
// ago, with an exact achivement/presenceRatio ratio. begin sits ten days further back, as Java's does.
func seedScore(t *testing.T, h *apptest.Harness, email string, achivement, presenceRatio float64, days int) {
	t.Helper()
	game := insert(t, h.DB, &models.Game{Name: fmt.Sprintf("Game ended %d days ago", days)})
	scenario := insert(t, h.DB, &models.Scenario{Name: fmt.Sprintf("HighSpeed %d", days), GameID: game})
	played := insert(t, h.DB, &models.PlayedGame{
		ScenarioID: scenario, Begin: daysAgo(days + 10), End: daysAgo(days),
	})
	insert(t, h.DB, &models.PlayedGameScore{
		PlayedGameID: played, UserID: mustUser(t, h.Store, email).ID,
		Achivement: achivement, PresenceRatio: presenceRatio,
	})
}

// seedPlayers is ScoresPageTest.seedPlayers(): one score each for the first count fixture players, all
// with 10 points so the tie-break orders them by user id.
func seedPlayers(t *testing.T, h *apptest.Harness, count int) {
	t.Helper()
	for i := 1; i <= count; i++ {
		seedScore(t, h, fmt.Sprintf("player%02d@domain.com", i), 10, 1, 2)
	}
}

// ~~~~~~~~~~~~ response helpers

// showScores is ScoresPageTest.show(): GET with the controller's 5s playerScores cache cleared, so the
// rows that were just seeded are always read. The status and content type are pinned on every request,
// as Java's assertIsOk plus assertContentType("text/html", ...) did.
func showScores(t *testing.T, h *apptest.Harness, path string) string {
	t.Helper()
	h.ClearCache()
	response := h.Get(path)
	h.AssertStatus(response, 200)
	h.AssertHeader(response, "Content-Type", "text/html; charset=utf-8")
	return h.Markup(response)
}

// buttonGroup is ScoresPageTest.buttonGroup(): the period buttons group, from its opening div to its
// closing one.
func buttonGroup(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, "<div class=\"buttons\">")
	if start < 0 {
		t.Fatalf("period buttons group not found\n%s", body)
	}
	end := strings.Index(body[start:], "</div>")
	if end < 0 {
		t.Fatalf("no closing div after the period buttons group\n%s", body)
	}
	return body[start : start+end]
}

// usersTable is ScoresPageTest.usersTable(): the players table, from its id back to the <table> that
// opens it and forward to its closing tag.
func usersTable(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, "id=\"users-list\"")
	if start < 0 {
		t.Fatalf("users table not found\n%s", body)
	}
	table := strings.LastIndex(body[:start], "<table")
	if table < 0 {
		t.Fatalf("table element not found\n%s", body)
	}
	end := strings.Index(body[table:], "</table>")
	if end < 0 {
		t.Fatalf("no closing table\n%s", body)
	}
	return body[table : table+end]
}

// tbodyOf is ScoresPageTest.tbodyOf(): the rows of a table, without the header row.
func tbodyOf(t *testing.T, table string) string {
	t.Helper()
	start := strings.Index(table, "<tbody>")
	if start < 0 {
		t.Fatalf("tbody not found\n%s", table)
	}
	end := strings.Index(table[start:], "</tbody>")
	if end < 0 {
		t.Fatalf("no closing tbody\n%s", table)
	}
	return table[start : start+end]
}
