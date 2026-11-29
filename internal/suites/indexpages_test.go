// The home page suite: test/IndexPageTest.java, app/views/Application/index.html and the tags it calls
// (ingameLogin, miniLeaderBoard, showNews -> attachments -> pluralize, pagination), in both directions of
// every conditional.
//
// Two constructs stay asserted absent, exactly as the Java suite says:
//   - miniOpenTTDStatus: index.html no longer calls it. Play compiles tags inside HTML comments, so the
//     commented-out block of five calls used to put "Server is down :(" on every home page; templ has
//     nothing to render there.
//   - ingameLogin's login-link branch: the home page only calls the tag when a user is connected, so its
//     else path is unreachable. It is exercised on /openttd instead.
//
// #{pagination size:10} is the literal 10 of index.html, not the number of news topics, so nbPages is
// 10 / pageSize. At the configured forum.pageSize of 10 the block is dead code; the pagination cases
// lower the pageSize through apptest.PageSize, which is what Java's reflection on
// controllers.Application.pageSize did.
package suites_test

import (
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// ~~~~~~~~~~~~ anonymous (connectedUser is nil: Profile.Security.connected() maps the anonymous address
// and a missing session to nil)

func TestIndexPageAnonymousShowsTitleActiveNavAndLoginLinks(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	resp := h.Get("/")
	h.AssertStatus(resp, 200)
	h.AssertHeader(resp, "Content-Type", "text/html; charset=utf-8")
	body := h.Markup(resp)

	// #{extends 'main.html' /} and #{set title:'News' /}
	h.AssertContains("<title>Strategyboard - News</title>", body)
	h.AssertContains("<h1 class=\"title is-3\">News</h1>", body)
	// main.html nav: the News item is active for controller Application
	h.AssertContains("<a class=\"navbar-item is-active\" href=\"/\">News</a>", body)
	// main.html #{else} branch, and secure.check('administrator') denying an anonymous
	h.AssertContains(">Login</a>", body)
	h.AssertContains(">Signup</a>", body)
	h.AssertNotContains("href=\"/admin\"", body)
	// main.html flash branches, neither set on this request
	h.AssertNotContains("notification is-success", body)
	h.AssertNotContains("notification is-danger", body)
}

func TestIndexPageLeftColumnRendersOnlyTheLeaderboardPanel(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	body := h.Markup(h.Get("/"))
	left := indexLeftColumn(t, body)

	// index.html no longer carries the commented #{miniOpenTTDStatus} block, so neither the comment
	// markers nor the five "server is down" panels appear.
	h.AssertNotContains("<!--", left)
	h.AssertNotContains("-->", left)
	h.AssertNotContains("Server is down :(", left)
	h.AssertNotContains(">OpenTTD server</a>", left)
	// The narrow column holds the leaderboard, and the page still has its two columns
	h.AssertContains("This month scores", left)
	if got := h.Count("This month scores", left); got != 1 {
		t.Errorf("expected 1 leaderboard panel in the left column, got %d", got)
	}
	h.AssertContains("<div class=\"columns\">", body)
	h.AssertContains("<div class=\"column is-full-mobile is-two-thirds-tablet is-three-quarters-desktop\">", body)
}

func TestIndexPageAnonymousHasNoInGameLoginPanel(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	// index.html #{if connectedUser} false path: nothing is rendered there.
	body := h.Markup(h.Get("/"))
	h.AssertNotContains("In game login", body)
	h.AssertNotContains("!login", body)
}

func TestIndexPageNewsIsListedInDescendingPostOrder(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	// Forum.getVisibleTopics() orders by the latest post, so #{list items:news} renders newest first.
	body := h.Markup(h.Get("/"))
	plain := strings.Index(body, "Plain news")
	if plain < 0 {
		t.Fatalf("Plain news not found")
	}
	withAttachments := strings.Index(body, "News with attachments")
	second := strings.Index(body, "Second news")
	first := strings.Index(body, "First news")
	if withAttachments >= second {
		t.Errorf("news with attachments (%d) must come before Second news (%d)", withAttachments, second)
	}
	if second >= first {
		t.Errorf("Second news (%d) must come before First news (%d)", second, first)
	}
	if plain >= withAttachments {
		t.Errorf("Plain news (%d) must be the newest (%d)", plain, withAttachments)
	}
}

func TestIndexPageShowNewsFormatsTimestampAndTurnsNewlinesIntoBreaks(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	body := h.Markup(h.Get("/"))
	// showNews: _arg.postedAt.format('MM/dd, yyyy hh:mma'). The hour depends on the machine's time zone
	// (fixtures are stored as dates), so only the date part is asserted literally.
	for _, date := range []string{"01/08, 2024", "01/07, 2024", "01/06, 2024", "01/05, 2024"} {
		h.AssertContains(date, body)
	}
	// Java ran this regex on the raw bytes, where Play kept the spaces of "01/08, 2024 05:00AM". The Go
	// markup is whitespace-collapsed (BaseForumViewTest.markup semantics) and the assertion runs on it
	// un-compacted, so the two spaces are still there.
	h.AssertMatchesRaw(`\d{2}/\d{2}, 2024 \d{2}:\d{2}(AM|PM)`, body)
	// showNews: content.nl2br().raw()
	h.AssertContains("First line of the plain news<br/>Second line of the plain news", body)
}

func TestIndexPageAttachmentsRenderBothBranchesAndBothPluralForms(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	body := h.Markup(h.Get("/"))
	panel := newsPanel(t, body, "News with attachments")
	if got := h.Count("fa-solid fa-file", panel); got != 3 {
		t.Errorf("expected 3 file icons, got %d: %s", got, panel)
	}
	// attachments.html writes ": ${description}" and ", ${pluralize}" on the line after </a>, so Play
	// printed no space between the tag and the colon and none before the final ".". templ emits those
	// nodes separately, and the collapsed markup leaves one space on each side of every punctuation the
	// template wrote between expressions, so the needles allow it; the punctuation order, the
	// description and the two plural forms are pinned as Java pinned them.
	// description + downloads both truthy -> plural form
	h.AssertMatchesRaw(`<a href="[^"]*">report\.txt</a>\s*:\s*Attachment report\s*,\s*2 downloads\s*\.<br>`, panel)
	// description absent and downloads 0 -> both inner ifs take their false path: nothing sits between
	// the link and the period.
	h.AssertMatchesRaw(`<a href="[^"]*">chart\.png</a>\s*\.<br>`, panel)
	// downloads truthy, description absent -> singular form
	h.AssertMatchesRaw(`<a href="[^"]*">single\.txt</a>\s*,\s*1 download\s*\.<br>`, panel)
	h.AssertNotContains("0 downloads", panel)

	// a news post with no attachment takes attachments' empty branch
	h.AssertNotContains("fa-solid fa-file", newsPanel(t, body, "Plain news"))
}

func TestIndexPageEmptyLeaderboardRendersThePanelWithoutRows(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	body := h.Markup(h.Get("/"))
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

	resp := h.Get("/")
	h.AssertMatchesRaw(`Index User</a></td>\s*<td align="right">7</td>`, leaderboardTable(t, string(h.RawBody(resp))))
	h.AssertNotContains("News Author", h.Markup(resp))
}

func TestIndexPagePaginationIsAbsentWhenThereIsASinglePage(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()

	// forum.pageSize is 10 and index.html passes size:10 -> nbPages == 1 -> #{if nbPages > 1} false
	body := h.Markup(h.Get("/"))
	h.AssertNotContains("<nav class=\"pagination\">", body)
}

func TestIndexPagePaginationMarksTheFirstPageAsActive(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.PageSize(2) // nbPages = 10 / 2 = 5, page nil -> page ?: 1 takes its left side

	resp := h.Get("/")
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

	resp := h.Get("/?page=3")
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
	// page 3 is past the four topics -> #{list items:news} iterates zero times
	h.AssertNotContains("First news", body)
	h.AssertNotContains("Second news", body)
}

func TestIndexPagePaginationSkipsPagesOutsideTheWindowOfTheCurrentOne(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.PageSize(1) // nbPages = 10 / 1 = 10 -> nbPages <= 5 false

	// page nil -> page ?: 1
	block := h.PaginationBlock(h.Markup(h.Get("/")))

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

	block := h.PaginationBlock(h.Markup(h.Get("/?page=5")))

	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">5</a></li>", block)
	for _, page := range []string{"?page=1", "?page=3", "?page=4", "?page=6", "?page=7", "?page=10"} {
		h.AssertContains(page, block)
	}
	for _, absent := range []string{"?page=2", "?page=8", "?page=9"} {
		h.AssertNotContains(absent, block)
	}
}

