// The Go-only probe. /healthz is not in conf/routes, so it runs outside Secure: plain text, no session
// cookie. Play had no equivalent url, and a Play visitor hitting /about got the catch-all's 404 page -
// the lookup for an "about" controller fails there.
package suites_test

import (
	"testing"

	"strategyboard/test/go/apptest"
)

func TestHealthzReportsTheBuild(t *testing.T) {
	h := apptest.New(t)

	resp := h.Get("/healthz")
	h.AssertStatus(resp, 200)
	h.AssertHeader(resp, "Content-Type", "text/plain; charset=UTF-8")

	// The hash comes from the buildinfo Go embeds at build time, and goroutines stays the last field:
	// boot-test.sh reads the count with ${...##*goroutines=}. A test binary carries no vcs settings, so
	// only the shape is assertable here - make build records HEAD, which the deployed binary carries.
	h.AssertMatchesRaw(`^ok revision=(unknown|[0-9a-f]{40} modified=(true|false) built=\S+) robots=\d+/\d+ retrying=\d+ goroutines=\d+\n$`,
		string(h.RawBody(resp)))
	if got := len(h.Cookies(resp)); got != 0 {
		t.Errorf("GET /healthz must set no cookie, got %d", got)
	}
}

func TestAboutAnswersTheNotFoundPage(t *testing.T) {
	// /about is gone: the catch-all still matches the one-segment url, finds no controller Play had, and
	// answers the app's 404 page - no build label in it.
	h := apptest.New(t)

	resp := h.Get("/about")
	h.AssertStatus(resp, 404)
	h.AssertNotFoundBody(h.Markup(resp))
	h.AssertNotContains("revision=", h.Markup(resp))
}
