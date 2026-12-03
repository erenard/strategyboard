// The OpenTTD page suite: test/OpenttdPageTest.java, app/views/openttd/Openttd/index.html and the tags
// it renders (ingameLogin, miniLeaderBoard, secure.check, showOpenTTDStatus, showRecentGames,
// showBestGames), in both directions of each conditional.
//
// How the Java suite reaches each branch, and what the Go counterpart is:
//   - The status branch. Java builds a GameInfo in the service OpenttdAdminHandler's constructor wired,
//     through ExternalServices.getInstance().getExternalGameService().exposeGame(scenarioId, info), and
//     leaves the scenarios it wants "down" unexposed. The Go app reads the same slot from the in-process
//     robot (controllers.serverStatus -> Supervisor.Service().GetGame), so a case publishes through
//     apptest.Harness.Supervisor.Service().ExposeGame, and a scenario nobody published is down.
//     The harness builds a fresh supervisor per test, so Java's @After that cleared the shared singleton
//     is not needed here.
//   - The caches. Openttd.index() caches the leaderboard and the game lists for 5s, so Java cleared
//     Cache before every request. openttdPage does the same with apptest.Harness.ClearCache.
//   - secure.check 'moderator'. Java renders the tag; Go gates the moderation box on
//     web.Ctx.HasProfile("moderator"), the same Profile.Security.check() the annotation runs. With the
//     Permission rows gone, only a group carrying admin = true passes it: the dump's Moderators group had
//     no Permission row at all, so its accounts were already refused.
//   - Relative dates. Java compares against JavaExtensions.since(end); Go compares against
//     i18n.Since(end, App.Now()), which is what views.since calls.
//   - Markup slicing. Java cut regions out of un-collapsed content with the Bulma column classes as
//     anchors; Go does the same on apptest.Harness.Markup, which collapses runs of whitespace. Java's
//     assertMatches needles that carry a literal space or \s* therefore become AssertMatchesRaw, and the
//     ones that carry none become AssertContains: templ writes no whitespace between elements, so a tag
//     boundary that Java printed as a newline is absent here.
//
// Deviations pinned here, none of them emulated:
//   - D-2: start and stop are POST forms now, so the moderation box carries
//     <form action="/openttd/start/3" method="POST"> <button class="button">Start</button> </form>
//     where Java printed <a class="button" href="/openttd/start/3">Start</a>. The legacy GET answers
//     405 with Allow: POST, and the method mismatch lands before the access check, so an anonymous or
//     user GET of those urls reports 405 instead of Play's 302 to /login and 403. The POST keeps Play's
//     statuses: 302 to /login for nobody logged in, 403 for anybody outside the Admin group.
//   - start() is still not exercised as a moderator, for Java's reason: OpenttdAdminHandler.startup()
//     opened real admin sockets, and Supervisor.Startup() opens the same ports (base + 100 per
//     scenario). The page's links are what index.html needs, and stop() is safe because nothing is
//     connected in a harness.
//   - Suite-side difference: Java's seedScores() put every score on the HIGH_SPEED scenario, while
//     suites.seedLeaderboardScore() gives each game its own Scenario row. No assertion in the
//     leaderboard case reads a scenario, so the rows Java's fixture kept are not reproduced.
package suites_test

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	netadmin "com.openttd/network/admin"

	"strategyboard/src/i18n"
	"strategyboard/src/models"
	"strategyboard/test/go/apptest"
)

// The five scenarios of test/openttd-data.yml, which dbtest.LoadOpenttd inserts as ids 1..5. Java read
// them from RobotConfiguration: HIGH_SPEED 1, TOYLAND 2, ARTIC 3, DESERTIC 4, STEAM 5.
const (
	openttdHighSpeed      int64 = 1
	openttdToyland        int64 = 2
	openttdArtic          int64 = 3
	openttdDesertic       int64 = 4
	openttdSteam          int64 = 5
	openttdModeratorLabel       = "Moderation options"
)

// ~~~~~~~~~~~~ anonymous: connectedUser null, moderation hidden, every server down