func TestIndexPageHomePageRendersWithoutAnyNews(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	deleteHomeNews(t, h)

	resp := h.Get("/")
	h.AssertStatus(resp, 200)
	body := h.Markup(resp)
	h.AssertNotContains("message-body", body)
	h.AssertNotContains("First news", body)
	h.AssertNotContains("Plain news", body)
	h.AssertContains("This month scores", body)
	h.AssertContains("<title>Strategyboard - News</title>", body)
}

// Application.index() reads getVisibleTopics(), so a hidden news topic never reaches the home page. The
// page is public, so the flag is not resolved per role: an administrator, who reads a hidden topic through
// forum.Forums.show(), does not get it here either.
func TestIndexPageAHiddenNewsTopicIsAbsentForEveryRole(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	seedHiddenNews(t, h)

	// Its post is the newest of the Home Page forum, so an unfiltered getTopics() would print it first.
	h.AssertContains("Plain news", h.Markup(h.Get("/")))
	h.AssertNotContains("Hidden news", h.Markup(h.Get("/")))

	h.ClearCookies()
	h.Login("modo@domain.com", "secret")
	h.AssertNotContains("Hidden news", h.Markup(h.Get("/")))

	h.ClearCookies()
	h.Login("admin@domain.com", "secret")
	h.AssertNotContains("Hidden news", h.Markup(h.Get("/")))

	// It stays readable at Permission.moderate, on its forum page.
	hidden := h.Get("/forums/5/topics/8")
	h.AssertStatus(hidden, 200)
	h.AssertContains("Hidden news", h.Markup(hidden))
}

