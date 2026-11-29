// The plain-user access suite: test/UserTest.java. A signed-in user of the General group sits at
// Permission.post (level 3), so every VIEWER page answers and the hidden topic - which Topics.show()
// refuses below Permission.moderate - answers 403 with the forbidden page.
package suites_test

import (
	"testing"

	"strategyboard/internal/apptest"
)

func TestUserAccess(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	// The paths the Java suite's @Before signs Bob in for, in the order it asks them.
	for _, path := range []string{"/", "/forums", "/forums/1", "/forums/1/topics/1", "/forums/1/topics/2"} {
		resp := h.Get(path)
		h.AssertStatus(resp, 200)
		h.AssertHeader(resp, "Content-Type", contentType)
	}

	// assertContentType("text/html", ...) plus assertCharset(defaultWebEncoding) are the two halves of
	// the single Content-Type the pipeline writes.
	resp := h.Get("/forums/1/topics/3")
	h.AssertStatus(resp, 403)
	h.AssertHeader(resp, "Content-Type", contentType)
	h.AssertForbiddenBody(h.Markup(resp))
}
