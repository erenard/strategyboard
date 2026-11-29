// The scaffolding of the ported model suites, the counterpart of test/BaseModelTest.java.
//
// The Java suites call the entity methods inside a JPA transaction; the Go rewrite has no entity layer,
// so the same code paths are the ones the app really uses: internal/queries.Store for the finders and
// counters a template reads, and internal/crud.Handler.DeleteRow for object._delete(). Two printing
// differences follow from that:
//
//   - Play prints an entity as EntityName[id] through JPABase.toString(); Go's models print their label
//     (models.Category.String() is the name), so the list helpers below print labels, and the ids are
//     asserted separately. Attachment's relations are the only place where an id is printed as text: Java
//     wrote " - User : User[3]", Go writes " - User : 3".
//   - Play prints a fixture date as java.sql.Timestamp ("2024-01-02 01:00:00.0"): the YAML value parses
//     at midnight in the JVM's zone and the JDBC connection runs on UTC, so every fixture date reads one
//     hour later. Go has the same skew - the MySQL driver writes and reads DATETIME in the machine's
//     local zone - so stamp() prints 01:00:00 for a January fixture date, without Java's trailing ".0".
//     Unix() still carries the instant the fixture meant, so the date assertions use stamp() and the
//     timestamp assertions use Unix().
package suites_test

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"strategyboard/internal/apptest"
	"strategyboard/internal/crud"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
)

// named is what the list helpers print: every model has a String() giving the label Play prints.
type named interface{ String() string }

// names is BaseModelTest.names(): "[a, b]" in the order the query returned.
func names[T named](rows []T) string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.String())
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// sortedNames is names() of a query Play wrote without an order by, where the row order is whatever
// MariaDB returns. The suites only pin the set of labels, so they are compared in sorted order.
func sortedNames[T named](rows []T) string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.String())
	}
	sort.Strings(out)
	return "[" + strings.Join(out, ", ") + "]"
}

// idList is "[1, 2]" of ids in the order they came back.
func idList(values []int64) string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		out = append(out, fmt.Sprintf("%d", value))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func postIDs(posts []models.Post) []int64 {
	out := make([]int64, 0, len(posts))
	for _, post := range posts {
		out = append(out, post.ID)
	}
	return out
}

// stamp is a stored datetime as the suites print it: the second-resolution DATETIME MariaDB keeps.
func stamp(at time.Time) string { return at.Format("2006-01-02 15:04:05") }

// postLine is BaseModelTest.postLines() of one row: "1:Topic Normal@2024-01-01 00:00:00".
func postLine(post *models.Post) string {
	if post == nil {
		return "null"
	}
	return fmt.Sprintf("%d:%s@%s", post.ID, post.Subject.String, stamp(post.PostedAt))
}