// ~~~~~~~~~~~~ logged in (connectedUser is the user, uuid set by Secure.onAuthenticated())

func TestIndexPageLoggedInHomeShowsInGameLoginUuidMessagesBadgeAndWelcome(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.Login("index@domain.com", "secret")

	resp := h.Get("/")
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
	// main.html dropdown, newMessagesCount > 0 branch, flash.success branch
	h.AssertContains("<a class=\"navbar-link\">Index User</a>", body)
	h.AssertContains("Messages<span class=\"tag is-primary\">1</span>", body)
	h.AssertContains(">My profile</a>", body)
	h.AssertContains(">Logout</a>", body)
	h.AssertSuccessAlert("Welcome back Index User !", body)
}

func TestIndexPageAdminHomeShowsAdministrationLinkWithoutUnreadTag(t *testing.T) {
	h := apptest.New(t)
	h.LoadIndex()
	h.Login("admin@domain.com", "secret")

	resp := h.Get("/")
	h.AssertStatus(resp, 200)
	body := h.Markup(resp)

	// main.html secure.check('administrator') true branch (CRUD is mounted at /admin)
	h.AssertContains("href=\"/admin/\"", body)
	h.AssertContains(">Administration</a>", body)
	// newMessagesCount == 0 -> false branch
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

// seedHiddenNews is IndexPageTest.seedHiddenNews(): one hidden topic in the Home Page forum. After
// data.yml (topics 1..5) and index-data.yml (topics 6, 7) it takes topic id 8, so forum.Forums.show(5)
// can be addressed as /forums/5/topics/8.
func seedHiddenNews(t *testing.T, h *apptest.Harness) {
	t.Helper()
	topic := insert(t, h.DB, &models.Topic{ForumID: h.Seed.Forum(t, "homePage"), Hidden: models.Bit(true)})
	insert(t, h.DB, &models.Post{
		Subject:    sql.NullString{String: "Hidden news", Valid: true},
		Content:    "Body of the hidden news post.",
		PostedAt:   daysAgo(0),
		PostedByID: h.Seed.User(t, "newsAuthor"),
		TopicID:    topic,
	})
}

// deleteHomeNews empties the Home Page forum, attachments first so no post row is left dangling.
// queries.DeleteTopic does not remove the attachments of its posts, so the three tables are walked in the
// order Java's deleteNews() used.
func deleteHomeNews(t *testing.T, h *apptest.Harness) {
	t.Helper()
	home := h.Seed.Forum(t, "homePage")
	for _, statement := range []string{
		"DELETE FROM Attachment WHERE post_id IN (SELECT id FROM Post WHERE topic_id IN (SELECT id FROM Topic WHERE forum_id = ?))",
		"DELETE FROM Post WHERE topic_id IN (SELECT id FROM Topic WHERE forum_id = ?)",
		"DELETE FROM Topic WHERE forum_id = ?",
	} {
		if err := h.DB.Exec(statement, home).Error; err != nil {
			t.Fatalf("delete news of forum %d: %v", home, err)
		}
	}
}

// ~~~~~~~~~~~~ response helpers

// indexLeftColumn is IndexPageTest.leftColumn(): the narrow column of index.html, up to the news column.
func indexLeftColumn(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, "<div class=\"column is-full-mobile is-one-third-tablet is-one-quarter-desktop\">")
	if start < 0 {
		t.Fatalf("left column not found\n%s", body)
	}
	end := strings.Index(body[start:], "<div class=\"column is-full-mobile is-two-thirds-tablet is-three-quarters-desktop\">")
	if end < 0 {
		t.Fatalf("news column not found\n%s", body)
	}
	return body[start : start+end]
}

// newsPanel is IndexPageTest.newsPanel(): the showNews body that follows a news subject. The slice stops at
// the first </div>, which is the box of the attachments when there are any, and the message-body otherwise.
func newsPanel(t *testing.T, body, subject string) string {
	t.Helper()
	start := strings.Index(body, subject)
	if start < 0 {
		t.Fatalf("news panel for %q not found\n%s", subject, body)
	}
	messageBody := strings.Index(body[start:], "message-body")
	if messageBody < 0 {
		t.Fatalf("message-body not found for %q\n%s", subject, body)
	}
	from := start + messageBody
	end := strings.Index(body[from:], "</div>")
	if end < 0 {
		t.Fatalf("no closing div after the message-body of %q\n%s", subject, body)
	}
	return body[from : from+end]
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
