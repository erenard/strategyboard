// The attachment-download suite: test/AttachmentsDownloadTest.java, controllers.forum.Attachments.download().
//
// The route argument is named id (conf/routes) because the action parameter is `Long id`: Play binds route
// arguments by parameter name, so an argument called attachmentId left id null and the loading failed with
// "id to load is required for loading".
//
// Branches and behaviours pinned below:
//   - Attachment.findById(id) then notFoundIfNull(): an unknown id answers 404 with errors/404.html.
//   - @Check(Profile.REPLYER): anonymous visitors get Secure.checkAccess()'s redirect, which keeps the GET
//     url in the flash, while replyer, moderator and administrator all pass Profile.Security.check().
//   - Attachment.downloads is never incremented by this action: only the CRUD form writes it (see
//     CrudAdminAttachmentsTest), so the counter of a downloaded attachment stays as it was.
//   - Profile.Security.check() looks for a forumId route argument, which this route does not have, so it
//     falls back to Category 2 (Main Category). Bob has reply permission there and therefore downloads an
//     attachment whose post lives in modoForum1, a forum he cannot reply in.
//
// Two deviations, both recorded in the migration plan and asserted here instead of emulated:
//   - Play opens a FileInputStream and lets FileNotFoundException become a 500 (the golden
//     attachments-logged answers 500 for the row whose file is not on disk). Go answers 404 for a missing
//     file. A row whose realfilename is null makes Java's path ".../null" and fails the open; Go joins an
//     empty name to the directory, which is an existing directory, so that case is a 500 page - the same
//     status Play's real handler answers - rather than Java's FunctionalTest exception.
//   - Play's read loop writes the whole 64 KiB buffer instead of the bytes that were read, so a 12-byte file
//     produces 65536 bytes (the untouched tail of the freshly allocated buffer is NUL) and a 70000-byte file
//     produces 131072 bytes. Go sends the bytes as they are on disk. Content-Length appears when the body
//     fits in net/http's response buffer, where renderBinary() never ran and Play left it out; a larger body
//     is chunked and carries no Content-Length, as Play's did.
//
// test/attachments-data.yml adds attachments 1..5 (ids continue from test/data.yml) and the topic/post the
// fifth one hangs on; the files it names are written by h.LoadAttachments(), since the configuration points
// at a scratch directory here rather than %test.forum.attachments.path. probe-absent.txt is deliberately
// never written: attachment 3 points at it.
package suites_test