func TestOpenttdAnonymousPageHasTitleActiveNavLoginLinkAndFiveDownPanels(t *testing.T) {
	h := apptest.New(t)

	resp := openttdGet(t, h)
	h.AssertStatus(resp, http.StatusOK)
	h.AssertHeader(resp, "Content-Type", contentType)

	body := h.Markup(resp)
	// #{extends 'main.html' /} and #{set title: 'OpenTTD server' /}
	h.AssertContains("<title>Strategyboard - OpenTTD server</title>", body)
	h.AssertContains("<h1 class=\"title is-3\">OpenTTD server</h1>", body)
	// main.html nav: OpenTTD active, News not
	h.AssertContains("<a class=\"navbar-item is-active\" href=\"/openttd\">OpenTTD</a>", body)
	h.AssertNotContains("<a class=\"navbar-item is-active\" href=\"/news\">News</a>", body)
	h.AssertContains(">Scores</a>", body)
	// main.html #{else} branch, and #{secure.check 'administrator'} denying an anonymous visitor
	h.AssertContains(">Login</a>", body)
	h.AssertContains(">Signup</a>", body)
	h.AssertNotContains("href=\"/admin\"", body)
	// main.html flash branches, neither set on this request
	h.AssertNotContains("notification is-success", body)
	h.AssertNotContains("notification is-danger", body)

	// five showOpenTTDStatus calls with a nil status -> the #{else} cell
	assertCount(t, h.Count("Server is down :(", body), 5)
	for _, heading := range []string{
		"OpenTTD artic server status", "OpenTTD desertic server status", "OpenTTD high speed server status",
		"OpenTTD steam server status", "OpenTTD toyland server status",
	} {
		h.AssertContains(heading, body)
	}
}

// The landing page: / is bound to the same action as /openttd, so it renders the OpenTTD markup,
// highlights the OpenTTD nav item, and leaves the News item pointing at /news inactive. Anonymous, so
// moderation stays hidden and ingameLogin takes its login-link branch.
func TestLandingPageIsTheOpenTTDPage(t *testing.T) {
	h := apptest.New(t)
	// Date.since() reads App.Now(), so the two requests below must share one instant.
	h.SetClock(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))

	h.ClearCache()
	resp := h.Get("/")
	h.AssertStatus(resp, http.StatusOK)
	h.AssertHeader(resp, "Content-Type", contentType)

	body := h.Markup(resp)
	h.AssertContains("<title>Strategyboard - OpenTTD server</title>", body)
	h.AssertContains("<h1 class=\"title is-3\">OpenTTD server</h1>", body)
	h.AssertContains("<a class=\"navbar-item is-active\" href=\"/openttd\">OpenTTD</a>", body)
	h.AssertNotContains("<a class=\"navbar-item is-active\" href=\"/news\">News</a>", body)
	h.AssertNotContains(openttdModeratorLabel, body)
	assertCount(t, h.Count("Server is down :(", body), 5)

	// One action behind both urls: the two pages are byte-identical.
	h.ClearCache()
	if got, want := body, h.Markup(h.Get("/openttd")); got != want {
		t.Errorf("GET / and GET /openttd must render the same markup\n/ was:\n%s\n/openttd was:\n%s", got, want)
	}
}

func TestOpenttdAnonymousHasEmptyLeaderboardRecentGamesAndBestGames(t *testing.T) {
	h := apptest.New(t)

	body := openttdPage(t, h)
	left := openttdLeftColumn(t, body)

	// ingameLogin #{else}: a login link inside the panel
	h.AssertContains("In game login", left)
	h.AssertContains("<a href=\"/login\">Login</a>", left)
	h.AssertNotContains("!login", left)

	// miniLeaderBoard over an empty list: the panel and its heading, no rows
	h.AssertContains("This month scores", left)
	h.AssertContains("<a href=\"/scores\">This month scores</a>", left)
	h.AssertNotContains("<tr>", leaderboardTable(t, left))
	h.AssertNotContains("/users/", leaderboardTable(t, left))

	// secure.check 'moderator' false path: nothing is rendered where the panel would be
	h.AssertNotContains(openttdModeratorLabel, left)
	h.AssertNotContains("/openttd/start/", left)
	h.AssertNotContains("/openttd/stop/", left)

	// showRecentGames and showBestGames over empty lists: headers only
	recent := recentGamesTable(t, body)
	h.AssertContains("<th>Since</th>", recent)
	h.AssertContains("<th>Scenario</th>", recent)
	h.AssertContains("<th>Won by</th>", recent)
	h.AssertNotContains("<tr>", tbodyOf(t, recent))
	for _, alt := range []string{"artic scenario", "desertic scenario", "high speed scenario", "steam scenario", "toyland scenario"} {
		panel := bestGamesTable(t, body, alt)
		h.AssertContains("<th>Player</th>", panel)
		h.AssertContains("<th>Score</th>", panel)
		h.AssertContains("<th>Since</th>", panel)
		h.AssertNotContains("<tr>", tbodyOf(t, panel))
		h.AssertNotContains("Anonymous", panel)
	}
}

