// The logout-flow suite: test/LogoutFlowTest.java, controllers.Secure.login() and controllers.Secure.logout()
// of modules/secure, as driven by GET /login and GET /logout, together with the three hooks of
// controllers.Profile.Security: authenticate(), onAuthenticated() and onDisconnect().
//
// Branches pinned below:
//   - Secure.authenticate() writes the remember-me cookie only when the remember parameter is ticked:
//     value sign-username-expiry, maxAge 2592000 (secure.rememberme.duration of 30d), path "/", no domain.
//     Profile.Security.onAuthenticated() then gives the row a four-character uuid.
//   - Secure.login() is the only reader of that cookie, so a cookie is only honored on GET /login: the
//     signature check runs on the part after the first dash, and a matching one puts username in the session
//     and redirects to the url kept in the flash (absent here, so "/"). The response carries no rewritten
//     rememberme cookie, and Profile.Security.authenticate() never runs, so there is no "Welcome back Bob !"
//     flash.
//   - An expired cookie calls logout(), which is a nested action call: Play turns it into redirect("Secure
//     .logout") and never runs logout()'s body, so the answer is 302 /logout with no flash, an untouched
//     session, and no dropped cookie. The module's own flash.success("secure.logout") is never reached.
//   - A cookie whose signature does not verify, or whose dashes are missing (lastIndex > firstIndex is false),
//     falls through to flash.keep("url") + render(), i.e. the login page with a null session.
//   - Long.parseLong(time) is not guarded: a malformed expiration escapes as a NumberFormatException, which
//     is a 500 in production. Java asserts the exception because play.test.FunctionalTest never goes through
//     PlayHandler; Go answers the production errors/500.html, so the message is only in the log (deviation).
//   - Secure.logout() clears the session, removes the cookie, calls Profile.Security.onDisconnect() (uuid
//     back to empty) and then Profile.Security.onDisconnected(), whose flash.success("You've been logged out")
//     is what the next page prints. A logout nobody performed behaves the same, because onDisconnect() skips
//     the row when nobody is connected.
//
// Deviations of the cookie itself, none of them behavioural:
//   - The payload carries Unix seconds, not Java's System.currentTimeMillis(), so the expiration segment is
//     10 digits instead of 13. Go signs and reads its own value, and a cookie Play wrote is not accepted (D-15).
//   - Crypto.sign and the application secret differ, so the 40 hex characters are Go's own HMAC-SHA1.
//   - removeCookie writes Max-Age=0 with an Expires stamp; Go writes Max-Age=-1. Both tell the browser to
//     drop the cookie, and Go's own cookie reader normalizes any non-positive Max-Age to -1, so the two
//     assertions below read -1 rather than Play's 0.
package suites_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"strategyboard/test/go/apptest"
)

const loggedOutFlash = "You've been logged out"

// newsHeader is LogoutFlowTest.NEWS_PAGE_HEADER. Application.index() sets no subtitle, so the paragraph
// is empty, and "/news" is not a @Check(VIEWER) route, so visiting it never puts the anonymous address in
// the session - which is what the session assertions below rely on.
const newsHeader = "<div class=\"block\"> <h1 class=\"title is-3\">News</h1> <p class=\"subtitle is-6\"></p> </div>"

var (
	rememberValuePattern = regexp.MustCompile(`^[0-9a-f]{40}-bob@domain.com-[0-9]{10}$`)
	shortUUIDPattern     = regexp.MustCompile(`^[0-9a-zA-Z]{4}$`)
)

// ~~~~~~~~~~~~ Secure.authenticate() with remember ticked

func TestLoginWithRememberWritesASignedCookieAndANewUUID(t *testing.T) {
	h := apptest.New(t)
	if got := userByEmail(t, h, "bob@domain.com").UUID; got != "" {
		t.Fatalf("expected no uuid on the fixture row, got %q", got)
	}

	response := h.Post("/login", "username", "bob@domain.com", "password", "secret", "remember", "true")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/")
	h.AssertFlashValue(response, "success", "Welcome back Bob !")
	if got := h.SessionUsername(response); got != "bob@domain.com" {
		t.Errorf("expected session.username=bob@domain.com, got %q", got)
	}

	cookie := h.Cookie(response, "rememberme")
	if cookie == nil {
		t.Fatalf("expected a rememberme cookie, got %v", h.Cookies(response))
	}
	// sign-username-expiration, with the expiration 30d ahead of now
	if !rememberValuePattern.MatchString(cookie.Value) {
		t.Errorf("unexpected cookie value: %s", cookie.Value)
	}
	if cookie.MaxAge != 2592000 {
		t.Errorf("expected maxAge 2592000, got %d", cookie.MaxAge)
	}
	if cookie.Path != "/" {
		t.Errorf("expected path /, got %q", cookie.Path)
	}
	if cookie.Domain != "" {
		t.Errorf("expected no domain, got %q", cookie.Domain)
	}
	// what Secure.login() compares: the signature over everything after the first dash
	firstDash := strings.IndexByte(cookie.Value, '-')
	lastDash := strings.LastIndexByte(cookie.Value, '-')
	if want := h.Server.App.Auth.Sign(cookie.Value[firstDash+1:]); want != cookie.Value[:firstDash] {
		t.Errorf("signature %s does not verify against %s", cookie.Value[:firstDash], want)
	}
	if cookie.Value[firstDash+1:lastDash] != "bob@domain.com" {
		t.Errorf("expected bob@domain.com inside the payload, got %q", cookie.Value[firstDash+1:lastDash])
	}

	// Profile.Security.onAuthenticated() writes a four-character uuid that no other row holds
	assertShortUUID(t, h, "bob@domain.com")
}

