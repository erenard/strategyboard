// The topic-deletion suite: test/TopicsDeleteTest.java, controllers.forum.Topics.delete().
//
// The route declares POST only (conf/routes, and D-2 keeps that shape), so the action is never reachable
// through a GET.
//
// Branches and behaviours pinned below:
//   - Topic.findById(topicId) then notFoundIfNull(): an unknown id answers 404 with errors/404.html.
//   - topic.delete() cascades: Topic.posts is @OneToMany(cascade = CascadeType.ALL), so removing a topic
//     removes its posts too, and the counters move by more than one row.
//   - flash.success("success.topic.deleted") resolves through conf/messages into
//     "The topic has been deleted.", and the alert appears on the forum page the redirect target renders:
//     Forums.show(forumId, null) is a controller method called from another one, so ControllersEnhancer
//     turns it into a redirect - 302 + Location /forums/{forumId}.
//   - forumId is never compared with topic.forum: the topic is loaded by topicId alone, so a url naming a
//     forum the topic does not belong to still deletes it and redirects to that forum's page.
//   - Neither locked nor hidden topics are spared: the only guard is @Check(Profile.ADMINISTRATOR).
//   - Secure.checkAccess() keeps flash("url") as `GET ? request.url : Play.ctxPath + "/"`, so an anonymous
//     POST is redirected to /login with url = / rather than the delete path.
//   - Profile.Security.check() fails for a moderator and for a replyer, and Profile.Security.onCheckFailed()
//     is the module default, which calls forbidden() and renders errors/403.html.
//
// The suites each start from test/data.yml: forums 1..5, topics 1..5 (t1, t2 locked, t3 hidden, news1 and
// news2 in forum 5), posts 1..6 (p1 and p2 on t1, p3 on t2, p4 on t3, p5 on news1, p6 on news2).
package suites_test

import (
	"testing"

	"gorm.io/gorm"

	"strategyboard/internal/apptest"
)

const deletedFlash = "The topic has been deleted."

// assertPresent is the assertNotNull(inTransaction(() -> Topic.findById(id))) of the Java suite.
func assertPresent(t *testing.T, db *gorm.DB, table string, id int64) {
	t.Helper()
	var count int64
	if err := db.Table(table).Where("id = ?", id).Count(&count).Error; err != nil {
		t.Fatalf("count of %s %d: %v", table, id, err)
	}
	if count == 0 {
		t.Fatalf("%s %d is gone", table, id)
	}
}

// ~~~~~~~~~~~~ the rows the delete removes

/** t1 carries p1 and p2, so the cascade takes two posts with the topic. */
func TestDeleteRemovesTheTopicAndCascadesToItsPosts(t *testing.T) {
	h := apptest.New(t)
	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))

	h.Login("admin@domain.com", "secret")
	response := h.Post("/forums/1/topics/1/delete")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1")
	h.AssertFlashValue(response, "success", deletedFlash)
	h.AssertEmptyErrors(response)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(4))
	assertDeleted(t, h.DB, "Topic", 1)
	assertDeleted(t, h.DB, "Post", 1)
	assertDeleted(t, h.DB, "Post", 2)
	assertPresent(t, h.DB, "Topic", 2)
	assertPresent(t, h.DB, "Post", 3)

	// app/views/forum/Forums/show.html: forum 1 keeps t2 and t3, one post each
	body := h.Markup(h.Get("/forums/1"))
	h.AssertSuccessAlert(deletedFlash, body)
	h.AssertPageHeader(body, "mainForum1", "2 posts in 2 topics")
	h.AssertContains("<a href=\"/forums/1/topics/2\">Topic Locked</a>", body)
	h.AssertContains("<a href=\"/forums/1/topics/3\">Topic Hidden</a>", body)
	h.AssertNotContains("/forums/1/topics/1", body)
}

/** A locked topic is deleted without a word: the guard is the profile, not the topic flags. */
func TestDeleteOfALockedTopicIsAcceptedByTheAdministrator(t *testing.T) {
	h := apptest.New(t)

	h.Login("admin@domain.com", "secret")
	response := h.Post("/forums/1/topics/2/delete")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1")
	h.AssertFlashValue(response, "success", deletedFlash)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(5))
	assertDeleted(t, h.DB, "Topic", 2)
	assertDeleted(t, h.DB, "Post", 3)

	h.AssertSuccessAlert(deletedFlash, h.Markup(h.Get("/forums/1")))
}