func TestOpenttdAnonymousIsSentToTheLoginPageInsteadOfStartingOrStoppingAServer(t *testing.T) {
	h := apptest.New(t)

	// start() and stop() are not @Check(VIEWER), so Profile.checkAccess() does not put the anonymous
	// address in the session and Secure.checkAccess() redirects to its login page instead of reaching
	// the action. Java reached that action with a GET; D-2 makes the route POST only, so the legacy GET
	// is refused by the route table (405, Allow: POST) before the access check runs.
	start := h.Post("/openttd/start/3")
	h.AssertStatus(start, http.StatusFound)
	h.AssertLocation(start, "/login")

	loginPage := h.Markup(h.Get("/login"))
	h.AssertContains("<form action=\"/login\"", loginPage)
	h.AssertContains("name=\"username\"", loginPage)
	h.AssertNotContains("OpenTTD server", loginPage)
	h.AssertNotContains(openttdModeratorLabel, loginPage)

	stop := h.Post("/openttd/stop/3")
	h.AssertStatus(stop, http.StatusFound)
	h.AssertLocation(stop, "/login")

	for _, path := range []string{"/openttd/start/3", "/openttd/stop/3"} {
		legacy := h.Get(path)
		h.AssertStatus(legacy, http.StatusMethodNotAllowed)
		h.AssertHeader(legacy, "Allow", "POST")
	}
}

// ~~~~~~~~~~~~ logged in with the users group: connectedUser truthy, moderation hidden

func TestOpenttdUserSeesInGameLoginUuidWelcomeAndNoModerationPanel(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	resp := openttdGet(t, h)
	h.AssertStatus(resp, http.StatusOK)
	body := h.Markup(resp)
	left := openttdLeftColumn(t, body)

	// ingameLogin #{if _arg} true path
	h.AssertContains("In game login", left)
	h.AssertContains(">In game login</p>", left)
	uuid := uuidOf(t, h, "bob@domain.com")
	if uuid == "" {
		t.Fatalf("no in game uuid after login")
	}
	h.AssertContains("!login "+uuid, left)
	h.AssertNotContains("<a href=\"/login\">Login</a>", left)

	// main.html #{if connectedUser} true path, newMessagesCount == 0 false path
	h.AssertContains("<a class=\"navbar-link\">Bob</a>", body)
	h.AssertNotContains("tag is-primary", body)
	h.AssertContains(">My profile</a>", body)
	h.AssertContains(">Logout</a>", body)
	h.AssertNotContains(">Signup</a>", body)
	// Profile.Security.authenticate sets flash.success -> main.html notification is-success branch
	h.AssertSuccessAlert("Welcome back Bob !", body)

	// secure.check 'moderator' false path: Bob's General group carries no admin flag, and the Permission
	// rows that used to grade it are gone with the forum feature.
	h.AssertNotContains(openttdModeratorLabel, left)
	h.AssertNotContains("/openttd/start/", left)
}

func TestOpenttdUserCannotStartOrStopServers(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	// Play answered 403 to the GET of these urls; D-2 keeps the refusal for the POST and answers 405 to
	// the legacy GET, because the route table refuses the method before the profile check runs.
	for _, path := range []string{"/openttd/start/2", "/openttd/stop/2"} {
		h.AssertStatus(h.Post(path), http.StatusForbidden)
		legacy := h.Get(path)
		h.AssertStatus(legacy, http.StatusMethodNotAllowed)
		h.AssertHeader(legacy, "Allow", "POST")
	}
}

