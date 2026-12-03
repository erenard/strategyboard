// The news page suite: test/IndexPageTest.java, app/views/Application/index.html and the tags it calls
// (ingameLogin, miniLeaderBoard, pagination), in both directions of every conditional. The page is
// served at /news, the url Application.index() answers on since the landing page became the OpenTTD one.
//
// Two constructs stay asserted absent, exactly as the Java suite says:
//   - miniOpenTTDStatus: index.html no longer calls it. Play compiles tags inside HTML comments, so the
//     commented-out block of five calls used to put "Server is down :(" on every home page; templ has
//     nothing to render there.
//   - ingameLogin's login-link branch: the home page only calls the tag when a user is connected, so its
//     else path is unreachable. It is exercised on /openttd instead.
//
// showNews and its nested attachments went with the forum feature, so the news column of index.html is
// gone: the page is the leaderboard column alone, and the cases that walked the news list are gone with it.
//
// #{pagination size:10} is the literal 10 of index.html, not a count of anything on the page, so nbPages is
// 10 / pageSize. At the configured app.pageSize of 10 the block is dead code; the pagination cases lower
// the pageSize through apptest.PageSize, which is what Java's reflection on controllers.Application.pageSize
// did.
package suites_test

import (
	"fmt"
	"strings"
	"testing"

	"strategyboard/src/models"
	"strategyboard/test/go/apptest"
)

// ~~~~~~~~~~~~ anonymous (connectedUser is nil: Profile.Security.connected() maps the anonymous address
// and a missing session to nil)

func TestIndexPageAnonymousShowsTitleActiveNavAndLoginLinks(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	resp := h.Get("/news")
	h.AssertStatus(resp, 200)
	h.AssertHeader(resp, "Content-Type", "text/html; charset=utf-8")
	body := h.Markup(resp)

	// #{extends 'main.html' /} and #{set title:'News' /} -- the title key stays News, so the navbar
	// item the Layout highlights keeps its label
	h.AssertContains("<title>Strategyboard - News</title>", body)
	h.AssertContains("<h1 class=\"title is-3\">News</h1>", body)
	// main.html nav: the News item is active for controller Application, and points at /news
	h.AssertContains("<a class=\"navbar-item is-active\" href=\"/news\">News</a>", body)
	h.AssertNotContains("<a class=\"navbar-item is-active\" href=\"/openttd\">OpenTTD</a>", body)
	// main.html #{else} branch, and secure.check('administrator') denying an anonymous
	h.AssertContains(">Login</a>", body)
	h.AssertContains(">Signup</a>", body)
	h.AssertNotContains("href=\"/admin\"", body)
	// main.html flash branches, neither set on this request
	h.AssertNotContains("notification is-success", body)
	h.AssertNotContains("notification is-danger", body)
}

func TestIndexPageRendersOnlyTheLeaderboardColumn(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	body := h.Markup(h.Get("/news"))
	left := indexLeftColumn(t, body)

	// index.html no longer carries the commented #{miniOpenTTDStatus} block, so neither the comment
	// markers nor the five "server is down" panels appear.
	h.AssertNotContains("<!--", left)
	h.AssertNotContains("-->", left)
	h.AssertNotContains("Server is down :(", left)
	h.AssertNotContains(">OpenTTD server</a>", left)
	// The narrow column holds the leaderboard
	h.AssertContains("This month scores", left)
	if got := h.Count("This month scores", left); got != 1 {
		t.Errorf("expected 1 leaderboard panel in the column, got %d", got)
	}
	// The news column of index.html is gone with the forum feature: the row keeps its single column,
	// and nothing in the page is a news message
	h.AssertContains("<div class=\"columns\">", body)
	h.AssertNotContains("is-two-thirds-tablet", body)
	h.AssertNotContains("message-body", body)
	h.AssertNotContains("fa-solid fa-file", body)
}

func TestIndexPageAnonymousHasNoInGameLoginPanel(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	// index.html #{if connectedUser} false path: nothing is rendered there.
	body := h.Markup(h.Get("/news"))
	h.AssertNotContains("In game login", body)
	h.AssertNotContains("!login", body)
}

func TestIndexPageEmptyLeaderboardRendersThePanelWithoutRows(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	body := h.Markup(h.Get("/news"))
	table := leaderboardTable(t, body)
	h.AssertContains("This month scores", body)
	// #{list items:_arg} over an empty list: no rows at all
	h.AssertNotContains("<tr>", table)
	h.AssertNotContains("/users/", table)
}

