// The topic-page suite: test/TopicsPageTest.java, app/views/forum/Topics/{show,post,reply}.html in both
// directions of every conditional, plus the controller branches that decide which of them renders.
//
// reply.html's #{ifError 'content'} true branch cannot be reached over HTTP: forum.Topics.createReply()
// declares no validation at all, so an empty reply is stored instead of rejected. Both sides of that
// conditional are produced by rendering the component directly (BaseForumViewTest.renderView becomes
// apptest.PageCtx + Harness.Render).
//
// Branches and behaviours pinned below:
//   - #{showPost post /} without showTopic is the tag's #{if _showTopic} false branch: no "Posted in" line.
//   - #{pagination} renders nothing while topic.postsCount fits in the configured page size, and the three
//     page links plus the is-current cell appear once it does not.
//   - topic.views += 1 happens after the hidden-topic guard, so a refused read never counts.
//   - #{secure.check 'replyer'} and #{secure.check 'moderator'} both fail for an anonymous visitor; a
//     replyer sees Reply while #{ifnot topic.locked} is the false branch on a locked topic.
//   - Topics.show() forbids a hidden topic below Permission.moderate, and errors/403.html answers the
//     #{else} branch because the action forbids before rendering anything.
//   - post.html and reply.html take their "by <name>" subtitle from connectedUser, and #{error 'content'} /
//     #{ifError 'content'} decide the help paragraph.
//   - forum.Topics.create() validates @Required subject only, so a topic without content is created, and a
//     locked forum turns both newTopic() and create() into a redirect carrying error.forum.locked.
//   - forum.Topics.reply() reads topic.locked but never topic.hidden, so the reply form of a hidden topic
//     renders for a replyer.
//
// Three differences from the Java suite, all recorded in MIGRATION_PLAN.md:
//   - D-2: forum.Topics.lock() was a GET, so the (Un)lock control is a POST form. actionButtons prefixes it
//     with "POST ", where Java printed a plain link.
//   - Play escaped the « and » of reply.html's title into &laquo; / &raquo;; #{get 'title'} prints raw in Go,
//     so the entity characters come out as themselves.
//   - forum.Topics.create() binds a String parameter the form never sends: Java stored null in Post.content,
//     Go stores "" (web.Ctx.FormValue reports an absent value as ""). Both print an empty message-body, which
//     is what the assertion below reads; the reply path keeps NULL, because nullFormValue() distinguishes an
//     absent subject from an empty one.
//
// The suites each start from test/data.yml: forums 1..5, topics 1..5 (t1 unlocked with p1 by Bob and p2 by
// Moderator, t2 locked with p3, t3 hidden with p4, news1 and news2 in forum 5), posts 1..6.
package suites_test

import (
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"testing"
	"time"

	"gorm.io/gorm"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
	"strategyboard/internal/views"
)

// ~~~~~~~~~~~~ show.html

/** #{showPost post /} without showTopic: no topic line, no pagination, one message div per post. */
func TestTopicPageListsPostsWithoutTopicLinksAndWithoutPagination(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	response := h.Get("/forums/1/topics/1")
	h.AssertStatus(response, 200)
	body := h.Markup(response)

	h.AssertPageHeader(body, "Topic Normal", "2 posts by 2 users")
	h.AssertContains("<nav class=\"breadcrumb\"> <ul> <li><a href=\"/forums\">Forums</a></li>"+
		" <li><a href=\"/forums/1\">mainForum1</a></li> <li class=\"is-active\">Topic Normal</li> </ul> </nav>", body)

	// #{pagination}: topic.postsCount (2) fits in the configured pageSize, so the tag renders nothing
	if got := h.PaginationBlock(body); got != "" {
		t.Errorf("expected no pagination block, got %s", got)
	}

	h.AssertContains("<div class=\"message\"> <div class=\"message-header\">"+
		" <p class=\"date\">01/01, 2024 01:00AM</p> <a href=\"/users/3\">Bob</a> 1 post </div>"+
		" <div class=\"message-body\"> First post of the normal topic. </div> </div>", body)
	h.AssertContains("<a href=\"/users/2\">Moderator</a> 3 posts </div>", body)
	h.AssertNotContains("Posted in", body)
	// One message div per post. Counting "message" would also match message-header and message-body.
	assertCount(t, h.Count("<div class=\"message\">", body), 2)
}

