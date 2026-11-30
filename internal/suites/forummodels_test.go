// The forum model suites: test/CategoryModelTest.java, test/ForumModelTest.java,
// test/TopicModelTest.java and test/PostModelTest.java. They issue no request; every assertion goes
// through the persistence layer the templates read (internal/queries) and through the delete path the
// admin pages use (internal/crud.Handler.DeleteRow).
package suites_test

import (
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
)

// ~~~~~~~~~~~~ Category (test/CategoryModelTest.java)

func TestCategoryFixtureRowsInIdOrder(t *testing.T) {
	h := apptest.New(t)

	moderators := mustRow[models.Category](t, h.DB, "Category", 1)
	main := mustRow[models.Category](t, h.DB, "Category", 2)
	assertCount(t, moderators.ID, 1)
	assertCount(t, main.ID, 2)
	assertText(t, moderators.String(), "Moderators Category")
	assertText(t, main.String(), "Main Category")
	assertText(t, moderators.Name, "Moderators Category")
	assertText(t, main.Name, "Main Category")

	// data.yml never sets displayOrder, and Fixtures only writes the keys it finds, so Java keeps the
	// @Required Integer null. Go stores and reads it the same way: the column stays NULL.
	assertNoNumber(t, moderators.DisplayOrder)
	assertNoNumber(t, main.DisplayOrder)

	all, err := h.Store.AllCategories()
	if err != nil {
		t.Fatal(err)
	}
	assertText(t, names(all), "[Moderators Category, Main Category]")
	assertCount(t, tableCount(t, h.DB, "Category"), 2)
}

func TestCategoryCountsIncludeHiddenTopics(t *testing.T) {
	h := apptest.New(t)

	// Main Category: mainForum1, mainForum2 and homePage; 5 topics and 6 posts, the hidden topic t3 and
	// its post included because none of the three counts filters on hidden.
	assertCount(t, categoryForumCount(t, h.DB, 2), 3)
	assertCount(t, categoryCount(t, h.Store, "Topic", 2, false), 5)
	assertCount(t, categoryCount(t, h.Store, "Post", 2, false), 6)

	// Moderators Category: two forums, no topic in data.yml.
	assertCount(t, categoryForumCount(t, h.DB, 1), 2)
	assertCount(t, categoryCount(t, h.Store, "Topic", 1, false), 0)
	assertCount(t, categoryCount(t, h.Store, "Post", 1, false), 0)
}

func TestCategoryVisibleCountsDropHiddenTopics(t *testing.T) {
	h := apptest.New(t)

	// The hidden topic t3 of mainForum1 and its post are dropped, which is why 5 becomes 4 here.
	assertCount(t, categoryCount(t, h.Store, "Topic", 2, true), 4)
	assertCount(t, categoryCount(t, h.Store, "Post", 2, true), 5)
	assertCount(t, categoryCount(t, h.Store, "Topic", 2, false), 5)
	assertCount(t, categoryCount(t, h.Store, "Post", 2, false), 6)

	// Moderators Category holds no topic at all.
	assertCount(t, categoryCount(t, h.Store, "Topic", 1, true), 0)
	assertCount(t, categoryCount(t, h.Store, "Post", 1, true), 0)
}

func TestCategoryForumsPaginateWithoutAnyOrderingClause(t *testing.T) {
	h := apptest.New(t)

	// Forum.find("category = ?1") has no order by, so the rows come back in insertion order; Go orders by
	// id, which is the order the fixtures inserted them in.
	assertText(t, names(storeForums(t, h.Store, 2, 1, 10)), "[mainForum1, mainForum2, Home Page]")
	assertText(t, names(storeForums(t, h.Store, 1, 1, 10)), "[modoForum1, modoForum2]")
	assertText(t, names(storeForums(t, h.Store, 2, 2, 2)), "[Home Page]")
	assertText(t, names(storeForums(t, h.Store, 2, 3, 2)), "[]")
}

func TestCategoryLastPostIsTheNewestPostOfTheCategory(t *testing.T) {
	h := apptest.New(t)

	// Play does not filter hidden topics here. The hidden topic t3 holds post 4, older than post 6, so
	// the filter cannot be seen; Forum.getLastPost() is where the filter matters.
	last := categoryLastPost(t, h.Store, 2)
	assertText(t, postLine(last), "6:Second news@2024-01-06 01:00:00")
	assertAuthor(t, h.Store, last, "admin@domain.com")

	// Moderators Category holds no post, so getLastPost() answers null.
	assertText(t, postLine(categoryLastPost(t, h.Store, 1)), "null")
}

