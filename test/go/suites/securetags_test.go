// The secure tags: test/SecureTagsTest.java, which renders modules/secure/app/views/tags/secure/
// isConnected.tag and checkNot.tag directly. Nothing in the application calls them - the module's own
// check.tag inlines its own condition and never delegates - so the Java suite reached them through
// TemplateLoader with a hand-built args map.
//
// The Go counterparts are the predicates the templates read: web.Ctx.IsConnected() is
// Profile.Security.isConnected(), and HasProfile / NotProfile are Profile.Security.check(profile) seen
// from a template that renders its body when the profile is granted or refused. A #{doBody /} block is
// a templ block guarded by the same predicate, so the assertions pin the predicate instead of the body
// the tag printed, and the two directions of each tag are the two directions of the block.
//
// args map -> context:
//   - viewArgs(username, path) becomes apptest.Harness.PageCtx, and an empty session.username becomes
//     apptest.Harness.NobodyCtx, which PageCtx cannot express because it looks the address up.
//   - _arg becomes the profile name passed to the predicate: auth.ProfileAdministrator etc., the same
//     strings conf/routes writes into @Check.
//
// The cases that graded a profile through request.routeArgs.forumId - the Permission row of that forum's
// category, and Play's hardcoded Category id 2 fallback - went with the forum feature, and so did
// renderArgs.accessLevel, which only reported the level those rows carried. What is left is the collapse:
// an address that resolves, the Admin group, and the two profiles above VIEWER.
package suites_test

import (
	"testing"

	"strategyboard/src/auth"
	"strategyboard/test/go/apptest"
)

// ~~~~~~~~~~~~ tags/secure/isConnected.tag

func TestSecureIsConnectedRendersTheBodyOfALoggedInAccount(t *testing.T) {
	h := apptest.New(t)
	ctx := h.PageCtx("bob@domain.com", "/users", "forum.Users")

	if !ctx.IsConnected() {
		t.Errorf("bob is a real account, so isConnected must render its body")
	}
}

func TestSecureIsConnectedRendersNothingForTheAnonymousAccount(t *testing.T) {
	// Profile.Security.connected() turns Profile.ANONYMOUS_EMAIL into null, so the anonymous row is
	// not "connected" even though it is a real User row.
	h := apptest.New(t)
	ctx := h.PageCtx("anonymous@domain.com", "/users", "forum.Users")

	assertText(t, ctx.User.Email, h.Cfg.AnonymousEmail)
	if ctx.IsConnected() {
		t.Errorf("the anonymous address must not render the body")
	}
}

func TestSecureIsConnectedRendersNothingWhenNobodyIsLogged(t *testing.T) {
	h := apptest.New(t)
	ctx := h.NobodyCtx("/users", "forum.Users")

	if ctx.IsConnected() {
		t.Errorf("no session username means no body")
	}
}

// ~~~~~~~~~~~~ tags/secure/checkNot.tag

func TestSecureCheckNotRendersTheBodyWhenTheProfileIsRefused(t *testing.T) {
	h := apptest.New(t)
	ctx := h.PageCtx("bob@domain.com", "/admin", "admin.AdminUsers")

	if !ctx.NotProfile(auth.ProfileAdministrator) {
		t.Errorf("the General group is not an admin one, so checkNot must render its body")
	}
	if !ctx.NotProfile(auth.ProfileModerator) {
		t.Errorf("a profile above VIEWER needs the Admin group, so checkNot must render its body")
	}
}

func TestSecureCheckNotRendersNothingForAnAdministrator(t *testing.T) {
	h := apptest.New(t)
	ctx := h.PageCtx("admin@domain.com", "/admin", "admin.AdminUsers")

	assertBool(t, ctx.HasProfile(auth.ProfileAdministrator), true)
	assertBool(t, ctx.HasProfile(auth.ProfileModerator), true)
	assertBool(t, ctx.NotProfile(auth.ProfileAdministrator), false)
	assertBool(t, ctx.NotProfile(auth.ProfileModerator), false)
}

func TestSecureCheckNotGrantsViewerAndLoggedToAnyResolvedAddress(t *testing.T) {
	h := apptest.New(t)

	// VIEWER is the anonymous bootstrap's own profile, so it grants whatever the bootstrap resolves -
	// including the Anonymous row - and LOGGED asks only that an address resolves.
	bob := h.PageCtx("bob@domain.com", "/users", "forum.Users")
	assertBool(t, bob.HasProfile(auth.ProfileViewer), true)
	assertBool(t, bob.HasProfile(auth.ProfileLogged), true)

	anonymous := h.PageCtx("anonymous@domain.com", "/users", "forum.Users")
	assertBool(t, anonymous.HasProfile(auth.ProfileViewer), true)
	assertBool(t, anonymous.HasProfile(auth.ProfileLogged), true)
}

func TestSecureCheckNotRendersTheBodyWhenNobodyIsLogged(t *testing.T) {
	h := apptest.New(t)
	ctx := h.NobodyCtx("/users", "forum.Users")

	for _, profile := range []string{auth.ProfileViewer, auth.ProfileLogged, auth.ProfileModerator,
		auth.ProfileAdministrator} {
		assertBool(t, ctx.NotProfile(profile), true)
	}
}

// ~~~~~~~~~~~~ assertions

// assertBool is Assert.assertEquals(expected, actual) for a tag condition.
func assertBool(t *testing.T, got, want bool) {
	t.Helper()
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}
