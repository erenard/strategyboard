// The moderation suite: test/TopicsLockTest.java - the flags of controllers.forum.Topics (lock(), hide(),
// move()) and the guards that read them (reply(), createReply()).
//
// The defect these suites pin: lock(), hide() and move() used to change the field on the entity only.
// Play 1.7.1's flush policy does not write a plain field mutation on a request that ends in a
// controller-to-controller redirect, so the row kept its old value while flash.success() announced the
// change. Every guard that reads topic.locked or topic.hidden afterwards saw the old value: a moderator
// locked a topic and Bob could still reply to it, a hidden topic stayed visible, a moved topic stayed in
// its source forum. Forums.lock() and Topics.show() already call save() for the same reason; these three
// now do too, and the assertions below read the row rather than the status code, which is what
// ModeratorTest.canLockATopic() left unchecked.
//
// Branches and behaviours pinned below:
//   - lock() flips Topic.locked in both directions and answers 302 to /forums/{forumId} with
//     success.topic.locked / success.topic.unlocked resolved from conf/messages.
//   - hide() flips Topic.hidden the same way, and move() writes Topic.forum. forumId stays only the
//     redirect target.
//   - once the flag is stored, reply() and createReply() refuse with error.topic.locked and create no Post.
//     The refusal is caused by the stored flag, not by the topic id: the same request on an unlocked topic
//     is accepted and stores a Post.
//   - forum/Topics/show.html drops the Reply link for a topic locked through the UI, which is the
//     #{ifnot topic.locked} branch TopicsPageTest only ever exercised on a fixture-locked topic.
//   - Topics.show() forbids a hidden topic below Permission.moderate (403 for a replyer) and renders it for
//     a moderator or an administrator, the level Forums.show() uses to list it; Forums.show() drops it from
//     the visible list of a user below that level through forum.getVisibleTopics().
//   - lock() does not spare a hidden topic: the only guard is @Check(Profile.MODERATOR).
//   - notFoundIfNull() covers the three actions with an unknown topicId, and move() with an unknown toForumId.
//
// D-2 deviation: forum.Topics.lock() was declared GET in conf/routes, so the Go route table declares POST
// and the template posts a form. Java's GET urls are POSTed here, and the legacy GET answers 405 with
// Allow: POST. One consequence the Java suite cannot show: an anonymous GET on the lock url used to be
// redirected to /login with the lock path kept in the flash, while Go's 405 handler is mounted on the route
// itself, before Secure.checkAccess(), so it answers 405 and never redirects.
//
// The suites each start from test/data.yml: forums 1..5, topics 1..5 (t1 unlocked with p1 and p2, t2 locked
// with p3, t3 hidden with p4, news1 and news2 in forum 5), posts 1..6, so a reply written by an action is
// always Post id 7.
package suites_test

import (
	"strconv"
	"strings"
	"testing"

	"strategyboard/internal/apptest"
)

const (
	lockedFlash    = "The topic has been locked."
	unlockedFlash  = "The topic has been unlocked."
	hiddenFlash    = "The topic has been hidden."
	restoredFlash  = "The topic has been restored."
	movedFlash     = "The topic has been moved."
	lockedReplyErr = "This topic is not open for replying."
)

// topicFlagsOf reads Topic.locked / Topic.hidden, exactly like Java's lockedOf() / hiddenOf().
func topicFlagsOf(t *testing.T, h *apptest.Harness, id int64) (locked, hidden bool) {
	t.Helper()
	topic, err := h.Store.TopicByID(id)
	if err != nil {
		t.Fatalf("topic %d: %v", id, err)
	}
	if topic == nil {
		t.Fatalf("no topic %d", id)
	}
	return bool(topic.Locked), bool(topic.Hidden)
}

// forumOfTopic is Java's forumOf(): "forum=" + topic.forum.id.
func forumOfTopic(t *testing.T, h *apptest.Harness, id int64) string {
	t.Helper()
	topic, err := h.Store.TopicByID(id)
	if err != nil {
		t.Fatalf("topic %d: %v", id, err)
	}
	if topic == nil {
		t.Fatalf("no topic %d", id)
	}
	return "forum=" + strconv.FormatInt(topic.ForumID, 10)
}

func postCountOf(t *testing.T, h *apptest.Harness) int64 {
	t.Helper()
	return tableCount(t, h.DB, "Post")
}

// buttonsOf is actionButtons(body).toString(): the buttons in document order, inside Java's brackets.
func buttonsOf(t *testing.T, h *apptest.Harness, body string) string {
	t.Helper()
	return "[" + strings.Join(h.ActionButtons(body), ", ") + "]"
}

// ~~~~~~~~~~~~ the flag reaches the row

