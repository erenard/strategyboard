// The login page suite: test/LoginPageTest.java and app/views/Secure/login.html, the template the secure
// module renders after a failed POST /login and for GET /login.
//
// A failed POST never renders the page in the same request: Profile.Security.authenticate() returns false,
// controllers.Secure.authenticate() puts the flash values and calls login(), and the app's login()
// (forum/Users.java) redirects, so the response is 302 with Location /login and the flash goes into the
// session cookie. The markup below is read from the GET /login that follows, which is how a browser sees it.
//
// Profile.Security.authenticate() writes flash.errorDetail on each of its three refusals and flash.notconfirmed
// plus a fresh uuid on the third one, so each branch of #{if flash.errorDetail} and of #{if flash.notconfirmed}
// is reached by a different account state. flash.error is the module's own message, secure.error, which the
// application overrides in conf/messages with "Oops, unknown email or password.".
//
// params.flash() copies the submitted parameters into the flash, which feeds the
// ${flash.remember ? 'checked="true"' : ""} ternary. remember arrives as the string "false", which is truthy,
// so a POST always re-checks the box; the unchecked branch appears when flash.remember is absent, i.e. on a
// GET /login and on a POST that did not send the field. ${flash.email} is never set by anything, so the email
// box always comes back empty.
//
// Two recorded deviations from the Java needles, both in the markup rather than the behaviour:
//   - The checked attribute: Groovy escapes an attribute value it builds from an expression, so Play wrote
//     checked=&quot;true&quot;. Go's rememberCheckbox writes checked="true" (see internal/views/login.templ).
//   - The CSRF input: Play's #{authenticityToken /} names the field authenticityToken and writes a hex
//     value; Go's middleware names it authenticity_token (auth.CSRFField) and writes gorilla's base64 token.
//   - The session cookie: Play's PLAY_SESSION cookie is not reusable, so the rewrite names it after the
//     session.name key; the cookie assertion below reads that name.
//
// A POST without a username is not exercised, here or in Java: @Required on Secure.authenticate makes
// Security.invoke() reach play.utils.Java.invokeStaticOrParent with a null argument, which throws before any
// template runs. Go answers the validation error page instead, which userspages_test.go pins.
package suites_test

