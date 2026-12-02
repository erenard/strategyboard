// The error-page suite: test/ErrorPagesTest.java, app/views/errors/403.html, errors/404.html and
// errors/500.html.
//
//   - errors/403.html: Play's #{if connected} reads a name nothing ever binds. play.mvc.Controller injects
//     session/flash/params/request/renderArgs and play.mvc/results/Error.java adds exception/result, but not
//     connected: Profile.Security.connected() is a Security hook, not a renderArg. Groovy answers unknown
//     names with null, so the true branch - "login as administrator" - is dead code in production. Go has no
//     such branch at all: ForbiddenBody writes the plain sentence, so the dead branch is pinned below rather
//     than reproduced with a stand-in.
//   - errors/500.html: Java's DEV branch #{500 exception /} and its PROD branch are mutually exclusive, and
//     auto-test runs in DEV, so the PROD cases flip Play.mode. The Go binary runs in production mode only, so
//     the DEV page - and the mode knob that switches between them - have no counterpart: only the PROD page is
//     asserted, and Play's dev-mode stack page is a recorded deviation.
//   - errors/404.html is reached by a real request: forum.Users.confirmRegistration calls notFoundIfNull() for
//     an unknown uuid, and an unknown controller through the catch-all answers the same page. A url no route
//     matches at all reaches it through Echo's NotFoundHandler. Play rendered that outside any transaction, so
//     main.html's #{secure.check} tags hit Profile.Security.check() -> User.findByEmail() with no EntityManager;
//     that used to raise JPAException and become a 500 until the check started answering false. Go always has a
//     Store, so a 404 with a session cookie resolves the row and shows the connected navbar - a deviation
//     pinned below.
package suites_test

import (
	"testing"

	"strategyboard/src/views"
	"strategyboard/test/go/apptest"
)

const forbiddenHeader = "<div class=\"block\"> <h1 class=\"title is-3\">Forbidden</h1> " +
	"<p class=\"subtitle is-6\">You don't have the permission to access this page.</p> </div>"

const errorTitle = "<title>Application error</title>"

const loginParagraph = "<p> Please <a href=\"/login\">login</a>. </p>"

const goBackParagraph = "<p> Please go back to the <a href=\"/\">home page</a>. </p>"

// ~~~~~~~~~~~~ errors/403.html

// The direct render of the page, the way Java reached it with viewArgs() and renderView().
func TestTheForbiddenPageOfAnAnonymousVisitorOnlyInvitesItToLogin(t *testing.T) {
	h := apptest.New(t)

	body := h.Render(views.ForbiddenPage(h.PageCtx("anonymous@domain.com", "/admin", "")))

	h.AssertForbiddenBody(body)
	h.AssertContains(loginParagraph, body)
	h.AssertNotContains("as administrator", body)
	h.AssertNotContains("<a class=\"navbar-item\" href=\"/admin/\">Administration</a>", body)

	// Java bound connectedUser to User.findByEmail(username) as such, so its direct render showed the
	// Anonymous dropdown and no Login/Signup items. Go's direct render filters the anonymous address the way
	// Profile.Security.connected() does on a request, so that branch is unreachable here (deviation).
	h.AssertContains("<a class=\"navbar-item\" href=\"/login\">Login</a> <a class=\"navbar-item\" href=\"/signup\">Signup</a>", body)
	h.AssertNotContains("<span class=\"navbar-item has-dropdown is-hoverable\">", body)
}

// The same render for a connected account. Java also put a "connected" stand-in in the args to reach the
// administrator sentence; nothing in Go can, so the plain sentence is asserted twice.
func TestTheForbiddenPageOfAConnectedVisitorStillInvitesItToLogin(t *testing.T) {
	h := apptest.New(t)

	body := h.Render(views.ForbiddenPage(h.PageCtx("bob@domain.com", "/admin", "")))

	h.AssertForbiddenBody(body)
	h.AssertContains(loginParagraph, body)
	h.AssertNotContains("as administrator", body)
	h.AssertNotContains("<a class=\"navbar-item\" href=\"/signup\">Signup</a>", body)
	h.AssertContains("<span class=\"navbar-item has-dropdown is-hoverable\"> <a class=\"navbar-link\">Bob</a>", body)
}

// A logged-in non-administrator hits an administrator-only CRUD page: Secure.checkAccess() finds the
// @Check(Profile.ADMINISTRATOR), Profile.Security.check() refuses it and onCheckFailed() calls forbidden().
func TestARealForbiddenResponseRendersThePlainSentence(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	response := h.Get("/admin/adminusergroups")
	h.AssertStatus(response, 403)
	body := h.Markup(response)

	h.AssertForbiddenBody(body)
	h.AssertContains(loginParagraph, body)
	h.AssertNotContains("as administrator", body)
	// the flash of the login that just happened is still on the page
	h.AssertSuccessAlert("Welcome back Moderator !", body)
}

// ~~~~~~~~~~~~ errors/500.html

