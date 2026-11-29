// The user-page suites: test/UsersPageTest.java, app/views/forum/Users/*.html - index.html, show.html,
// forgottenEmail.html, forgottenPassword.html, signup.html and profile.html, in both directions of every
// conditional.
//
// showRecentGames's #{else}Anonymous branch is not exercised here either: User.getRecentsGames() selects
// games through PlayedGameScore, so every listed game has a score and PlayedGame.getWinner() never answers
// nil. The false branch is asserted absent instead.
//
// Every case that changes Bob's password or email is its own harness: apptest.New re-seeds data.yml, which
// is what BaseFunctionalTest.loadFixtures() does before each Java case.
package suites_test

import (
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"strategyboard/internal/apptest"
	"strategyboard/internal/auth"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
)

// secretHash is BaseUsersPageTest's SECRET_HASH: Codec.hexMD5("secret").
const secretHash = "5ebe2294ecd0e0f08eab7690d2a6ee69"

// ~~~~~~~~~~~~ index.html

func TestUsersIndexCountsUsersPlurallyAndListsTheirTotals(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	resp := h.Get("/users")
	h.AssertStatus(resp, 200)
	body := h.Markup(resp)

	h.AssertPageHeader(body, "Members", "3 users")
	rows := h.TableRows(body)
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<td class=\"main\"> <a href=\"/users/1\">Admin</a> </td> <td class=\"main\"> 2 </td>"+
		" <td class=\"main\"> 2 </td> <td class=\"infos\"> 0 </td>", rows[0])
	h.AssertContains("<td class=\"main\"> <a href=\"/users/3\">Bob</a> </td> <td class=\"main\"> 1 </td>"+
		" <td class=\"main\"> 1 </td> <td class=\"infos\"> 0 </td>", rows[1])
	h.AssertContains("<td class=\"main\"> <a href=\"/users/2\">Moderator</a> </td> <td class=\"main\"> 3 </td>"+
		" <td class=\"main\"> 3 </td> <td class=\"infos\"> 0 </td>", rows[2])

	// #{pagination ...}: nbPages == 1 at the configured pageSize, so the tag renders nothing.
	if block := h.PaginationBlock(body); block != "" {
		t.Errorf("expected no pagination at pageSize 10, got %s", block)
	}

	// User.findAllActive only counts users that posted or scored, so Anonymous is not listed.
	h.AssertNotContains(">Anonymous</a>", body)
	h.AssertSuccessAlert("Welcome back Admin !", body)
}

func TestUsersIndexPaginatesWhenUsersExceedPageSize(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()
	h.PageSize(2)

	firstPage := h.Markup(h.Get("/users"))
	h.AssertPageHeader(firstPage, "Members", "3 users")
	h.AssertContains("<nav class=\"pagination\"> <ul class=\"pagination-list\">"+
		" <li><a class=\"pagination-link is-current\" href=\"#\">1</a></li>"+
		" <li><a class=\"pagination-link\" href=\"/users?page=2\">2</a></li> </ul> </nav>",
		h.PaginationBlock(firstPage))
	rows := h.TableRows(firstPage)
	if len(rows) != 2 {
		t.Fatalf("expected 2 rows on the first page, got %d", len(rows))
	}
	h.AssertContains(">Admin</a>", firstPage)
	h.AssertContains(">Bob</a>", firstPage)
	h.AssertNotContains(">Moderator</a>", firstPage)

	secondPage := h.Markup(h.Get("/users?page=2"))
	h.AssertContains("<nav class=\"pagination\"> <ul class=\"pagination-list\">"+
		" <li><a class=\"pagination-link\" href=\"/users?page=1\">1</a></li>"+
		" <li><a class=\"pagination-link is-current\" href=\"#\">2</a></li> </ul> </nav>",
		h.PaginationBlock(secondPage))
	rows = h.TableRows(secondPage)
	if len(rows) != 1 {
		t.Fatalf("expected 1 row on the second page, got %d", len(rows))
	}
	h.AssertContains(">Moderator</a>", rows[0])

	// Past the last page: #{if _page == i} is false for every page number, and #{list} is empty.
	thirdPage := h.Markup(h.Get("/users?page=3"))
	h.AssertContains("<nav class=\"pagination\"> <ul class=\"pagination-list\">"+
		" <li><a class=\"pagination-link\" href=\"/users?page=1\">1</a></li>"+
		" <li><a class=\"pagination-link\" href=\"/users?page=2\">2</a></li> </ul> </nav>",
		h.PaginationBlock(thirdPage))
	// main.html marks its own nav item, so only the pagination is checked.
	if block := h.PaginationBlock(thirdPage); block == "" || h.Count("is-current", block) != 0 {
		t.Errorf("expected no is-current past the last page, got %s", block)
	}
	if rows := h.TableRows(thirdPage); len(rows) != 0 {
		t.Errorf("expected no rows past the last page, got %v", rows)
	}
}

