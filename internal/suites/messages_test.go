// The message model suite: test/MessageTest.java, the query behind forum/Messages/inbox.html and
// outbox.html.
//
// Two Java nulls have no counterpart in Go, and both are pinned rather than reproduced:
//
//   - Message.toString() is "Message[id]" in Java; models.Message.String() gives the subject, which is
//     what the mailbox page prints. The id form is asserted through the row's ID instead.
//   - at is a java.util.Date that Java may leave null, and content is a @Lob that may be null. Go's at is
//     a plain time.Time and content a plain string, so an unset field stores the zero instant and "". The
//     production dump has no NULL at or subject row, so the application never scans one; MariaDB reads the
//     zero datetime back, which keeps the row listed and counted exactly as Java's NULL row was.
package suites_test

import (
	"testing"
	"time"

	"gorm.io/gorm"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
)

// newMessage is MessageTest.newMessage(): two days old, unread, and a body built from the subject.
func newMessage(t *testing.T, db *gorm.DB, from, to int64, subject string) int64 {
	t.Helper()
	return insert(t, db, &models.Message{
		FromID: from, ToID: to, At: daysAgo(2), Subject: subject,
		Content: "Body of " + subject, Readed: models.Bit(false),
	})
}

func seedMessages(t *testing.T, h *apptest.Harness) {
	t.Helper()
	bob := seedUser(t, h, "bob")
	admin := seedUser(t, h, "admin")
	modo := seedUser(t, h, "modo")

	newMessage(t, h.DB, admin, bob, "Message to Bob one")
	newMessage(t, h.DB, modo, bob, "Message to Bob two")
	newMessage(t, h.DB, bob, admin, "Message from Bob")
	newMessage(t, h.DB, admin, modo, "Message admin to modo")
}

func messageInbox(t *testing.T, store *queries.Store, userID int64, page, pageSize int) []models.Message {
	t.Helper()
	messages, err := store.MessageInbox(userID, page, pageSize)
	if err != nil {
		t.Fatalf("inbox of user %d: %v", userID, err)
	}
	return messages
}

func messageOutbox(t *testing.T, store *queries.Store, userID int64, page, pageSize int) []models.Message {
	t.Helper()
	messages, err := store.MessageOutbox(userID, page, pageSize)
	if err != nil {
		t.Fatalf("outbox of user %d: %v", userID, err)
	}
	return messages
}

func messageInboxCount(t *testing.T, store *queries.Store, userID int64) int64 {
	t.Helper()
	count, err := store.MessageInboxCount(userID)
	if err != nil {
		t.Fatalf("inbox count of user %d: %v", userID, err)
	}
	return count
}

func messageOutboxCount(t *testing.T, store *queries.Store, userID int64) int64 {
	t.Helper()
	count, err := store.MessageOutboxCount(userID)
	if err != nil {
		t.Fatalf("outbox count of user %d: %v", userID, err)
	}
	return count
}

func TestInboxListsTheMessagesAddressedToTheUserInInsertionOrder(t *testing.T) {
	h := apptest.New(t)
	seedMessages(t, h)

	assertText(t, subjectLines(messageInbox(t, h.Store, seedUser(t, h, "bob"), 1, 10)),
		"[Message to Bob one, Message to Bob two]")
	assertText(t, subjectLines(messageInbox(t, h.Store, seedUser(t, h, "admin"), 1, 10)), "[Message from Bob]")
	assertText(t, subjectLines(messageInbox(t, h.Store, seedUser(t, h, "modo"), 1, 10)), "[Message admin to modo]")
	assertCount(t, messageInboxCount(t, h.Store, seedUser(t, h, "bob")), int64(2))
	assertCount(t, messageInboxCount(t, h.Store, seedUser(t, h, "admin")), int64(1))
}

func TestOutboxListsTheMessagesTheUserSentToOthers(t *testing.T) {
	h := apptest.New(t)
	seedMessages(t, h)

	// The viewer is never in its own outbox: only the messages it sent are listed.
	assertText(t, subjectLines(messageOutbox(t, h.Store, seedUser(t, h, "bob"), 1, 10)), "[Message from Bob]")
	assertText(t, subjectLines(messageOutbox(t, h.Store, seedUser(t, h, "admin"), 1, 10)),
		"[Message to Bob one, Message admin to modo]")
	assertText(t, subjectLines(messageOutbox(t, h.Store, seedUser(t, h, "modo"), 1, 10)), "[Message to Bob two]")
}