func TestCategoriesForUserListsThePermittedCategories(t *testing.T) {
	h := apptest.New(t)

	for _, pair := range []struct {
		email  string
		want   string
		sorted bool
	}{
		// No Permission row for the Admin group: the query needs p.accessLevel > 0.
		{email: "admin@domain.com", want: "[]"},
		// Moderators hold moderateMain (4) and postModerators (3), the General group postMain (3) and
		// postModerators (3). "select distinct" has no order by, so the pair is compared as a set.
		{email: "modo@domain.com", want: "[Main Category, Moderators Category]", sorted: true},
		{email: "bob@domain.com", want: "[Main Category, Moderators Category]", sorted: true},
		// The anonymous group only has viewMain (accessLevel 1), which still passes "> 0".
		{email: "anonymous@domain.com", want: "[Main Category]"},
		{email: "nope@domain.com", want: "[]"},
	} {
		categories, err := h.Store.CategoriesForUser(pair.email)
		if err != nil {
			t.Fatal(err)
		}
		got := names(categories)
		if pair.sorted {
			got = sortedNames(categories)
		}
		assertText(t, got, pair.want)
	}

	// The groups the query walks through are the fixture's four.
	for _, pair := range []struct {
		email string
		group string
	}{
		{"admin@domain.com", "Admin"},
		{"modo@domain.com", "Moderators"},
		{"bob@domain.com", "General"},
		{"anonymous@domain.com", "Anonymous"},
	} {
		user := mustUser(t, h.Store, pair.email)
		assertText(t, mustRow[models.UserGroup](t, h.DB, "UserGroup", user.GroupID).Name, pair.group)
	}
}

func TestCategoryCreateProducesAnEmptyCategory(t *testing.T) {
	h := apptest.New(t)

	fresh := insert(t, h.DB, &models.Category{Name: "Fresh Category", DisplayOrder: int32p(7)})
	assertCount(t, fresh, 3)
	row := mustRow[models.Category](t, h.DB, "Category", fresh)
	assertText(t, row.Name, "Fresh Category")
	assertNumber(t, row.DisplayOrder, 7)

	assertCount(t, categoryForumCount(t, h.DB, fresh), 0)
	assertCount(t, categoryCount(t, h.Store, "Topic", fresh, false), 0)
	assertCount(t, categoryCount(t, h.Store, "Post", fresh, false), 0)
	assertText(t, names(storeForums(t, h.Store, fresh, 1, 10)), "[]")
	assertText(t, postLine(categoryLastPost(t, h.Store, fresh)), "null")

	assertCount(t, tableCount(t, h.DB, "Category"), 3)
	all, err := h.Store.AllCategories()
	if err != nil {
		t.Fatal(err)
	}
	assertText(t, names(all), "[Moderators Category, Main Category, Fresh Category]")
}

func TestCategoryDeleteRemovesACategoryNothingPointsAt(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	fresh := insert(t, h.DB, &models.Category{Name: "Fresh Category", DisplayOrder: int32p(7)})
	if err := handler.DeleteRow(crudEntity(t, "admincategories"), fresh); err != nil {
		t.Fatalf("delete of a fresh category: %v", err)
	}
	assertCount(t, tableCount(t, h.DB, "Category"), 2)
	assertDeleted(t, h.DB, "Category", fresh)
}

func TestCategoryDeleteIsRefusedByThePermissionsThatPointAtIt(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	// Category cascades to Forum only: the permissions collection is commented out in the entity. The
	// cascade reaches the forums of Main Category, and MariaDB refuses them through Permission.category_id.
	assertText(t, names(storeForums(t, h.Store, 2, 1, 10)), "[mainForum1, mainForum2, Home Page]")
	err := handler.DeleteRow(crudEntity(t, "admincategories"), 2)
	assertForeignKeyFailure(t, err, "Permission")
}

func TestNothingIsRemovedWhenTheDeleteOfACategoryIsRefused(t *testing.T) {
	// Play's transaction is rollback-only after the failed flush, so its surviving rows are counted in a
	// transaction of its own. The Go cascade runs as one transaction, which rolls back the same way.
	h := apptest.New(t)
	handler := crudHandler(t, h)

	err := handler.DeleteRow(crudEntity(t, "admincategories"), 2)
	assertForeignKeyFailure(t, err, "Permission")

	assertCount(t, tableCount(t, h.DB, "Category"), 2)
	assertCount(t, tableCount(t, h.DB, "Permission"), 5)
	assertCount(t, tableCount(t, h.DB, "Forum"), 5)
	assertCount(t, tableCount(t, h.DB, "Topic"), 5)
	assertCount(t, tableCount(t, h.DB, "Post"), 6)
	assertText(t, mustRow[models.Category](t, h.DB, "Category", 2).String(), "Main Category")

	// getLastPost() walks the category through its forums, so the news post of the Home Page forum
	// (post 6) is still the newest one of Main Category.
	assertText(t, postLine(categoryLastPost(t, h.Store, 2)), "6:Second news@2024-01-06 01:00:00")
}

// ~~~~~~~~~~~~ Forum (test/ForumModelTest.java)

func TestForumFixtureRow(t *testing.T) {
	h := apptest.New(t)

	forum := mustRow[models.Forum](t, h.DB, "Forum", 1)
	assertText(t, forum.Name, "mainForum1")
	assertText(t, forum.String(), "mainForum1")
	category := mustRow[models.Category](t, h.DB, "Category", forum.CategoryID)
	assertText(t, category.String(), "Main Category")
	assertCount(t, category.ID, 2)
	assertCount(t, forum.DisplayOrder, 1)
	if forum.Locked {
		t.Fatal("forum 1 locked: the fixture writes false")
	}
	assertCount(t, tableCount(t, h.DB, "Forum"), 5)

	var all []models.Forum
	if err := h.DB.Order("id").Find(&all).Error; err != nil {
		t.Fatal(err)
	}
	assertText(t, names(all), "[mainForum1, mainForum2, modoForum1, modoForum2, Home Page]")
}