func TestOpenttdLeaderboardShowsOnlyScoresOfTheLastMonth(t *testing.T) {
	h := apptest.New(t)

	// Integer ratios keep cast(sum(achivement / presenceRatio) as int) exact.
	seedLeaderboardScore(t, h, "bob@domain.com", 120, 10, 5)
	seedLeaderboardScore(t, h, "bob@domain.com", 30, 5, 5)      // 12 + 6
	seedLeaderboardScore(t, h, "modo@domain.com", 100, 20, 5)   // 5
	seedLeaderboardScore(t, h, "admin@domain.com", 500, 10, 40) // older than a month

	table := leaderboardTable(t, openttdPage(t, h))
	h.AssertMatchesRaw(`Bob</a></td>\s*<td align="right">18</td>`, table)
	h.AssertMatchesRaw(`Moderator</a></td>\s*<td align="right">5</td>`, table)
	h.AssertNotContains("Admin</a>", table)
	// ordering: 18 before 5
	if strings.Index(table, "Bob") >= strings.Index(table, "Moderator") {
		t.Errorf("the leaderboard must order by points: %s", table)
	}
}

// ~~~~~~~~~~~~ games lists

func TestOpenttdRecentGamesAreListedNewestFirstWithAndWithoutWinner(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	seedPlayedGame(t, h, openttdArtic, 4, 2, playedScore{email: "bob@domain.com", achivement: 120, presenceRatio: 10})
	seedPlayedGame(t, h, openttdDesertic, 3, 1) // no score at all -> no winner
	seedPlayedGame(t, h, openttdHighSpeed, 20, 12, playedScore{email: "modo@domain.com", achivement: 100, presenceRatio: 20})

	tbody := tbodyOf(t, recentGamesTable(t, openttdPage(t, h)))

	// PlayedGame.getLastPlayedGames() orders by end desc: desertic (1 day) first
	desertic := strings.Index(tbody, "Desertic Scenario")
	artic := strings.Index(tbody, "Artic Scenario")
	highSpeed := strings.Index(tbody, "HighSpeed Scenario")
	if desertic < 0 {
		t.Fatalf("desertic game not found: %s", tbody)
	}
	if desertic >= artic {
		t.Errorf("the artic game must come after the newer desertic one: %s", tbody)
	}
	if artic >= highSpeed {
		t.Errorf("the artic game must come before the older high speed one: %s", tbody)
	}

	// scenario column: train image + name
	h.AssertContains("<img src=\"/images/openttd/desertic_train.gif\" alt=\"scenarioTrain\"", tbody)
	h.AssertContains("class=\"train_icon\"", tbody)

	// #{if playedGame.winner} true path
	h.AssertMatchesRaw(`<a href="/users/\d+">Bob</a> with 12 points`, tbody)
	// #{else} path: the desertic game has no score row at all
	h.AssertMatchesRaw(`Anonymous\s*</td>`, tbody)

	// #{list} renders playedGame.end.since() for every row
	for _, days := range []int{1, 2, 12} {
		h.AssertContains(openttdSince(t, h, days), tbody)
	}
	assertCount(t, h.Count("<tr>", tbody), 3)
}