import (
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// attachmentRow is Attachment.findById(id), failing when the row is missing.
func attachmentRow(t *testing.T, h *apptest.Harness, id int64) *models.Attachment {
	t.Helper()
	row, err := h.Store.AttachmentByID(id)
	if err != nil {
		t.Fatalf("attachment %d: %v", id, err)
	}
	if row == nil {
		t.Fatalf("no attachment %d", id)
	}
	return row
}

// assertBytes is the Java suite's assertEquals on the raw body, without the NUL padding Play appended.
func assertBytes(t *testing.T, raw []byte, want string) {
	t.Helper()
	if string(raw) != want {
		shown := raw
		if len(shown) > 40 {
			shown = shown[:40]
		}
		t.Fatalf("body of %d bytes: got %q..., want %q", len(raw), string(shown), want)
	}
}

// ~~~~~~~~~~~~ the bytes the read loop produced

/** A 12-byte file is sent as 12 bytes; Java wrote the whole 64 KiB read buffer once. */
func TestDownloadOfASmallFileSendsOnlyItsBytes(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.Login("bob@domain.com", "secret")

	response := h.Get("/attachments/1")
	h.AssertStatus(response, 200)
	h.AssertHeader(response, "Content-Type", "text/plain")
	if got := h.Header(response, "Location"); got != "" {
		t.Errorf("the download action never redirects, got Location %q", got)
	}
	h.AssertHeader(response, "Content-Disposition", "attachment;filename=report.txt")
	if got := h.SessionUsername(response); got != "bob@domain.com" {
		t.Errorf("expected session.username=bob@domain.com, got %q", got)
	}

	// Java: 65536 bytes, the tail NUL. Go sends the file, and net/http writes Content-Length.
	raw := h.RawBody(response)
	assertBytes(t, raw, "1234567890ab")
	assertCount(t, int64(len(raw)), int64(12))
	h.AssertHeader(response, "Content-Length", "12")
}

/** Attachment 2 has no mimetype, so Play left response.contentType untouched and Go sends an empty header. */
func TestDownloadOfAnAttachmentWithoutMimeTypeLeavesTheContentTypeEmpty(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.Login("bob@domain.com", "secret")

	response := h.Get("/attachments/2")
	h.AssertStatus(response, 200)
	if got := h.Header(response, "Content-Type"); got != "" {
		t.Errorf("expected an empty Content-Type, got %q", got)
	}
	h.AssertHeader(response, "Content-Disposition", "attachment;filename=no-mime.txt")

	assertBytes(t, h.RawBody(response), "1234567890ab")
}

/** Attachment 4 is 70000 bytes: Java wrote the buffer twice, Go writes the file once. */
func TestDownloadOfAFileBiggerThanTheBufferSendsItOnce(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.Login("bob@domain.com", "secret")

	response := h.Get("/attachments/4")
	h.AssertStatus(response, 200)
	h.AssertHeader(response, "Content-Type", "application/octet-stream")
	h.AssertHeader(response, "Content-Disposition", "attachment;filename=large.bin")

	raw := h.RawBody(response)
	assertCount(t, int64(len(raw)), int64(70000))
	for i, b := range raw {
		if b != 0 {
			t.Fatalf("expected a NUL at offset %d of the file, got %d", i, b)
		}
	}
	// net/http only derives Content-Length when the whole body fits in its response buffer, so the 70 KB
	// answer is chunked and carries none - the same answer Play gave, whose renderBinary() never ran.
	if got := h.Header(response, "Content-Length"); got != "" {
		t.Errorf("expected no Content-Length on a chunked body, got %q", got)
	}
}

/** The action returns nothing after the stream: no template follows the bytes, and the status stays 200. */
func TestDownloadWritesNoBodyBeyondTheFileContent(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.Login("bob@domain.com", "secret")

	response := h.Get("/attachments/1")
	h.AssertStatus(response, 200)
	raw := h.RawBody(response)
	assertCount(t, int64(len(raw)), int64(12))
	// No template is rendered for a binary answer, so nothing follows the buffer
	h.AssertNotContains("<html", string(raw))
}

// ~~~~~~~~~~~~ the profiles of Profile.Security.check()

func TestDownloadIsAllowedForTheAdministratorAndTheModerator(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()

	h.Login("admin@domain.com", "secret")
	asAdmin := h.Get("/attachments/1")
	h.AssertStatus(asAdmin, 200)
	h.AssertHeader(asAdmin, "Content-Type", "text/plain")

	h.Logout()
	h.Login("modo@domain.com", "secret")
	asModerator := h.Get("/attachments/1")
	h.AssertStatus(asModerator, 200)
	h.AssertHeader(asModerator, "Content-Type", "text/plain")
	h.AssertHeader(asModerator, "Content-Disposition", "attachment;filename=report.txt")
}

/** Attachment 5 belongs to a post of modoForum1, whose category only gives Bob view permission. */
func TestDownloadIgnoresTheForumOfThePostBecauseTheRouteHasNoForumIdArgument(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.Login("bob@domain.com", "secret")

	response := h.Get("/attachments/5")
	h.AssertStatus(response, 200)
	h.AssertHeader(response, "Content-Type", "text/plain")
	h.AssertHeader(response, "Content-Disposition", "attachment;filename=view-only.txt")
	assertCount(t, int64(len(h.RawBody(response))), int64(12))
}

func TestAnonymousIsRedirectedToLoginAndTheAttachmentUrlIsKept(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()

	response := h.Get("/attachments/1")
	h.AssertStatus(response, 302)
	h.AssertLocation(response, "/login")
	// Secure.checkAccess() keeps request.url for a GET, which Secure.login() then redirects back to
	h.AssertFlashValue(response, "url", "/attachments/1")
	h.AssertEmptyErrors(response)
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected no session, got %q", got)
	}
	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(5))
}

// ~~~~~~~~~~~~ rows that cannot be streamed

func TestDownloadOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.Login("bob@domain.com", "secret")

	response := h.Get("/attachments/999")
	h.AssertStatus(response, 404)
	h.AssertHeader(response, "Content-Type", "text/html; charset=utf-8")
	h.AssertNotFoundBody(h.Markup(response))
}

/**
 * Attachment 3 names probe-absent.txt, which no test writes. Play let FileNotFoundException escape and the
 * real handler answered 500; Go answers the 404 page, and the counter of the row stays what the fixture wrote.
 */
func TestDownloadOfAFileMissingFromDiskIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.Login("bob@domain.com", "secret")

	response := h.Get("/attachments/3")
	h.AssertStatus(response, 404)
	h.AssertNotFoundBody(h.Markup(response))
	assertCount(t, int64(*attachmentRow(t, h, 3).Downloads), int64(0))
}

/**
 * A row whose realfilename is null makes Java's path ".../null", and its `file != null` guard cannot stop
 * it: File construction never returns null, so the only reachable outcome is a failed open. Go joins an
 * empty name to the attachments directory, which exists and is a directory, so the read fails with EISDIR
 * rather than ErrNotExist and the answer is the production errors/500.html.
 */
func TestDownloadOfARowWithoutRealfilenameAnswersTheErrorPage(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	if err := h.DB.Model(&models.Attachment{}).Where("id = ?", 1).Update("realfilename", "").Error; err != nil {
		t.Fatalf("clear realfilename of attachment 1: %v", err)
	}
	h.Login("bob@domain.com", "secret")

	response := h.Get("/attachments/1")
	h.AssertStatus(response, 500)
	h.AssertContains("Oops, an error occured", h.Markup(response))
	h.AssertContains("This exception has been logged with id", h.Markup(response))
}

// ~~~~~~~~~~~~ the counter nobody updates

func TestDownloadNeverIncrementsTheDownloadsCounter(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.Login("bob@domain.com", "secret")

	assertCount(t, int64(*attachmentRow(t, h, 1).Downloads), int64(1))
	h.AssertStatus(h.Get("/attachments/1"), 200)
	h.AssertStatus(h.Get("/attachments/1"), 200)

	after := attachmentRow(t, h, 1)
	assertCount(t, int64(*after.Downloads), int64(1))
	assertCount(t, after.ID, int64(1))
}