func TestForumVisibleCountsSkipHiddenTopics(t *testing.T) {
	h := apptest.New(t)

	// Forum 1: t1 (posts 1 and 2), t2 (post 3), t3 hidden (post 4).
	assertCount(t, forumCount(t, h.Store, 1, "Topic", false), 3)
	assertCount(t, forumCount(t, h.Store, 1, "Topic", true), 2)
	assertCount(t, forumCount(t, h.Store, 1, "Post", false), 4)
	assertCount(t, forumCount(t, h.Store, 1, "Post", true), 3)

	// homePage: news1 and news2, nothing hidden.
	assertCount(t, forumCount(t, h.Store, 5, "Topic", false), 2)
	assertCount(t, forumCount(t, h.Store, 5, "Topic", true), 2)
	assertCount(t, forumCount(t, h.Store, 5, "Post", false), 2)
	assertCount(t, forumCount(t, h.Store, 5, "Post", true), 2)

	// modoForum1: a forum with no topic at all.
	for _, table := range []string{"Topic", "Post"} {
		assertCount(t, forumCount(t, h.Store, 3, table, false), 0)
		assertCount(t, forumCount(t, h.Store, 3, table, true), 0)
	}
}

func TestForumTopicListsAreOrderedByTheNewestPostOfEachTopic(t *testing.T) {
	h := apptest.New(t)

	// Post 4 (hidden topic, 2024-01-04) is the newest post of Forum 1, so t3 comes first even though the
	// list is not filtered here.
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 1, 1, 10, true)),
		"[3:Topic Hidden, 2:Topic Locked, 1:Topic Normal]")
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 1, 1, 10, false)),
		"[2:Topic Locked, 1:Topic Normal]")
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 5, 1, 10, true)),
		"[5:Second news, 4:First news]")
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 3, 1, 10, true)), "[]")
}

func TestForumTopicListsPaginateOnTheSortedRows(t *testing.T) {
	h := apptest.New(t)

	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 1, 2, 2, true)), "[1:Topic Normal]")
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 1, 3, 2, true)), "[]")
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 1, 1, 1, false)), "[2:Topic Locked]")
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 1, 2, 1, false)), "[1:Topic Normal]")
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 1, 3, 1, false)), "[]")
}

func TestForumLastPostIsTheNewestPostOfAVisibleTopic(t *testing.T) {
	h := apptest.New(t)

	// Post 4 belongs to the hidden topic t3 and is the newest one in Forum 1; getLastPost() answers post 3
	// instead, the newest post of a visible topic.
	last := forumLastPost(t, h.Store, 1)
	assertText(t, postLine(last), "3:Topic Locked@2024-01-03 01:00:00")
	assertAuthor(t, h.Store, last, "modo@domain.com")

	last = forumLastPost(t, h.Store, 5)
	assertText(t, postLine(last), "6:Second news@2024-01-06 01:00:00")
	assertAuthor(t, h.Store, last, "admin@domain.com")

	// A forum without any post answers null, which is what Forums/show.html renders as no last-post line.
	assertText(t, postLine(forumLastPost(t, h.Store, 3)), "null")
}

func TestForumCreateProducesAnEmptyForum(t *testing.T) {
	h := apptest.New(t)

	fresh := insert(t, h.DB, &models.Forum{
		Name: "Fresh Forum", Description: "Fresh description", DisplayOrder: 6, CategoryID: 2,
	})
	assertCount(t, fresh, 6)
	row := mustRow[models.Forum](t, h.DB, "Forum", fresh)
	assertText(t, row.Name, "Fresh Forum")
	assertText(t, row.Description, "Fresh description")
	assertCount(t, row.DisplayOrder, 6)
	if row.Locked {
		t.Fatal("new forum locked: the constructor leaves it false")
	}
	assertText(t, mustRow[models.Category](t, h.DB, "Category", row.CategoryID).String(), "Main Category")

	assertCount(t, forumCount(t, h.Store, fresh, "Topic", false), 0)
	assertCount(t, forumCount(t, h.Store, fresh, "Post", false), 0)
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, fresh, 1, 10, true)), "[]")
	assertText(t, postLine(forumLastPost(t, h.Store, fresh)), "null")
	assertCount(t, tableCount(t, h.DB, "Forum"), 6)

	// The topics collection is not initialised by the constructor, unlike PlayedGame.scores. In Go the row
	// only holds the forum_id column, so there is no field that could be read.
	var topics []models.Topic
	if err := h.DB.Where("forum_id = ?", fresh).Find(&topics).Error; err != nil {
		t.Fatal(err)
	}
	assertCount(t, int64(len(topics)), 0)
}