func TestTopicPageIncrementsViewsOnEveryVisit(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	assertText(t, topicViewsOf(t, h, 1), "views=0")

	h.Get("/forums/1/topics/1")
	assertText(t, topicViewsOf(t, h, 1), "views=1")
	h.Get("/forums/1/topics/1")
	assertText(t, topicViewsOf(t, h, 1), "views=2")
}

/** Topics.show() forbids before the increment, so a refused read never counts. */
func TestHiddenTopicKeepsItsViewCountForAProfileBelowModerate(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	h.AssertStatus(h.Get("/forums/1/topics/3"), 403)
	assertText(t, topicViewsOf(t, h, 3), "views=0")
	h.Get("/forums/1/topics/3")
	assertText(t, topicViewsOf(t, h, 3), "views=0")
}

func TestHiddenTopicIncrementsViewsForAModerator(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")
	h.AssertStatus(h.Get("/forums/1/topics/3"), 200)
	assertText(t, topicViewsOf(t, h, 3), "views=1")
	h.Get("/forums/1/topics/3")
	assertText(t, topicViewsOf(t, h, 3), "views=2")
}

func TestTopicPagePaginatesWhenPostsExceedPageSize(t *testing.T) {
	h := apptest.New(t)
	seedExtraPosts(t, h, 1, 4)
	h.Login("bob@domain.com", "secret")
	h.PageSize(2)

	firstPage := h.Markup(h.Get("/forums/1/topics/1"))
	h.AssertPageHeader(firstPage, "Topic Normal", "6 posts by 2 users")
	h.AssertContains("<nav class=\"pagination\"> <ul class=\"pagination-list\">"+
		" <li><a class=\"pagination-link is-current\" href=\"#\">1</a></li>"+
		" <li><a class=\"pagination-link\" href=\"/forums/1/topics/1?page=2\">2</a></li>"+
		" <li><a class=\"pagination-link\" href=\"/forums/1/topics/1?page=3\">3</a></li> </ul> </nav>",
		h.PaginationBlock(firstPage))
	assertCount(t, h.Count("<div class=\"message\">", firstPage), 2)

	secondPage := h.Markup(h.Get("/forums/1/topics/1?page=2"))
	h.AssertContains("<nav class=\"pagination\"> <ul class=\"pagination-list\">"+
		" <li><a class=\"pagination-link\" href=\"/forums/1/topics/1?page=1\">1</a></li>"+
		" <li><a class=\"pagination-link is-current\" href=\"#\">2</a></li>"+
		" <li><a class=\"pagination-link\" href=\"/forums/1/topics/1?page=3\">3</a></li> </ul> </nav>",
		h.PaginationBlock(secondPage))
	assertCount(t, h.Count("<div class=\"message\">", secondPage), 2)

	thirdPage := h.Markup(h.Get("/forums/1/topics/1?page=3"))
	h.AssertContains("<nav class=\"pagination\"> <ul class=\"pagination-list\">"+
		" <li><a class=\"pagination-link\" href=\"/forums/1/topics/1?page=1\">1</a></li>"+
		" <li><a class=\"pagination-link\" href=\"/forums/1/topics/1?page=2\">2</a></li>"+
		" <li><a class=\"pagination-link is-current\" href=\"#\">3</a></li> </ul> </nav>",
		h.PaginationBlock(thirdPage))
	assertCount(t, h.Count("<div class=\"message\">", thirdPage), 2)
}

/** #{secure.check 'replyer'} and #{secure.check 'moderator'} both fail, so nothing is offered. */
func TestTopicPageShowsNoButtonToAnAnonymousVisitor(t *testing.T) {
	h := apptest.New(t)

	body := h.Markup(h.Get("/forums/1/topics/1"))
	h.AssertPageHeader(body, "Topic Normal", "2 posts by 2 users")
	assertCount(t, int64(len(h.ActionButtons(body))), int64(0))
}