// The production page: the heading and the logged id, and nothing of the dev-mode detail. /secure is a
// bare catch-all url whose controller has no index template, so Play raised TemplateNotFoundException and
// Go reports the same failure through its 500 page. The bare /forum.messages that Java used here answers
// 404 now, since that controller is gone with the forum feature.
func TestTheErrorPageLogsAnIdForAFailingAction(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/secure")
	h.AssertStatus(response, 500)
	body := h.Markup(response)

	h.AssertContains(errorTitle, body)
	h.AssertContains("<h1>Oops, an error occured</h1>", body)
	// Java asserted "<p> This exception has been logged with id <strong>[^<]+</strong>. </p>". templ writes the
	// paragraph with no whitespace at all, so only the sentence and the strong element are pinned: the spaces in
	// Play's needle are its template indentation (whitespace-only deviation).
	h.AssertContains("<p> This exception has been logged with id <strong>", body)
	h.AssertMatchesRaw(`<strong>[^<]+</strong>\.</p>`, body)
	h.AssertNotContains("Unexpected error", body)
	h.AssertNotContains("Template not found", body)
}

// Java's two DEV cases render errors/500.html with Play.mode = DEV and assert the #{500 exception /} block
// ("<div id=\"header\" class=\"block\"> <h1> Unexpected error </h1> <p> Unexpected error : Boom in dev </p>
// </div>") plus its logged id, and one of them asserts the mode is put back afterwards. The Go binary has one
// mode, so the dev page and the mode knob are not ported: the assertion above is the PROD branch, and the
// exception text never reaches the page.
//
// Java's "no id for an exception that is not a PlayException" case has no counterpart either: every failure the
// binary answers is logged with an id, so the paragraph is always written.
func TestTheDevErrorPageHasNoCounterpart(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/secure")
	h.AssertStatus(response, 500)
	body := h.Markup(response)

	h.AssertContains("<p> This exception has been logged with id <strong>", body)
	h.AssertNotContains("<div id=\"header\"", body)
	h.AssertNotContains("<div id=\"more\"", body)
}

// The urls of the retired feature answer the 404 page: neither the controller nor the action resolves in
// the catch-all, and no route matches them either.
func TestTheForumMessagesAndAttachmentURLsAreNotFound(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	for _, path := range []string{"/forums", "/forums/1", "/forums/1/topics/1", "/messages/inbox",
		"/messages/outbox", "/attachments/1", "/forum.messages/inbox", "/forum.forums/index"} {
		resp := h.Get(path)
		h.AssertStatus(resp, 404)
		h.AssertNotFoundBody(h.Markup(resp))
	}
}

// ~~~~~~~~~~~~ errors/404.html

// forum.Users.confirmRegistration calls notFoundIfNull() for an unknown uuid: its title is Forbidden but its
// subtitle is its own sentence, not the one of errors/403.html.
func TestAnUnknownUUIDNotFoundSTheRegistrationPage(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/signup/noSuchUuid")
	h.AssertStatus(response, 404)
	body := h.Markup(response)

	h.AssertPageHeader(body, "Forbidden", "The page you search does not exist !")
	h.AssertContains(goBackParagraph, body)
	h.AssertContains("<a class=\"navbar-item\" href=\"/login\">Login</a>", body)
}

// A url the catch-all routes do not match - three segments, so neither /{controller} nor
// /{controller}/{action} - is answered with errors/404.html. Java's FunctionalTest let Router.route()'s
// NotFound escape, so it asserted the exception ("GET /no/controller/here") and then rendered the template
// with the EntityManager unbound. Go answers the page over HTTP, which is what PlayHandler.serve404() did.
func TestAnUnmatchedURLAnswersTheNotFoundPage(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/no/controller/here")
	h.AssertStatus(response, 404)
	body := h.Markup(response)

	h.AssertNotFoundBody(body)
	h.AssertContains(goBackParagraph, body)
	// No session, so main.html takes its anonymous branch
	h.AssertContains(">Login</a>", body)
	h.AssertNotContains(">Logout</a>", body)
}

// The same request with a session in it. Play had no EntityManager there, so #{secure.check} answered false and
// the page stayed anonymous. Go reads the row through its Store, so the connected navbar appears (deviation).
func TestAnUnmatchedURLWithASessionShowsTheConnectedNavbar(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	response := h.Get("/no/controller/here")
	h.AssertStatus(response, 404)
	body := h.Markup(response)

	h.AssertNotFoundBody(body)
	h.AssertContains(">Logout</a>", body)
	h.AssertNotContains(">Login</a>", body)
}

// Two more ways to reach a 404. A POST on a url with no route, and /nope, which matches /{controller} and so
// asks for controllers.nope.index - Java's ActionInvoker.resolve() turned that into NotFound with
// "nope.index action not found". Go answers the page for both; the message is in the log only (deviation).
func TestAnUnmatchedURLAnswersNotFoundForAnUnknownControllerAndForAPost(t *testing.T) {
	h := apptest.New(t)

	notFound := h.Get("/nope")
	h.AssertStatus(notFound, 404)
	h.AssertNotFoundBody(h.Markup(notFound))

	post := h.Post("/no/controller/here", "username", "bob@domain.com")
	h.AssertStatus(post, 404)
	h.AssertNotFoundBody(h.Markup(post))
}
