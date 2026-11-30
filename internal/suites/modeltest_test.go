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
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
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

// categoryForums is Category.getForums(page, pageSize): the forums of a category in insertion order.
func categoryForums(t *testing.T, store *queries.Store, categoryID int64, page, pageSize int) []models.Forum {
	t.Helper()
	forums, err := store.CategoryForums(categoryID, page, pageSize)
	if err != nil {
		t.Fatalf("forums of category %d: %v", categoryID, err)
	}
	return forums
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

// assertNumber is assertEquals on a nullable int column. Java's field is an Integer, so NULL is a real
// value here, not 0: Category.displayOrder is null for both fixture categories.
func assertNumber(t *testing.T, got *int32, want int32) {
	t.Helper()
	if got == nil || *got != want {
		t.Fatalf("number: got %v, want %d", got, want)
	}
}

// assertNoNumber is Assert.assertNull on a nullable int column.
func assertNoNumber(t *testing.T, got *int32) {
	t.Helper()
	if got != nil {
		t.Fatalf("number: got %d, want null", *got)
	}
}

// assertNoForeignKey is assertTrue(entity.relation == null): the FK column of the row is NULL. The model
// types hold plain int64 keys, which read NULL as 0, so the column is read directly.
func assertNoForeignKey(t *testing.T, db *gorm.DB, table string, id int64, column string) {
	t.Helper()
	var value sql.NullInt64
	if err := db.Table(table).Select(column).Where("id = ?", id).Scan(&value).Error; err != nil {
		t.Fatalf("read %s of %s %d: %v", column, table, id, err)
	}
	if value.Valid {
		t.Fatalf("%s.%s of %d: got %d, want null", table, column, id, value.Int64)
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

// postCountOfTopic is Topic.getPostsCount() restricted to one topic: how many Post rows point at it.
func postCountOfTopic(t *testing.T, db *gorm.DB, topicID int64) int64 {
	t.Helper()
	var count int64
	if err := db.Table("Post").Where("topic_id = ?", topicID).Count(&count).Error; err != nil {
		t.Fatalf("count of posts of topic %d: %v", topicID, err)
	}
	return count
}

// countRowsWhere is a collection read of one relation column: how many rows of table carry that value.
// Java reads the lazy @OneToMany collections inside a transaction; Go asks the database for the same set.
func countRowsWhere(t *testing.T, db *gorm.DB, table, column string, value int64) int64 {
	t.Helper()
	var count int64
	if err := db.Table(table).Where(column+" = ?", value).Count(&count).Error; err != nil {
		t.Fatalf("count of %s with %s = %d: %v", table, column, value, err)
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

// ~~~~~~~~~~~~ findAll of one table

// allRows is Model.findAll(): every row of a table in id order. Play's findAll() carries no order by
// and MariaDB answers the rows in the order the fixture file inserted them, which is the same sequence.
func allRows[T any](t *testing.T, db *gorm.DB, table string) []T {
	t.Helper()
	var out []T
	if err := db.Table(table).Order("id").Find(&out).Error; err != nil {
		t.Fatalf("findAll of %s: %v", table, err)
	}
	return out
}

// rowName is the label of a related row: the name of Category, Forum, User and UserGroup, which is what
// their toString() override prints.
func rowName(t *testing.T, db *gorm.DB, table string, id int64) string {
	t.Helper()
	var name sql.NullString
	if err := db.Table(table).Select("name").Where("id = ?", id).Scan(&name).Error; err != nil {
		t.Fatalf("name of %s %d: %v", table, id, err)
	}
	return name.String
}

func groupName(t *testing.T, db *gorm.DB, groupID int64) string {
	t.Helper()
	return rowName(t, db, "UserGroup", groupID)
}

// groupIsAdmin is User.group.admin, the flag User.getCategories() short-circuits on. It lives on the
// group, not on the user, so it has to be read out of UserGroup.
func groupIsAdmin(t *testing.T, db *gorm.DB, groupID int64) bool {
	t.Helper()
	var group models.UserGroup
	if err := db.Find(&group, groupID).Error; err != nil {
		t.Fatalf("group %d: %v", groupID, err)
	}
	return bool(group.Admin)
}

// ~~~~~~~~~~~~ Permission rows (models/forum/Permission.java's toString())
//
// Java prints "group - accessLevel - category" by reading the two relations. Go's row holds only the
// ids, so the label is joined here the way internal/crud/entities.go joins it for the admin list.
func permissionLines(t *testing.T, db *gorm.DB, rows []models.Permission) string {
	t.Helper()
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, groupName(t, db, row.GroupID)+" - "+strconv.Itoa(row.AccessLevel)+" - "+
			rowName(t, db, "Category", row.CategoryID))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// permissionLabel is models.forum.Permission.toString() of one row: the same join permissionLines makes
// for a list, without the brackets around it.
func permissionLabel(t *testing.T, db *gorm.DB, row *models.Permission) string {
	t.Helper()
	return groupName(t, db, row.GroupID) + " - " + strconv.Itoa(row.AccessLevel) + " - " +
		rowName(t, db, "Category", row.CategoryID)
}

// permissionCount is Permission.count() restricted to one group.
func permissionCount(t *testing.T, db *gorm.DB, groupID int64) int64 {
	t.Helper()
	var count int64
	if err := db.Table("Permission").Where("group_id = ?", groupID).Count(&count).Error; err != nil {
		t.Fatalf("permissions of group %d: %v", groupID, err)
	}
	return count
}

// permissionsFor is Permission.find("group = ?1 and category = ?2").fetch(): every grant of one pair,
// which the fixtures never duplicate until a suite adds one.
func permissionsFor(t *testing.T, db *gorm.DB, groupID, categoryID int64) []models.Permission {
	t.Helper()
	var out []models.Permission
	if err := db.Where("group_id = ? AND category_id = ?", groupID, categoryID).Order("id").Find(&out).Error; err != nil {
		t.Fatalf("permissions of group %d and category %d: %v", groupID, categoryID, err)
	}
	return out
}

// ~~~~~~~~~~~~ Message rows
//
// MessageTest prints subjects, not the entity label, and Message.id/subject/readed on one line. Java's
// names() collapses whitespace with replaceAll("\\s+", " "); a null subject prints "null", where Go's
// plain string reads back as "" - the difference is pinned in the suite.
func subjectLines(rows []models.Message) string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, strings.Join(strings.Fields(row.Subject), " "))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func readedLines(rows []models.Message) string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, fmt.Sprintf("%d:%s:readed=%t", row.ID, row.Subject, bool(row.Readed)))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func readedCount(t *testing.T, db *gorm.DB, userID int64, readed bool) int64 {
	t.Helper()
	var count int64
	if err := db.Table("Message").Where("to_id = ? AND readed = ?", userID, readed).Count(&count).Error; err != nil {
		t.Fatalf("readed messages of user %d: %v", userID, err)
	}
	return count
}

// ~~~~~~~~~~~~ PlayedGame rows

// gameIds is BaseModelTest.gameIds(): the ids in the order the query returned them, "[3, 2, 1]".
func gameIds(rows []models.PlayedGame) string { return idList(gameIDList(rows)) }

func gameIDList(rows []models.PlayedGame) []int64 {
	out := make([]int64, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.ID)
	}
	return out
}

// gameLines is BaseModelTest.gameLines(): "[3:HighSpeed Scenario scores=0]". The scenario name is looked
// up because Go's row carries only scenario_id. scores= is always 0 here: Java's bags stay uninitialised
// on the rows these queries return (getRecentsGames() selects s.playedGame, getLastPlayedGames() selects
// the entity), so the score rows a game really has are asserted through countScores instead.
func gameLines(t *testing.T, store *queries.Store, rows []models.PlayedGame) string {
	t.Helper()
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		name := "null"
		if scenario, err := store.ScenarioByID(row.ScenarioID); err != nil {
			t.Fatalf("scenario %d of game %d: %v", row.ScenarioID, row.ID, err)
		} else if scenario != nil {
			name = scenario.String()
		}
		out = append(out, fmt.Sprintf("%d:%s scores=0", row.ID, name))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// countScores is the size a loaded PlayedGame.scores collection would answer.
func countScores(t *testing.T, db *gorm.DB, gameID int64) int64 {
	t.Helper()
	var count int64
	if err := db.Table("PlayedGameScore").Where("playedGame_id = ?", gameID).Count(&count).Error; err != nil {
		t.Fatalf("scores of game %d: %v", gameID, err)
	}
	return count
}

// newGame is BaseModelTest.newGame(): an hour long, ending at end.
func newGame(t *testing.T, db *gorm.DB, scenarioID int64, end time.Time) int64 {
	t.Helper()
	return insert(t, db, &models.PlayedGame{ScenarioID: scenarioID, Begin: end.Add(-time.Hour), End: end})
}

// newScore is BaseModelTest.newScore(). The column keeps Java's typo, achivement.
func newScore(t *testing.T, db *gorm.DB, gameID, userID int64, presenceRatio, achievement float64) int64 {
	t.Helper()
	return insert(t, db, &models.PlayedGameScore{
		PlayedGameID: gameID, UserID: userID, PresenceRatio: presenceRatio, Achivement: achievement,
	})
}

// daysAgo is BaseModelTest.daysAgo(): now minus days, so daysAgo(5) is five days in the past and a
// negative argument is a date ahead of now.
func daysAgo(days int) time.Time {
	return time.Now().Add(-time.Duration(days) * 24 * time.Hour)
}

// epoch is what Java's calendar(0) becomes: the lower bound PlayedGameScore.getPlayerScores() uses when
// its from argument is null.
func epoch() time.Time { return time.Unix(0, 0) }

// ~~~~~~~~~~~~ PlayerScore rows

// scoreLines is BaseModelTest.scoreLines(): "[index=1 player=Score Player 01 id=5 points=280 games=2]".
func scoreLines(rows []models.PlayerScore) string {
	out := make([]string, 0, len(rows))
	for i := range rows {
		out = append(out, describeScore(&rows[i]))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// describeScore is BaseModelTest.describeScore(). Go holds the fields the aggregate fills as plain
// values, so the two Java nulls are recognised by their zero values: an unset player is id 0, and an
// unset gameCount is 0 because a real COUNT(*) is never 0. points is a sql.NullInt64, which is the one
// field that keeps null as null.
func describeScore(row *models.PlayerScore) string {
	if row == nil {
		return "null"
	}
	out := "index=" + strconv.FormatInt(row.Index, 10)
	if row.Player.ID == 0 {
		out += " player=null id=null"
	} else {
		out += " player=" + row.Player.Name + " id=" + strconv.FormatInt(row.Player.ID, 10)
	}
	if row.Points.Valid {
		out += " points=" + strconv.FormatInt(row.Points.Int64, 10)
	} else {
		out += " points=null"
	}
	if row.GameCount == 0 {
		out += " games=null"
	} else {
		out += " games=" + strconv.FormatInt(row.GameCount, 10)
	}
	return out
}

// bestLines is one line per row of PlayedGame.getBestPlayedGamesForScenarioId(). Java hands back
// Object[] rows printed as "[PlayedGame[1], 100.0, Score Player 01]"; Go's queries.BestPlayedGame is a
// typed row of the game and the aggregated achievement, printed as "game:achievement" with the achievement
// in Java's Double.toString form. The player column the HQL grouped by has no counterpart:
// controllers.helpers.bestGameRows resolves the winner of the picked game instead.
func bestLines(rows []queries.BestPlayedGame) string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		out = append(out, fmt.Sprintf("%d:%s", row.Game.ID, doubleText(row.Achievement)))
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// doubleText is Java's Double.toString(): always at least one digit after the decimal point, no more.
// Go's FormatFloat drops the trailing ".0", so it is put back.
func doubleText(value float64) string {
	text := strconv.FormatFloat(value, 'f', -1, 64)
	if !strings.Contains(text, ".") {
		text += ".0"
	}
	return text
}
