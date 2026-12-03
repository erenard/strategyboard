// The access-control suites: test/AnonymousTest.java, test/AdministratorTest.java,
// test/ModeratorTest.java and test/ApplicationTest.java. They pin what Secure.checkAccess() plus
// Profile.Security.check() answer for each group, and the moderation actions of the Admin group.
//
// The forum pages these suites walked are gone with the feature, so the VIEWER list is the home page, the
// members list, the leaderboard, OpenTTD and the registration forms. Decision D-2 moved the mutation routes
// to POST, so an action is asserted as a POST plus the legacy GET that answers 405.
package suites_test

import (
	"testing"

	"strategyboard/test/go/apptest"
)

// contentType is what assertContentType("text/html", response) plus assertCharset(defaultWebEncoding)
// add up to: the value the pipeline writes for a rendered page.
const contentType = "text/html; charset=utf-8"

// viewerPaths is every GET a resolved address reaches and that renders: the public pages of the app.
// /scores is not among them, because ScoresIndex() is a redirect to /scores/last_month.
var viewerPaths = []string{"/", "/users", "/users/3", "/scores/last_month", "/openttd",
	"/signup", "/forgottenEmail", "/forgottenPassword", "/login"}

func TestAnonymousAccess(t *testing.T) {
	h := apptest.New(t)

	// Profile.checkAccess() puts the anonymous address in the session for a GET that asks only VIEWER,
	// so the public pages answer 200 rather than redirecting to /login.
	for _, path := range viewerPaths {
		resp := h.Get(path)
		h.AssertStatus(resp, 200)
		h.AssertHeader(resp, "Content-Type", contentType)
	}
}

// With no session cookie at all, Secure.checkAccess() answers its login action: a 302 to /login with the
// url kept in the flash. The page is asserted on its own harness, because a VIEWER GET earlier in the same
// suite would already have put the anonymous address in the session.
func TestAnonymousWithNoSessionIsSentToTheLoginPage(t *testing.T) {
	h := apptest.New(t)

	resp := h.Get("/profile")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/login")
	h.AssertFlashValue(resp, "url", "/profile")
}

func TestAdministratorAccess(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	for _, path := range append(viewerPaths, "/admin") {
		resp := h.Get(path)
		h.AssertStatus(resp, 200)
		h.AssertHeader(resp, "Content-Type", contentType)
	}
}

func TestModeratorAccess(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	for _, path := range viewerPaths {
		resp := h.Get(path)
		h.AssertStatus(resp, 200)
		h.AssertHeader(resp, "Content-Type", contentType)
	}

	// The administrators-only CRUD pages stay refused, and so do the two moderation actions: with the
	// Permission rows gone, a profile above VIEWER needs the Admin group, which the fixture's Moderators
	// group does not have. The dump's group 2 holds no Permission row either, so production agrees.
	resp := h.Get("/admin")
	h.AssertStatus(resp, 403)
	h.AssertForbiddenBody(h.Markup(resp))
	for _, path := range []string{"/openttd/start/3", "/openttd/stop/3"} {
		h.AssertStatus(h.Post(path), 403)
		h.AssertForbiddenBody(h.Markup(h.Post(path)))
	}
}

func TestAdministratorMutations(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	// Openttd.stop() ends with index(), which Play turns into a framework redirect. D-2 makes the route a
	// POST form; the legacy GET answers 405 rather than mutating state.
	resp := h.Post("/openttd/stop/3")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/openttd")
	h.AssertStatus(h.Post("/openttd/stop/3"), 302)
	h.AssertStatus(h.Get("/openttd"), 200)

	for _, path := range []string{"/openttd/start/3", "/openttd/stop/3"} {
		legacy := h.Get(path)
		h.AssertStatus(legacy, 405)
		h.AssertHeader(legacy, "Allow", "POST")
	}
}

func TestIndexPage(t *testing.T) {
	// ApplicationTest.testThatIndexPageWorks. controllers.Application carries neither @With(Profile)
	// nor @With(Secure), and Play cleared PLAY_FLASH, PLAY_ERRORS and PLAY_SESSION on every response, so
	// the page answers with cookies that hold nothing. Both urls keep that shape: /news is Application
	// (open()), and / is openttd.Openttd.index() served open() too - @Check(VIEWER) is satisfied by the
	// anonymous bootstrap anyway, so an anonymous visitor gets the page and no address in the session.
	h := apptest.New(t)
	for _, path := range []string{"/", "/news"} {
		resp := h.Get(path)
		h.AssertStatus(resp, 200)
		h.AssertHeader(resp, "Content-Type", contentType)
		if got := h.SessionUsername(resp); got != "" {
			t.Errorf("GET %s must carry no username in the session, got %q", path, got)
		}
		h.AssertEmptyFlash(resp)
		h.AssertEmptyErrors(resp)
	}
}

func TestBasicInvariant(t *testing.T) {
	// BasicTest.aVeryImportantThingToTest.
	if 1+1 != 2 {
		t.Fatal("2 + 1 is not 3")
	}
}
