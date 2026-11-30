// The forum list and forum page suites: test/ForumsPageTest.java, app/views/forum/Forums/index.html and
// app/views/forum/Forums/show.html, in both directions of every conditional.
//
// The totals are decided per category, because Permission is one row per (group, category): below
// Permission.moderate the counts come from the hidden-filtered queries, so the hidden topic 3 and its
// post are not advertised, and forum.Forums.show() drops it from its own list the same way. An
// administrator passes every category through UserGroup.admin, so the hidden topic is counted and listed.
//
// Two things differ from the Java suite, both recorded in MIGRATION_PLAN.md:
//   - D-2: forum.Forums.lock() was a GET, so the (Un)lock control is a POST form here. actionButtons
//     prefixes it with "POST ", and the legacy GET answers 405 instead of 302.
//   - the topic rows come out in the order MariaDB's duplicate weedout produces from
//     "SELECT DISTINCT t ... JOIN Post ... ORDER BY p.postedAt DESC": the row kept for a topic is the
//     first the scan met, so topics sort by their *first* post, newest first. The Java suite pinned that
//     order through Hibernate's identical JPQL, and Go runs the same statement, so the same rows come out.
package suites_test

import (
	"database/sql"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
	"strategyboard/internal/views"
)

// ~~~~~~~~~~~~ index.html