func TestForumNewTopicAddsATopicWithOnePost(t *testing.T) {
	h := apptest.New(t)

	fresh := insert(t, h.DB, &models.Forum{
		Name: "Fresh Forum", Description: "Fresh description", DisplayOrder: 6, CategoryID: 2,
	})
	topic, err := h.Store.CreateTopic(fresh, mustUser(t, h.Store, "bob@domain.com").ID, "Fresh topic", "Fresh content")
	if err != nil {
		t.Fatal(err)
	}
	assertCount(t, topic.ID, 6)
	assertCount(t, topic.ForumID, 6)
	assertCount(t, topicPostsCount(t, h.Store, topic.ID), 1)

	assertCount(t, forumCount(t, h.Store, fresh, "Topic", false), 1)
	assertCount(t, forumCount(t, h.Store, fresh, "Topic", true), 1)
	assertCount(t, forumCount(t, h.Store, fresh, "Post", false), 1)
	assertCount(t, forumCount(t, h.Store, fresh, "Post", true), 1)
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, fresh, 1, 10, true)), "[6:Fresh topic]")

	// The post of a topic made in Go carries the wall clock, so only its author is pinned.
	last := forumLastPost(t, h.Store, fresh)
	if last == nil {
		t.Fatal("forum last post: nil")
	}
	assertAuthor(t, h.Store, last, "bob@domain.com")
}

func TestForumDeleteCascadesToTheTopicsAndTheirPosts(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	// Forum.topics cascades, and Topic cascades further down to Post, so removing forum 1 takes its three
	// topics and their four posts with it. Play only runs the cascade when the topics collection is
	// loaded; Go walks the children by forum_id, which is why the same rows go whatever was read first.
	if err := handler.DeleteRow(crudEntity(t, "adminforums"), 1); err != nil {
		t.Fatalf("delete of mainForum1: %v", err)
	}
	assertCount(t, tableCount(t, h.DB, "Forum"), 4)
	assertCount(t, tableCount(t, h.DB, "Topic"), 2)
	assertCount(t, tableCount(t, h.DB, "Post"), 2)
	assertDeleted(t, h.DB, "Forum", 1)
	assertDeleted(t, h.DB, "Topic", 1)
	assertDeleted(t, h.DB, "Topic", 2)
	assertDeleted(t, h.DB, "Topic", 3)
	assertDeleted(t, h.DB, "Post", 1)
	assertDeleted(t, h.DB, "Post", 2)
	assertDeleted(t, h.DB, "Post", 3)
	assertDeleted(t, h.DB, "Post", 4)

	var all []models.Forum
	if err := h.DB.Order("id").Find(&all).Error; err != nil {
		t.Fatal(err)
	}
	assertText(t, names(all), "[mainForum2, modoForum1, modoForum2, Home Page]")
}

func TestForumWithNoTopicCanBeRemoved(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	if err := handler.DeleteRow(crudEntity(t, "adminforums"), 3); err != nil {
		t.Fatalf("delete of modoForum1: %v", err)
	}
	assertCount(t, tableCount(t, h.DB, "Forum"), 4)
	assertDeleted(t, h.DB, "Forum", 3)
	// The other moderators forum is untouched.
	assertText(t, mustRow[models.Forum](t, h.DB, "Forum", 4).String(), "modoForum2")
	assertCount(t, tableCount(t, h.DB, "Topic"), 5)
	assertCount(t, tableCount(t, h.DB, "Post"), 6)
}

func TestForumAndScenarioRowsNeverMeet(t *testing.T) {
	// Forum lives in the forum package, Scenario in the leaderboard one: the forum fixtures and the
	// leaderboard fixtures are separate tables.
	h := apptest.New(t)
	assertCount(t, tableCount(t, h.DB, "Scenario"), 0)
	assertCount(t, tableCount(t, h.DB, "Forum"), 5)
}

// ~~~~~~~~~~~~ Topic (test/TopicModelTest.java)

func TestTopicHasNoSubjectOfItsOwn(t *testing.T) {
	h := apptest.New(t)

	topic := mustRow[models.Topic](t, h.DB, "Topic", 1)
	assertText(t, mustRow[models.Forum](t, h.DB, "Forum", topic.ForumID).String(), "mainForum1")
	assertCount(t, topic.Views, 0)
	if topic.Locked || topic.Hidden {
		t.Fatalf("topic 1 defaults: locked %v hidden %v", topic.Locked, topic.Hidden)
	}

	// The title comes from the first post, not from a field of Topic: data.yml writes a subject key on
	// every topic, and Hibernate only binds properties the entity declares, so that key is ignored.
	assertText(t, topicPost(t, h.Store, 1, "first").Subject.String, "Topic Normal")

	if field, ok := reflect.TypeOf(models.Topic{}).FieldByName("Subject"); ok {
		t.Fatalf("models.Topic declares a Subject field: %s", field.Name)
	}
}

func TestFlagsOfEveryFixtureTopic(t *testing.T) {
	h := apptest.New(t)

	for _, pair := range []struct {
		id     int64
		locked bool
		hidden bool
	}{
		{1, false, false}, {2, true, false}, {3, false, true}, {4, false, false}, {5, false, false},
	} {
		topic := mustRow[models.Topic](t, h.DB, "Topic", pair.id)
		if bool(topic.Locked) != pair.locked || bool(topic.Hidden) != pair.hidden {
			t.Fatalf("topic %d: locked %v hidden %v, want %v/%v", pair.id, topic.Locked, topic.Hidden, pair.locked, pair.hidden)
		}
	}

	assertCount(t, tableCount(t, h.DB, "Topic"), 5)
	var all []models.Topic
	if err := h.DB.Order("id").Find(&all).Error; err != nil {
		t.Fatal(err)
	}
	got := make([]int64, 0, len(all))
	for _, topic := range all {
		got = append(got, topic.ID)
	}
	assertText(t, idList(got), "[1, 2, 3, 4, 5]")
}