func TestIndexPageLeaderboardShowsOnlyScoresOfTheLastMonth(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	seedLeaderboardScore(t, h, "index@domain.com", 10, 2.0, 20)
	seedLeaderboardScore(t, h, "index@domain.com", 4, 2.0, 15)
	// older than a month -> filtered out
	seedLeaderboardScore(t, h, "news@domain.com", 100, 1.0, 60)

	resp := h.Get("/news")
	h.AssertMatchesRaw(`Index User</a></td>\s*<td align="right">7</td>`, leaderboardTable(t, string(h.RawBody(resp))))
	h.AssertNotContains("News Author", h.Markup(resp))
}

func TestIndexPagePaginationIsAbsentWhenThereIsASinglePage(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	// app.pageSize is 10 and index.html passes size:10 -> nbPages == 1 -> #{if nbPages > 1} false
	body := h.Markup(h.Get("/news"))
	h.AssertNotContains("<nav class=\"pagination\">", body)
}

func TestIndexPagePaginationMarksTheFirstPageAsActive(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.PageSize(2) // nbPages = 10 / 2 = 5, page nil -> page ?: 1 takes its left side

	resp := h.Get("/news")
	h.AssertStatus(resp, 200)
	block := h.PaginationBlock(h.Markup(resp))

	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">1</a></li>", block)
	if got := h.Count("is-current", block); got != 1 {
		t.Errorf("expected 1 current link, got %d: %s", got, block)
	}
	for _, page := range []string{"?page=2", "?page=3", "?page=4", "?page=5"} {
		h.AssertContains(page, block)
	}
	// nbPages <= 5 -> every page is listed
	if got := strings.Count(block, "<li>"); got != 5 {
		t.Errorf("expected 5 list items, got %d: %s", got, block)
	}
}

func TestIndexPagePaginationHonoursThePageParameter(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.PageSize(2) // nbPages = 5, and page ?: 1 takes its right side

	resp := h.Get("/news?page=3")
	h.AssertStatus(resp, 200)
	body := h.Markup(resp)
	block := h.PaginationBlock(body)

	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">3</a></li>", block)
	for _, page := range []string{"?page=1", "?page=2", "?page=4", "?page=5"} {
		h.AssertContains(page, block)
	}
	if got := h.Count("is-current", block); got != 1 {
		t.Errorf("expected 1 current link, got %d: %s", got, block)
	}
}

func TestIndexPagePaginationSkipsPagesOutsideTheWindowOfTheCurrentOne(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.PageSize(1) // nbPages = 10 / 1 = 10 -> nbPages <= 5 false

	// page nil -> page ?: 1
	block := h.PaginationBlock(h.Markup(h.Get("/news")))

	h.AssertContains("?page=1", block)  // i == 1
	h.AssertContains("?page=3", block)  // Math.abs(i - _page) <= 2
	h.AssertContains("?page=5", block)  // i % 5 == 0
	h.AssertContains("?page=10", block) // i == nbPages
	for _, absent := range []string{"?page=4", "?page=6", "?page=7", "?page=8", "?page=9"} {
		h.AssertNotContains(absent, block)
	}
	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">1</a></li>", block)
}

func TestIndexPagePaginationKeepsTheNeighboursOfTheCurrentPage(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.PageSize(1) // nbPages = 10

	block := h.PaginationBlock(h.Markup(h.Get("/news?page=5")))

	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">5</a></li>", block)
	for _, page := range []string{"?page=1", "?page=3", "?page=4", "?page=6", "?page=7", "?page=10"} {
		h.AssertContains(page, block)
	}
	for _, absent := range []string{"?page=2", "?page=8", "?page=9"} {
		h.AssertNotContains(absent, block)
	}
}

func TestIndexPageRendersWithoutAnyScoreAtAll(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	resp := h.Get("/news")
	h.AssertStatus(resp, 200)
	body := h.Markup(resp)
	h.AssertContains("This month scores", body)
	h.AssertNotContains("<tr>", leaderboardTable(t, body))
	h.AssertContains("<title>Strategyboard - News</title>", body)
}

// ~~~~~~~~~~~~ logged in (connectedUser is the user, uuid set by Secure.onAuthenticated())

