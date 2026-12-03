// The Html5 suites: test/Html5PagesTest.java, app/views/Html5/index.html, life.html and mandelbrot.html.
//
// Html5 has no route of its own: conf/routes resolves it through the catch-all pair at the end of the file,
// * /{controller} -> {controller}.index and * /{controller}/{action} -> {controller}.{action}, so /html5
// reaches Html5.index and /html5/life reaches Html5.life. The Go route table carries the same pair, and the
// three actions are exempt from Secure.checkAccess because Html5 extends Application, which never carries
// @With(Profile). Nobody logs in here: the anonymous visitor gets the Login and Signup items of the nav bar.
//
// The active class of a nav item is a ternary on request.controller, so each of the three pages asserts its
// own item is active - the only way each of the three comparisons becomes true - and asserts a second item
// is inactive.
package suites_test

import (
	"testing"

	"strategyboard/test/go/apptest"
)

const html5AnonymousNav = "<a class=\"navbar-item\" href=\"/login\">Login</a> <a class=\"navbar-item\" href=\"/signup\">Signup</a>"

func TestHtml5IndexListsTheTwoDemosAndMarksTheHtml5ItemActive(t *testing.T) {
	h := apptest.New(t)

	body := html5Page(t, h, "/html5")
	h.AssertPageHeader(body, "HTML5 and WebGL", "Demos of these two amazing technologies")
	h.AssertContains("<a class=\"navbar-item is-active\" href=\"/html5\">HTML5</a>", body)
	// The other items are inactive: the controller is Html5, not Application or forum.Users
	h.AssertContains("<a class=\"navbar-item\" href=\"/news\">News</a>", body)
	h.AssertContains("<a class=\"navbar-item\" href=\"/users\">Members</a>", body)
	h.AssertContains(html5AnonymousNav, body)
	h.AssertNotContains("Administration", body)

	h.AssertContains("<div class=\"notification is-info\">", body)
	h.AssertContains("<div class=\"media-left\"> <a href=\"/html5/life\"> <img src=\"/public/html5/life.png\" alt=\"canvas\" width=\"133\" height=\"100\"> </a> </div>", body)
	h.AssertContains("<h3>Game of life</h3>", body)
	h.AssertContains("<div class=\"media-left\"> <a href=\"/html5/mandelbrot\"> <img src=\"/public/html5/mandelbrot.png\" alt=\"webgl\" width=\"133\" height=\"100\"> </a> </div>", body)
	h.AssertContains("<h3>Mandelbrot fractal</h3>", body)
}

func TestHtml5LifePageEmbedsTheCanvasDemo(t *testing.T) {
	h := apptest.New(t)

	body := html5Page(t, h, "/html5/life")
	h.AssertPageHeader(body, "Conway's game of life", "Rendered with HTML5 canvas")
	h.AssertContains("<a class=\"navbar-item is-active\" href=\"/html5\">HTML5</a>", body)
	h.AssertContains("<iframe id=\"lifeJs\" src=\"https://erenard.github.io/life.js\"></iframe>", body)
	h.AssertContains(html5AnonymousNav, body)
	// mandelbrot.html is not rendered here, so its iframe is absent
	h.AssertNotContains("<iframe id=\"mandelbrot\"", body)
}

func TestHtml5MandelbrotPageEmbedsTheWebGLDemo(t *testing.T) {
	h := apptest.New(t)

	body := html5Page(t, h, "/html5/mandelbrot")
	h.AssertPageHeader(body, "Mandelbrot fractal", "Rendered with WebGL shaders")
	h.AssertContains("<a class=\"navbar-item is-active\" href=\"/html5\">HTML5</a>", body)
	h.AssertContains("<iframe id=\"mandelbrot\" src=\"https://erenard.github.io/mandelbrot\"></iframe>", body)
	h.AssertContains(html5AnonymousNav, body)
	h.AssertNotContains("<iframe id=\"lifeJs\"", body)
}

// The catch-all route sends /html5/whatever to Html5.whatever, which does not exist. Play raised
// play.mvc.results.NotFound with "html5.unknownAction action not found", and FunctionalTest.makeRequest
// rethrew it instead of answering, so the Java case catches the exception. Go goes through the HTTP layer,
// so the same miss is the 404 page and the message is only in the log (deviation).
func TestAnUnknownHtml5ActionIsNotFound(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/html5/unknownAction")
	h.AssertStatus(response, 404)
	h.AssertNotFoundBody(h.Markup(response))
	h.AssertNotContains("iframe", h.Markup(response))
}

// The demo pages link /public/..., served by staticDir:public. A file that is not there is not served:
// Play's FunctionalTest path answered 200 with an empty body, and Play's real handler answered 500 - the
// NPE of main.html's #{secure.check} tag outside a context - so neither answer is reproduced here. Go
// answers the 404 page (deviation).
func TestTheHtml5StaticFilesAreServedFromThePublicDir(t *testing.T) {
	h := apptest.New(t)

	for _, path := range []string{
		"/public/stylesheets/app.css",
		"/public/stylesheets/theme-slate.css",
		"/public/html5/life.png",
		"/public/html5/mandelbrot.png",
	} {
		response := h.Get(path)
		h.AssertStatus(response, 200)
		if len(h.RawBody(response)) == 0 {
			t.Errorf("expected %s to carry bytes", path)
		}
	}

	missing := h.Get("/public/html5/noSuchImage.png")
	h.AssertStatus(missing, 404)
	h.AssertNotFoundBody(h.Markup(missing))
}

// html5Page is Html5PagesTest.page(): GET, assert 200, return the collapsed markup. Each Go case owns its
// own harness, so Java's clearCookies() has no counterpart.
func html5Page(t *testing.T, h *apptest.Harness, path string) string {
	t.Helper()
	response := h.Get(path)
	h.AssertStatus(response, 200)
	return h.Markup(response)
}