func TestTopicPostsAreListedInInsertionOrder(t *testing.T) {
	h := apptest.New(t)

	assertCount(t, topicPostsCount(t, h.Store, 1), 2)
	assertText(t, postLines(storePosts(t, h.Store, 1, 1, 10)),
		"[1:Topic Normal@2024-01-01 01:00:00, 2:Topic Normal reply@2024-01-02 01:00:00]")

	// No order by: page 2 of size 1 is the second inserted post, page 3 is empty.
	assertText(t, postLines(storePosts(t, h.Store, 1, 1, 1)), "[1:Topic Normal@2024-01-01 01:00:00]")
	assertText(t, postLines(storePosts(t, h.Store, 1, 2, 1)), "[2:Topic Normal reply@2024-01-02 01:00:00]")
	assertText(t, postLines(storePosts(t, h.Store, 1, 3, 1)), "[]")
}

func TestTopicFirstAndLastPostAreOrderedByPostedAt(t *testing.T) {
	h := apptest.New(t)

	for _, pair := range []struct {
		topic  int64
		which  string
		line   string
		author string
	}{
		{1, "first", "1:Topic Normal@2024-01-01 01:00:00", "bob@domain.com"},
		{1, "last", "2:Topic Normal reply@2024-01-02 01:00:00", "modo@domain.com"},
		{2, "last", "3:Topic Locked@2024-01-03 01:00:00", "modo@domain.com"},
		{4, "first", "5:First news@2024-01-05 01:00:00", "admin@domain.com"},
	} {
		post := topicPost(t, h.Store, pair.topic, pair.which)
		assertText(t, postLine(post), pair.line)
		assertAuthor(t, h.Store, post, pair.author)
	}

	// A topic with a single post answers the same post twice.
	first := topicPost(t, h.Store, 4, "first")
	last := topicPost(t, h.Store, 4, "last")
	assertCount(t, first.ID, last.ID)
}

func TestTopicVoicesCountCountsTheDistinctAuthors(t *testing.T) {
	h := apptest.New(t)

	// t1 is started by Bob and answered by the moderator: two voices, two posts.
	assertCount(t, topicVoicesCount(t, h.Store, 1), 2)
	assertCount(t, topicVoicesCount(t, h.Store, 2), 1)
	assertCount(t, topicVoicesCount(t, h.Store, 3), 1)
	assertCount(t, topicVoicesCount(t, h.Store, 4), 1)
}

func TestTopicCreateProducesOnePostAndTheDefaults(t *testing.T) {
	h := apptest.New(t)

	topic, err := h.Store.CreateTopic(1, mustUser(t, h.Store, "bob@domain.com").ID, "Fresh topic", "Fresh content")
	if err != nil {
		t.Fatal(err)
	}
	assertCount(t, topic.ID, 6)
	assertCount(t, topic.ForumID, 1)
	assertCount(t, topic.Views, 0)
	if topic.Locked || topic.Hidden {
		t.Fatalf("new topic defaults: locked %v hidden %v", topic.Locked, topic.Hidden)
	}
	assertCount(t, topicPostsCount(t, h.Store, topic.ID), 1)

	first := topicPost(t, h.Store, topic.ID, "first")
	assertText(t, first.Subject.String, "Fresh topic")
	assertAuthor(t, h.Store, first, "bob@domain.com")
	if first.PostedAt.IsZero() {
		t.Fatal("new topic post has no timestamp")
	}
	assertCount(t, tableCount(t, h.DB, "Topic"), 6)
}

func TestTopicReplyAddsAPostOfItsOwn(t *testing.T) {
	h := apptest.New(t)

	topic, err := h.Store.CreateTopic(1, mustUser(t, h.Store, "bob@domain.com").ID, "Fresh topic", "Fresh content")
	if err != nil {
		t.Fatal(err)
	}
	replied, err := h.Store.Reply(topic.ID, mustUser(t, h.Store, "modo@domain.com").ID,
		sql.NullString{String: "Reply", Valid: true}, "Reply content")
	if err != nil {
		t.Fatal(err)
	}

	// The topic's own post takes id 7, the reply id 8, and no query runs between the two persists.
	assertCount(t, replied.ID, 8)
	assertCount(t, replied.TopicID, 6)
	assertText(t, replied.Subject.String, "Reply")
	assertText(t, replied.Content, "Reply content")
	assertAuthor(t, h.Store, replied, "modo@domain.com")
	assertCount(t, topicPostsCount(t, h.Store, topic.ID), 2)
	// getVoicesCount() counts distinct authors, so two accounts give 2 voices.
	assertCount(t, topicVoicesCount(t, h.Store, topic.ID), 2)
	assertText(t, idList(postIDs(storePosts(t, h.Store, topic.ID, 1, 10))), "[7, 8]")
}