func TestUsersIndexCountsASingleUserInSingular(t *testing.T) {
	h := apptest.New(t)
	setUserActive(t, h, "admin@domain.com", false)
	setUserActive(t, h, "modo@domain.com", false)
	h.Login("bob@domain.com", "secret")

	body := h.Markup(h.Get("/users"))
	// #{pluralize size:nbUsers, word:'user'} singular branch.
	h.AssertPageHeader(body, "Members", "1 user")
	rows := h.TableRows(body)
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	h.AssertContains(">Bob</a>", rows[0])
	if block := h.PaginationBlock(body); block != "" {
		t.Errorf("expected no pagination for one user, got %s", block)
	}
}

func TestUsersIndexShowsTheGamesColumnOfAUserWithScores(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	seedGameForUser(t, h, "bob@domain.com", 12, 3)
	h.LoginAdmin()

	rows := h.TableRows(h.Markup(h.Get("/users")))
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows, got %d", len(rows))
	}
	h.AssertContains("<a href=\"/users/3\">Bob</a> </td> <td class=\"main\"> 1 </td> <td class=\"main\"> 1 </td>"+
		" <td class=\"infos\"> 1 </td>", rows[1])
	h.AssertContains("<a href=\"/users/1\">Admin</a> </td> <td class=\"main\"> 2 </td> <td class=\"main\"> 2 </td>"+
		" <td class=\"infos\"> 0 </td>", rows[0])
}

// ~~~~~~~~~~~~ show.html

func TestUserPageOmitsBothSectionsForAUserWithoutPostsOrGames(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get("/users/4"))
	h.AssertPageHeader(body, "Anonymous", "0 games, 0 posts in 0 topics")
	h.AssertContains("<nav class=\"breadcrumb\"> <ul> <li><a href=\"/users\">Members</a></li>"+
		" <li class=\"is-active\">Anonymous</li> </ul> </nav>", body)
	// #{if user.recentsGames} and #{if user.recentsPosts} are both empty lists.
	h.AssertNotContains("<h3>Recents games ...</h3>", body)
	h.AssertNotContains("<h3>Recents posts ...</h3>", body)
	h.AssertNotContains("message-body", body)
	h.AssertNotContains("<th>Won by</th>", body)
}

func TestUserPageShowsOnlyThePostsSectionForAUserWithoutGames(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get("/users/3"))
	h.AssertPageHeader(body, "Bob", "0 games, 1 post in 1 topic")
	h.AssertNotContains("<h3>Recents games ...</h3>", body)
	h.AssertNotContains("<th>Won by</th>", body)
	h.AssertContains("<h3>Recents posts ...</h3>", body)

	// #{showPost arg:post, showTopic:true /}: the tag's #{if _showTopic} branch.
	h.AssertContains("Posted in <a href=\"/forums/1/topics/1\">mainForum1 - Topic Normal</a>", body)
	h.AssertContains("First post of the normal topic.", body)
	h.AssertContains("<a href=\"/users/3\">Bob</a> 1 post </div>", body)
}