/** A hidden topic is deleted as well: Topics.show() only forbids it below Permission.moderate. */
func TestDeleteOfAHiddenTopicIsAcceptedByTheAdministrator(t *testing.T) {
	h := apptest.New(t)

	h.Login("admin@domain.com", "secret")
	response := h.Post("/forums/1/topics/3/delete")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1")
	h.AssertFlashValue(response, "success", deletedFlash)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(5))
	assertDeleted(t, h.DB, "Topic", 3)
	assertDeleted(t, h.DB, "Post", 4)

	// forum 1 keeps t1 with its two posts, and t2
	body := h.Markup(h.Get("/forums/1"))
	h.AssertPageHeader(body, "mainForum1", "3 posts in 2 topics")
	h.AssertContains("<a href=\"/forums/1/topics/1\">Topic Normal</a>", body)
}

// ~~~~~~~~~~~~ forumId is only the redirect target

/** Topic 4 belongs to forum 5 (Home Page); the url names forum 1, and topic 4 still disappears. */
func TestDeleteDoesNotCompareTheTopicWithTheForumNamedInTheUrl(t *testing.T) {
	h := apptest.New(t)

	h.Login("admin@domain.com", "secret")
	response := h.Post("/forums/1/topics/4/delete")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/forums/1")
	h.AssertFlashValue(response, "success", deletedFlash)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(5))
	assertDeleted(t, h.DB, "Topic", 4)
	assertDeleted(t, h.DB, "Post", 5)
	// news2 is the topic of forum 5 that survives
	assertPresent(t, h.DB, "Topic", 5)
	assertPresent(t, h.DB, "Post", 6)

	body := h.Markup(h.Get("/forums/1"))
	h.AssertSuccessAlert(deletedFlash, body)
	h.AssertPageHeader(body, "mainForum1", "4 posts in 3 topics")
	h.AssertNotContains("/forums/5/topics/4", body)
}

func TestDeleteOfAnUnknownTopicIsNotFoundAndRemovesNothing(t *testing.T) {
	h := apptest.New(t)

	h.Login("admin@domain.com", "secret")
	response := h.Post("/forums/1/topics/999/delete")
	h.AssertStatus(response, 404)
	h.AssertHeader(response, "Content-Type", "text/html; charset=utf-8")
	h.AssertNotFoundBody(h.Markup(response))
	h.AssertEmptyFlash(response)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))
	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))
}

// ~~~~~~~~~~~~ guards

func TestAnonymousIsRedirectedToLoginAndTheUrlOfTheRootIsKept(t *testing.T) {
	h := apptest.New(t)

	response := h.Post("/forums/1/topics/1/delete")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	// Secure.checkAccess() keeps Play.ctxPath + "/" for a POST, so the delete path is not remembered
	h.AssertFlashValue(response, "url", "/")
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected no session, got %q", got)
	}

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))
	assertPresent(t, h.DB, "Topic", 1)
}

func TestAModeratorIsForbiddenFromDeletingATopic(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	response := h.Post("/forums/1/topics/1/delete")
	h.AssertStatus(response, 403)
	h.AssertEmptyFlash(response)

	body := h.Markup(response)
	h.AssertForbiddenBody(body)
	// errors/403.html is the app template, so the flash of login() is an alert rather than a flash box
	h.AssertSuccessAlert("Welcome back Moderator !", body)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))
	assertPresent(t, h.DB, "Topic", 1)
}

/** Profile.ADMINISTRATOR is above Profile.REPLYER, so Bob's permission level of the category is not enough. */
func TestAReplyerIsForbiddenFromDeletingATopic(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	response := h.Post("/forums/1/topics/1/delete")
	h.AssertStatus(response, 403)

	body := h.Markup(response)
	h.AssertForbiddenBody(body)
	h.AssertSuccessAlert("Welcome back Bob !", body)
	h.AssertNotContains("/forums/1/topics/1/delete", body)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))
	assertPresent(t, h.DB, "Topic", 1)
}

// ~~~~~~~~~~~~ the forum page the redirect points at

/** Two deletes in a row: the flash of the second one replaces the first, and both rows are gone. */
func TestConsecutiveDeletesLeaveOnlyTheFlashOfTheLastOne(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	h.AssertFlashValue(h.Post("/forums/1/topics/1/delete"), "success", deletedFlash)
	h.AssertFlashValue(h.Post("/forums/1/topics/2/delete"), "success", deletedFlash)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(3))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(3))
	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))

	body := h.Markup(h.Get("/forums/1"))
	h.AssertSuccessAlert(deletedFlash, body)
	if got := h.Count(deletedFlash, body); got != 1 {
		t.Errorf("expected one alert, got %d", got)
	}
	// #{pluralize} turns the singular counts into "1 post in 1 topic"
	h.AssertPageHeader(body, "mainForum1", "1 post in 1 topic")
	h.AssertContains("<a href=\"/forums/1/topics/3\">Topic Hidden</a>", body)
}
