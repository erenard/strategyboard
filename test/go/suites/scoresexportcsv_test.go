// The CSV-export suite: test/ScoresExportCsvTest.java, controllers.openttd.Scores.exportAsCSV() and the two
// routes that reach it.
//
// conf/routes declares GET /scores/{period} above GET /scores/exportCSV, so the export path is matched by the
// period route first: openttd.Scores.show("exportCSV", null) normalizes the unknown period to last_month and
// renders the leaderboard page instead of a CSV. The Go route table keeps that order (D-4), so the same
// shadowing holds here.
//
// Branches pinned below:
//   - @Check(Profile.MODERATOR): anonymous visitors get Secure.checkAccess()'s redirect with the export url
//     kept in the flash, Bob gets errors/403.html, and the Admin group passes Profile.Security.check() by its
//     admin flag. The fixture's Moderators group has no admin flag, so it is refused like any other group;
//     the dump's group 2 carries no Permission row, so production answers the same.
//   - ScoresPageTest already covers GET /scores and /scores/{period} and the page markup, so only the export
//     paths are exercised here.
//
// D-4 deviation: the endpoint is unrouted. Play reached the action through the catch-all
// `* /{controller}/{action}` route as GET /openttd.scores/exportAsCSV, set response.contentType = "text/csv"
// before the loop and wrote nothing, because the loop awaits a FutureTask nothing ever starts - so any row in
// PlayedGameScore would block the request forever, and the empty 200 with no Content-Length and no bytes is
// the only answer that action can produce. Go keeps the link in the template and drops the endpoint, so the
// legacy url answers errors/404.html. The profile checks still run before the handler, so the anonymous and
// user answers are Play's.
//
// GET /openttd.scores/exportCSV (no "As") resolves through the same catch-all to an action Scores does not
// have. Java's ActionInvoker.resolve() raised ActionNotFoundException before any body ran, and the exception
// escaped play.Invoker.Invocation.init(), leaving the JPA transaction open and leaking one Hikari connection
// per request; it is not asserted in the Java suite. Go answers the 404 page and logs the miss.
package suites_test

import (
	"testing"

	"strategyboard/test/go/apptest"
)

const exportPath = "/openttd.scores/exportAsCSV"

const scoresHeader = "<div class=\"block\"> <h1 class=\"title is-3\">Scores</h1> " +
	"<p class=\"subtitle is-6\">0 scores</p> </div>"

// ~~~~~~~~~~~~ GET /openttd.scores/exportAsCSV

/** The legacy url is refused below the Admin group: @Check(MODERATOR) no longer reads a Permission row. */
func TestExportAsCsvIsForbiddenForAModeratorOutsideTheAdminGroup(t *testing.T) {
	h := apptest.New(t)
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(0))

	h.Login("modo@domain.com", "secret")
	response := h.Get(exportPath)
	h.AssertStatus(response, 403)
	h.AssertForbiddenBody(h.Markup(response))
	if got := h.SessionUsername(response); got != "modo@domain.com" {
		t.Errorf("expected session.username=modo@domain.com, got %q", got)
	}
	h.AssertNotContains("text/csv", h.Header(response, "Content-Type"))
}

func TestExportAsCsvIsUnroutedForTheAdministrator(t *testing.T) {
	h := apptest.New(t)
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(0))

	h.Login("admin@domain.com", "secret")
	response := h.Get(exportPath)
	h.AssertStatus(response, 404)
	h.AssertNotFoundBody(h.Markup(response))
	if got := h.Cookie(response, "rememberme"); got != nil {
		t.Errorf("expected no rememberme cookie, got %v", got)
	}
}

func TestExportAsCsvIsForbiddenForAUserOutsideTheAdminGroup(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	response := h.Get(exportPath)
	h.AssertStatus(response, 403)
	h.AssertHeader(response, "Content-Type", "text/html; charset=utf-8")
	h.AssertEmptyFlash(response)

	body := h.Markup(response)
	h.AssertForbiddenBody(body)
	// errors/403.html is the app template, so the flash login() left is rendered as an alert
	h.AssertSuccessAlert("Welcome back Bob !", body)
	h.AssertNotContains("text/csv", body)
}

func TestAnonymousIsRedirectedToLoginAndTheExportUrlIsKept(t *testing.T) {
	h := apptest.New(t)

	response := h.Get(exportPath)
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	// Secure.checkAccess() keeps request.url for a GET, which Secure.login() redirects back to
	h.AssertFlashValue(response, "url", exportPath)
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected no session, got %q", got)
	}
}

/** An action Scores does not have, reached through the same catch-all route. */
func TestTheExportCsvActionOfTheLegacyRouteIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	response := h.Get("/openttd.scores/exportCSV")
	h.AssertStatus(response, 404)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ GET /scores/exportCSV is taken by the period route

/** Scores.show() normalizes the period "exportCSV" to last_month and answers the leaderboard page. */
func TestTheExportCsvRouteIsShadowedByThePeriodRoute(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	response := h.Get("/scores/exportCSV")
	h.AssertStatus(response, 200)
	h.AssertHeader(response, "Content-Type", "text/html; charset=utf-8")

	body := h.Markup(response)
	h.AssertContains("<title>Strategyboard - Scores</title>", body)
	h.AssertContains(scoresHeader, body)
	// the button the template offers to the Admin group points at the route that never reaches the action
	h.AssertContains("<a class=\"button is-danger\" href=\"/scores/exportCSV\">Export as CSV</a>", body)
	h.AssertNotContains("Content-Disposition", body)
}

func TestAnAnonymousVisitorSeesTheSameLeaderboardPageThroughThePeriodRoute(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/scores/exportCSV")
	h.AssertStatus(response, 200)

	body := h.Markup(response)
	h.AssertContains(scoresHeader, body)
	// #{secure check 'moderator'} is the false branch, as the anonymous session of scores-nonsense.txt shows
	h.AssertNotContains("Export as CSV", body)
}