func TestUserPageShowsTheGamesTableWhenTheUserHasPlayedGames(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	seedGameForUser(t, h, "bob@domain.com", 12, 3)
	h.Login("bob@domain.com", "secret")

	body := h.Markup(h.Get("/users/3"))
	// #{pluralize} singular branches for game, post and topic.
	h.AssertPageHeader(body, "Bob", "1 game, 1 post in 1 topic")

	// #{if user.recentsGames} true branch.
	h.AssertContains("<h3>Recents games ...</h3>", body)
	rows := h.TableRows(body)
	if len(rows) != 1 {
		t.Fatalf("expected 1 game row, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<td>3 days ago</td> <td><img src=\"/images/openttd/high_speed_train.gif\""+
		" alt=\"scenarioTrain\" align=\"middle\" class=\"train_icon\"> HighSpeed Scenario</td>", rows[0])
	// #{if playedGame.winner} true branch; the #{else} branch is unreachable through this query.
	h.AssertContains("<td> <a href=\"/users/3\">Bob</a> with 12 points </td>", rows[0])
	h.AssertNotContains(">Anonymous<", body)

	h.AssertContains("<h3>Recents posts ...</h3>", body)
	h.AssertContains("Posted in <a href=\"/forums/1/topics/1\">mainForum1 - Topic Normal</a>", body)
}

func TestUserPageExcludesPostsMadeOnHiddenTopics(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	seedGameForUser(t, h, "bob@domain.com", 12, 3)
	seedPostForUser(t, h, "bob@domain.com", 3, "Post on the hidden topic", "Hidden topic content.", 1)
	h.Login("bob@domain.com", "secret")

	body := h.Markup(h.Get("/users/3"))
	// The counters include the hidden post, the recent list does not: getRecentsPosts() filters
	// topic.hidden = false while getPostsCount() and getTopicsCount() do not.
	h.AssertPageHeader(body, "Bob", "1 game, 2 posts in 2 topics")
	h.AssertContains("<h3>Recents posts ...</h3>", body)
	h.AssertContains("Posted in <a href=\"/forums/1/topics/1\">mainForum1 - Topic Normal</a>", body)
	h.AssertNotContains("Topic Hidden", body)
	h.AssertNotContains("/forums/1/topics/3", body)
	if got := h.Count("Posted in", body); got != 1 {
		t.Errorf("expected 1 Posted in, got %d", got)
	}
}

func TestUnknownUserPageIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	resp := h.Get("/users/999")
	h.AssertStatus(resp, 404)
	body := h.Markup(resp)
	h.AssertPageHeader(body, "Forbidden", "The forum, topic, or post you search does not exist !")
	h.AssertContains("Please go back to the <a href=\"/\">home page</a>.", body)
}

// ~~~~~~~~~~~~ forgottenEmail.html

func TestForgottenEmailFormHasNoErrorClassOnAPlainGet(t *testing.T) {
	h := apptest.New(t)

	body := h.Markup(h.Get("/forgottenEmail"))
	h.AssertPageHeader(body, "Email retrieval", "Please enter your pseudo and password.")
	h.AssertField(body, "pseudo", "Username ", "")
	h.AssertField(body, "password", "Password ", "")
	h.AssertNotContains("help is-danger", body)
	h.AssertContains("<button type=\"submit\" class=\"button is-info\" >Show my email</button>", body)
	h.AssertContains("<form id=\"userform\" action=\"/forgottenEmail\" method=\"POST\"", body)
}