/** lock() has to write Topic.locked, otherwise the guards of reply() and createReply() never fire. */
func TestLockStoresTheFlagOnTheRowInBothDirections(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")
	if locked, _ := topicFlagsOf(t, h, 1); locked {
		t.Fatalf("expected topic 1 unlocked")
	}

	// D-2: the Play route was GET, the Go route is POST and the template posts a form.
	locked := h.Post("/forums/1/topics/1/lock")
	h.AssertStatus(locked, 302)
	h.AssertLocation(locked, "/forums/1")
	h.AssertFlashValue(locked, "success", lockedFlash)
	if got, _ := topicFlagsOf(t, h, 1); !got {
		t.Errorf("expected Topic.locked=true after the lock")
	}
	h.AssertSuccessAlert(lockedFlash, h.Markup(h.Get("/forums/1")))

	unlocked := h.Post("/forums/1/topics/1/lock")
	h.AssertStatus(unlocked, 302)
	h.AssertLocation(unlocked, "/forums/1")
	h.AssertFlashValue(unlocked, "success", unlockedFlash)
	if got, _ := topicFlagsOf(t, h, 1); got {
		t.Errorf("expected Topic.locked=false after the second lock")
	}
	h.AssertSuccessAlert(unlockedFlash, h.Markup(h.Get("/forums/1")))
}

/** The reply link disappears from the topic page once the flag is stored, not only on a fixture row. */
func TestAUILockedTopicHasNoReplyLinkForAReplyer(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")
	h.AssertFlashValue(h.Post("/forums/1/topics/1/lock"), "success", lockedFlash)

	h.Logout()
	h.Login("bob@domain.com", "secret")
	body := h.Markup(h.Get("/forums/1/topics/1"))
	h.AssertPageHeader(body, "Topic Normal", "2 posts by 2 users")
	assertText(t, buttonsOf(t, h, body), "[]")

	// A moderator keeps both moderation buttons; D-2 makes (Un)lock a POST form, which actionButtons
	// prefixes with "POST " the way it already did for (Un)hide.
	h.Logout()
	h.Login("modo@domain.com", "secret")
	assertText(t, buttonsOf(t, h, h.Markup(h.Get("/forums/1/topics/1"))),
		"[(Un)lock -> POST /forums/1/topics/1/lock, (Un)hide -> POST /forums/1/topics/1/hide]")
}

/** hide() has to write Topic.hidden, or the topic stays visible to everybody below Profile.MODERATOR. */
func TestHideStoresTheFlagOnTheRowInBothDirections(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")
	if _, hidden := topicFlagsOf(t, h, 1); hidden {
		t.Fatalf("expected topic 1 not hidden")
	}

	hidden := h.Post("/forums/1/topics/1/hide")
	h.AssertStatus(hidden, 302)
	h.AssertLocation(hidden, "/forums/1")
	h.AssertFlashValue(hidden, "success", hiddenFlash)
	if _, got := topicFlagsOf(t, h, 1); !got {
		t.Errorf("expected Topic.hidden=true after the hide")
	}

	// Topics.show() forbids it below Permission.moderate, and Forums.show() drops it from the
	// visible list of a plain user.
	h.Logout()
	h.Login("bob@domain.com", "secret")
	h.AssertStatus(h.Get("/forums/1/topics/1"), 403)
	h.AssertForbiddenBody(h.Markup(h.Get("/forums/1/topics/1")))
	h.AssertPageHeader(h.Markup(h.Get("/forums/1")), "mainForum1", "1 post in 1 topic")

	h.Logout()
	h.Login("modo@domain.com", "secret")
	restored := h.Post("/forums/1/topics/1/hide")
	h.AssertStatus(restored, 302)
	h.AssertFlashValue(restored, "success", restoredFlash)
	if _, got := topicFlagsOf(t, h, 1); got {
		t.Errorf("expected Topic.hidden=false after the second hide")
	}

	h.Logout()
	h.Login("bob@domain.com", "secret")
	h.AssertStatus(h.Get("/forums/1/topics/1"), 200)
	h.AssertPageHeader(h.Markup(h.Get("/forums/1")), "mainForum1", "3 posts in 2 topics")
}