import (
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

const (
	loginHeader = "<div class=\"block\"> <h1 class=\"title is-3\">Login</h1> " +
		"<p class=\"subtitle is-6\">Please enter you email address and password.</p> </div>"

	// The Go form carries no trailing space before the closing angle bracket, which the whitespace
	// insensitive comparison absorbs.
	openForm = "<form action=\"/login\" method=\"post\" accept-charset=\"utf-8\" enctype=\"application/x-www-form-urlencoded\" >"

	emailField = "<div class=\"field\"> <label class=\"label\" for=\"username\">Email</label> <div class=\"control\"> <input type=\"email\" name=\"username\" value=\"\" id=\"email\" class=\"input\" placeholder=\"Email\" /> </div> </div>"

	passwordField = "<div class=\"field\"> <label class=\"label\" for=\"password\">Password</label> <div class=\"control\"> <input type=\"password\" name=\"password\" value=\"\" id=\"password\" class=\"input\" placeholder=\"Password\"/> </div> </div>"

	signInButton = "<button type=\"submit\" id=\"signin\" class=\"button is-primary\">Sign in</button>"

	forgottenDropdown = "<div class=\"dropdown is-hoverable\"> <button type=\"button\" class=\"button is-info\"> I have forgotten ! </button> <div class=\"dropdown-menu\"> <div class=\"dropdown-content\"> <a class=\"dropdown-item\" href=\"/forgottenEmail\">my email</a> <a class=\"dropdown-item\" href=\"/forgottenPassword\">my password</a> </div> </div> </div>"

	// Play wrote checked=&quot;true&quot;; Go writes the plain quote (see the header).
	checkedBox = "<input type=\"checkbox\" name=\"remember\" id=\"remember\" value=\"true\" checked=\"true\"> Remember me </label>"

	uncheckedBox = "<input type=\"checkbox\" name=\"remember\" id=\"remember\" value=\"true\" > Remember me </label>"

	resendLink = "<a class=\"button is-warning\" href=\"/confirmation/"
)

// ~~~~~~~~~~~~ the page without a failed POST

func TestTheLoginPageOfAnAnonymousVisitorHasNoAlertAndNoResendLink(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/login")
	h.AssertStatus(response, 200)
	body := h.Markup(response)

	h.AssertContains(loginHeader, body)
	assertWholeForm(t, h, body)
	// The checkbox is written without the attribute: flash.remember is absent
	h.AssertContains(uncheckedBox, body)
	h.AssertNotContains("checked=", body)
	h.AssertContains("</form>", body)
	// Secure is the controller, so Login is the active nav item and Signup sits next to it
	h.AssertContains("<a class=\"navbar-item is-active\" href=\"/login\">Login</a> <a class=\"navbar-item\" href=\"/signup\">Signup</a>", body)
	h.AssertNotContains("notification is-danger", body)
	h.AssertNotContains("Resend me a confirmation email", body)
}

// ~~~~~~~~~~~~ the three refusals of Profile.Security.authenticate()

func TestABadPasswordIsRefusedAndKeepsTheRememberBoxChecked(t *testing.T) {
	h := apptest.New(t)

	failed := failedLogin(t, h, "username", "bob@domain.com", "password", "wrong", "remember", "true")
	flash := h.Flash(failed)
	if flash["errorDetail"] != "Bad email or bad password" {
		t.Errorf("expected errorDetail=Bad email or bad password, got %v", flash)
	}
	if flash["username"] != "bob@domain.com" {
		t.Errorf("expected flash.username to be the submitted address, got %v", flash)
	}
	if flash["password"] != "wrong" {
		t.Errorf("expected flash.password to be the submitted password, got %v", flash)
	}

	body := loginPageAfterFailure(t, h, failed)
	assertDetail(t, h, "Bad email or bad password", body)
	assertWholeForm(t, h, body)
	// flash.remember is "true" -> the ternary writes the attribute
	h.AssertContains(checkedBox, body)
	h.AssertNotContains("Resend me a confirmation email", body)
}

func TestARememberFieldOfFalseStillChecksTheBoxBecauseAStringIsTruthy(t *testing.T) {
	h := apptest.New(t)

	failed := failedLogin(t, h, "username", "bob@domain.com", "password", "wrong", "remember", "false")
	if got := h.Flash(failed)["remember"]; got != "false" {
		t.Errorf("expected flash.remember=false, got %q", got)
	}

	body := loginPageAfterFailure(t, h, failed)
	assertDetail(t, h, "Bad email or bad password", body)
	h.AssertContains(checkedBox, body)
}

func TestAnInactiveAccountIsRefusedWithoutConfirmationLink(t *testing.T) {
	h := apptest.New(t)
	setUserActive(t, h, "bob@domain.com", false)

	failed := failedLogin(t, h, "username", "bob@domain.com", "password", "secret", "remember", "true")
	if got := h.Flash(failed)["errorDetail"]; got != "This account is not active" {
		t.Errorf("expected errorDetail=This account is not active, got %v", h.Flash(failed))
	}

	body := loginPageAfterFailure(t, h, failed)
	assertDetail(t, h, "This account is not active", body)
	h.AssertContains(checkedBox, body)
	h.AssertNotContains("Resend me a confirmation email", body)
}

func TestAnUnconfirmedAccountOffersTheResendConfirmationLinkAndLeavesTheBoxUnchecked(t *testing.T) {
	h := apptest.New(t)
	setUserConfirmed(t, h, "bob@domain.com", false)

	// No remember field at all -> flash.remember absent -> the unchecked branch of the ternary
	failed := failedLogin(t, h, "username", "bob@domain.com", "password", "secret")
	flash := h.Flash(failed)
	if flash["errorDetail"] != "This account is not confirmed" {
		t.Errorf("expected errorDetail=This account is not confirmed, got %v", flash)
	}
	if _, ok := flash["remember"]; ok {
		t.Errorf("expected flash.remember to be absent, got %v", flash)
	}

	body := loginPageAfterFailure(t, h, failed)
	assertDetail(t, h, "This account is not confirmed", body)
	h.AssertContains(uncheckedBox, body)

	// authenticate() stores a new uuid on the account and puts it in the flash, so the link the template
	// writes carries exactly that uuid: @{forum.Users.resendConfirmation(uuid)}
	uuid := userByEmail(t, h, "bob@domain.com").UUID
	if uuid == "" {
		t.Fatalf("expected a uuid on the account, got empty")
	}
	if flash["notconfirmed"] != uuid {
		t.Errorf("expected flash.notconfirmed=%s, got %v", uuid, flash)
	}
	h.AssertContains(resendLink+uuid+"\">Resend me a confirmation email</a>", body)
}

func TestTheResendConfirmationLinkOfTheLoginPageSendsTheWelcomeMailAgain(t *testing.T) {
	h := apptest.New(t)
	setUserConfirmed(t, h, "bob@domain.com", false)

	failed := failedLogin(t, h, "username", "bob@domain.com", "password", "secret")
	uuid := h.Flash(failed)["notconfirmed"]
	h.AssertContains(resendLink+uuid+"\">Resend me a confirmation email</a>", loginPageAfterFailure(t, h, failed))

	// GET /confirmation/{uuid} is forum.Users.resendConfirmation, which mails and then redirects
	h.ClearCookies()
	response := h.Get("/confirmation/" + uuid)
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	h.AssertSuccessAlert("Please check your emails ...", h.Markup(h.Get("/login")))
}

// ~~~~~~~~~~~~ a successful login

func TestASuccessfulLoginRedirectsToTheHomeRootAndStoresTheSession(t *testing.T) {
	h := apptest.New(t)

	response := h.Post("/login", "username", "admin@domain.com", "password", "secret")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/")
	if got := h.SessionUsername(response); got != "admin@domain.com" {
		t.Errorf("expected session.username=admin@domain.com, got %q", got)
	}
	// Play set PLAY_SESSION; the rewrite carries the session under the session.name key (deviation)
	if h.Cookie(response, h.Cfg.SessionName) == nil {
		t.Errorf("expected a %s cookie, got %v", h.Cfg.SessionName, h.Cookies(response))
	}

	// Application.index renders the welcome flash the secure module wrote on authentication
	h.AssertSuccessAlert("Welcome back Admin !", h.Markup(h.Get("/")))
}

func TestASuccessfulLoginWithRememberMeSetsTheRememberMeCookie(t *testing.T) {
	h := apptest.New(t)

	response := h.Post("/login", "username", "admin@domain.com", "password", "secret", "remember", "true")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/")
	if h.Cookie(response, "rememberme") == nil {
		t.Errorf("expected a rememberme cookie, got %v", h.Cookies(response))
	}
}

// ~~~~~~~~~~~~ helpers

// failedLogin is LoginPageTest.failedLogin(): POST /login, which fails and redirects to /login. The flash
// of the response is what the page the redirect points at reads, so the caller keeps the Response.
func failedLogin(t *testing.T, h *apptest.Harness, fields ...string) *apptest.Response {
	t.Helper()
	response := h.Post("/login", fields...)
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	if got := h.Flash(response)["error"]; got != "Oops, unknown email or password." {
		t.Fatalf("expected flash error=Oops, unknown email or password., got %v", h.Flash(response))
	}
	return response
}

// loginPageAfterFailure is LoginPageTest.loginPage(): the login page the redirect points at.
func loginPageAfterFailure(t *testing.T, h *apptest.Harness, failed *apptest.Response) string {
	t.Helper()
	h.AssertStatus(failed, 302)
	return h.Markup(h.Get("/login"))
}

// assertDetail is LoginPageTest.assertDetail(): the detail above the fields, and the module's own message
// in main.html's error box.
func assertDetail(t *testing.T, h *apptest.Harness, detail, body string) {
	t.Helper()
	h.AssertContains("<div class=\"notification is-danger\"> "+detail+" </div>", body)
	h.AssertErrorAlert("Oops, unknown email or password.", body)
}

// assertWholeForm is LoginPageTest.assertWholeForm(). #{authenticityToken /} writes a random token after
// the opening <form>, so the form is asserted piece by piece. Play's token is hex (Codec.UUID().substring);
// gorilla's is base64 of 32 random bytes, so the character class is Go's own (deviation).
func assertWholeForm(t *testing.T, h *apptest.Harness, body string) {
	t.Helper()
	h.AssertContains(openForm, body)
	h.AssertMatchesRaw(`<input type="hidden" name="authenticity_token" value="[A-Za-z0-9+/=]+"/>`, body)
	h.AssertContains(emailField, body)
	h.AssertContains(passwordField, body)
	h.AssertContains(signInButton, body)
	h.AssertContains(forgottenDropdown, body)
}

// setUserConfirmed flips User.confirmed, the state LoginPageTest reaches by saving the row.
func setUserConfirmed(t *testing.T, h *apptest.Harness, email string, confirmed bool) {
	t.Helper()
	user := userByEmail(t, h, email)
	if err := h.DB.Model(&models.User{ID: user.ID}).Update("confirmed", models.Bit(confirmed)).Error; err != nil {
		t.Fatalf("set %s confirmed: %v", email, err)
	}
}