func TestTopicPageShowsReplyAndModerationButtonsToAModerator(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	// Java printed "(Un)lock -> /forums/1/topics/1/lock" because Play declared it GET; D-2 makes it a form.
	assertText(t, buttonsOf(t, h, h.Markup(h.Get("/forums/1/topics/1"))),
		"[Reply -> /forums/1/topics/1/reply, (Un)lock -> POST /forums/1/topics/1/lock,"+
			" (Un)hide -> POST /forums/1/topics/1/hide]")
}

/** #{secure.check 'replyer'} passes, #{ifnot topic.locked} fails, and #{pluralize} takes its singulars. */
func TestLockedTopicHasNoReplyButtonForAPoster(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	body := h.Markup(h.Get("/forums/1/topics/2"))
	h.AssertPageHeader(body, "Topic Locked", "1 post by 1 user")
	assertCount(t, int64(len(h.ActionButtons(body))), int64(0))
	h.AssertContains("First post of the locked topic.", body)
}

func TestLockedTopicStillShowsModerationButtonsToAModerator(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	body := h.Markup(h.Get("/forums/1/topics/2"))
	h.AssertPageHeader(body, "Topic Locked", "1 post by 1 user")
	assertText(t, buttonsOf(t, h, body),
		"[(Un)lock -> POST /forums/1/topics/2/lock, (Un)hide -> POST /forums/1/topics/2/hide]")
}

/** Permission.moderateMain = 4 for the Moderators group: the forum list links the hidden topic, so the
 * page it points at has to render. Permission.administrate = 5 passes too. */
func TestHiddenTopicIsForbiddenBelowModerateAndReadableAtModerate(t *testing.T) {
	h := apptest.New(t)

	assertForbiddenTopicPageAs(t, h, "anonymous@domain.com")
	h.Logout()
	assertForbiddenTopicPageAs(t, h, "bob@domain.com")

	h.Logout()
	h.Login("modo@domain.com", "secret")
	moderatorBody := h.Markup(h.Get("/forums/1/topics/3"))
	h.AssertPageHeader(moderatorBody, "Topic Hidden", "1 post by 1 user")
	h.AssertContains("<nav class=\"breadcrumb\"> <ul> <li><a href=\"/forums\">Forums</a></li>"+
		" <li><a href=\"/forums/1\">mainForum1</a></li> <li class=\"is-active\">Topic Hidden</li> </ul> </nav>",
		moderatorBody)
	h.AssertContains("<div class=\"message-body\"> First post of the hidden topic. </div>", moderatorBody)
	assertCount(t, h.Count("<div class=\"message\">", moderatorBody), 1)
	// t3 is not locked, so #{ifnot topic.locked} renders the Reply link for a replyer level
	assertText(t, buttonsOf(t, h, moderatorBody),
		"[Reply -> /forums/1/topics/3/reply, (Un)lock -> POST /forums/1/topics/3/lock,"+
			" (Un)hide -> POST /forums/1/topics/3/hide]")

	h.Logout()
	h.Login("admin@domain.com", "secret")
	adminBody := h.Markup(h.Get("/forums/1/topics/3"))
	h.AssertPageHeader(adminBody, "Topic Hidden", "1 post by 1 user")
	h.AssertContains("<div class=\"message-body\"> First post of the hidden topic. </div>", adminBody)
	assertCount(t, h.Count("<div class=\"message\">", adminBody), 1)
}

// assertForbiddenTopicPageAs is Java's assertForbiddenTopicAs(): Topic.show() forbids before rendering
// anything, so errors/403.html answers its #{else} branch. Go never prints the administrator sentence,
// because #{if connected} reads a name Play never binds (see views.ForbiddenBody).
func assertForbiddenTopicPageAs(t *testing.T, h *apptest.Harness, email string) {
	t.Helper()
	h.ClearCookies()
	if user := userByEmail(t, h, email); user != nil && user.Email != h.Cfg.AnonymousEmail {
		h.Login(email, "secret")
	}
	response := h.Get("/forums/1/topics/3")
	h.AssertStatus(response, 403)

	body := h.Markup(response)
	h.AssertPageHeader(body, "Forbidden", "You don't have the permission to access this page.")
	h.AssertContains("<p> Please <a href=\"/login\">login</a>. </p>", body)
	h.AssertNotContains("login</a> as administrator", body)
}

func TestUnknownTopicIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	response := h.Get("/forums/1/topics/999")
	h.AssertStatus(response, 404)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ post.html

func TestNewTopicFormIsCleanAndCarriesThePosterName(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	body := h.Markup(h.Get("/forums/1/newTopic"))

	// post.html wraps its subtitle in #{set 'subtitle'}, whose newlines leave a space before </p>
	h.AssertContains("<div class=\"block\"> <h1 class=\"title is-3\">New topic</h1> <p class=\"subtitle is-6\">by Bob </p> </div>", body)
	h.AssertContains("<nav class=\"breadcrumb\"> <ul> <li><a href=\"/forums\">Forums</a></li>"+
		" <li><a href=\"/forums/1\">mainForum1</a></li> <li class=\"is-active\">New topic</li> </ul> </nav>", body)
	h.AssertField(body, "subject", "Subject ", "")
	h.AssertField(body, "content", "Content ", "")
	h.AssertContains("<textarea name=\"content\" rows=\"8\" class=\"textarea\" id=\"contentText\"></textarea>", body)
	h.AssertContains("<form id=\"post\" action=\"/forums/1/topics\" method=\"POST\"", body)
	h.AssertContains("<a class=\"button is-primary\" href=\"/forums/1\">Cancel</a>", body)
}

func TestNewTopicFormIsNotReachableWithoutLogin(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/forums/1/newTopic")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	h.AssertFlashValue(response, "url", "/forums/1/newTopic")
}

/** @Required subject rejects before the forum row is read, and params.flash() keeps the typed content. */
func TestNewTopicKeepsTheSubjectRequiredErrorAndTheContentFlash(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	response := h.Post("/forums/1/topics", "subject", "", "content", "Some body.")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1/newTopic")
	h.AssertMatches(`^validation\.required$`, h.ErrorMessage(response, "subject"))
	h.AssertFlashValue(response, "content", "Some body.")

	body := h.Markup(h.Get("/forums/1/newTopic"))
	h.AssertErrorAlert("Please correct these errors !", body)
	h.AssertField(body, "subject", "Subject ", "Required")
	h.AssertField(body, "content", "Content ", "")
	// params.flash() -> ${flash.content} inside the textarea
	h.AssertContains("<textarea name=\"content\" rows=\"8\" class=\"textarea\" id=\"contentText\">Some body.</textarea>", body)
}

func TestNewTopicWithoutContentIsCreatedBecauseCreateValidatesNothing(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	response := h.Post("/forums/1/topics", "subject", "Topic without content")
	h.AssertStatus(response, 302)
	h.AssertMatches("/forums/1/topics/[0-9]+", h.Location(response))

	body := h.Markup(h.Get(locationPath(t, h, response)))
	h.AssertPageHeader(body, "Topic without content", "1 post by 1 user")
	assertCount(t, h.Count("<div class=\"message\">", body), 1)
}

func TestNewTopicIsCreatedInTheForumWithThePosterAsItsAuthor(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	response := h.Post("/forums/1/topics", "subject", "Brand new topic", "content", "Body of the new topic.")
	h.AssertStatus(response, 302)
	h.AssertMatches("/forums/1/topics/[0-9]+", h.Location(response))

	assertText(t, newTopicState(t, h, "Brand new topic"), "forum=1 posts=1 views=0 author=Bob")

	body := h.Markup(h.Get(locationPath(t, h, response)))
	h.AssertPageHeader(body, "Brand new topic", "1 post by 1 user")
	h.AssertContains("Body of the new topic.", body)
}

/** forum.Topics.post() reads forum.locked and hands the request to Forums.show(), which renders the alert. */
func TestNewTopicOnALockedForumRedirectsToTheForumWithAnError(t *testing.T) {
	h := apptest.New(t)
	setForumLocked(t, h, 2, true)
	h.Login("bob@domain.com", "secret")

	response := h.Get("/forums/2/newTopic")
	h.AssertStatus(response, 302)
	h.AssertFlashValue(response, "error", "This forum is not open for posting.")

	body := h.Markup(h.Get("/forums/2"))
	h.AssertErrorAlert("This forum is not open for posting.", body)
	// #{secure.check 'poster'} passes, #{ifnot forum.locked} fails: no posting button left
	assertCount(t, int64(len(h.ActionButtons(body))), int64(0))
}

