// The access-control suites: test/AnonymousTest.java, test/AdministratorTest.java,
// test/ModeratorTest.java and test/ApplicationTest.java. They pin what Secure.checkAccess() plus
// Profile.Security.check() answer for each group, and the moderator's three mutation routes.
//
// Decision D-2 moves the mutation routes to POST, so the Java suite's GET /forums/1/topics/1/lock is
// asserted here as a POST plus a legacy GET that answers 405.
package suites_test

import (
	"testing"

	"strategyboard/internal/apptest"
)

// contentType is what assertContentType("text/html", response) plus assertCharset(defaultWebEncoding)
// add up to: the value the pipeline writes for a rendered page.
const contentType = "text/html; charset=utf-8"

func TestAnonymousAccess(t *testing.T) {
	h := apptest.New(t)

	// An anonymous visitor reaches every VIEWER page. /forums answers 200 because Profile.checkAccess()
	// puts the anonymous address in the session for a GET that asks only VIEWER.
	for _, path := range []string{"/", "/forums", "/forums/1", "/forums/1/topics/1", "/forums/1/topics/2"} {
		resp := h.Get(path)
		h.AssertStatus(resp, 200)
		h.AssertHeader(resp, "Content-Type", contentType)
	}

	// Permission.viewAnonymous gives the anonymous group level 1, below Permission.moderate, so
	// Topics.show() still refuses the hidden topic.
	resp := h.Get("/forums/1/topics/3")
	h.AssertStatus(resp, 403)
	h.AssertHeader(resp, "Content-Type", contentType)
	h.AssertForbiddenBody(h.Markup(resp))
}

func TestAdministratorAccess(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	for _, path := range []string{"/", "/forums", "/forums/1", "/forums/1/topics/1", "/forums/1/topics/2",
		"/forums/1/topics/3"} {
		resp := h.Get(path)
		h.AssertStatus(resp, 200)
		h.AssertHeader(resp, "Content-Type", contentType)
	}

	// Topics.show() only forbids a hidden topic below Permission.moderate; an administrator is at
	// Permission.administrate, so the forum list link it is given works.
	h.AssertContains("Topic Hidden", h.Markup(h.Get("/forums/1/topics/3")))
}

func TestModeratorAccess(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	for _, path := range []string{"/", "/forums", "/forums/1", "/forums/3", "/forums/1/topics/1",
		"/forums/1/topics/2", "/forums/1/topics/3"} {
		resp := h.Get(path)
		h.AssertStatus(resp, 200)
		h.AssertHeader(resp, "Content-Type", contentType)
	}

	// Permission.moderateMain gives this group level 4, so the hidden topic's link works.
	h.AssertContains("Topic Hidden", h.Markup(h.Get("/forums/1/topics/3")))
}

func TestModeratorMutations(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	// Topics.lock() ends with Forums.show(), which Play turns into a framework redirect. D-2 makes the
	// route a POST form; the legacy GET answers 405 rather than mutating state.
	resp := h.Post("/forums/1/topics/1/lock")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forums/1")
	h.AssertStatus(h.Post("/forums/1/topics/1/lock"), 302)
	h.AssertStatus(h.Get("/forums/1"), 200)

	legacy := h.Get("/forums/1/topics/1/lock")
	h.AssertStatus(legacy, 405)
	h.AssertHeader(legacy, "Allow", "POST")

	// Topics.hide() is POST-only in conf/routes, and hiding an already hidden topic stays a redirect.
	resp = h.Post("/forums/1/topics/1/hide")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forums/1")
	h.AssertStatus(h.Post("/forums/1/topics/1/hide"), 302)
	h.AssertStatus(h.Get("/forums/1"), 200)

	// Topics.move() redirects to the forum the topic left.
	resp = h.Post("/forums/1/topics/1/move/2")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forums/1")
	resp = h.Post("/forums/2/topics/1/move/1")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forums/2")
}

func TestIndexPage(t *testing.T) {
	// ApplicationTest.testThatIndexPageWorks. controllers.Application carries neither @With(Profile)
	// nor @With(Secure), and Play cleared PLAY_FLASH, PLAY_ERRORS and PLAY_SESSION on every response, so
	// the home page answers with cookies that hold nothing.
	h := apptest.New(t)
	resp := h.Get("/")
	h.AssertStatus(resp, 200)
	h.AssertHeader(resp, "Content-Type", contentType)
	if got := h.SessionUsername(resp); got != "" {
		t.Errorf("GET / must carry no username in the session, got %q", got)
	}
	h.AssertEmptyFlash(resp)
	h.AssertEmptyErrors(resp)
}

func TestBasicInvariant(t *testing.T) {
	// BasicTest.aVeryImportantThingToTest.
	if 1+1 != 2 {
		t.Fatal("2 + 1 is not 3")
	}
}