/** move() has to write Topic.forum; forumId is only the redirect target it names. */
func TestMoveStoresTheDestinationForumOnTheRow(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")
	assertText(t, forumOfTopic(t, h, 1), "forum=1")

	response := h.Post("/forums/1/topics/1/move/2")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1")
	h.AssertFlashValue(response, "success", movedFlash)
	assertText(t, forumOfTopic(t, h, 1), "forum=2")

	// forum 2 had no topic, forum 1 keeps the locked and hidden ones
	h.AssertPageHeader(h.Markup(h.Get("/forums/2")), "mainForum2", "2 posts in 1 topic")
	h.AssertContains("<a href=\"/forums/2/topics/1\">Topic Normal</a>", h.Markup(h.Get("/forums/2")))
	h.AssertPageHeader(h.Markup(h.Get("/forums/1")), "mainForum1", "2 posts in 2 topics")
	h.AssertNotContains("/forums/1/topics/1", h.Markup(h.Get("/forums/1")))

	// The topic is shown under its new forum, breadcrumb included
	h.Logout()
	h.Login("bob@domain.com", "secret")
	h.AssertContains("<li><a href=\"/forums/2\">mainForum2</a></li> <li class=\"is-active\">Topic Normal</li>",
		h.Markup(h.Get("/forums/2/topics/1")))

	h.Logout()
	h.Login("admin@domain.com", "secret")
	h.AssertFlashValue(h.Post("/forums/2/topics/1/move/1"), "success", movedFlash)
	assertText(t, forumOfTopic(t, h, 1), "forum=1")
}

/** A hidden topic is locked without a word, like delete() spares nothing, and stays readable for the moderator. */
func TestAHiddenTopicIsStillLocked(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")
	if locked, _ := topicFlagsOf(t, h, 3); locked {
		t.Fatalf("expected topic 3 unlocked")
	}

	h.AssertFlashValue(h.Post("/forums/1/topics/3/lock"), "success", lockedFlash)
	locked, hidden := topicFlagsOf(t, h, 3)
	if !locked {
		t.Errorf("expected Topic.locked=true")
	}
	if !hidden {
		t.Errorf("expected Topic.hidden to stay true")
	}
	h.AssertStatus(h.Get("/forums/1/topics/3"), 200)
	h.AssertPageHeader(h.Markup(h.Get("/forums/1/topics/3")), "Topic Hidden", "1 post by 1 user")
}

// ~~~~~~~~~~~~ a locked topic takes no reply

/** The reply form is refused once the flag is stored, with the topic page as the redirect target. */
func TestReplyFormOnAUILockedTopicIsRefused(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")
	h.AssertFlashValue(h.Post("/forums/1/topics/1/lock"), "success", lockedFlash)

	h.Logout()
	h.Login("bob@domain.com", "secret")
	response := h.Get("/forums/1/topics/1/reply")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1/topics/1")
	h.AssertFlashValue(response, "error", lockedReplyErr)

	h.AssertErrorAlert(lockedReplyErr, h.Markup(h.Get("/forums/1/topics/1")))
	assertCount(t, postCountOf(t, h), int64(6))
}

/** The POST is refused too: Topics.createReply() reads the same flag, and stores nothing. */
func TestReplyOnAUILockedTopicIsRefusedAndStoresNothing(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")
	h.AssertFlashValue(h.Post("/forums/1/topics/1/lock"), "success", lockedFlash)

	h.Logout()
	h.Login("bob@domain.com", "secret")
	response := h.Post("/forums/1/topics/1", "content", "Reply to a locked topic.")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1/topics/1")
	h.AssertFlashValue(response, "error", lockedReplyErr)
	h.AssertEmptyErrors(response)

	assertCount(t, postCountOf(t, h), int64(6))
	assertDeleted(t, h.DB, "Post", 7)
	assertText(t, "posts="+strconv.FormatInt(topicPostsCount(t, h.Store, 1), 10), "posts=2")

	body := h.Markup(h.Get("/forums/1/topics/1"))
	h.AssertErrorAlert(lockedReplyErr, body)
	h.AssertNotContains("Reply to a locked topic.", body)
}

/** The administrator is not exempted either: the guard is topic.locked, not the profile. */
func TestAnAdministratorCannotReplyToAUILockedTopic(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")
	h.AssertFlashValue(h.Post("/forums/1/topics/1/lock"), "success", lockedFlash)

	response := h.Post("/forums/1/topics/1", "content", "Admin reply.")
	h.AssertStatus(response, 302)
	h.AssertFlashValue(response, "error", lockedReplyErr)
	assertCount(t, postCountOf(t, h), int64(6))

	// Unlocking makes the very same request pass again
	h.AssertFlashValue(h.Post("/forums/1/topics/1/lock"), "success", unlockedFlash)
	accepted := h.Post("/forums/1/topics/1", "content", "Admin reply.")
	h.AssertStatus(accepted, 302)
	h.AssertLocation(accepted, "/forums/1/topics/1")
	if got := h.Flash(accepted)["error"]; got != "" {
		t.Errorf("expected no error flash, got %q", got)
	}

	assertCount(t, postCountOf(t, h), int64(7))
	assertPresent(t, h.DB, "Post", 7)
	h.AssertContains("Admin reply.", h.Markup(h.Get("/forums/1/topics/1")))
}

