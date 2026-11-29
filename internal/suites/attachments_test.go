// The attachment model suite: test/AttachmentModelTest.java.
//
// Java's toString() prints the two relations as entity labels ("Post[1]", "Bob", "Message[1]") and reads
// null for an unset mimetype. Go's row holds the foreign keys and a plain string, so the same string is
// built from ids and the empty mimetype prints as nothing before the colon:
//
//   - Java "text/plain:report.txt - User : Bob - Post : Post[1]"  ->  Go "text/plain:report.txt - User : 3 - Post : 1"
//   - Java "null:no-mime.txt - User : Admin - Post : Post[2]"     ->  Go ":no-mime.txt - User : 1 - Post : 2"
//   - Java "null:fresh.txt"                                       ->  Go ":fresh.txt"
//
// attachmentLines() prints the same three relations, with nil where Java prints null. The only Java null
// Go cannot store is Attachment.size, which Java leaves null on a row built in code: Go's int32 answers 0.
package suites_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"gorm.io/gorm"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
)

// attachment is BaseModelTest.attachment(): an Attachment row by id.
func attachment(t *testing.T, store *queries.Store, id int64) *models.Attachment {
	t.Helper()
	row, err := store.AttachmentByID(id)
	if errors.Is(err, queries.ErrNotFound) {
		t.Fatalf("no attachment %d", id)
	}
	if err != nil {
		t.Fatalf("attachment %d: %v", id, err)
	}
	return row
}

// postAttachments is Post.getAttachments(): every attachment hanging on a post, in insertion order.
func postAttachments(t *testing.T, store *queries.Store, postID int64) []models.Attachment {
	t.Helper()
	rows, err := store.PostAttachments(postID)
	if err != nil {
		t.Fatalf("attachments of post %d: %v", postID, err)
	}
	return rows
}

func TestNoAttachmentRowUntilTheFixtureFileIsLoaded(t *testing.T) {
	h := apptest.New(t)

	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(0))
	assertText(t, names(allRows[models.Attachment](t, h.DB, "Attachment")), "[]")
}

func TestFixtureRowsCarryTheirFileAndTheirCounters(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()

	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(5))
	// names() would print Go's String() override rather than "Attachment[1]", so the rows are compared
	// through attachmentLines(); the toString() branch is pinned below.
	assertText(t, attachmentLines(t, h.Store, allRows[models.Attachment](t, h.DB, "Attachment")),
		"[1:report.txt post=1 user=Bob message=nil, "+
			"2:no-mime.txt post=2 user=Admin message=nil, "+
			"3:absent.txt post=3 user=Moderator message=nil, "+
			"4:large.bin post=4 user=Admin message=nil, "+
			"5:view-only.txt post=7 user=Bob message=nil]")

	small := attachment(t, h.Store, 1)
	assertText(t, small.Filename, "report.txt")
	assertText(t, small.RealFilename, "probe-report.txt")
	assertText(t, small.Mimetype, "text/plain")
	assertText(t, small.Description, "Small attachment")
	assertCount(t, *small.Downloads, int32(1))
	assertCount(t, int64(small.Size), int64(12))
	assertText(t, stamp(small.At), "2024-01-01 01:00:00")
	assertCount(t, *small.PostID, int64(1))
	assertText(t, userByID(t, h.Store, *small.UserID).String(), "Bob")
	if small.MessageID != nil {
		t.Fatal("attachment 1 has no message")
	}
	// The three relations of Java's entity are printed in the order user, post, message; Go prints the
	// ids they hold.
	assertText(t, small.String(), "text/plain:report.txt - User : 3 - Post : 1")

	// Attachment 2 has no mimetype, so the first half of the label is empty where Java reads "null:".
	noMime := attachment(t, h.Store, 2)
	assertText(t, noMime.Mimetype, "")
	assertText(t, noMime.String(), ":no-mime.txt - User : 1 - Post : 2")
	assertCount(t, int64(*noMime.Downloads), int64(0))
	assertCount(t, int64(attachment(t, h.Store, 3).Size), int64(8))
	assertCount(t, int64(attachment(t, h.Store, 4).Size), int64(70000))
}

func TestFixtureRowsPointAtThePostsTheirFileBelongsTo(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()

	assertText(t, attachmentLines(t, h.Store, postAttachments(t, h.Store, 1)),
		"[1:report.txt post=1 user=Bob message=nil]")
	assertText(t, attachmentLines(t, h.Store, postAttachments(t, h.Store, 2)),
		"[2:no-mime.txt post=2 user=Admin message=nil]")
	assertText(t, attachmentLines(t, h.Store, postAttachments(t, h.Store, 3)),
		"[3:absent.txt post=3 user=Moderator message=nil]")
	assertText(t, attachmentLines(t, h.Store, postAttachments(t, h.Store, 4)),
		"[4:large.bin post=4 user=Admin message=nil]")
	// The moderators topic of attachments-data.yml is topic 6, its post is post 7.
	assertText(t, attachmentLines(t, h.Store, postAttachments(t, h.Store, 7)),
		"[5:view-only.txt post=7 user=Bob message=nil]")

	fifth := attachment(t, h.Store, 5)
	topic := mustRow[models.Topic](t, h.DB, "Topic", topicOfPost(t, h.DB, *fifth.PostID))
	assertCount(t, topic.ID, int64(6))
	assertCount(t, topic.ForumID, int64(3))
	// That fixture entry never sets description, unlike attachment 1: Java reads null, Go reads "".
	assertText(t, fifth.Description, "")
}