func TestForgottenEmailKeepsTheRequiredErrorsOfEmptyFields(t *testing.T) {
	h := apptest.New(t)
	// The form must be fetched first: an anonymous POST has no CSRF token to carry, and Play intercepted
	// it through the secure module.
	h.Get("/forgottenEmail")

	resp := h.Post("/forgottenEmail", "pseudo", "", "password", "")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forgottenEmail")
	if got := h.ErrorMessage(resp, "pseudo"); got != "validation.required" {
		t.Errorf("pseudo: expected validation.required, got %q", got)
	}
	if got := h.ErrorMessage(resp, "password"); got != "validation.required" {
		t.Errorf("password: expected validation.required, got %q", got)
	}

	body := h.Markup(h.Get("/forgottenEmail"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "pseudo", "Username ", "Required")
	h.AssertField(body, "password", "Password ", "Required")
}

func TestForgottenEmailRejectsAWrongPassword(t *testing.T) {
	h := apptest.New(t)
	h.Get("/forgottenEmail")

	resp := h.Post("/forgottenEmail", "pseudo", "Bob", "password", "nope")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forgottenEmail")
	h.AssertFlashValue(resp, "error", "Incorrect pseudo or password !")

	// No validation error, so every field keeps the false branch of #{ifError}.
	body := h.Markup(h.Get("/forgottenEmail"))
	h.AssertErrorAlert("Incorrect pseudo or password !", body)
	h.AssertField(body, "pseudo", "Username ", "")
	h.AssertField(body, "password", "Password ", "")
}

func TestForgottenEmailRejectsAnUnknownPseudo(t *testing.T) {
	h := apptest.New(t)
	h.Get("/forgottenEmail")

	resp := h.Post("/forgottenEmail", "pseudo", "Nobody", "password", "secret")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forgottenEmail")
	h.AssertFlashValue(resp, "error", "Incorrect pseudo or password !")

	body := h.Markup(h.Get("/forgottenEmail"))
	h.AssertErrorAlert("Incorrect pseudo or password !", body)
	h.AssertNotContains("help is-danger", body)
}

func TestForgottenEmailRevealsTheEmailOnTheLoginPage(t *testing.T) {
	h := apptest.New(t)
	h.Get("/forgottenEmail")

	resp := h.Post("/forgottenEmail", "pseudo", "Bob", "password", "secret")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/login")
	h.AssertFlashValue(resp, "success", "Your email is bob@domain.com")
	h.AssertFlashValue(resp, "email", "bob@domain.com")

	h.AssertSuccessAlert("Your email is bob@domain.com", h.Markup(h.Get("/login")))
}

// ~~~~~~~~~~~~ forgottenPassword.html

func TestForgottenPasswordFormHasNoErrorClassAndNoFlashValue(t *testing.T) {
	h := apptest.New(t)

	body := h.Markup(h.Get("/forgottenPassword"))
	h.AssertPageHeader(body, "Password retrieval", "Please enter your email address.")
	h.AssertField(body, "email", "Email ", "")
	h.AssertContains("<input type=\"email\" name=\"email\" value=\"\" class=\"input\" placeholder=\"Email\"/>", body)
	h.AssertContains("<button class=\"button is-info\" type=\"submit\">Reset my password</button>", body)
	h.AssertEmptyFlash(h.Get("/forgottenPassword"))
}

func TestForgottenPasswordKeepsTheErrorOfAnUnknownEmail(t *testing.T) {
	h := apptest.New(t)
	h.Get("/forgottenPassword")

	resp := h.Post("/forgottenPassword", "email", "zz@domain.com")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forgottenPassword")
	if got := h.ErrorMessage(resp, "email"); got != "Unkown email: zz@domain.com" {
		t.Errorf("email: expected Unkown email: zz@domain.com, got %q", got)
	}

	body := h.Markup(h.Get("/forgottenPassword"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "email", "Email ", "Unkown email: zz@domain.com")
	// params.flash() puts email back, which ${flash.email} reads.
	h.AssertContains("<input type=\"email\" name=\"email\" value=\"zz@domain.com\"", body)
}

func TestForgottenPasswordKeepsTheErrorOfAnInvalidEmailFormat(t *testing.T) {
	h := apptest.New(t)
	h.Get("/forgottenPassword")

	resp := h.Post("/forgottenPassword", "email", "not-an-email")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forgottenPassword")

	body := h.Markup(h.Get("/forgottenPassword"))
	h.AssertErrorAlert("Please correct these errors !", body)
	// @Email is checked before Users.sendPassword() adds its own error, so #{error 'email'} shows it.
	h.AssertField(body, "email", "Email ", "Invalid email address")
	if text := h.ErrorText(resp); !strings.Contains(text, "Unkown email: not-an-email") {
		t.Errorf("expected the unknown-email rejection too, got %s", text)
	}
}

func TestForgottenPasswordResetsThePasswordAndRedirectsToLogin(t *testing.T) {
	h := apptest.New(t)
	h.Get("/forgottenPassword")
	hashBefore := passwordHashOf(t, h, "bob@domain.com")

	resp := h.Post("/forgottenPassword", "email", "bob@domain.com")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/login")
	h.AssertFlashValue(resp, "success", "A new password has been sent to you !")
	h.AssertFlashValue(resp, "email", "bob@domain.com")

	hashAfter := passwordHashOf(t, h, "bob@domain.com")
	assertText(t, hashBefore, secretHash)
	if hashAfter == secretHash {
		t.Errorf("the reset must replace the hash, it stayed %s", hashAfter)
	}

	h.AssertSuccessAlert("A new password has been sent to you !", h.Markup(h.Get("/login")))
	// The form comes back clean: the kept errors were consumed by the redirect.
	h.AssertNotContains("help is-danger", h.Markup(h.Get("/forgottenPassword")))
}

// ~~~~~~~~~~~~ signup.html

func TestSignupFormRendersTheCaptchaAndItsUuid(t *testing.T) {
	h := apptest.New(t)

	body := h.Markup(h.Get("/signup"))
	h.AssertPageHeader(body, "Signup", "Please enter your user informations")
	h.AssertField(body, "email", "Email, we will send you an email for confirmation. ", "")
	h.AssertLabellessField(body, "Display name. ", "")
	h.AssertLabellessField(body, "Password, it must be at least 5 character long. ", "")
	h.AssertLabellessField(body, "Password confirmation. ", "")
	h.AssertField(body, "code", "Please type this: ", "")
	h.AssertNotContains("help is-danger", body)

	uuid := captchaUUID(t, body)
	h.AssertContains("<img src=\"/captcha?id="+uuid+"\" />", body)
	h.AssertContains("<input type=\"hidden\" name=\"uuid\" value=\""+uuid+"\" />", body)
}

func TestSignupKeepsTheRequiredErrorsOfAnEmptyForm(t *testing.T) {
	h := apptest.New(t)
	h.Get("/signup")

	resp := h.Post("/signup", "email", "", "name", "", "password", "", "password2", "", "code", "", "uuid", "fixed-uuid")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/signup")

	body := h.Markup(h.Get("/signup"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "email", "Email, we will send you an email for confirmation. ", "Required")
	h.AssertLabellessField(body, "Display name. ", "Required")
	h.AssertLabellessField(body, "Password, it must be at least 5 character long. ", "Required")
	// @Equals("password") passes on two empty values, so password2 stays in the false branch.
	h.AssertLabellessField(body, "Password confirmation. ", "")
	h.AssertField(body, "code", "Please type this: ", "Required")
	h.AssertContains("<input type=\"email\" name=\"email\" value=\"\" id=\"email\"", body)
}

func TestSignupRejectsAnAlreadyRegisteredEmail(t *testing.T) {
	h := apptest.New(t)
	h.Get("/signup")

	resp := h.Post("/signup", "email", "bob@domain.com", "name", "Fresh", "password", "secret",
		"password2", "secret", "code", "zzzz", "uuid", "fixed-uuid")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/signup")
	if got := h.ErrorMessage(resp, "email"); got != "This email is already registered." {
		t.Errorf("email: expected This email is already registered., got %q", got)
	}

	body := h.Markup(h.Get("/signup"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "email", "Email, we will send you an email for confirmation. ",
		"This email is already registered.")
	h.AssertField(body, "code", "Please type this: ", "Invalid code. Please type it again")
	h.AssertLabellessField(body, "Display name. ", "")
	h.AssertLabellessField(body, "Password, it must be at least 5 character long. ", "")
	h.AssertLabellessField(body, "Password confirmation. ", "")
	h.AssertContains("<input type=\"email\" name=\"email\" value=\"bob@domain.com\"", body)
	h.AssertContains("<input type=\"text\" name=\"name\" value=\"Fresh\"", body)
}

func TestSignupRejectsOnlyTheCaptchaCode(t *testing.T) {
	h := apptest.New(t)
	h.Get("/signup")

	resp := h.Post("/signup", "email", "fresh@domain.com", "name", "Fresh", "password", "secret",
		"password2", "secret", "code", "zzzz", "uuid", "fixed-uuid")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/signup")
	if got := h.ErrorMessage(resp, "code"); got != "Invalid code. Please type it again" {
		t.Errorf("code: expected Invalid code. Please type it again, got %q", got)
	}

	body := h.Markup(h.Get("/signup"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "email", "Email, we will send you an email for confirmation. ", "")
	h.AssertField(body, "code", "Please type this: ", "Invalid code. Please type it again")
	h.AssertNotContains("This email is already registered", body)
	if got := h.Count("help is-danger", body); got != 1 {
		t.Errorf("expected exactly one help is-danger, got %d", got)
	}
}

func TestSignupRegistersTheUserAndRedirectsToLoginWithTheWelcomeFlash(t *testing.T) {
	h := apptest.New(t)
	uuid := captchaUUID(t, h.Markup(h.Get("/signup")))

	// Application.captcha() stores the code with Cache.set(id, code, "10mn"); clearing the cache here
	// would make Users.register() reject the code it just generated.
	h.AssertStatus(h.Get("/captcha?id="+uuid), 200)
	code, ok := h.CacheGet(uuid).(string)
	if !ok || code == "" {
		t.Fatalf("expected a cached captcha code under %s, got %v", uuid, h.CacheGet(uuid))
	}

	resp := h.Post("/signup", "email", "fresh@domain.com", "name", "Fresh", "password", "secret",
		"password2", "secret", "code", code, "uuid", uuid)
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/login")
	h.AssertFlashValue(resp, "success", "Your account is created. Please check your emails ...")

	state := newUserState(t, h, "fresh@domain.com")
	h.AssertMatchesRaw("uuid=[0-9a-f-]{36} confirmed=false group=General active=true", state)
	h.AssertSuccessAlert("Your account is created. Please check your emails ...", h.Markup(h.Get("/login")))
}

// ~~~~~~~~~~~~ profile.html

func TestProfileFormShowsTheConnectedEmailWithoutErrors(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	body := h.Markup(h.Get("/profile"))
	h.AssertPageHeader(body, "My profile", "Update your user information")
	h.AssertField(body, "password", "Current password ", "")
	h.AssertField(body, "email", "Email, we will send you an email for confirmation. ", "")
	h.AssertField(body, "email2", "Email confirmation ", "")
	h.AssertField(body, "newPassword", "New password, it must be at least 5 character long. ", "")
	h.AssertField(body, "newPassword2", "New password confirmation ", "")
	h.AssertNotContains("help is-danger", body)

	// ${user.email} for both email inputs, ${flash.newPassword} empty for the password inputs.
	h.AssertContains("<input type=\"email\" name=\"email\" value=\"bob@domain.com\"", body)
	h.AssertContains("<input type=\"email\" name=\"email2\" value=\"bob@domain.com\"", body)
	h.AssertContains("<input type=\"password\" name=\"newPassword\" value=\"\"", body)
	h.AssertContains("<input type=\"password\" name=\"newPassword2\" value=\"\"", body)
}

func TestProfileRejectsAnonymousUsersWithARedirectToLogin(t *testing.T) {
	h := apptest.New(t)

	resp := h.Get("/profile")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/login")
	h.AssertFlashValue(resp, "url", "/profile")
}

// A session that holds anonymous@domain.com does pass @Check(LOGGED): Profile.checkAccess() puts that
// address in the session for a @Check(VIEWER) request, and Security.check("") only asks whether a row
// exists. forum.Users.profile() then ran with connectedUser() == null - Security.connected() filters the
// anonymous address out - and profile.html faulted on it. It now answers Application.backToPreviousPage(),
// which with no referer calls Application.index(): Play's ControllersEnhancer turns an action called from
// another action into redirect("Application.index"), so the visitor gets a 302 to the home page and never a
// profile form.
func TestAnonymousSessionIsSentToTheHomePageFromTheProfileForm(t *testing.T) {
	h := apptest.New(t)
	h.AssertStatus(h.Get("/forums"), 200)
	if got := h.SessionUsername(h.Get("/forums")); got != "anonymous@domain.com" {
		t.Errorf("expected the anonymous address in the session, got %q", got)
	}

	resp := h.Get("/profile")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/")
	// Nothing of the form is rendered.
	body := h.Markup(resp)
	h.AssertNotContains("Update your user information", body)
	h.AssertNotContains("name=\"newPassword\"", body)
}

// The referer branch of backToPreviousPage(): the page the anonymous visitor came from.
func TestAnonymousSessionWithARefererIsSentBackToThePageThatReferredIt(t *testing.T) {
	h := apptest.New(t)
	h.AssertStatus(h.Get("/forums"), 200)

	resp := h.GetFrom("/profile", "/forums")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/forums")
}

// The form posts to the page it is on, so its referer is /profile itself, and bouncing back there would
// loop: the home page answers instead. Nothing is written, and the anonymous row is untouched.
func TestAnonymousSessionPostingTheProfileFormIsSentToTheHomePageAndWritesNothing(t *testing.T) {
	h := apptest.New(t)
	h.AssertStatus(h.Get("/forums"), 200)
	assertText(t, emailOf(t, h, "anonymous@domain.com"), "anonymous@domain.com")
	if hash := passwordHashOf(t, h, "anonymous@domain.com"); hash != "" {
		t.Errorf("the anonymous row must hold no password hash, got %q", hash)
	}

	resp := h.PostFrom("/profile", "/profile", []string{
		"password", "secret", "email", "other@domain.com", "email2", "other@domain.com",
		"newPassword", "fresh", "newPassword2", "fresh",
	})
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/")
	h.AssertNotContains("Your account has been updated", h.Markup(resp))
	h.AssertEmptyFlash(resp)

	assertText(t, emailOf(t, h, "anonymous@domain.com"), "anonymous@domain.com")
	if hash := passwordHashOf(t, h, "anonymous@domain.com"); hash != "" {
		t.Errorf("the anonymous row must still hold no password hash, got %q", hash)
	}
	if email := emailOf(t, h, "other@domain.com"); email != "" {
		t.Errorf("nothing must be written for other@domain.com, found %q", email)
	}
}

func TestProfileRejectsAShortWrongPasswordOnBothSidesOfTheField(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	resp := h.Post("/profile", "password", "nope", "email", "bob@domain.com", "email2", "bob@domain.com")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/profile")

	body := h.Markup(h.Get("/profile"))
	h.AssertErrorAlert("Please correct these errors !", body)
	// @MinSize(5) fires before Users.update() adds "Wrong password", and #{error} shows the first.
	h.AssertField(body, "password", "Current password ", "Minimum size is 5")
	if text := h.ErrorText(resp); !strings.Contains(text, "Wrong password") {
		t.Errorf("expected the wrong-password rejection too, got %s", text)
	}
	h.AssertField(body, "email", "Email, we will send you an email for confirmation. ", "")
	h.AssertField(body, "email2", "Email confirmation ", "")
	h.AssertField(body, "newPassword", "New password, it must be at least 5 character long. ", "")
	h.AssertField(body, "newPassword2", "New password confirmation ", "")
}

func TestProfileRejectsALongWrongPassword(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	resp := h.Post("/profile", "password", "wrongpass", "email", "bob@domain.com", "email2", "bob@domain.com")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/profile")

	body := h.Markup(h.Get("/profile"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "password", "Current password ", "Wrong password")
	// profile.html has no value attribute on the current-password input, so it is never repopulated.
	h.AssertContains("<input type=\"password\" name=\"password\" class=\"input\""+
		" placeholder=\"Please enter your password.\"/>", body)
}

func TestProfileRejectsAnEmailTakenByAnotherAccount(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	resp := h.Post("/profile", "password", "secret", "email", "admin@domain.com", "email2", "admin@domain.com")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/profile")

	body := h.Markup(h.Get("/profile"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "email", "Email, we will send you an email for confirmation. ",
		"This email (admin@domain.com) is already registered.")
	h.AssertField(body, "email2", "Email confirmation ", "")
	// profile.html reads ${user.email}, not the submitted value, so the rejected address is not shown.
	h.AssertContains("<input type=\"email\" name=\"email\" value=\"bob@domain.com\"", body)
	assertText(t, emailOf(t, h, "bob@domain.com"), "bob@domain.com")
}

func TestProfileRejectsAMismatchedEmailConfirmation(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	resp := h.Post("/profile", "password", "secret", "email", "new@domain.com", "email2", "other@domain.com")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/profile")
	if got := h.ErrorMessage(resp, "email2"); got != "validation.equals" {
		t.Errorf("email2: expected validation.equals, got %q", got)
	}

	body := h.Markup(h.Get("/profile"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "email2", "Email confirmation ", "Must be equal to email")
	h.AssertField(body, "email", "Email, we will send you an email for confirmation. ", "")
}

func TestProfileRejectsATooShortNewPasswordAndItsConfirmation(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	resp := h.Post("/profile", "password", "secret", "email", "bob@domain.com", "email2", "bob@domain.com",
		"newPassword", "abc", "newPassword2", "xyz")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/profile")

	body := h.Markup(h.Get("/profile"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "newPassword", "New password, it must be at least 5 character long. ", "Minimum size is 5")
	h.AssertField(body, "newPassword2", "New password confirmation ", "Must be equal to newPassword")
	h.AssertField(body, "password", "Current password ", "")
	h.AssertField(body, "email", "Email, we will send you an email for confirmation. ", "")
	h.AssertContains("<input type=\"password\" name=\"newPassword\" value=\"abc\"", body)
	h.AssertContains("<input type=\"password\" name=\"newPassword2\" value=\"xyz\"", body)
}

func TestProfileRejectsAMismatchedNewPasswordConfirmation(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	resp := h.Post("/profile", "password", "secret", "email", "bob@domain.com", "email2", "bob@domain.com",
		"newPassword", "newpass123", "newPassword2", "other123")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/profile")
	if got := h.ErrorMessage(resp, "newPassword2"); got != "validation.equals" {
		t.Errorf("newPassword2: expected validation.equals, got %q", got)
	}

	body := h.Markup(h.Get("/profile"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "newPassword2", "New password confirmation ", "Must be equal to newPassword")
	h.AssertField(body, "newPassword", "New password, it must be at least 5 character long. ", "")
	h.AssertContains("<input type=\"password\" name=\"newPassword\" value=\"newpass123\"", body)
	assertText(t, passwordHashOf(t, h, "bob@domain.com"), secretHash)
}

func TestProfileUpdatesThePasswordWithoutTouchingTheEmail(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	resp := h.Post("/profile", "password", "secret", "email", "bob@domain.com", "email2", "bob@domain.com",
		"newPassword", "newpass123", "newPassword2", "newpass123")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/profile")
	h.AssertFlashValue(resp, "success", "Your account has been updated.")

	assertText(t, passwordHashOf(t, h, "bob@domain.com"), auth.Hash("newpass123"))
	assertText(t, emailOf(t, h, "bob@domain.com"), "bob@domain.com")

	// emailSentence stays empty because the email was not changed.
	h.AssertSuccessAlert("Your account has been updated.", h.Markup(h.Get("/profile")))
}

func TestProfileUpdatesTheEmailAndResetsTheConfirmation(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	resp := h.Post("/profile", "password", "secret", "email", "moved@domain.com", "email2", "moved@domain.com")
	h.AssertStatus(resp, 302)
	h.AssertLocation(resp, "/profile")
	h.AssertFlashValue(resp, "success", "Your account has been updated. Please check your emails ...")
	if got := h.SessionUsername(resp); got != "moved@domain.com" {
		t.Errorf("expected the new address in the session, got %q", got)
	}

	state := movedUserState(t, h, "moved@domain.com")
	h.AssertMatchesRaw("uuid=[0-9a-f-]{36} confirmed=false hash="+secretHash, state)

	body := h.Markup(h.Get("/profile"))
	h.AssertSuccessAlert("Your account has been updated. Please check your emails ...", body)
	h.AssertContains("<input type=\"email\" name=\"email\" value=\"moved@domain.com\"", body)
}

// ~~~~~~~~~~~~ helpers

// captchaUUID is Users.signup()'s uuid, taken from the captcha img of the rendered form. Play writes the
// img self-closed, templ writes the HTML5 void form, so the closing slash is optional here - the same
// tolerance compact() applies to the needles.
func captchaUUID(t *testing.T, body string) string {
	t.Helper()
	match := regexp.MustCompile(`<img src="/captcha\?id=([^"]+)"\s*/?>`).FindStringSubmatch(body)
	if match == nil {
		t.Fatalf("captcha img not found\n%s", body[:min(len(body), 600)])
	}
	return match[1]
}

// userByEmail is User.findByEmail(): nil when no row holds the address, which is what the cases that
// assert nothing was written need.
func userByEmail(t *testing.T, h *apptest.Harness, email string) *models.User {
	t.Helper()
	user, err := h.Store.UserByEmail(email)
	if errors.Is(err, queries.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("user %q: %v", email, err)
	}
	return user
}

// passwordHashOf and emailOf answer "" when no row holds the address.
func passwordHashOf(t *testing.T, h *apptest.Harness, email string) string {
	t.Helper()
	user := userByEmail(t, h, email)
	if user == nil {
		return ""
	}
	return user.PasswordHash
}

func emailOf(t *testing.T, h *apptest.Harness, email string) string {
	t.Helper()
	user := userByEmail(t, h, email)
	if user == nil {
		return ""
	}
	return user.Email
}

// setUserActive is the Java suite's inTransactionVoid: the active flag index.html's list filters on.
func setUserActive(t *testing.T, h *apptest.Harness, email string, active bool) {
	t.Helper()
	if err := h.DB.Exec("UPDATE User SET active = ? WHERE email = ?", models.Bit(active), email).Error; err != nil {
		t.Fatalf("set active of %s: %v", email, err)
	}
}

// seedGameForUser is BaseUsersPageTest.seedGameEndedDaysAgo(): one game that ended daysAgo days ago, won
// by the given user. Java writes begin as daysAgo(daysAgo + 10), so the game spans ten days.
func seedGameForUser(t *testing.T, h *apptest.Harness, email string, points, daysAgoDays int) {
	t.Helper()
	end := daysAgo(daysAgoDays)
	gameID := insert(t, h.DB, &models.PlayedGame{ScenarioID: 1, Begin: end.Add(-10 * 24 * time.Hour), End: end})
	insert(t, h.DB, &models.PlayedGameScore{
		PlayedGameID: gameID, UserID: mustUser(t, h.Store, email).ID, PresenceRatio: 1, Achivement: float64(points),
	})
}

// seedPostForUser is BaseUsersPageTest.seedPost(): a post by the given user on the given topic. Java sets
// subject, so the column is not NULL - the NULL subject is what a reply leaves behind.
func seedPostForUser(t *testing.T, h *apptest.Harness, email string, topicID int64, subject, content string, days int) int64 {
	t.Helper()
	post := models.Post{
		TopicID: topicID, PostedByID: mustUser(t, h.Store, email).ID,
		Subject: sql.NullString{String: subject, Valid: true}, Content: content,
		PostedAt: daysAgo(days),
	}
	id := insert(t, h.DB, &post)
	return id
}

// newUserState is the Java suite's inTransaction read after register(): "[uuid=... confirmed=false
// group=General active=true]".
func newUserState(t *testing.T, h *apptest.Harness, email string) string {
	t.Helper()
	user := userByEmail(t, h, email)
	if user == nil {
		return "not created"
	}
	return "uuid=" + user.UUID + " confirmed=" + flagText(bool(user.Confirmed)) + " group=" +
		groupName(t, h.DB, user.GroupID) + " active=" + flagText(bool(user.Active))
}

// movedUserState is the same read after profile(): the reset confirmation and the untouched hash.
func movedUserState(t *testing.T, h *apptest.Harness, email string) string {
	t.Helper()
	user := mustUser(t, h.Store, email)
	return "uuid=" + user.UUID + " confirmed=" + flagText(bool(user.Confirmed)) + " hash=" + user.PasswordHash
}