func TestLoginWithoutRememberLeavesNoCookie(t *testing.T) {
	h := apptest.New(t)

	response := h.Post("/login", "username", "bob@domain.com", "password", "secret")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/")
	if got := h.Cookie(response, "rememberme"); got != nil {
		t.Errorf("expected no rememberme cookie, got %v", got)
	}
	if got := h.SessionUsername(response); got != "bob@domain.com" {
		t.Errorf("expected session.username=bob@domain.com, got %q", got)
	}
	assertShortUUID(t, h, "bob@domain.com")
}

// ~~~~~~~~~~~~ Secure.logout()

func TestLogoutClearsTheSessionAndExpiresTheRememberCookie(t *testing.T) {
	h := apptest.New(t)
	signedIn := h.Post("/login", "username", "bob@domain.com", "password", "secret", "remember", "true")
	if h.Cookie(signedIn, "rememberme") == nil {
		t.Fatalf("expected a rememberme cookie from the login, got %v", h.Cookies(signedIn))
	}

	response := h.Get("/logout")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/")
	// Profile.Security.onDisconnected() writes this flash; the module's secure.logout never runs
	h.AssertFlashValue(response, "success", loggedOutFlash)
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected an empty session, got %q", got)
	}

	removed := h.Cookie(response, "rememberme")
	if removed == nil {
		t.Fatalf("the cookie must be present to be expired, got %v", h.Cookies(response))
	}
	if removed.Value != "" {
		t.Errorf("expected an empty cookie value, got %q", removed.Value)
	}
	if removed.MaxAge != -1 {
		t.Errorf("expected an expired cookie (maxAge -1), got %d", removed.MaxAge)
	}
	if removed.Path != "/" {
		t.Errorf("expected path /, got %q", removed.Path)
	}
	if removed.Domain != "" {
		t.Errorf("expected no domain, got %q", removed.Domain)
	}

	// Profile.Security.onDisconnect() clears the uuid of the row that was connected
	if got := userByEmail(t, h, "bob@domain.com").UUID; got != "" {
		t.Errorf("expected the uuid to be cleared, got %q", got)
	}
}

// Secure.logout() calls onDisconnected(), which calls Application.index(null). A controller method invoked
// from another one answers with a Result, so the logout action stops before flash.success("secure.logout")
// and before its own login().
func TestTheLoggedOutFlashIsPrintedOnTheNewsPageOfTheNestedIndexCall(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	// the welcome flash of the login POST is consumed here, leaving a page with no flash at all
	h.AssertEmptyFlash(h.Get("/news"))
	h.AssertFlashValue(h.Get("/logout"), "success", loggedOutFlash)

	body := h.Markup(h.Get("/news"))
	h.AssertContains(newsHeader, body)
	h.AssertSuccessAlert(loggedOutFlash, body)
	if got := h.SessionUsername(h.Get("/news")); got != "" {
		t.Errorf("expected an empty session on the news page, got %q", got)
	}
}

func TestTheLoginPageRenderedAfterLogoutStillCarriesTheLoggedOutFlash(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	h.AssertFlashValue(h.Get("/logout"), "success", loggedOutFlash)

	// the flash is consumed by this one request, so the page must be fetched exactly once
	response := h.Get("/login")
	h.AssertStatus(response, 200)
	body := h.Markup(response)
	h.AssertContains(loginHeader, body)
	h.AssertContains(openForm, body)
	h.AssertSuccessAlert(loggedOutFlash, body)
}

func TestALogoutNobodyPerformedDoesTheSameThing(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/logout")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/")
	h.AssertFlashValue(response, "success", loggedOutFlash)
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected an empty session, got %q", got)
	}

	removed := h.Cookie(response, "rememberme")
	if removed == nil {
		t.Fatalf("expected a rememberme cookie to expire, got %v", h.Cookies(response))
	}
	if removed.Value != "" || removed.MaxAge != -1 || removed.Path != "/" || removed.Domain != "" {
		t.Errorf("unexpected expired cookie: %+v", removed)
	}

	body := h.Markup(h.Get("/news"))
	h.AssertSuccessAlert(loggedOutFlash, body)
	h.AssertContains(newsHeader, body)
	if got := h.SessionUsername(h.Get("/news")); got != "" {
		t.Errorf("expected an empty session on the news page, got %q", got)
	}
}

// ~~~~~~~~~~~~ Secure.login() reads the remember-me cookie