func postLines(posts []models.Post) string {
	out := make([]string, 0, len(posts))
	for i := range posts {
		out = append(out, postLine(&posts[i]))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// topicLine is BaseModelTest.topicLines() of one row: the topic id and the subject of its first post,
// which is the label a topic displays (Topic has no field of its own for it).
func topicLine(t *testing.T, store *queries.Store, topic models.Topic) string {
	t.Helper()
	first := topicPost(t, store, topic.ID, "first")
	if first == nil {
		return fmt.Sprintf("%d:(no post)", topic.ID)
	}
	return fmt.Sprintf("%d:%s", topic.ID, first.Subject.String)
}

func topicLines(t *testing.T, store *queries.Store, topics []models.Topic) string {
	out := make([]string, 0, len(topics))
	for _, topic := range topics {
		out = append(out, topicLine(t, store, topic))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// ~~~~~~~~~~~~ calling the store without repeating the error check

func categoryCount(t *testing.T, store *queries.Store, table string, categoryID int64, onlyVisible bool) int64 {
	t.Helper()
	count, err := store.CategoryCount(table, "", categoryID, onlyVisible)
	if err != nil {
		t.Fatalf("count of %s in category %d: %v", table, categoryID, err)
	}
	return count
}

func forumCount(t *testing.T, store *queries.Store, forumID int64, table string, onlyVisible bool) int64 {
	t.Helper()
	count, err := store.ForumCount(forumID, table, onlyVisible)
	if err != nil {
		t.Fatalf("count of %s in forum %d: %v", table, forumID, err)
	}
	return count
}

func topicPostsCount(t *testing.T, store *queries.Store, topicID int64) int64 {
	t.Helper()
	count, err := store.TopicPostsCount(topicID)
	if err != nil {
		t.Fatalf("posts of topic %d: %v", topicID, err)
	}
	return count
}

func topicVoicesCount(t *testing.T, store *queries.Store, topicID int64) int64 {
	t.Helper()
	count, err := store.TopicVoicesCount(topicID)
	if err != nil {
		t.Fatalf("voices of topic %d: %v", topicID, err)
	}
	return count
}

// categoryForumCount is Category.getForumsCount(): the forums that point at a category.
func categoryForumCount(t *testing.T, db *gorm.DB, categoryID int64) int64 {
	t.Helper()
	var count int64
	if err := db.Table("Forum").Where("category_id = ?", categoryID).Count(&count).Error; err != nil {
		t.Fatalf("forums of category %d: %v", categoryID, err)
	}
	return count
}

// lastPost turns queries.ErrNotFound, the store's "no row", into nil: Play's getLastPost() answers null.
func lastPost(t *testing.T, post *models.Post, err error) *models.Post {
	t.Helper()
	if errors.Is(err, queries.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("last post: %v", err)
	}
	return post
}

func categoryLastPost(t *testing.T, store *queries.Store, categoryID int64) *models.Post {
	t.Helper()
	post, err := store.CategoryLastPost(categoryID)
	return lastPost(t, post, err)
}

func forumLastPost(t *testing.T, store *queries.Store, forumID int64) *models.Post {
	t.Helper()
	post, err := store.ForumLastPost(forumID)
	return lastPost(t, post, err)
}

// topicPost is Topic.getFirstPost() / getLastPost(), selected by which.
func topicPost(t *testing.T, store *queries.Store, topicID int64, which string) *models.Post {
	t.Helper()
	var post *models.Post
	var err error
	if which == "first" {
		post, err = store.TopicFirstPost(topicID)
	} else {
		post, err = store.TopicLastPost(topicID)
	}
	return lastPost(t, post, err)
}

func storePosts(t *testing.T, store *queries.Store, topicID int64, page, pageSize int) []models.Post {
	t.Helper()
	posts, err := store.TopicPosts(topicID, page, pageSize)
	if err != nil {
		t.Fatalf("posts of topic %d: %v", topicID, err)
	}
	return posts
}

func storeTopics(t *testing.T, store *queries.Store, forumID int64, page, pageSize int, includeHidden bool) []models.Topic {
	t.Helper()
	topics, err := store.ForumTopics(forumID, page, pageSize, includeHidden)
	if err != nil {
		t.Fatalf("topics of forum %d: %v", forumID, err)
	}
	return topics
}

func storeForums(t *testing.T, store *queries.Store, categoryID int64, page, pageSize int) []models.Forum {
	t.Helper()
	forums, err := store.CategoryForums(categoryID, page, pageSize)
	if err != nil {
		t.Fatalf("forums of category %d: %v", categoryID, err)
	}
	return forums
}

func storeAttachments(t *testing.T, store *queries.Store, postID int64) []models.Attachment {
	t.Helper()
	attachments, err := store.PostAttachments(postID)
	if err != nil {
		t.Fatalf("attachments of post %d: %v", postID, err)
	}
	return attachments
}

// ~~~~~~~~~~~~ assertions

// assertCount is assertEquals on a row count, a counter or an id, whatever width the model stores.
func assertCount[T int | int32 | int64](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("count: got %d, want %d", got, want)
	}
}

// assertText is assertEquals on two strings.
func assertText(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// assertDeleted pins that no row with the id survives.
func assertDeleted(t *testing.T, db *gorm.DB, table string, id int64) {
	t.Helper()
	var count int64
	if err := db.Table(table).Where("id = ?", id).Count(&count).Error; err != nil {
		t.Fatalf("count of %s %d: %v", table, id, err)
	}
	if count != 0 {
		t.Fatalf("%s %d still exists", table, id)
	}
}

// assertForeignKeyFailure pins the branch of a delete a foreign key refuses. MariaDB's message names the
// database it runs on, which is www_test here and www in Play, so only the constraint's table is asserted.
func assertForeignKeyFailure(t *testing.T, err error, table string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected the delete to raise, but it returned normally")
	}
	text := err.Error()
	for _, needle := range []string{"foreign key constraint fails", "`" + table + "`"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("expected %q in the failure: %s", needle, text)
		}
	}
}

// assertAuthor pins the poster of a post against the fixture user of an address.
func assertAuthor(t *testing.T, store *queries.Store, post *models.Post, email string) {
	t.Helper()
	if post == nil {
		t.Fatalf("no post to check the author of (%s)", email)
	}
	user := mustUser(t, store, email)
	if post.PostedByID != user.ID {
		t.Fatalf("author is %d, want %s (%d)", post.PostedByID, user.Name, user.ID)
	}
}

// ~~~~~~~~~~~~ rows

// tableCount is Model.count() of one table.
func tableCount(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var count int64
	if err := db.Table(table).Count(&count).Error; err != nil {
		t.Fatalf("count of %s: %v", table, err)
	}
	return count
}

// mustRow fetches a row by id and fails when it is missing, which is what findById() followed by a
// dereference does in Java.
func mustRow[T any](t *testing.T, db *gorm.DB, table string, id int64) *T {
	t.Helper()
	var row T
	if err := db.Table(table).Where("id = ?", id).First(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("no %s row with id %d", table, id)
		}
		t.Fatalf("%s %d: %v", table, id, err)
	}
	return &row
}

func mustUser(t *testing.T, store *queries.Store, email string) *models.User {
	t.Helper()
	user, err := store.UserByEmail(email)
	if err != nil {
		t.Fatalf("no user %q: %v", email, err)
	}
	return user
}

// insert writes one row and returns its id, the counterpart of entity.create().
func insert[T any](t *testing.T, db *gorm.DB, row *T) int64 {
	t.Helper()
	if err := db.Create(row).Error; err != nil {
		t.Fatalf("insert: %v", err)
	}
	return rowID(row)
}

// rowID reads the primary key of a model after Create.
func rowID(row any) int64 {
	switch value := row.(type) {
	case *models.Category:
		return value.ID
	case *models.Forum:
		return value.ID
	case *models.Topic:
		return value.ID
	case *models.Post:
		return value.ID
	case *models.User:
		return value.ID
	case *models.UserGroup:
		return value.ID
	case *models.Permission:
		return value.ID
	case *models.Attachment:
		return value.ID
	case *models.Message:
		return value.ID
	case *models.Game:
		return value.ID
	case *models.Scenario:
		return value.ID
	case *models.PlayedGame:
		return value.ID
	case *models.PlayedGameScore:
		return value.ID
	default:
		panic("suites: unknown row type")
	}
}

// setPostedAt rewrites a post's timestamp, the way forum/Topics.reply() reassigns postedAt before the
// row is saved. MariaDB truncates DATETIME to the second, so millis do not survive.
func setPostedAt(t *testing.T, db *gorm.DB, postID int64, at time.Time) {
	t.Helper()
	if err := db.Table("Post").Where("id = ?", postID).UpdateColumn("postedAt", at).Error; err != nil {
		t.Fatalf("postedAt of post %d: %v", postID, err)
	}
}

// editedAtSet is the state forum/Topics.edit() produces: the column is NULL until a post is edited.
func editedAtSet(post *models.Post) bool { return post != nil && post.EditedAt != nil }

// int64p is a relation id, so a nil pointer stays NULL in the column.
func int64p(value int64) *int64 { return &value }

// crudHandler is the persistence handler of the admin pages, built the way webserver.New() builds it.
func crudHandler(t *testing.T, h *apptest.Harness) *crud.Handler {
	t.Helper()
	return &crud.Handler{DB: h.DB, PageSize: h.Cfg.CrudPageSize}
}

// crudEntity finds the descriptor of an admin controller ("adminforums").
func crudEntity(t *testing.T, controller string) *crud.Entity {
	t.Helper()
	for i := range crud.Entities {
		if crud.Entities[i].ControllerName == controller {
			return &crud.Entities[i]
		}
	}
	t.Fatalf("no CRUD entity named %s", controller)
	return nil
}