func TestOpenttdBestGamesShowWinnerPlayerLinkScoreAndEmptyRows(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	seedPlayedGame(t, h, openttdArtic, 8, 2, playedScore{email: "bob@domain.com", achivement: 120, presenceRatio: 10})
	// A second Artic game, ended later, for another user: getBestPlayedGamesForScenarioId groups by user
	// and orders by max(achivement), so Admin (250) comes before Bob (120).
	seedPlayedGame(t, h, openttdArtic, 5, 3, playedScore{email: "admin@domain.com", achivement: 250, presenceRatio: 10})
	seedPlayedGame(t, h, openttdDesertic, 6, 2, playedScore{email: "bob@domain.com", achivement: 0, presenceRatio: 10})
	seedPlayedGame(t, h, openttdSteam, 4, 1) // no score -> the best games list stays empty for Steam

	body := openttdPage(t, h)

	artic := tbodyOf(t, bestGamesTable(t, body, "artic scenario"))
	// #{if playedGame[0].winner}: player link and (int) max(achivement)
	h.AssertMatchesRaw(`<td>\s*<a href="/users/\d+">Admin</a>\s*</td>\s*<td>\s*250</td>`, artic)
	h.AssertMatchesRaw(`<td>\s*<a href="/users/\d+">Bob</a>\s*</td>\s*<td>\s*120</td>`, artic)
	// ordering by max achivement desc
	if strings.Index(artic, "Admin") >= strings.Index(artic, "Bob") {
		t.Errorf("the best games must order by score: %s", artic)
	}
	h.AssertContains(openttdSince(t, h, 3), artic)
	assertCount(t, h.Count("<tr>", artic), 2)

	// showBestGames' #{else} cannot be reached from this controller: every row of
	// getBestPlayedGamesForScenarioId comes from a PlayedGameScore, so getWinner() always finds a winner
	// for the game it returns. Assert the branch stays unused, and cover the zero score path: an
	// achivement of 0 renders "0" in the score cell.
	desertic := tbodyOf(t, bestGamesTable(t, body, "desertic scenario"))
	h.AssertMatchesRaw(`<td>\s*<a href="/users/\d+">Bob</a>\s*</td>\s*<td>\s*0</td>`, desertic)
	h.AssertNotContains("Anonymous", desertic)

	// Steam and Toyland have no score row -> empty tbody, headers still rendered
	assertCount(t, h.Count("<tr>", tbodyOf(t, bestGamesTable(t, body, "steam scenario"))), 0)
	assertCount(t, h.Count("<tr>", tbodyOf(t, bestGamesTable(t, body, "toyland scenario"))), 0)
	h.AssertNotContains("Anonymous", tbodyOf(t, bestGamesTable(t, body, "steam scenario")))
}

func TestOpenttdRecentGameWithoutAnyScoreIsReportedAsAnonymous(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	seedPlayedGame(t, h, openttdToyland, 3, 1)
	tbody := tbodyOf(t, recentGamesTable(t, openttdPage(t, h)))
	h.AssertMatchesRaw(`Anonymous\s*</td>`, tbody)
	h.AssertContains("<img src=\"/images/openttd/toyland_train.gif\" alt=\"scenarioTrain\"", tbody)
	h.AssertContains("Toyland Scenario", tbody)
}

// ~~~~~~~~~~~~ the Admin group: secure.check 'moderator' true path

func TestOpenttdAdministratorSeesAllFiveStartStopLinkGroups(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	left := openttdLeftColumn(t, openttdPage(t, h))

	h.AssertContains(openttdModeratorLabel, left)
	h.AssertContains("<div class=\"message is-danger\">", left)
	h.AssertContains("<p>Moderation options</p>", left)
	h.AssertContains("<div class=\"message-body\">", left)
	for _, label := range []string{"Artic Server", "Desertic Server", "High Speed Server", "Steam Server", "Toyland Server"} {
		h.AssertContains("<p>"+label+"</p>", left)
	}

	// index.html maps Artic->3, Desertic->4, High Speed->1, Steam->5, Toyland->2. D-2: the pair is two
	// POST forms where Play printed two links.
	for _, id := range []int64{openttdArtic, openttdDesertic, openttdHighSpeed, openttdSteam, openttdToyland} {
		idText := strconv.FormatInt(id, 10)
		h.AssertContains("<form action=\"/openttd/start/"+idText+"\" method=\"POST\" accept-charset=\"utf-8\">", left)
		h.AssertContains("<button class=\"button\" type=\"submit\">Start</button>", left)
		h.AssertContains("<form action=\"/openttd/stop/"+idText+"\" method=\"POST\" accept-charset=\"utf-8\">", left)
		h.AssertContains("<button class=\"button\" type=\"submit\">Stop</button>", left)
	}
	assertCount(t, h.Count("/openttd/start/", left), 5)
	assertCount(t, h.Count("/openttd/stop/", left), 5)
	assertCount(t, h.Count("<div class=\"buttons\">", left), 5)

	// the administrator is logged in, so ingameLogin takes its #{if} path
	h.AssertContains("!login "+uuidOf(t, h, "admin@domain.com"), left)
}

