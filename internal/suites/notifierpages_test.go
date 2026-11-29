// The notifier suite: test/NotifierTemplatesTest.java, app/views/Notifier/welcome.txt and
// app/views/Notifier/sendPassword.txt, plus the confirmation route the link in the welcome body points at.
//
// Java reached the template through play.mvc.Mailer, which derived the template name from the calling
// method and rendered it with the locals of that call, and captured the built Email with
// Mail.useMailSystem(new CapturingMailSystem()) because conf/application.conf sets mail.smtp=mock. Go has
// no template for these two bodies: internal/mail writes them as format strings, byte for byte, and the
// harness wires a mail.Mock in place of the SMTP transport (apptest.Harness.Mail). So the subject, the
// recipient and the body are read from the captured Message instead of from an Email plus a second render
// of the template, and the two agree on the uuid and the password they carry exactly as Java's did.
//
// The welcome body carries @@{forum.Users.confirmRegistration(uuid)}, the absolute form of
// GET /signup/{uuid}, so one case follows that link and one follows a uuid of an account that does not
// exist: both sides of notFoundIfNull() in forum.Users.confirmRegistration.
package suites_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// welcomeBody is welcome.txt: the greeting, the absolute confirmation link, the closing line. The space
// after the name and the absence of a trailing newline are what the template carries.
const welcomeBody = "Hey Bob, \n\nPlease confirm your registration by clicking on http://localhost/signup/abc-123\n\nThank !"

// passwordBody is sendPassword.txt, with the same trailing-space and no-final-newline shape.
const passwordBody = "Hey Moderator, \n\nHere is your new password aNewPassword\n\nThank !"

func TestWelcomeMailCarriesTheConfirmationLinkOfTheUuid(t *testing.T) {
	h := apptest.New(t)
	user := mustUser(t, h.Store, "bob@domain.com")
	user.UUID = "abc-123"
	saveUser(t, h, user)

	if err := sendWelcome(t, h, user, "http://localhost/signup/abc-123"); err != nil {
		t.Fatalf("Notifier.welcome failed: %v", err)
	}

	sent := h.Mail.Sent()
	if len(sent) != 1 {
		t.Fatalf("expected 1 message, got %d", len(sent))
	}
	if got := sent[0].Subject; got != "Welcome Bob" {
		t.Errorf("subject: got %q", got)
	}
	if got := sent[0].To; got != "bob@domain.com" {
		t.Errorf("recipient: got %q", got)
	}
	if got := sent[0].Body; got != welcomeBody {
		t.Errorf("body: got %q want %q", got, welcomeBody)
	}
}

func TestSendPasswordMailCarriesTheNewPassword(t *testing.T) {
	h := apptest.New(t)
	user := mustUser(t, h.Store, "modo@domain.com")

	if err := sendPassword(t, h, user, "aNewPassword"); err != nil {
		t.Fatalf("Notifier.sendPassword failed: %v", err)
	}

	sent := h.Mail.Sent()
	if len(sent) != 1 {
		t.Fatalf("expected 1 message, got %d", len(sent))
	}
	if got := sent[0].Subject; got != "Reset password Moderator" {
		t.Errorf("subject: got %q", got)
	}
	if got := sent[0].To; got != "modo@domain.com" {
		t.Errorf("recipient: got %q", got)
	}
	if got := sent[0].Body; got != passwordBody {
		t.Errorf("body: got %q want %q", got, passwordBody)
	}
}

func TestTheRegistrationPageOfTheLinkInTheWelcomeBodyConfirmsTheAccount(t *testing.T) {
	h := apptest.New(t)
	user := mustUser(t, h.Store, "anonymous@domain.com")
	user.Confirmed = false
	user.UUID = "dead-beef"
	saveUser(t, h, user)

	if err := sendWelcome(t, h, user, "http://localhost/signup/dead-beef"); err != nil {
		t.Fatalf("Notifier.welcome failed: %v", err)
	}
	sent := h.Mail.Sent()
	if len(sent) != 1 {
		t.Fatalf("expected 1 message, got %d", len(sent))
	}
	if !strings.Contains(sent[0].Body, "http://localhost/signup/dead-beef") {
		t.Errorf("the body must carry the link the user clicks: %q", sent[0].Body)
	}

	// GET /signup/{uuid} is forum.Users.confirmRegistration. It greets the account and then calls
	// login(), which redirects to /login, and the flash lands on that page.
	h.ClearCookies()
	response := h.Get("/signup/dead-beef")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, "/login")

	after := mustUser(t, h.Store, "anonymous@domain.com")
	if !after.Confirmed {
		t.Errorf("the account must be confirmed: %v", after.Confirmed)
	}
	h.AssertSuccessAlert("Welcome Anonymous !", h.Markup(h.Get("/login")))
}

func TestAnUnknownUuidInWelcomeBodyNotFoundsTheConfirmationRoute(t *testing.T) {
	h := apptest.New(t)

	// notFoundIfNull() renders errors/404.html, whose subtitle says what was searched for.
	h.ClearCookies()
	response := h.Get("/signup/noSuchUuid")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ mail helpers

// sendWelcome is Notifier.welcome(user): the confirmation mail whose link is the absolute url of
// GET /signup/{uuid}. Java's @@{forum.Users.confirmRegistration(uuid)} resolved against the request host,
// which in a functional test is localhost.
func sendWelcome(t *testing.T, h *apptest.Harness, user *models.User, link string) error {
	t.Helper()
	return h.Server.App.Services.Mail.Welcome(context.Background(), user.Name, user.Email, user.UUID, link)
}

// sendPassword is Notifier.sendPassword(user, password).
func sendPassword(t *testing.T, h *apptest.Harness, user *models.User, password string) error {
	t.Helper()
	return h.Server.App.Services.Mail.SendPassword(context.Background(), user.Name, user.Email, password)
}

// saveUser writes a fixture row back, the counterpart of user.save().
func saveUser(t *testing.T, h *apptest.Harness, user *models.User) {
	t.Helper()
	if err := h.Store.SaveUser(user); err != nil {
		t.Fatalf("save user %d: %v", user.ID, err)
	}
}