func TestTopicFirstAndLastPostOnlyOrderTheReplyByItsTimestamp(t *testing.T) {
	h := apptest.New(t)

	topic, err := h.Store.CreateTopic(1, mustUser(t, h.Store, "bob@domain.com").ID, "Fresh topic", "Fresh content")
	if err != nil {
		t.Fatal(err)
	}
	replied, err := h.Store.Reply(topic.ID, mustUser(t, h.Store, "modo@domain.com").ID,
		sql.NullString{String: "Reply", Valid: true}, "Reply content")
	if err != nil {
		t.Fatal(err)
	}
	own := topicPost(t, h.Store, topic.ID, "first")

	// forum/Topics.reply() only builds a Post, whose constructor stamps postedAt with the clock; the two
	// stamps land in the same second and neither query has a second sort key, so the answer cannot be
	// pinned without setting the dates - which is what reply() never does.
	same := time.Unix(1700000000, 0).UTC()
	setPostedAt(t, h.DB, own.ID, same)
	setPostedAt(t, h.DB, replied.ID, same)

	// Two rows of the same instant: MariaDB answers the row it reached first for both queries, so the
	// topic's own post is reported as both the first and the last.
	assertCount(t, topicPost(t, h.Store, topic.ID, "first").ID, 7)
	assertCount(t, topicPost(t, h.Store, topic.ID, "last").ID, 7)
	assertCount(t, topicPost(t, h.Store, topic.ID, "first").PostedAt.Unix(), 1700000000)
	assertCount(t, topicPost(t, h.Store, topic.ID, "last").PostedAt.Unix(), 1700000000)

	// A later stamp makes the reply the newest post, and the stored second survives.
	setPostedAt(t, h.DB, replied.ID, same.Add(time.Second))
	assertCount(t, topicPost(t, h.Store, topic.ID, "first").ID, 7)
	last := topicPost(t, h.Store, topic.ID, "last")
	assertCount(t, last.ID, 8)
	assertText(t, last.Subject.String, "Reply")
	assertCount(t, mustRow[models.Post](t, h.DB, "Post", replied.ID).PostedAt.Unix(), 1700000001)

	// An earlier stamp makes the reply the oldest post, so the topic's own post becomes the newest.
	setPostedAt(t, h.DB, replied.ID, same.Add(-time.Second))
	first := topicPost(t, h.Store, topic.ID, "first")
	assertCount(t, first.ID, 8)
	assertText(t, first.Subject.String, "Reply")
	assertText(t, topicPost(t, h.Store, topic.ID, "last").Subject.String, "Fresh topic")

	// TopicPosts() has no order by at all, so the window keeps the insertion order whatever the dates do.
	assertText(t, idList(postIDs(storePosts(t, h.Store, topic.ID, 1, 10))), "[7, 8]")
	assertText(t, postLines(storePosts(t, h.Store, topic.ID, 1, 10)),
		"[7:Fresh topic@2023-11-14 23:13:20, 8:Reply@2023-11-14 23:13:19]")
}

func TestTopicBlankRowHasTheDefaults(t *testing.T) {
	// forum/Topics.create() binds the posted topic through the no-arg constructor before overwriting the
	// fields, so the zero value is the state that action starts from.
	topic := models.Topic{}
	assertCount(t, topic.ID, 0)
	assertCount(t, topic.ForumID, 0)
	assertCount(t, topic.Views, 0)
	if topic.Locked || topic.Hidden {
		t.Fatalf("blank topic: locked %v hidden %v", topic.Locked, topic.Hidden)
	}

	h := apptest.New(t)
	assertCount(t, tableCount(t, h.DB, "Topic"), 5)
}

func TestTopicDeleteRemovesItsPosts(t *testing.T) {
	h := apptest.New(t)

	assertCount(t, topicPostsCount(t, h.Store, 1), 2)
	if err := h.Store.DeleteTopic(1); err != nil {
		t.Fatalf("delete of topic 1: %v", err)
	}
	assertCount(t, tableCount(t, h.DB, "Topic"), 4)
	assertCount(t, tableCount(t, h.DB, "Post"), 4)
	assertDeleted(t, h.DB, "Topic", 1)
	assertDeleted(t, h.DB, "Post", 1)
	assertDeleted(t, h.DB, "Post", 2)

	// Forum 1 keeps the locked topic and the hidden one, ordered by their newest post.
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 1, 1, 10, true)),
		"[3:Topic Hidden, 2:Topic Locked]")
}

func TestTopicDeleteIsRefusedWhileAnAttachmentPointsAtOneOfItsPosts(t *testing.T) {
	h := apptest.New(t)

	attachment := insert(t, h.DB, &models.Attachment{
		Filename: "fresh.txt", RealFilename: "fresh.txt", PostID: int64p(1),
	})
	assertCount(t, tableCount(t, h.DB, "Attachment"), 1)
	assertCount(t, attachment, 1)

	// Topic cascades to Post, Post never cascades to Attachment, so the DELETE of post 1 is refused.
	err := h.Store.DeleteTopic(1)
	assertForeignKeyFailure(t, err, "Attachment")
}