func TestForumsIndexForAnonymousShowsOnlyTheMainCategory(t *testing.T) {
	h := apptest.New(t)

	// Below Permission.moderate the counts come from the visible queries, so hidden topic 3 and its
	// post 4 are not advertised: mainForum1 counts 3 posts in 2 topics, the page 5 posts in 4 topics.
	body := h.Markup(h.Get("/forums"))
	h.AssertPageHeader(body, "Forums", "5 posts in 4 topics")
	assertCategoryTitles(t, body, []string{"Main Category"})

	rows := h.TableRows(body)
	if len(rows) != 3 {
		t.Fatalf("expected 3 forum rows, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<a href=\"/forums/1\">mainForum1</a> <p class=\"light\"> 3 posts in 2 topics </p>"+
		" Main forum 1 description", rows[0])
	// #{if forum.lastPost} true branch, with the view link pointing at the last post's page
	h.AssertContains("by <strong>Moderator</strong> (<a href=\"/forums/1/topics/2?page=1\">view</a>)", rows[0])
	// #{else} branch
	h.AssertContains("<a href=\"/forums/2\">mainForum2</a> <p class=\"light\"> 0 posts in 0 topics </p>", rows[1])
	h.AssertContains("No post", rows[1])
	h.AssertContains("by <strong>Admin</strong> (<a href=\"/forums/5/topics/5?page=1\">view</a>)", rows[2])

	// Category.forUser() excludes the moderators' category for the anonymous user
	h.AssertNotContains("modoForum1", body)
}

func TestForumsIndexForModeratorAddsTheModeratorsCategory(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	// Permission.moderateMain gives Main Category level 4 -> the full counts; Permission.postModerators
	// gives Moderators Category level 3 -> the visible ones, which are 0/0 anyway
	body := h.Markup(h.Get("/forums"))
	h.AssertPageHeader(body, "Forums", "6 posts in 5 topics")
	h.AssertSuccessAlert("Welcome back Moderator !", body)
	assertCategoryTitles(t, body, []string{"Moderators Category", "Main Category"})

	rows := h.TableRows(body)
	if len(rows) != 5 {
		t.Fatalf("expected 5 forum rows, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<a href=\"/forums/3\">modoForum1</a> <p class=\"light\"> 0 posts in 0 topics </p>", rows[0])
	h.AssertContains("No post", rows[0])
	h.AssertContains("<a href=\"/forums/4\">modoForum2</a>", rows[1])
	h.AssertContains("No post", rows[1])
	if got := h.Count("No post", body); got != 3 {
		t.Errorf("expected 3 forums without a last post, got %d", got)
	}
}

func TestForumsIndexForAdministratorCountsHiddenTopicsInTheForumTotals(t *testing.T) {
	h := apptest.New(t)
	h.Login("admin@domain.com", "secret")

	// Forum.getPostsCount()/getTopicsCount() are not filtered by hidden, so mainForum1 counts topic 3
	body := h.Markup(h.Get("/forums"))
	h.AssertPageHeader(body, "Forums", "6 posts in 5 topics")
	assertCategoryTitles(t, body, []string{"Moderators Category", "Main Category"})
	h.AssertContains("4 posts in 3 topics", body)
}

func TestForumsIndexPrintsSingularCountsAndAnEmptyCategoryPanel(t *testing.T) {
	h := apptest.New(t)
	seedForumExtras(t, h)
	h.Login("admin@domain.com", "secret")

	body := h.Markup(h.Get("/forums"))
	h.AssertPageHeader(body, "Forums", "11 posts in 7 topics")
	assertCategoryTitles(t, body, []string{"Moderators Category", "Main Category", "Empty Category"})

	// #{pluralize} singular branches for post and topic
	h.AssertContains("<a href=\"/forums/6\">Solo Forum</a> <p class=\"light\"> 1 post in 1 topic </p>"+
		" Solo forum description", body)
	h.AssertContains("by <strong>Bob</strong> (<a href=\"/forums/6/topics/6?page=1\">view</a>)", body)

	// A category without forums still renders its panel, with an empty tbody
	h.AssertContains("<p>Empty Category</p>", body)
	h.AssertContains("<tbody> </tbody>", body)
}

// ~~~~~~~~~~~~ show.html

func TestForumShowForAnonymousCountsOnlyTheVisibleTopics(t *testing.T) {
	h := apptest.New(t)

	body := h.Markup(h.Get("/forums/1"))
	h.AssertPageHeader(body, "mainForum1", "3 posts in 2 topics")
	h.AssertContains("<nav class=\"breadcrumb\"> <ul> <li><a href=\"/forums\">Forums</a></li>"+
		" <li class=\"is-active\">mainForum1</li> </ul> </nav>", body)

	rows := h.TableRows(body)
	if len(rows) != 2 {
		t.Fatalf("expected 2 topic rows, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<a href=\"/forums/1/topics/2\">Topic Locked</a> </td> <td class=\"infos count\"> 1 </td>"+
		" <td class=\"infos count\"> 0 </td>", rows[0])
	h.AssertNotContains("Topic Hidden", body)

	// #{secure.check 'poster'} and #{secure.check 'moderator'} both fail for an anonymous visitor
	if got := h.ActionButtons(body); len(got) != 0 {
		t.Errorf("expected no action button, got %v", got)
	}
	// #{pagination}: topicsCount (2) fits in the configured pageSize, so the tag renders nothing
	if got := h.PaginationBlock(body); got != "" {
		t.Errorf("expected no pagination block, got %s", got)
	}
}

func TestForumShowForModeratorCountsAndListsHiddenTopics(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	// accessLevel >= moderate -> Forum.getTopicsCount()/getTopics(), which are not hidden-filtered
	body := h.Markup(h.Get("/forums/1"))
	h.AssertPageHeader(body, "mainForum1", "4 posts in 3 topics")
	rows := h.TableRows(body)
	if len(rows) != 3 {
		t.Fatalf("expected 3 topic rows, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<a href=\"/forums/1/topics/3\">Topic Hidden</a>", rows[0])
	assertButtons(t, h.ActionButtons(body),
		[]string{"Post a new topic -> /forums/1/newTopic", "(Un)lock -> POST /forums/1/lock"})
}

func TestForumShowHidesTheNewTopicButtonOfALockedForum(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	setForumLocked(t, h, 1, true)
	// #{ifnot forum.locked} false branch, and #{secure.check 'moderator'} fails for Bob
	assertButtons(t, h.ActionButtons(h.Markup(h.Get("/forums/1"))), nil)

	setForumLocked(t, h, 1, false)
	// #{ifnot forum.locked} true branch
	assertButtons(t, h.ActionButtons(h.Markup(h.Get("/forums/1"))),
		[]string{"Post a new topic -> /forums/1/newTopic"})
}

func TestForumShowOfAPosterInAModeratorsForumHasNoButtons(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	// Permission.postModerators gives the Moderators group accessLevel 3, Permission.viewModerators
	// gives General 1, so the page renders but neither button appears.
	body := h.Markup(h.Get("/forums/3"))
	h.AssertPageHeader(body, "modoForum1", "0 posts in 0 topics")
	if got := h.ActionButtons(body); len(got) != 0 {
		t.Errorf("expected no action button, got %v", got)
	}
	// #{list items:topics} empty branch
	if got := h.TableRows(body); len(got) != 0 {
		t.Errorf("expected no topic row, got %v", got)
	}
}

func TestForumShowOfAnEmptyForumHasNoRows(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	body := h.Markup(h.Get("/forums/2"))
	h.AssertPageHeader(body, "mainForum2", "0 posts in 0 topics")
	if got := h.TableRows(body); len(got) != 0 {
		t.Errorf("expected no topic row, got %v", got)
	}
	if got := h.PaginationBlock(body); got != "" {
		t.Errorf("expected no pagination block, got %s", got)
	}
	assertButtons(t, h.ActionButtons(body), []string{"Post a new topic -> /forums/2/newTopic"})
}

func TestForumShowOfAForumWithASingleTopicAndPost(t *testing.T) {
	h := apptest.New(t)
	seedForumExtras(t, h)
	h.Login("bob@domain.com", "secret")

	// #{pluralize} singular branches for post and topic
	body := h.Markup(h.Get("/forums/6"))
	h.AssertPageHeader(body, "Solo Forum", "1 post in 1 topic")
	rows := h.TableRows(body)
	if len(rows) != 1 {
		t.Fatalf("expected 1 topic row, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<a href=\"/forums/6/topics/6\">Solo topic</a> </td> <td class=\"infos count\"> 1 </td>"+
		" <td class=\"infos count\"> 0 </td>", rows[0])
	// #{if topic.lastPost} true branch
	h.AssertContains("by <strong>Bob</strong> (<a href=\"/forums/6/topics/6?page=1\">view</a>)", rows[0])
}

func TestForumShowPaginatesTopicsAndLinksToTheLastPostPage(t *testing.T) {
	h := apptest.New(t)
	seedForumExtras(t, h)
	h.Login("bob@domain.com", "secret")
	h.PageSize(2)

	firstPage := h.Markup(h.Get("/forums/1"))
	h.AssertPageHeader(firstPage, "mainForum1", "7 posts in 3 topics")
	h.AssertContains("<nav class=\"pagination\"> <ul class=\"pagination-list\">"+
		" <li><a class=\"pagination-link is-current\" href=\"#\">1</a></li>"+
		" <li><a class=\"pagination-link\" href=\"/forums/1?page=2\">2</a></li> </ul> </nav>",
		h.PaginationBlock(firstPage))
	rows := h.TableRows(firstPage)
	if len(rows) != 2 {
		t.Fatalf("expected 2 topic rows on page 1, got %d: %v", len(rows), rows)
	}

	// #{if topic.postsCount > pageSize}: only the topic with 6 posts gets a last page link
	h.AssertContains("&nbsp;<a class=\"last\" href=\"/forums/1/topics/1?page=3\">last page</a>", rows[1])
	if got := h.Count("last page", firstPage); got != 1 {
		t.Errorf("expected 1 last page link, got %d", got)
	}

	secondPage := h.Markup(h.Get("/forums/1?page=2"))
	h.AssertContains("<nav class=\"pagination\"> <ul class=\"pagination-list\">"+
		" <li><a class=\"pagination-link\" href=\"/forums/1?page=1\">1</a></li>"+
		" <li><a class=\"pagination-link is-current\" href=\"#\">2</a></li> </ul> </nav>",
		h.PaginationBlock(secondPage))
	// Forum.getTopics() joins on Post, so the postless topic is counted in topicsCount but never listed
	if got := h.TableRows(secondPage); len(got) != 0 {
		t.Errorf("expected no topic row on page 2, got %v", got)
	}
}

func TestForumShowForModeratorPaginatesTheHiddenTopicsToo(t *testing.T) {
	h := apptest.New(t)
	seedForumExtras(t, h)
	h.Login("admin@domain.com", "secret")
	h.PageSize(2)

	body := h.Markup(h.Get("/forums/1"))
	h.AssertPageHeader(body, "mainForum1", "8 posts in 4 topics")
	h.AssertContains("<nav class=\"pagination\"> <ul class=\"pagination-list\">"+
		" <li><a class=\"pagination-link is-current\" href=\"#\">1</a></li>"+
		" <li><a class=\"pagination-link\" href=\"/forums/1?page=2\">2</a></li> </ul> </nav>",
		h.PaginationBlock(body))
	if got := h.TableRows(body); len(got) != 2 {
		t.Errorf("expected 2 topic rows, got %d: %v", len(got), got)
	}
}

// ~~~~~~~~~~~~ moderation

func TestForumLockAndUnlockToggleTheRowAndFlashOnTheForumsIndex(t *testing.T) {
	h := apptest.New(t)
	h.Login("modo@domain.com", "secret")

	// D-2: Play's GET becomes a POST form. The legacy GET answers 405 and leaves the row alone.
	legacy := h.Get("/forums/1/lock")
	h.AssertStatus(legacy, 405)
	h.AssertHeader(legacy, "Allow", "POST")
	if got := forumLockedFlag(t, h, 1); got != "locked=false" {
		t.Fatalf("the legacy GET mutated the row: %s", got)
	}

	locked := h.Post("/forums/1/lock")
	h.AssertStatus(locked, 302)
	h.AssertLocation(locked, "/forums")
	h.AssertFlashValue(locked, "success", "The forum has been locked.")
	if got := forumLockedFlag(t, h, 1); got != "locked=true" {
		t.Errorf("expected locked=true, got %s", got)
	}
	h.AssertSuccessAlert("The forum has been locked.", h.Markup(h.Get("/forums")))

	// forum/Forums/show.html takes the false branch of #{ifnot forum.locked}: only the moderation
	// button is left
	assertButtons(t, h.ActionButtons(h.Markup(h.Get("/forums/1"))),
		[]string{"(Un)lock -> POST /forums/1/lock"})

	unlocked := h.Post("/forums/1/lock")
	h.AssertStatus(unlocked, 302)
	h.AssertLocation(unlocked, "/forums")
	h.AssertFlashValue(unlocked, "success", "The forum has been unlocked.")
	if got := forumLockedFlag(t, h, 1); got != "locked=false" {
		t.Errorf("expected locked=false, got %s", got)
	}
	h.AssertSuccessAlert("The forum has been unlocked.", h.Markup(h.Get("/forums")))
	assertButtons(t, h.ActionButtons(h.Markup(h.Get("/forums/1"))),
		[]string{"Post a new topic -> /forums/1/newTopic", "(Un)lock -> POST /forums/1/lock"})
}

func TestUnknownForumIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.Login("bob@domain.com", "secret")

	response := h.Get("/forums/999")
	h.AssertStatus(response, 404)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ dead branch of show.html
//
// forum/Forums/show.html's #{if topic.lastPost} false branch is unreachable through the database:
// Topic.getFirstPost() and Topic.getLastPost() read the same rows, and the same row dereferences
// ${topic.firstPost.subject}. Java exercised it with a Topic subclass whose getLastPost() returns null;
// the Go equivalent is the typed data struct of the component, whose LastPost pointer is nil.

func TestForumShowOmitsTheLastPostCellForATopicWithoutALastPost(t *testing.T) {
	h := apptest.New(t)

	ctx := h.PageCtx("bob@domain.com", "/forums/1", "forum.Forums")
	forum, err := h.Store.ForumByID(h.Seed.Forum(t, "mainForum1"))
	if err != nil || forum == nil {
		t.Fatalf("mainForum1: %v", err)
	}
	topic, err := h.Store.TopicByID(h.Seed.Topic(t, "t1"))
	if err != nil || topic == nil {
		t.Fatalf("topic 1: %v", err)
	}

	body := h.Render(views.ForumShowPage(views.ForumShowData{
		Ctx:   ctx,
		Forum: *forum,
		// The Java stub pinned postsCount to 1 while the row itself carries two posts, which is what
		// keeps #{pagination} silent and the last page link absent; the struct does the same.
		Posts:  1,
		Topics: 1,
		Page:   1,
		TopicsOnPage: []views.TopicRow{
			{Topic: *topic, Subject: "Topic Normal", Posts: 1},
		},
	}))
	h.AssertPageHeader(body, "mainForum1", "1 post in 1 topic")

	rows := h.TableRows(body)
	if len(rows) != 1 {
		t.Fatalf("expected 1 topic row, got %d: %v", len(rows), rows)
	}
	h.AssertContains("<a href=\"/forums/1/topics/1\">Topic Normal</a> </td> <td class=\"infos count\"> 1 </td>"+
		" <td class=\"infos count\"> 0 </td> <td class=\"infos\"> </td>", rows[0])
	// the #{if topic.lastPost} false branch writes nothing at all
	h.AssertNotContains("by <strong>", rows[0])
	h.AssertNotContains("view</a>", rows[0])
}

// ~~~~~~~~~~~~ helpers

// seedForumExtras is ForumsPageTest.seedExtras(): a forum with one topic and one post (the singular
// pluralize forms), a topic without any post (a topicsCount that lists nothing), an empty category (the
// empty tbody of index.html) and four extra posts on topic 1 (pagination plus the last page link). The
// counters of data.yml continue, so the ids the assertions pin are forum 6, topic 6, post 7, topic 7 and
// category 7.
func seedForumExtras(t *testing.T, h *apptest.Harness) {
	t.Helper()
	solo := insert(t, h.DB, &models.Forum{
		Name: "Solo Forum", Description: "Solo forum description",
		CategoryID: h.Seed.Category(t, "mainCategory"), DisplayOrder: 6,
	})
	soloTopic := insert(t, h.DB, &models.Topic{ForumID: solo})
	insert(t, h.DB, &models.Post{
		Subject:    sql.NullString{String: "Solo topic", Valid: true},
		Content:    "Solo post content.",
		PostedAt:   time.Now(),
		PostedByID: h.Seed.User(t, "bob"),
		TopicID:    soloTopic,
	})

	// A topic with no post at all: counted by topicsCount, never listed, because both list queries join Post.
	insert(t, h.DB, &models.Topic{ForumID: h.Seed.Forum(t, "mainForum1")})

	empty := insert(t, h.DB, &models.Category{Name: "Empty Category", DisplayOrder: int32p(7)})
	insert(t, h.DB, &models.Permission{CategoryID: empty, GroupID: h.Seed.Group(t, "users"), AccessLevel: models.AccessView})

	// The extra posts land in later seconds than every fixture date, so topic 1 stays the topic with a
	// last page, and forum 1's last post becomes one of them.
	busy := h.Seed.Topic(t, "t1")
	modo := h.Seed.User(t, "modo")
	for i := 0; i < 4; i++ {
		insert(t, h.DB, &models.Post{
			Subject:    sql.NullString{String: fmt.Sprintf("Extra post %d", i), Valid: true},
			Content:    fmt.Sprintf("Extra content %d", i),
			PostedAt:   time.Now().Add(time.Duration(i) * time.Second),
			PostedByID: modo,
			TopicID:    busy,
		})
	}
}

func setForumLocked(t *testing.T, h *apptest.Harness, forumID int64, locked bool) {
	t.Helper()
	if err := h.DB.Model(&models.Forum{ID: forumID}).Update("locked", models.Bit(locked)).Error; err != nil {
		t.Fatalf("set forum %d locked: %v", forumID, err)
	}
}

func forumLockedFlag(t *testing.T, h *apptest.Harness, forumID int64) string {
	t.Helper()
	forum, err := h.Store.ForumByID(forumID)
	if err != nil {
		t.Fatalf("forum %d: %v", forumID, err)
	}
	if forum == nil {
		t.Fatalf("forum %d: no row", forumID)
	}
	return fmt.Sprintf("locked=%t", bool(forum.Locked))
}

// assertCategoryTitles is ForumsPageTest.categoryTitles(): the bare <p> of every category header, in
// document order. The layout writes no other bare <p>, so the list is exactly the categories.
func assertCategoryTitles(t *testing.T, body string, want []string) {
	t.Helper()
	titles := []string{}
	for _, match := range regexp.MustCompile(`<p>([^<]*)</p>`).FindAllStringSubmatch(body, -1) {
		titles = append(titles, match[1])
	}
	if strings.Join(titles, ", ") != strings.Join(want, ", ") {
		t.Errorf("expected categories %v, got %v", want, titles)
	}
}

func assertButtons(t *testing.T, got []string, want []string) {
	t.Helper()
	if strings.Join(got, ", ") != strings.Join(want, ", ") {
		t.Errorf("expected buttons %v, got %v", want, got)
	}
}