// A cookie that is still inside its expiration and correctly signed logs the visitor back in.
func TestAValidRememberCookieLogsTheVisitorInThroughTheLoginPage(t *testing.T) {
	h := apptest.New(t)

	response := h.GetWithCookie("/login", "rememberme", h.RememberCookie("bob@domain.com", time.Now().Add(time.Minute)))
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/")
	if got := h.SessionUsername(response); got != "bob@domain.com" {
		t.Errorf("expected session.username=bob@domain.com, got %q", got)
	}
	// redirectToOriginalURL() has no url in the flash, so it sends the visitor to "/"
	h.AssertEmptyFlash(response)
	if got := h.Cookie(response, "rememberme"); got != nil {
		t.Errorf("expected no rewritten rememberme cookie, got %v", got)
	}

	body := h.Markup(h.Get("/news"))
	h.AssertContains(newsHeader, body)
	// Profile.Security.authenticate() never runs, so no welcome flash reaches this page
	h.AssertNotContains("<div class=\"notification", body)
}

// onAuthenticated() runs on the remember-me path too, so the uuid is replaced without a password.
func TestTheRememberCookieAlsoReplacesTheUUIDOfTheRow(t *testing.T) {
	h := apptest.New(t)

	h.GetWithCookie("/login", "rememberme", h.RememberCookie("bob@domain.com", time.Now().Add(time.Minute)))
	assertShortUUID(t, h, "bob@domain.com")
	if got := h.SessionUsername(h.Get("/news")); got != "bob@domain.com" {
		t.Errorf("expected the session to carry bob@domain.com, got %q", got)
	}
}

// An expired cookie calls logout() before the signature is looked at, and aborts through it: the nested call
// is only the redirect, so nothing logout() would have done happens.
func TestAnExpiredRememberCookieIsRejectedThroughALogout(t *testing.T) {
	h := apptest.New(t)

	response := h.GetWithCookie("/login", "rememberme", h.RememberCookie("bob@domain.com", time.Now().Add(-time.Second)))
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/logout")
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected login() to leave the session alone, got %q", got)
	}
	h.AssertEmptyFlash(response)
	if got := h.Cookie(response, "rememberme"); got != nil {
		t.Errorf("expected logout()'s body not to run, so no cookie is dropped, got %v", got)
	}

	logout := h.Get("/logout")
	h.AssertStatus(logout, 302)
	h.AssertLocation(logout, "/")
	h.AssertFlashValue(logout, "success", loggedOutFlash)

	h.AssertSuccessAlert(loggedOutFlash, h.Markup(h.Get("/news")))
}

func TestACookieWithAnUnverifiedSignatureLeavesTheLoginPageRendered(t *testing.T) {
	h := apptest.New(t)

	response := h.GetWithCookie("/login", "rememberme",
		"deadbeef-bob@domain.com-"+strconv.FormatInt(time.Now().Add(time.Minute).Unix(), 10))
	h.AssertStatus(response, 200)
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected no session, got %q", got)
	}

	body := h.Markup(response)
	h.AssertContains(loginHeader, body)
	h.AssertContains(openForm, body)
	h.AssertNotContains("<div class=\"notification", body)
}

// A cookie without two dashes never enters the parsing block: lastIndex > firstIndex is false.
func TestACookieWithoutAnyDashLeavesTheLoginPageRendered(t *testing.T) {
	h := apptest.New(t)

	response := h.GetWithCookie("/login", "rememberme", "bob@domain.com")
	h.AssertStatus(response, 200)
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected no session, got %q", got)
	}

	body := h.Markup(response)
	h.AssertContains(loginHeader, body)
	h.AssertContains(openForm, body)
}

// Long.parseLong(time) is unguarded, so a cookie whose expiration is not a number fails the whole request.
// Secure.login() never reaches the signature comparison, and in production this is a 500. Java asserts the
// NumberFormatException itself because FunctionalTest bypasses PlayHandler; the Go binary answers the
// production errors/500.html, whose only trace of the failure is the logged id.
func TestACookieWithAMalformedExpirationAnswersTheErrorPage(t *testing.T) {
	h := apptest.New(t)

	expiry := time.Now().Add(time.Minute)
	future := strconv.FormatInt(expiry.Unix(), 10)
	malformed := h.RememberCookie("bob@domain.com", expiry) + "x-bob@domain.com-" + future + "x"

	response := h.GetWithCookie("/login", "rememberme", malformed)
	h.AssertStatus(response, 500)
	h.AssertContains("Oops, an error occured", h.Markup(response))
	h.AssertContains("This exception has been logged with id", h.Markup(response))
}

// ~~~~~~~~~~~~ helpers

// assertShortUUID is LogoutFlowTest's assertTrue(uuid.matches("[0-9a-zA-Z]{4}")) on a row.
func assertShortUUID(t *testing.T, h *apptest.Harness, email string) {
	t.Helper()
	uuid := userByEmail(t, h, email).UUID
	if !shortUUIDPattern.MatchString(uuid) {
		t.Fatalf("unexpected uuid: %q", uuid)
	}
}