func TestOutboxCountCountsTheMessagesTheUserSent(t *testing.T) {
	h := apptest.New(t)
	seedMessages(t, h)

	assertCount(t, messageOutboxCount(t, h.Store, seedUser(t, h, "bob")), int64(1))
	assertCount(t, messageOutboxCount(t, h.Store, seedUser(t, h, "admin")), int64(2))
	assertCount(t, messageOutboxCount(t, h.Store, seedUser(t, h, "modo")), int64(1))
}

func TestBothPagesOfAUserWithoutMessagesAreEmpty(t *testing.T) {
	h := apptest.New(t)

	anonymous := seedUser(t, h, "anonymous")
	assertText(t, subjectLines(messageInbox(t, h.Store, anonymous, 1, 10)), "[]")
	assertText(t, subjectLines(messageOutbox(t, h.Store, anonymous, 1, 10)), "[]")
	assertCount(t, messageInboxCount(t, h.Store, anonymous), int64(0))
	assertCount(t, messageOutboxCount(t, h.Store, anonymous), int64(0))
}

func TestOutboxPaginatesByPageAndPageSize(t *testing.T) {
	h := apptest.New(t)
	seedMessages(t, h)

	assertText(t, subjectLines(messageOutbox(t, h.Store, seedUser(t, h, "admin"), 1, 2)),
		"[Message to Bob one, Message admin to modo]")
	assertText(t, subjectLines(messageOutbox(t, h.Store, seedUser(t, h, "admin"), 2, 2)), "[]")
	assertText(t, subjectLines(messageOutbox(t, h.Store, seedUser(t, h, "admin"), 3, 2)), "[]")
}

func TestUnreadCountOnlyCountsTheRowsAddressedToTheUser(t *testing.T) {
	h := apptest.New(t)
	seedMessages(t, h)

	// Bob is the only addressee of two messages, and nobody has read any of them yet.
	assertCount(t, readedCount(t, h.DB, seedUser(t, h, "bob"), false), int64(2))
	assertCount(t, newMessagesCount(t, h.Store, seedUser(t, h, "bob")), int64(2))
	assertCount(t, readedCount(t, h.DB, seedUser(t, h, "admin"), false), int64(1))
	assertCount(t, newMessagesCount(t, h.Store, seedUser(t, h, "admin")), int64(1))
	assertCount(t, readedCount(t, h.DB, seedUser(t, h, "modo"), false), int64(1))
	assertCount(t, newMessagesCount(t, h.Store, seedUser(t, h, "modo")), int64(1))
	assertCount(t, readedCount(t, h.DB, seedUser(t, h, "anonymous"), false), int64(0))
	assertCount(t, newMessagesCount(t, h.Store, seedUser(t, h, "anonymous")), int64(0))

	// readed starts false, so the complement of the query answers nothing at first.
	assertCount(t, readedCount(t, h.DB, seedUser(t, h, "bob"), true), int64(0))
	assertCount(t, messageInboxCount(t, h.Store, seedUser(t, h, "bob")), int64(2))
}

func TestReadedByTheAddresseeKeepsTheMessageInTheInbox(t *testing.T) {
	h := apptest.New(t)
	seedMessages(t, h)

	second := mustRow[models.Message](t, h.DB, "Message", 2)
	assertCount(t, second.ID, int64(2))
	assertText(t, second.String(), "Message to Bob two")
	assertText(t, second.Content, "Body of Message to Bob two")
	assertText(t, flagText(bool(second.Readed)), "false")

	second.Readed = models.Bit(true)
	if err := h.DB.Save(second).Error; err != nil {
		t.Fatal(err)
	}

	reread := mustRow[models.Message](t, h.DB, "Message", 2)
	assertText(t, flagText(bool(reread.Readed)), "true")
	assertCount(t, readedCount(t, h.DB, seedUser(t, h, "bob"), false), int64(1))
	assertCount(t, newMessagesCount(t, h.Store, seedUser(t, h, "bob")), int64(1))
	assertCount(t, readedCount(t, h.DB, seedUser(t, h, "bob"), true), int64(1))

	// Both rows are still listed, in the order they were inserted, and the count of the page is unchanged:
	// inbox() never filters on readed, which is only what the navbar's unread tag counts.
	assertCount(t, messageInboxCount(t, h.Store, seedUser(t, h, "bob")), int64(2))
	assertText(t, readedLines(messageInbox(t, h.Store, seedUser(t, h, "bob"), 1, 10)),
		"[1:Message to Bob one:readed=false, 2:Message to Bob two:readed=true]")

	// Reading the mailbox of one user never touches the unread tag of another.
	assertCount(t, readedCount(t, h.DB, seedUser(t, h, "admin"), false), int64(1))
}