// The account named "Moderator" is in the Moderators group, which holds no admin flag. Under Play it
// reached the moderation box through Permission.moderate on the main category; that row is forum data and
// is gone from the check, so the box is absent and the two actions answer 403 - which is what the dump
// already answered, since group 2 carries no Permission row there.
func TestOpenttdModeratorOutsideTheAdminGroupSeesNoModerationPanel(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	left := openttdLeftColumn(t, openttdPage(t, h))
	h.AssertNotContains(openttdModeratorLabel, left)
	h.AssertNotContains("<p>Moderation options</p>", left)
	assertCount(t, h.Count("/openttd/start/", left), 0)
	assertCount(t, h.Count("/openttd/stop/", left), 0)

	for _, path := range []string{"/openttd/start/2", "/openttd/stop/2"} {
		h.AssertStatus(h.Post(path), http.StatusForbidden)
		legacy := h.Get(path)
		h.AssertStatus(legacy, http.StatusMethodNotAllowed)
		h.AssertHeader(legacy, "Allow", "POST")
	}
}

func TestOpenttdPageStructureMatchesTheMarkupOfTheTemplate(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	body := openttdPage(t, h)

	// the sidebar and the main column, plus the one row of status cells nested inside the wide one
	assertCount(t, h.Count("<div class=\"columns\">", body), 1)
	assertCount(t, h.Count("<div class=\"columns is-multiline\">", body), 1)
	assertCount(t, h.Count("<div class=\"column is-full-mobile is-one-third-tablet is-2-desktop\">", body), 1)
	assertCount(t, h.Count("<div class=\"column is-full-mobile is-two-thirds-tablet is-10-desktop\">", body), 1)
	h.AssertContains("<!--/span-->", body)
	// one wrapper per server status cell, which wrap two-up inside that row; the games panels carry no
	// wrapper at all, they stack full width below it
	assertCount(t, h.Count("<div class=\"column is-full-mobile is-half-tablet is-half-desktop\">", body), 5)
	assertCount(t, h.Count("<div class=\"column is-full-tablet is-half-desktop\">", body), 0)
	assertCount(t, h.Count("<p>OpenTTD ", body), 5)
	assertCount(t, h.Count("<p>Recent games ...</p>", body), 1)
	assertCount(t, h.Count("<p>Best games on ", body), 5)

	// the static scenario icons of the five best games headings
	for _, icon := range []struct{ file, alt string }{
		{"artic", "artic scenario"}, {"desertic", "desertic scenario"},
		{"high_speed", "high speed scenario"}, {"steam", "steam scenario"}, {"toyland", "toyland scenario"},
	} {
		h.AssertContains("<img src=\"/images/openttd/"+icon.file+"_train.gif\" alt=\""+icon.alt+
			"\" class=\"train_icon\">", body)
	}
}

func TestOpenttdAdministratorStopOfAnUnrunningServerRedirectsToThePageItRenders(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	// Openttd.stop() ends with index(), which Play turns into a framework redirect to the nested action's
	// url. IsRunning(3) is false, so nothing is shut down and the followed request renders index.html.
	response := h.Post("/openttd/stop/3")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, "/openttd")

	body := openttdPage(t, h)
	h.AssertContains("<title>Strategyboard - OpenTTD server</title>", body)
	h.AssertContains(openttdModeratorLabel, openttdLeftColumn(t, body))
	h.AssertContains("OpenTTD artic server status", body)

	legacy := h.Get("/openttd/stop/3")
	h.AssertStatus(legacy, http.StatusMethodNotAllowed)
	h.AssertHeader(legacy, "Allow", "POST")
}