/** Control case: an unlocked topic takes the reply, so the refusal above comes from the stored flag. */
func TestReplyOnAnUnlockedTopicIsStored(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	response := h.Post("/forums/1/topics/1", "content", "Reply body.")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1/topics/1")
	if got := h.Flash(response)["error"]; got != "" {
		t.Errorf("expected no error flash, got %q", got)
	}

	assertCount(t, postCountOf(t, h), int64(7))
	assertText(t, storedPost(t, h, 7), "subject=null content=Reply body. by=Bob")
	h.AssertContains("Reply body.", h.Markup(h.Get("/forums/1/topics/1")))
}

// ~~~~~~~~~~~~ guards and unknown ids

func TestAnonymousIsRedirectedToLoginAndThePostUrlOfTheRootIsKept(t *testing.T) {
	h := apptest.New(t)

	// Java's anonymous GET was redirected to /login with the lock path in the flash; the Go POST keeps
	// Play.ctxPath + "/", and the legacy GET answers 405 before Secure.checkAccess() runs.
	response := h.Post("/forums/1/topics/1/lock")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	h.AssertFlashValue(response, "url", "/")
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected no session, got %q", got)
	}

	legacy := h.Get("/forums/1/topics/1/lock")
	h.AssertStatus(legacy, 405)
	h.AssertHeader(legacy, "Allow", "POST")

	locked, _ := topicFlagsOf(t, h, 1)
	if locked {
		t.Errorf("expected Topic.locked to stay false")
	}
	assertCount(t, postCountOf(t, h), int64(6))
}

/** Profile.ADMINISTRATOR and Profile.MODERATOR are above Profile.REPLYER, so Bob's level is not enough. */
func TestAReplyerIsForbiddenFromLocking(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	response := h.Post("/forums/1/topics/1/lock")
	h.AssertStatus(response, 403)
	h.AssertForbiddenBody(h.Markup(response))

	locked, _ := topicFlagsOf(t, h, 1)
	if locked {
		t.Errorf("expected Topic.locked to stay false")
	}
	assertCount(t, postCountOf(t, h), int64(6))
}

/** Profile.MODERATOR passes through Permission.moderate of the topic's category (moderateMain = 4). */
func TestAModeratorCanLockATopic(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	response := h.Post("/forums/1/topics/1/lock")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1")
	h.AssertFlashValue(response, "success", lockedFlash)
	if got, _ := topicFlagsOf(t, h, 1); !got {
		t.Errorf("expected Topic.locked=true")
	}
}

func TestLockOfAnUnknownTopicIsNotFoundAndChangesNothing(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	response := h.Post("/forums/1/topics/999/lock")
	h.AssertStatus(response, 404)
	h.AssertNotFoundBody(h.Markup(response))
	h.AssertEmptyFlash(response)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, postCountOf(t, h), int64(6))
}

func TestHideOfAnUnknownTopicIsNotFoundAndChangesNothing(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	response := h.Post("/forums/1/topics/999/hide")
	h.AssertStatus(response, 404)
	h.AssertNotFoundBody(h.Markup(response))

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
}

/** The destination forum is loaded before the entity is touched, so a bad toForumId leaves topic 1 in forum 1. */
func TestMoveToAnUnknownForumIsNotFoundAndKeepsTheTopic(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	response := h.Post("/forums/1/topics/1/move/999")
	h.AssertStatus(response, 404)
	h.AssertNotFoundBody(h.Markup(response))

	assertText(t, forumOfTopic(t, h, 1), "forum=1")
	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))
}

// ~~~~~~~~~~~~ helpers

// storedPost is Java's "subject=" + post.subject + " content=" + post.content + " by=" + post.postedBy.name.
// Java prints a String field, so an absent subject is the literal "null"; Go's row holds a sql.NullString,
// which prints the same word only when the column is NULL (deviation-free: the column is NULL here because
// the reply form sends no subject field, which Play binds to null).
func storedPost(t *testing.T, h *apptest.Harness, id int64) string {
	t.Helper()
	post, err := h.Store.PostByID(id)
	if err != nil {
		t.Fatalf("post %d: %v", id, err)
	}
	if post == nil {
		t.Fatalf("no post %d", id)
	}
	subject := "null"
	if post.Subject.Valid {
		subject = post.Subject.String
	}
	author, err := h.Store.UserByID(post.PostedByID)
	if err != nil {
		t.Fatalf("postedBy of post %d: %v", id, err)
	}
	if author == nil {
		t.Fatalf("no postedBy for post %d", id)
	}
	return "subject=" + subject + " content=" + post.Content + " by=" + author.Name
}