// topicOfPost is attachment.post.topic.id: the topic of the post the row points at.
func topicOfPost(t *testing.T, db *gorm.DB, postID int64) int64 {
	t.Helper()
	var topicID int64
	if err := db.Table("Post").Select("topic_id").Where("id = ?", postID).Scan(&topicID).Error; err != nil {
		t.Fatalf("topic of post %d: %v", postID, err)
	}
	return topicID
}

func TestARowBuiltInCodeHasNothingButItsTwoRequiredNames(t *testing.T) {
	h := apptest.New(t)

	id := insert(t, h.DB, &models.Attachment{Filename: "fresh.txt", RealFilename: "fresh.txt"})

	assertCount(t, id, int64(1))
	fresh := attachment(t, h.Store, id)
	if fresh.Downloads != nil {
		t.Fatal("downloads must stay unset on a row built in code")
	}
	if fresh.PostID != nil || fresh.UserID != nil || fresh.MessageID != nil {
		t.Fatal("no relation is set on a row built in code")
	}
	assertText(t, stamp(fresh.At), "0001-01-01 00:00:00")
	assertText(t, fresh.Mimetype, "")
	assertText(t, fresh.Description, "")
	// Java reads NULL for size and prints "null:fresh.txt"; Go's int32 answers 0 and the empty mimetype
	// leaves only the colon.
	assertCount(t, int64(fresh.Size), int64(0))
	assertText(t, fresh.String(), ":fresh.txt")
	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(1))
}

func TestToStringAppendsTheRelationsThatAreSet(t *testing.T) {
	h := apptest.New(t)

	message := insert(t, h.DB, &models.Message{
		FromID: seedUser(t, h, "bob"), ToID: seedUser(t, h, "admin"),
		At: time.Unix(1700000000, 0), Subject: "Hello", Content: "Body of the message",
	})

	onMessage := insert(t, h.DB, &models.Attachment{
		Filename: "msg.txt", RealFilename: "msg.txt", MessageID: &message, Mimetype: "text/plain",
	})

	// No post, no user: only the message branch is appended.
	assertText(t, attachment(t, h.Store, onMessage).String(), "text/plain:msg.txt - Message : 1")

	postOne := int64(1)
	bob := seedUser(t, h, "bob")
	onPostAndUser := insert(t, h.DB, &models.Attachment{
		Filename: "both.txt", RealFilename: "both.txt",
		PostID: &postOne, UserID: &bob, MessageID: &message,
	})

	// All three branches, in the order the entity declares them: user, post, message.
	assertText(t, attachment(t, h.Store, onPostAndUser).String(),
		":both.txt - User : 3 - Post : 1 - Message : 1")
	// Two rows: the message itself is a Message row, not an Attachment.
	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(2))
	assertCount(t, tableCount(t, h.DB, "Message"), int64(1))
}

func TestAnAttachmentOnAMessageIsNotListedByTheAttachmentsOfAPost(t *testing.T) {
	h := apptest.New(t)

	message := insert(t, h.DB, &models.Message{
		FromID: seedUser(t, h, "bob"), ToID: seedUser(t, h, "admin"),
		At: time.Unix(1700000000, 0), Subject: "Hello", Content: "Body of the message",
	})
	id := insert(t, h.DB, &models.Attachment{
		Filename: "msg.txt", RealFilename: "msg.txt", MessageID: &message,
	})

	assertCount(t, id, int64(1))
	assertText(t, attachmentLines(t, h.Store, postAttachments(t, h.Store, 1)), "[]")
	assertText(t, attachmentLines(t, h.Store, allRows[models.Attachment](t, h.DB, "Attachment")),
		"[1:msg.txt post=nil user=nil message=1]")
}

func TestAttachmentsOfANewPostAreEmptyUntilOnePointsAtIt(t *testing.T) {
	h := apptest.New(t)

	// Post's constructor fills topic, author, subject and content and creates the row; the fixture posts
	// run to 6, so the fresh post is post 7.
	fresh := insert(t, h.DB, &models.Post{
		Subject:    sql.NullString{String: "Fresh post", Valid: true},
		Content:    "Fresh body",
		PostedAt:   time.Now(),
		PostedByID: seedUser(t, h, "bob"),
		TopicID:    1,
	})
	assertCount(t, fresh, int64(7))
	assertText(t, attachmentLines(t, h.Store, postAttachments(t, h.Store, fresh)), "[]")

	onNew := insert(t, h.DB, &models.Attachment{
		Filename: "on-new-post.txt", RealFilename: "on-new-post.txt", PostID: &fresh,
	})
	assertCount(t, onNew, int64(1))
	assertText(t, attachmentLines(t, h.Store, postAttachments(t, h.Store, fresh)),
		"[1:on-new-post.txt post=7 user=nil message=nil]")
	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(1))
}