func TestOpenttdModeratorSeesFourUpServersAndOneDownPanel(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	h.Login("modo@domain.com", "secret")

	exposeUp(t, h, openttdArtic, "Artic server", "r7000", 512, 1024, 7, 4, 1000, 3650)
	exposeUp(t, h, openttdDesertic, "Desertic server", "r7001", 1024, 512, 3, 2, 1000, 3651)
	exposeUp(t, h, openttdHighSpeed, "High Speed server", "r7002", 800, 600, 9, 8, 1001, 3652)
	exposeUp(t, h, openttdSteam, "Steam server", "r7003", 256, 256, 1, 6, 1002, 3653)
	// Toyland is left unpublished -> GetGame answers nil
	body := openttdPage(t, h)
	assertCount(t, h.Count("Server is down :(", body), 1)

	artic := statusPanel(t, body, "OpenTTD artic server status")
	h.AssertContains("<tr><td align=\"center\">Artic server</td></tr>", artic)
	h.AssertContains("<img src=\"/images/openttd/artic_on.gif\" alt=\"mapIcon\">", artic)
	h.AssertContains("512x1024", artic)
	h.AssertContains("Started: "+gameDayText(1000)+", current: "+gameDayText(3650), artic)
	h.AssertContains("7&nbsp;Companies, 4&nbsp;Clients", artic)
	h.AssertContains("Reach the best company performance in 10 years to win the game.", artic)
	h.AssertContains("<a href=\"http://www.openttd.org/en/download-stable\">OpenTTD r7000</a>", artic)

	toyland := statusPanel(t, body, "OpenTTD toyland server status")
	h.AssertContains("<tr><td>Server is down :(</td></tr>", toyland)
	h.AssertNotContains("download-stable", toyland)
	h.AssertNotContains("Companies", toyland)

	// the other three take the #{if} path with their own values
	h.AssertContains("Desertic server", statusPanel(t, body, "OpenTTD desertic server status"))
	h.AssertContains("1024x512", statusPanel(t, body, "OpenTTD desertic server status"))
	h.AssertContains("3&nbsp;Companies, 2&nbsp;Clients", statusPanel(t, body, "OpenTTD desertic server status"))
	h.AssertContains("High Speed server", statusPanel(t, body, "OpenTTD high speed server status"))
	h.AssertContains("/images/openttd/highSpeed_on.gif", statusPanel(t, body, "OpenTTD high speed server status"))
	h.AssertContains("9&nbsp;Companies, 8&nbsp;Clients", statusPanel(t, body, "OpenTTD high speed server status"))
	h.AssertContains("Steam server", statusPanel(t, body, "OpenTTD steam server status"))
	h.AssertContains("OpenTTD r7003", statusPanel(t, body, "OpenTTD steam server status"))

	// Scenario.getImage() per id: Toyland is down, so its image never appears
	h.AssertNotContains("toyland_on.gif", body)
	assertCount(t, h.Count("Reach the best company performance", body), 4)
}

// ~~~~~~~~~~~~ administrator: Secure.Security.check() short-circuits on group.admin

func TestOpenttdAdminSeesModerationWithoutUnreadTag(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	resp := openttdGet(t, h)
	h.AssertStatus(resp, http.StatusOK)
	body := h.Markup(resp)
	left := openttdLeftColumn(t, body)

	h.AssertContains(openttdModeratorLabel, left)
	assertCount(t, h.Count("/openttd/start/", left), 5)
	h.AssertContains("!login "+uuidOf(t, h, "admin@domain.com"), left)

	// main.html #{secure.check 'administrator'} true branch
	h.AssertContains("href=\"/admin/\"", body)
	h.AssertContains(">Administration</a>", body)
	h.AssertNotContains("tag is-primary", body)
	// Profile.Security.authenticate sets flash.success, so main.html renders the success notification.
	h.AssertSuccessAlert("Welcome back Admin !", body)
	h.AssertNotContains("notification is-danger", body)
}

// ~~~~~~~~~~~~ request helpers

// openttdGet is OpenttdPageTest.renderPage(): GET /openttd with the controller's 5s caches cleared, so
// the seeded rows are always read rather than a list an earlier case cached.
func openttdGet(t *testing.T, h *apptest.Harness) *apptest.Response {
	t.Helper()
	h.ClearCache()
	return h.Get("/openttd")
}

func openttdPage(t *testing.T, h *apptest.Harness) string {
	t.Helper()
	return h.Markup(openttdGet(t, h))
}

// exposeUp is OpenttdPageTest.exposeUp(): put a GameInfo in the service the robot owns, so
// controllers.serverStatus answers a server for that scenario.
func exposeUp(t *testing.T, h *apptest.Harness, scenarioID int64, name, revision string,
	width, height, companies, clients int, startDay, currentDay int64) {
	t.Helper()
	info := netadmin.NewGameInfo()
	info.SetServerName(name)
	info.SetServerRevision(revision)
	info.SetMapWidth(width)
	info.SetMapHeight(height)
	info.SetStartDate(startDay)
	info.SetCurrentDate(currentDay)
	info.SetCompaniesCount(companies)
	info.SetClientsCount(clients)
	h.Supervisor.Service().ExposeGame(scenarioID, info)
}