func TestCreateOnALockedForumRedirectsWithTheSameError(t *testing.T) {
	h := apptest.New(t)
	setForumLocked(t, h, 2, true)
	h.Login("bob@domain.com", "secret")

	response := h.Post("/forums/2/topics", "subject", "S", "content", "C")
	h.AssertStatus(response, 302)
	h.AssertFlashValue(response, "error", "This forum is not open for posting.")
	assertCount(t, forumTopicCount(t, h, 2), int64(0))
}

// ~~~~~~~~~~~~ reply.html

func TestReplyFormIsCleanAndPostsToTheTopicItself(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	// Play escaped the « and » of the concatenated title; #{get 'title'} prints raw in Go.
	body := h.Markup(h.Get("/forums/1/topics/1/reply"))

	h.AssertPageHeader(body, "Reply to «Topic Normal»", "by Bob")
	h.AssertContains("<nav class=\"breadcrumb\"> <ul> <li><a href=\"/forums\">Forums</a></li>"+
		" <li><a href=\"/forums/1\">mainForum1</a></li>"+
		" <li><a href=\"/forums/1/topics/1\">Topic Normal</a></li>"+
		" <li class=\"is-active\">Reply to «Topic Normal»</li> </ul> </nav>", body)
	h.AssertField(body, "content", "Content ", "")
	h.AssertContains("<form action=\"/forums/1/topics/1\" method=\"POST\" accept-charset=\"utf-8\">", body)
	h.AssertContains("<a class=\"button is-primary\" href=\"/forums/1/topics/1\">Cancel</a>", body)
}

func TestReplyFormSubtitleNamesTheConnectedUser(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	h.AssertPageHeader(h.Markup(h.Get("/forums/1/topics/1/reply")), "Reply to «Topic Normal»", "by Moderator")
}

func TestReplyFormIsNotReachableWithoutLogin(t *testing.T) {
	h := apptest.New(t)

	response := h.Get("/forums/1/topics/1/reply")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	h.AssertFlashValue(response, "url", "/forums/1/topics/1/reply")
}

func TestReplyFormOnALockedTopicRedirectsToTheTopicWithAnError(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	response := h.Get("/forums/1/topics/2/reply")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1/topics/2")
	h.AssertFlashValue(response, "error", "This topic is not open for replying.")

	body := h.Markup(h.Get("/forums/1/topics/2"))
	h.AssertErrorAlert("This topic is not open for replying.", body)
	h.AssertPageHeader(body, "Topic Locked", "1 post by 1 user")
}

/** forum.Topics.reply() checks topic.locked and never topic.hidden, so a replyer reaches the form. */
func TestReplyFormOnAHiddenTopicIsRenderedBecauseReplyIgnoresHidden(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	body := h.Markup(h.Get("/forums/1/topics/3/reply"))
	h.AssertPageHeader(body, "Reply to «Topic Hidden»", "by Bob")
	h.AssertContains("<li><a href=\"/forums/1/topics/3\">Topic Hidden</a></li>", body)
}

func TestReplyIsStoredEvenWithAnEmptyContent(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	response := h.Post("/forums/1/topics/1", "content", "")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1/topics/1")
	assertCount(t, topicPostsCount(t, h.Store, 1), int64(3))

	body := h.Markup(h.Get("/forums/1/topics/1"))
	h.AssertPageHeader(body, "Topic Normal", "3 posts by 2 users")
	assertCount(t, h.Count("<div class=\"message\">", body), 3)
}

func TestReplyWithContentIsStoredAndShownOnTheTopic(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")
	response := h.Post("/forums/1/topics/1", "content", "Reply body.")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1/topics/1")

	body := h.Markup(h.Get("/forums/1/topics/1"))
	h.AssertPageHeader(body, "Topic Normal", "3 posts by 2 users")
	h.AssertContains("Reply body.", body)
}

/** No controller reaches #{ifError 'content'}: createReply() validates nothing, so the rejection is
 * installed by hand and both branches are rendered directly. */