func TestTheDateOfAMessageReadsBackWithItsInstant(t *testing.T) {
	h := apptest.New(t)

	id := insert(t, h.DB, &models.Message{
		FromID: seedUser(t, h, "bob"), ToID: seedUser(t, h, "admin"),
		At: time.Unix(1700000000, 0), Subject: "Hello", Content: "line one\nline two\n\nline four",
	})

	stored := mustRow[models.Message](t, h.DB, "Message", id)
	assertCount(t, id, int64(1))

	// Message.at is a DATETIME, so the instant survives the round trip to the second - MariaDB keeps no
	// fraction, which is what Java's java.util.Date lost too when the column had no fractional precision.
	assertText(t, stamp(stored.At), "2023-11-14 23:13:20")
	assertCount(t, stored.At.Unix(), int64(1700000000))

	// A @Lob column is read back exactly as it was stored, line break and blank line included.
	assertText(t, stored.Content, "line one\nline two\n\nline four")
	assertText(t, stored.Subject, "Hello")
	assertText(t, userByID(t, h.Store, stored.FromID).String(), "Bob")
	assertText(t, userByID(t, h.Store, stored.ToID).String(), "Admin")
	// Go's String() is the subject, where Java's is "Message[1]": the id form is the ID field.
	assertText(t, stored.String(), "Hello")
	assertCount(t, stored.ID, int64(1))
}

func userByID(t *testing.T, store *queries.Store, id int64) *models.User {
	t.Helper()
	user, err := store.UserByID(id)
	if err != nil {
		t.Fatalf("user %d: %v", id, err)
	}
	return user
}

func TestAnUnsavedMessageCarriesNothingAtAll(t *testing.T) {
	// forum/Messages.send() binds the fields of a new Message. Java's bare row is null everywhere except
	// readed; Go's zero value is "" for the two strings and the zero instant for at, and readed is false
	// in both, so a new message starts unread either way.
	var bare models.Message

	assertCount(t, bare.ID, int64(0))
	assertText(t, stamp(bare.At), "0001-01-01 00:00:00")
	assertText(t, bare.Subject, "")
	assertText(t, bare.Content, "")
	assertCount(t, bare.FromID, int64(0))
	assertCount(t, bare.ToID, int64(0))
	assertText(t, flagText(bool(bare.Readed)), "false")
	assertText(t, bare.String(), "")
}

func TestAMessageWithoutItsDateOrSubjectIsStillStoredAndListed(t *testing.T) {
	h := apptest.New(t)

	// @Required is only checked by the controller binding, so a row missing at or subject reaches the table.
	noDate := insert(t, h.DB, &models.Message{
		FromID: seedUser(t, h, "bob"), ToID: seedUser(t, h, "admin"), Subject: "No date",
	})
	assertCount(t, noDate, int64(1))

	storedNoDate := mustRow[models.Message](t, h.DB, "Message", noDate)
	// Java stores NULL for at; Go stores the zero instant, which MariaDB reads back unchanged.
	assertText(t, stamp(storedNoDate.At), "0001-01-01 00:00:00")
	assertText(t, flagText(bool(storedNoDate.Readed)), "false")
	assertText(t, storedNoDate.Content, "")
	// inbox has no order by and no filter, so a row without a date is listed and counted.
	assertText(t, subjectLines(messageInbox(t, h.Store, seedUser(t, h, "admin"), 1, 10)), "[No date]")
	assertCount(t, messageInboxCount(t, h.Store, seedUser(t, h, "admin")), int64(1))
	assertCount(t, readedCount(t, h.DB, seedUser(t, h, "admin"), false), int64(1))

	noSubject := insert(t, h.DB, &models.Message{
		FromID: seedUser(t, h, "bob"), ToID: seedUser(t, h, "admin"), At: time.Unix(1700000000, 0),
	})
	assertCount(t, noSubject, int64(2))

	storedNoSubject := mustRow[models.Message](t, h.DB, "Message", noSubject)
	assertText(t, storedNoSubject.Subject, "")
	assertText(t, storedNoSubject.Content, "")
	assertText(t, stamp(storedNoSubject.At), "2023-11-14 23:13:20")

	// Java prints a null subject as "null"; Go's empty string prints as nothing between the separators.
	// Both rows stay in insertion order, because the date is not part of the query.
	assertText(t, subjectLines(messageInbox(t, h.Store, seedUser(t, h, "admin"), 1, 10)), "[No date, ]")
	assertText(t, readedLines(messageInbox(t, h.Store, seedUser(t, h, "admin"), 1, 10)),
		"[1:No date:readed=false, 2::readed=false]")
	assertCount(t, tableCount(t, h.DB, "Message"), int64(2))
}