// ~~~~~~~~~~~~ fixture helpers

// playedScore is one PlayedGameScore of a seeded game: the user, its achivement and presenceRatio.
type playedScore struct {
	email         string
	achivement    float64
	presenceRatio float64
}

// seedPlayedGame is OpenttdPageTest.seedPlayedGame(): one PlayedGame of the given scenario, ending
// endDays days ago, with one score row per playedScore. It answers the game's id.
func seedPlayedGame(t *testing.T, h *apptest.Harness, scenarioID int64, beginDays, endDays int, scores ...playedScore) int64 {
	t.Helper()
	scenario := scenarioRow(t, h.DB, scenarioID)
	if scenario == nil {
		t.Fatalf("no scenario %d; the suite needs LoadOpenttd()", scenarioID)
	}
	id := insert(t, h.DB, &models.PlayedGame{
		ScenarioID: scenarioID, Begin: daysAgo(beginDays), End: daysAgo(endDays),
	})
	for _, score := range scores {
		newScore(t, h.DB, id, mustUser(t, h.Store, score.email).ID, score.presenceRatio, score.achivement)
	}
	return id
}

// openttdSince is OpenttdPageTest.since(daysAgo(n)): the string views.since prints for a game that
// ended n days ago, computed with the app clock the page reads.
func openttdSince(t *testing.T, h *apptest.Harness, days int) string {
	t.Helper()
	return i18n.Since(daysAgo(days), h.Server.App.Now())
}

// ~~~~~~~~~~~~ response helpers

// openttdLeftColumn is OpenttdPageTest.leftColumn(): the narrow column of index.html, up to the main
// column that stacks the status and game panels.
func openttdLeftColumn(t *testing.T, body string) string {
	t.Helper()
	start := strings.Index(body, "<div class=\"column is-full-mobile is-one-third-tablet is-2-desktop\">")
	if start < 0 {
		t.Fatalf("left column not found\n%s", body)
	}
	end := strings.Index(body[start:], "<div class=\"column is-full-mobile is-two-thirds-tablet is-10-desktop\">")
	if end < 0 {
		t.Fatalf("main column not found\n%s", body)
	}
	return body[start : start+end]
}

// recentGamesTable is OpenttdPageTest.recentGamesTable(): the showRecentGames table after its heading.
func recentGamesTable(t *testing.T, body string) string {
	t.Helper()
	heading := strings.Index(body, "Recent games ...")
	if heading < 0 {
		t.Fatalf("recent games panel not found\n%s", body)
	}
	return tableAfter(t, body, heading)
}

// bestGamesTable is OpenttdPageTest.bestGamesTable(): the showBestGames table following the heading
// carrying the given scenario img alt.
func bestGamesTable(t *testing.T, body string, scenarioAlt string) string {
	t.Helper()
	heading := strings.Index(body, "alt=\""+scenarioAlt+"\"")
	if heading < 0 {
		t.Fatalf("best games panel for %q not found\n%s", scenarioAlt, body)
	}
	return tableAfter(t, body, heading)
}

// tableAfter is OpenttdPageTest.tableAfter(): one table, tag to tag, from an offset.
func tableAfter(t *testing.T, body string, from int) string {
	t.Helper()
	start := strings.Index(body[from:], "<table")
	if start < 0 {
		t.Fatalf("table not found after offset %d\n%s", from, body)
	}
	from += start
	end := strings.Index(body[from:], "</table>")
	if end < 0 {
		t.Fatalf("no closing table after offset %d\n%s", from, body)
	}
	return body[from : from+end]
}

// statusPanel is OpenttdPageTest.statusPanel(): the showOpenTTDStatus table of the panel carrying the
// given heading.
func statusPanel(t *testing.T, body, heading string) string {
	t.Helper()
	start := strings.Index(body, heading)
	if start < 0 {
		t.Fatalf("status panel %q not found\n%s", heading, body)
	}
	return tableAfter(t, body, start)
}