func TestReplyFormShowsBothDirectionsOfTheContentErrorBranchOnDirectRendering(t *testing.T) {
	h := apptest.New(t)

	topic, err := h.Store.TopicByID(1)
	if err != nil || topic == nil {
		t.Fatalf("topic 1: %v", err)
	}
	forum, err := h.Store.ForumByID(1)
	if err != nil || forum == nil {
		t.Fatalf("forum 1: %v", err)
	}

	withError := h.PageCtx("bob@domain.com", "/forums/1/topics/1/reply", "forum.Topics")
	withError.Reject("content", "Content is required")
	h.AssertField(h.Render(views.TopicReplyPage(views.TopicReplyData{
		Ctx: withError, Topic: *topic, Forum: *forum, Subject: "Topic Normal",
	})), "content", "Content ", "Content is required")

	clean := h.PageCtx("bob@domain.com", "/forums/1/topics/1/reply", "forum.Topics")
	h.AssertField(h.Render(views.TopicReplyPage(views.TopicReplyData{
		Ctx: clean, Topic: *topic, Forum: *forum, Subject: "Topic Normal",
	})), "content", "Content ", "")
}

// ~~~~~~~~~~~~ helpers

// topicViewsOf is Java's dbViews(): "views=" + topic.views.
func topicViewsOf(t *testing.T, h *apptest.Harness, id int64) string {
	t.Helper()
	topic, err := h.Store.TopicByID(id)
	if err != nil {
		t.Fatalf("topic %d: %v", id, err)
	}
	if topic == nil {
		t.Fatalf("no topic %d", id)
	}
	return fmt.Sprintf("views=%d", topic.Views)
}

// seedExtraPosts is Java's seedExtraPosts(): posts by Moderator on the topic, newest last. Go's
// TopicPosts() orders by id, so the pages match the order the fixture ids come out in.
func seedExtraPosts(t *testing.T, h *apptest.Harness, topicID int64, count int) {
	t.Helper()
	author := mustUser(t, h.Store, "modo@domain.com")
	for i := 0; i < count; i++ {
		post := models.Post{
			TopicID:    topicID,
			PostedByID: author.ID,
			Subject:    sql.NullString{String: fmt.Sprintf("Extra post %d", i), Valid: true},
			Content:    fmt.Sprintf("Extra content %d", i),
			PostedAt:   time.Now().Add(time.Duration(i) * time.Second),
		}
		insert(t, h.DB, &post)
	}
}

// newTopicState is the Java suite's inTransaction read after create(): the first post carrying the
// subject, and the topic that post hangs on.
func newTopicState(t *testing.T, h *apptest.Harness, subject string) string {
	t.Helper()
	var post models.Post
	if err := h.DB.Where("subject = ?", subject).First(&post).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "not created"
		}
		t.Fatalf("post with subject %q: %v", subject, err)
	}
	topic, err := h.Store.TopicByID(post.TopicID)
	if err != nil {
		t.Fatalf("topic %d: %v", post.TopicID, err)
	}
	if topic == nil {
		return "not created"
	}
	author := userByID(t, h.Store, post.PostedByID)
	return fmt.Sprintf("forum=%d posts=%d views=%d author=%s", topic.ForumID,
		topicPostsCount(t, h.Store, topic.ID), topic.Views, author.Name)
}

// locationPath is Java's location(response): Play's auto-test wrote a bare path, Go always answers an
// absolute Location (the shape the parity goldens pin), so the path is taken back out before following it.
func locationPath(t *testing.T, h *apptest.Harness, resp *apptest.Response) string {
	t.Helper()
	target, err := url.Parse(h.Location(resp))
	if err != nil {
		t.Fatalf("Location %q: %v", h.Location(resp), err)
	}
	if target.RawQuery != "" {
		return target.Path + "?" + target.RawQuery
	}
	return target.Path
}

func forumTopicCount(t *testing.T, h *apptest.Harness, forumID int64) int64 {
	t.Helper()
	var count int64
	if err := h.DB.Where("forum_id = ?", forumID).Model(models.Topic{}).Count(&count).Error; err != nil {
		t.Fatalf("topics of forum %d: %v", forumID, err)
	}
	return count
}
