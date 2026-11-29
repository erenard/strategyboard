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
//   - request.routeArgs.forumId becomes Ctx.ForumID. Zero is Play's "no forumId", which falls back to
//     Category id 2, exactly as Profile.Security.check() does.
//
// renderArgs.accessLevel is pinned through Ctx.AccessLevel(): check() stores it before it compares, so
// a refused profile still reports the level of the Permission row it read (Play.java line 116).
package suites_test

import (
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/auth"
	"strategyboard/internal/models"
)

// ~~~~~~~~~~~~ tags/secure/isConnected.tag

func TestSecureIsConnectedRendersTheBodyOfALoggedInAccount(t *testing.T) {
	h := apptest.New(t)
	ctx := h.PageCtx("bob@domain.com", "/forums", "forum.Forums")

	if !ctx.IsConnected() {
		t.Errorf("bob is a real account, so isConnected must render its body")
	}
}

func TestSecureIsConnectedRendersNothingForTheAnonymousAccount(t *testing.T) {
	// Profile.Security.connected() turns Profile.ANONYMOUS_EMAIL into null, so the anonymous row is
	// not "connected" even though it is a real User row.
	h := apptest.New(t)
	ctx := h.PageCtx("anonymous@domain.com", "/forums", "forum.Forums")

	assertText(t, ctx.User.Email, h.Cfg.AnonymousEmail)
	if ctx.IsConnected() {
		t.Errorf("the anonymous address must not render the body")
	}
}

func TestSecureIsConnectedRendersNothingWhenNobodyIsLogged(t *testing.T) {
	h := apptest.New(t)
	ctx := h.NobodyCtx("/forums", "forum.Forums")

	if ctx.IsConnected() {
		t.Errorf("no session username means no body")
	}
}

// ~~~~~~~~~~~~ tags/secure/checkNot.tag

func TestSecureCheckNotRendersTheBodyWhenTheProfileIsRefused(t *testing.T) {
	h := apptest.New(t)
	ctx := h.PageCtx("bob@domain.com", "/admin", "admin.AdminCategories")

	if !ctx.NotProfile(auth.ProfileAdministrator) {
		t.Errorf("the General group is not an admin one, so checkNot must render its body")
	}
}

func TestSecureCheckNotRendersNothingForAnAdministrator(t *testing.T) {
	h := apptest.New(t)
	ctx := h.PageCtx("admin@domain.com", "/admin", "admin.AdminCategories")

	assertBool(t, ctx.HasProfile(auth.ProfileAdministrator), true)
	assertCount(t, ctx.AccessLevel(), models.AccessAdministrate)
	assertBool(t, ctx.NotProfile(auth.ProfileAdministrator), false)
}

func TestSecureCheckNotUsesThePermissionOfTheDefaultCategoryWhenTheRouteHasNoForumId(t *testing.T) {
	h := apptest.New(t)
	// Category.findById(2) is mainCategory, and the General group holds postMain (3) there.
	ctx := h.PageCtx("bob@domain.com", "/forums", "forum.Forums")

	// replyer (2) <= 3 -> granted, so checkNot renders nothing
	assertBool(t, ctx.HasProfile(auth.ProfileReplyer), true)
	assertCount(t, ctx.AccessLevel(), models.AccessPost)
	assertBool(t, ctx.NotProfile(auth.ProfileReplyer), false)

	// moderator (4) > 3 -> refused
	assertBool(t, ctx.NotProfile(auth.ProfileModerator), true)
	assertCount(t, ctx.AccessLevel(), models.AccessPost)

	// a profile that matches none of the four names keeps permissionLevel at administrate
	assertBool(t, ctx.NotProfile("wizard"), true)
	assertCount(t, ctx.AccessLevel(), models.AccessPost)
}

func TestSecureCheckNotUsesThePermissionOfTheForumNamedByTheRoute(t *testing.T) {
	h := apptest.New(t)

	// modoForum1 belongs to moderatorsCategory, whose General group has no permission at all, so Bob
	// fails; Moderator has postModerators (3) on that category and passes.
	modo := h.PageCtx("modo@domain.com", "/forums/3", "forum.Forums")
	modo.ForumID = 3
	assertBool(t, modo.HasProfile(auth.ProfilePoster), true)
	assertCount(t, modo.AccessLevel(), models.AccessPost)
	assertBool(t, modo.NotProfile(auth.ProfilePoster), false)

	bob := h.PageCtx("bob@domain.com", "/forums/3", "forum.Forums")
	bob.ForumID = 3
	assertBool(t, bob.NotProfile(auth.ProfilePoster), true)
	// The General group's only row on moderatorsCategory is view (1), which is below poster (3).
	assertCount(t, bob.AccessLevel(), models.AccessView)
}

func TestSecureCheckNotRendersTheBodyWhenNobodyIsLogged(t *testing.T) {
	h := apptest.New(t)
	ctx := h.NobodyCtx("/forums", "forum.Forums")

	assertBool(t, ctx.NotProfile(auth.ProfileAdministrator), true)
	assertCount(t, ctx.AccessLevel(), 0)
}

// ~~~~~~~~~~~~ assertions

// assertBool is Assert.assertEquals(expected, actual) for a tag condition.
func assertBool(t *testing.T, got, want bool) {
	t.Helper()
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}