func TestTheTransactionOfATopicDeleteRefusedByAnAttachmentIsRolledBack(t *testing.T) {
	// Neither the topic, nor its posts, nor the attachment row of that transaction survive it.
	h := apptest.New(t)

	if err := h.Store.DeleteTopic(attachmentIntoPostOne(t, h)); err == nil {
		t.Fatal("expected the delete to raise")
	}
	assertCount(t, tableCount(t, h.DB, "Topic"), 5)
	assertCount(t, tableCount(t, h.DB, "Post"), 6)
	assertCount(t, tableCount(t, h.DB, "Attachment"), 1)
	assertText(t, postLines(storePosts(t, h.Store, 1, 1, 10)),
		"[1:Topic Normal@2024-01-01 01:00:00, 2:Topic Normal reply@2024-01-02 01:00:00]")
}

func attachmentIntoPostOne(t *testing.T, h *apptest.Harness) int64 {
	t.Helper()
	return insert(t, h.DB, &models.Attachment{Filename: "fresh.txt", RealFilename: "fresh.txt", PostID: int64p(1)})
}

func TestTopicsOfAForumWithNoTopicAreEmpty(t *testing.T) {
	h := apptest.New(t)

	assertCount(t, forumCount(t, h.Store, 3, "Topic", false), 0)
	assertText(t, topicLines(t, h.Store, storeTopics(t, h.Store, 3, 1, 10, true)), "[]")
}

// ~~~~~~~~~~~~ Post (test/PostModelTest.java)

func TestPostFixtureRow(t *testing.T) {
	h := apptest.New(t)

	post := mustRow[models.Post](t, h.DB, "Post", 1)
	assertText(t, post.Subject.String, "Topic Normal")
	assertText(t, post.Content, "First post of the normal topic.")

	// The @As("yyyy-MM-dd") key parses as midnight, and both branches read it back one hour later: Play
	// because the JDBC connection runs on UTC while the JVM's zone is CET (+1h in January), Go because
	// the driver renders the value in the machine's local zone.
	assertText(t, stamp(post.PostedAt), "2024-01-01 01:00:00")
	if editedAtSet(post) {
		t.Fatalf("post 1 editedAt is set: no fixture writes it")
	}
	assertAuthor(t, h.Store, post, "bob@domain.com")
	assertCount(t, post.TopicID, 1)

	// Java prints "Post[1]" through JPABase.toString(); Go prints the subject, which is the label the
	// templates use.
	assertText(t, post.String(), "Topic Normal")

	assertCount(t, tableCount(t, h.DB, "Post"), 6)
	var all []models.Post
	if err := h.DB.Order("id").Find(&all).Error; err != nil {
		t.Fatal(err)
	}
	assertText(t, idList(postIDs(all)), "[1, 2, 3, 4, 5, 6]")
}

func TestEveryFixturePostBelongsToATopic(t *testing.T) {
	h := apptest.New(t)

	// Topic.getPosts() and Post.topic agree on the pairing, so topic 1 owns posts 1 and 2.
	for id, want := range map[int64]int64{1: 1, 2: 1, 3: 2, 4: 3, 5: 4, 6: 5} {
		assertCount(t, mustRow[models.Post](t, h.DB, "Post", id).TopicID, want)
	}
}

func TestPostWithoutAttachmentAnswersAnEmptyList(t *testing.T) {
	h := apptest.New(t)

	assertText(t, attachmentLines(t, h.Store, storeAttachments(t, h.Store, 1)), "[]")
	assertText(t, attachmentLines(t, h.Store, storeAttachments(t, h.Store, 6)), "[]")
	assertCount(t, tableCount(t, h.DB, "Attachment"), 0)
}

func TestPostAttachmentsAreListedInInsertionOrder(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()

	// attachments-data.yml gives attachment 1 to post 1 and attachment 5 to post 7.
	assertText(t, attachmentLines(t, h.Store, storeAttachments(t, h.Store, 1)), "[1:report.txt post=1 user=Bob message=nil]")
	assertText(t, attachmentLines(t, h.Store, storeAttachments(t, h.Store, 7)), "[5:view-only.txt post=7 user=Bob message=nil]")

	// Post 5 and post 6 belong to the news topics and carry no attachment row.
	assertText(t, attachmentLines(t, h.Store, storeAttachments(t, h.Store, 5)), "[]")
	assertText(t, attachmentLines(t, h.Store, storeAttachments(t, h.Store, 6)), "[]")

	// The CRUD label embeds the relations: Java wrote "Post[1]", Go writes the bare id.
	assertText(t, names(storeAttachments(t, h.Store, 1)), "[text/plain:report.txt - User : 3 - Post : 1]")
}