func TestIndexPageLoggedInHomeShowsInGameLoginUuidAndWelcome(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.Login("index@domain.com", "secret")

	resp := h.Get("/news")
	h.AssertStatus(resp, 200)
	body := h.Markup(resp)

	// index.html #{if connectedUser} true path -> ingameLogin with a truthy arg
	h.AssertContains("In game login", body)
	h.AssertContains(">In game login</p>", body)
	uuid := uuidOf(t, h, "index@domain.com")
	if uuid == "" {
		t.Fatalf("no in game uuid after login")
	}
	h.AssertContains("!login "+uuid, body)
	h.AssertNotContains(">Signup</a>", body)
	h.AssertNotContains(">Login</a>", body)
	// main.html dropdown: the Messages item is gone with the feature, so no unread tag anywhere
	h.AssertContains("<a class=\"navbar-link\">Index User</a>", body)
	h.AssertNotContains("tag is-primary", body)
	h.AssertContains(">My profile</a>", body)
	h.AssertContains(">Logout</a>", body)
	// Profile.Security.authenticate sets flash.success -> main.html notification is-success branch
	h.AssertSuccessAlert("Welcome back Index User !", body)
}

func TestIndexPageAdminHomeShowsAdministrationLink(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.Login("admin@domain.com", "secret")

	resp := h.Get("/news")
	h.AssertStatus(resp, 200)
	body := h.Markup(resp)

	// main.html secure.check('administrator') true branch (CRUD is mounted at /admin)
	h.AssertContains("href=\"/admin/\"", body)
	h.AssertContains(">Administration</a>", body)
	// no unread tag: the Messages dropdown item is gone
	h.AssertNotContains("tag is-primary", body)
	h.AssertContains("!login "+uuidOf(t, h, "admin@domain.com"), body)
	// flash.success branch, no flash.error anywhere on this page
	h.AssertSuccessAlert("Welcome back Admin !", body)
	h.AssertNotContains("notification is-danger", body)
}

// ~~~~~~~~~~~~ fixture helpers

// seedLeaderboardScore is IndexPageTest.seedScore(): one PlayedGameScore whose game ended the given number
// of days ago. The Game and Scenario rows continue the counters of the data files, which no assertion pins.
func seedLeaderboardScore(t *testing.T, h *apptest.Harness, email string, achivement, presenceRatio float64, days int) {
	t.Helper()
	game := insert(t, h.DB, &models.Game{Name: fmt.Sprintf("Game ended %d days ago", days)})
	scenario := insert(t, h.DB, &models.Scenario{Name: fmt.Sprintf("HighSpeed %d", days), GameID: game})
	played := insert(t, h.DB, &models.PlayedGame{ScenarioID: scenario, Begin: daysAgo(days + 10), End: daysAgo(days)})
	insert(t, h.DB, &models.PlayedGameScore{
		PlayedGameID: played, UserID: mustUser(t, h.Store, email).ID,
		Achivement: achivement, PresenceRatio: presenceRatio,
	})
}

// ~~~~~~~~~~~~ response helpers

// indexLeftColumn is IndexPageTest.leftColumn(): the narrow column of index.html. The news column that
// used to end it is gone, so the slice stops at the end of the row.
func indexLeftColumn(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, "<div class=\"column is-full-mobile is-one-third-tablet is-one-quarter-desktop\">")
	if start < 0 {
		t.Fatalf("leaderboard column not found\n%s", body)
	}
	end := strings.Index(body[start:], "</div>")
	if end < 0 {
		t.Fatalf("no closing div after the column\n%s", body)
	}
	return body[start : start+end]
}

// leaderboardTable is IndexPageTest.leaderboardTable(): the miniLeaderBoard table, tag to tag.
func leaderboardTable(t *testing.T, body string) string {
	t.Helper()
	heading := strings.Index(body, "This month scores")
	if heading < 0 {
		t.Fatalf("leaderboard panel not found\n%s", body)
	}
	start := strings.Index(body[heading:], "<table")
	if start < 0 {
		t.Fatalf("leaderboard table not found\n%s", body)
	}
	from := heading + start
	end := strings.Index(body[from:], "</table>")
	if end < 0 {
		t.Fatalf("no closing table\n%s", body)
	}
	return body[from : from+end]
}

// uuidOf is the in game token Profile.Security.onAuthenticated() wrote on the row when the account
// logged in.
func uuidOf(t *testing.T, h *apptest.Harness, email string) string {
	t.Helper()
	return mustUser(t, h.Store, email).UUID
}