func TestPostCreateSetsPostedAtAndCreatesTheRow(t *testing.T) {
	h := apptest.New(t)

	fresh := insert(t, h.DB, &models.Post{
		Subject:    sql.NullString{String: "Fresh post", Valid: true},
		Content:    "Fresh body",
		PostedAt:   time.Now(),
		PostedByID: mustUser(t, h.Store, "bob@domain.com").ID,
		TopicID:    1,
	})
	assertCount(t, fresh, 7)
	row := mustRow[models.Post](t, h.DB, "Post", fresh)
	assertText(t, row.Subject.String, "Fresh post")
	assertText(t, row.Content, "Fresh body")
	assertCount(t, row.TopicID, 1)
	assertAuthor(t, h.Store, row, "bob@domain.com")
	if editedAtSet(row) {
		t.Fatal("new post editedAt is set")
	}
	if row.PostedAt.IsZero() {
		t.Fatal("new post has no timestamp")
	}
	assertText(t, attachmentLines(t, h.Store, storeAttachments(t, h.Store, fresh)), "[]")
	assertCount(t, tableCount(t, h.DB, "Post"), 7)

	// The topic of the constructor now holds its two posts: the fixture reply and the new one.
	assertCount(t, topicPostsCount(t, h.Store, 1), 3)
}

func TestPostCreateKeepsAStampFromTheRequest(t *testing.T) {
	h := apptest.New(t)

	// forum/Topics.reply() reassigns postedAt after the constructor ran; the constructor alone stamps the
	// moment of creation.
	stamped := time.Now()
	fresh := insert(t, h.DB, &models.Post{
		Subject:    sql.NullString{String: "Fresh post", Valid: true},
		Content:    "Fresh body",
		PostedAt:   stamped,
		PostedByID: mustUser(t, h.Store, "bob@domain.com").ID,
		TopicID:    1,
	})
	forced := time.Unix(1700000000, 0).UTC()
	setPostedAt(t, h.DB, fresh, forced)

	assertCount(t, forced.Unix(), 1700000000)
	if !forced.Before(stamped) {
		t.Fatalf("the stamp taken at creation (%s) is not later than 2023-11-14", stamp(stamped))
	}
	stored := mustRow[models.Post](t, h.DB, "Post", fresh)
	assertCount(t, stored.PostedAt.Unix(), forced.Unix())

	// MariaDB keeps DATETIME to the second, so the millis Java's java.sql.Timestamp carried are rounded
	// down here, and the instant survives: the stored column is midnight UTC whatever stamp() prints.
	assertCount(t, mustRow[models.Post](t, h.DB, "Post", 1).PostedAt.Unix(), 1704067200)
}

func TestPostBlankRowLeavesEveryFieldAtItsDefault(t *testing.T) {
	// forum/Topics.reply() fills this state in from the request.
	post := models.Post{}
	assertCount(t, post.ID, 0)
	if post.Subject.Valid {
		t.Fatalf("blank post has a subject: %q", post.Subject.String)
	}
	assertText(t, post.String(), "")
	assertText(t, post.Content, "")
	if !post.PostedAt.IsZero() {
		t.Fatalf("blank post has a timestamp: %s", stamp(post.PostedAt))
	}
	if editedAtSet(&post) {
		t.Fatal("blank post editedAt is set")
	}
	assertCount(t, post.PostedByID, 0)
	assertCount(t, post.TopicID, 0)

	h := apptest.New(t)
	assertCount(t, tableCount(t, h.DB, "Post"), 6)
}

func TestPostSubjectOfANullColumnPrintsEmpty(t *testing.T) {
	h := apptest.New(t)

	// forum.Topics.createReply() declares subject but never renders an input for it, so the column stays
	// NULL and #{showPost ...} prints an empty topic line.
	fresh := insert(t, h.DB, &models.Post{
		Content:    "Reply with no subject",
		PostedAt:   time.Now(),
		PostedByID: mustUser(t, h.Store, "bob@domain.com").ID,
		TopicID:    1,
	})
	row := mustRow[models.Post](t, h.DB, "Post", fresh)
	if row.Subject.Valid {
		t.Fatalf("subject written where none was posted: %q", row.Subject.String)
	}
	assertText(t, row.String(), "")
}

func TestPostContentSurvivesAMultiLineBody(t *testing.T) {
	h := apptest.New(t)

	body := "line one\nline two\n\nline four"
	fresh := insert(t, h.DB, &models.Post{
		Subject:    sql.NullString{String: "Fresh post", Valid: true},
		Content:    body,
		PostedAt:   time.Now(),
		PostedByID: mustUser(t, h.Store, "bob@domain.com").ID,
		TopicID:    1,
	})
	assertText(t, mustRow[models.Post](t, h.DB, "Post", fresh).Content, body)
}

// attachmentLines is BaseModelTest.attachmentLines(): "1:report.txt post=Post[1] user=Bob message=null",
// with the entity labels replaced by the ids and name Go has on the row.
func attachmentLines(t *testing.T, store *queries.Store, attachments []models.Attachment) string {
	t.Helper()
	out := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		line := fmt.Sprintf("%d:%s post=%s", attachment.ID, attachment.Filename, relationLabel(attachment.PostID))
		line += " user=" + relationUser(t, store, attachment.UserID)
		line += " message=" + relationLabel(attachment.MessageID)
		out = append(out, line)
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func relationLabel(id *int64) string {
	if id == nil {
		return "nil"
	}
	return fmt.Sprintf("%d", *id)
}

func relationUser(t *testing.T, store *queries.Store, id *int64) string {
	t.Helper()
	if id == nil {
		return "nil"
	}
	user, err := store.UserByID(*id)
	if err != nil {
		t.Fatalf("user %d of an attachment: %v", *id, err)
	}
	return user.Name
}
