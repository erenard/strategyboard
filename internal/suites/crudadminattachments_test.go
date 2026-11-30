// The CRUD admin suite for models.forum.Attachment: test/CrudAdminAttachmentsTest.java,
// controllers.admin.AdminAttachments.
//
// Attachment declares post, message and user as optional @ManyToOne relations (so crud.relationField
// offers "(None)"), then mimetype, description, downloads, filename (@Required), at (@As("yyyy-MM-dd")),
// size and realfilename (@Required). The list rows and the breadcrumb print Attachment.toString(), which
// concatenates mimetype, filename then the relations in the order user, post, message - internal/crud/
// entities.go resolves the three foreign keys to their labels for that.
//
// Attachment has no Binary field, so CRUD.attachment always ends with notFound() and tags/crud/fileField
// .html is never rendered for this entity: crud_binary never appears in the form.
//
// h.LoadAttachments() adds test/attachments-data.yml's rows 1..5 and writes the files they point at, the
// counterpart of the Java @Before. The CRUD form never reads those files; they matter to
// forum/Attachments.download() only, and the delete below asserts that the row's removal leaves them.
//
// One deviation is asserted here rather than emulated: a row whose mimetype is NULL prints ":no-mime.txt"
// where Java concatenates the raw null and prints "null:no-mime.txt". The Go column is an empty string and
// the same difference is pinned in attachments_test.go. The Java suite's fourth case asks for a field the
// entity does not have (GET /admin/adminattachments/2/zzz), which raised NoSuchFieldException; Go answers
// the 404 page, recorded in MIGRATION_PLAN.md.
//
// Every case fetches a page after LoginAdmin, because Secure.authenticate() leaves a "Welcome back Admin !"
// flash that the first rendered page prints.
package suites_test

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// attachmentsPath is the module's route set for controllers.admin.AdminAttachments.
const attachmentsPath = "/admin/adminattachments"

const attachmentNumericHelp = "Numeric."

// postOptions and userOptions are the id, label pairs crud.relationField lists. Post and Message print
// Entity[id]; User prints its name. models.forum.Message has no fixture row, so its select holds only the
// placeholder.
var postOptions = []string{"1", "Post[1]", "2", "Post[2]", "3", "Post[3]", "4", "Post[4]", "5", "Post[5]",
	"6", "Post[6]", "7", "Post[7]"}

var userOptions = []string{"1", "Admin", "2", "Moderator", "3", "Bob", "4", "Anonymous"}

// ~~~~~~~~~~~~ blank (GET /admin/adminattachments/new)

func TestAdminAttachmentsBlankFormOffersNoneForTheThreeRelationsAndNamesTheRequiredOnes(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Get(attachmentsPath + "/new")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudHeader(body)
	h.AssertCrudBlankTitle(body, "Attachment")
	h.AssertCrudBreadcrumb(body, "adminattachments", "AdminAttachments", attachmentsPath+"/new")
	h.AssertCrudCreateForm(body, attachmentsPath)
	h.AssertCrudBlankButtons(body)
	h.AssertCrudFooter(body)
	h.AssertCrudFlash(body, "flashSuccess", "Welcome back Admin !")

	h.AssertCrudRelationField(body, "post", "(None)", "", "", postOptions...)
	h.AssertCrudRelationField(body, "message", "(None)", "", "")
	h.AssertCrudRelationField(body, "user", "(None)", "", "", userOptions...)

	h.AssertCrudTextField(body, "mimetype", "", "")
	h.AssertCrudTextField(body, "description", "", "")
	h.AssertCrudNumberField(body, "downloads", "", attachmentNumericHelp)
	h.AssertCrudTextField(body, "filename", "", "Required.")
	h.AssertCrudDateField(body, "at", "", "yyyy-MM-dd format.")
	h.AssertCrudNumberField(body, "size", "", attachmentNumericHelp)
	h.AssertCrudTextField(body, "realfilename", "", "Required.")

	// tags/crud/fileField.html needs ObjectField.type "binary", which this entity never produces
	h.AssertNotContains("crud_binary", body)
}

// ~~~~~~~~~~~~ show (GET /admin/adminattachments/{id})

func TestAdminAttachmentsShowFormCarriesTheStoredValuesIncludingTheDateFormat(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Get(attachmentsPath + "/1")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudShowTitle(body, "Attachment")
	h.AssertCrudBreadcrumbOf(body, "adminattachments", "AdminAttachments", attachmentsPath+"/1",
		"text/plain:report.txt - User : Bob - Post : Post[1]")
	h.AssertCrudSaveForm(body, attachmentsPath+"/1")
	h.AssertCrudDeleteForm(body, attachmentsPath+"/1")
	h.AssertCrudShowButtons(body)
	h.AssertCrudDeleteButton(body, "Attachment")
	h.AssertCrudFooter(body)
	h.AssertCrudLoginFlash(body)

	h.AssertCrudRelationField(body, "post", "(None)", "", "1", postOptions...)
	h.AssertCrudRelationField(body, "user", "(None)", "", "3", userOptions...)
	h.AssertCrudTextField(body, "mimetype", "text/plain", "")
	h.AssertCrudTextField(body, "description", "Small attachment", "")
	h.AssertCrudNumberField(body, "downloads", "1", attachmentNumericHelp)
	h.AssertCrudTextField(body, "filename", "report.txt", "Required.")
	// crud.dateField formats the stored date with the configured pattern
	h.AssertCrudDateField(body, "at", "2024-01-01", "yyyy-MM-dd format.")
	h.AssertCrudNumberField(body, "size", "12", attachmentNumericHelp)
	h.AssertCrudTextField(body, "realfilename", "probe-report.txt", "Required.")
}

func TestAdminAttachmentsShowFormOfARowWithoutAMimetypePrintsTheNullInTheBreadcrumbOnly(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	body := h.Markup(h.Get(attachmentsPath + "/2"))
	// Java concatenates the raw null mimetype; Go's column is an empty string, so only the colon remains
	h.AssertCrudBreadcrumbOf(body, "adminattachments", "AdminAttachments", attachmentsPath+"/2",
		":no-mime.txt - User : Admin - Post : Post[2]")
	h.AssertCrudTextField(body, "mimetype", "", "")
	h.AssertCrudRelationField(body, "message", "(None)", "", "")
}

func TestAdminAttachmentsShowOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Get(attachmentsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ create (POST /admin/adminattachments)

func TestAdminAttachmentsCreateWithoutAnyValueReportsOnlyTheTwoRequiredFields(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Post(attachmentsPath)
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudBlankTitle(body, "Attachment")
	h.AssertCrudTextFieldError(body, "filename", "", "Required", "Required.")
	h.AssertCrudTextFieldError(body, "realfilename", "", "Required", "Required.")

	// relations, dates and numbers are optional here, so nothing else is reported
	h.AssertNotContains(`object_mimetype" class="hasError"`, body)
	h.AssertNotContains(`object_downloads" class="hasError"`, body)
	h.AssertNotContains(`object_at" class="hasError"`, body)
	h.AssertNotContains(`object_size" class="hasError"`, body)
	h.AssertEmptyErrors(response)

	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(5))
}

func TestAdminAttachmentsCreateWithADateThatIsNotTheDeclaredFormatReportsIncorrectValueAndDropsTheValue(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Post(attachmentsPath, "object.filename", "f.txt", "object.realfilename", "r.txt",
		"object.at", "not-a-date")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	// the binder could not parse the date, so the field keeps no value and the input renders empty
	h.AssertCrudDateFieldError(body, "at", "", "Incorrect value", "yyyy-MM-dd format.")
	h.AssertCrudTextField(body, "filename", "f.txt", "Required.")
	h.AssertCrudTextField(body, "realfilename", "r.txt", "Required.")

	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(5))
}

func TestAdminAttachmentsCreateWithANonNumericDownloadsReportsIncorrectValue(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Post(attachmentsPath, "object.filename", "f.txt", "object.realfilename", "r.txt",
		"object.downloads", "many", "object.size", "large")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudNumberFieldError(body, "downloads", "many", "Incorrect value", attachmentNumericHelp)
	h.AssertCrudNumberFieldError(body, "size", "large", "Incorrect value", attachmentNumericHelp)

	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(5))
}

func TestAdminAttachmentsCreateWithSaveRedirectsToTheListAndWritesTheRelations(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Post(attachmentsPath, "object.filename", "Fresh.txt", "object.realfilename", "fresh.txt",
		"object.mimetype", "text/plain", "object.description", "Created by the CRUD form",
		"object.downloads", "3", "object.size", "12", "object.at", "2024-02-03", "object.post.id", "1",
		"object.user.id", "2", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, attachmentsPath)
	h.AssertFlashValue(response, "success", "The Attachment has been created")

	body := h.Markup(h.Get(attachmentsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Attachment has been created")
	h.AssertCrudRowCount(body, 6, "AdminAttachments")
	h.AssertCrudListRow(body, "even", attachmentsPath+"/6",
		"text/plain:Fresh.txt - User : Moderator - Post : Post[1]")

	created := mustRow[models.Attachment](t, h.DB, "Attachment", 6)
	assertText(t, created.Filename, "Fresh.txt")
	assertCount(t, *created.PostID, int64(1))
	assertCount(t, *created.UserID, int64(2))
	assertNumber(t, created.Downloads, 3)
}

func TestAdminAttachmentsCreateWithoutSaveRedirectsToTheNewRowAndLeavesTheOptionalFieldsNull(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Post(attachmentsPath, "object.filename", "Fresh.txt", "object.realfilename", "fresh.txt")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, attachmentsPath+"/6")
	h.AssertFlashValue(response, "success", "The Attachment has been created")

	body := h.Markup(h.Get(attachmentsPath + "/6"))
	h.AssertCrudBreadcrumbOf(body, "adminattachments", "AdminAttachments", attachmentsPath+"/6", ":Fresh.txt")
	// Neither relation was posted, so both selects fall back to (None)
	h.AssertCrudRelationField(body, "post", "(None)", "", "", postOptions...)
	h.AssertCrudRelationField(body, "user", "(None)", "", "", userOptions...)
	h.AssertCrudTextFieldMatching(body, "mimetype", "", "")

	assertNoForeignKey(t, h.DB, "Attachment", 6, "post_id")
	assertNoForeignKey(t, h.DB, "Attachment", 6, "user_id")
}

func TestAdminAttachmentsCreateWithSaveAndAddAnotherRedirectsToBlankAgain(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Post(attachmentsPath, "object.filename", "Fresh.txt", "object.realfilename", "fresh.txt",
		"_saveAndAddAnother", "Save and create another")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, attachmentsPath+"/new")
	h.AssertFlashValue(response, "success", "The Attachment has been created")

	h.AssertCrudBlankTitle(h.Markup(h.Get(attachmentsPath+"/new")), "Attachment")
	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(6))
}

// ~~~~~~~~~~~~ save (POST /admin/adminattachments/{id})

func TestAdminAttachmentsSaveWithSaveRedirectsToTheListAndRewritesTheRelations(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Post(attachmentsPath+"/2", "object.filename", "Renamed.txt", "object.realfilename",
		"no-mime.txt", "object.downloads", "9", "object.post.id", "2", "object.user.id", "1", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, attachmentsPath)
	h.AssertFlashValue(response, "success", "The Attachment has been saved")

	body := h.Markup(h.Get(attachmentsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Attachment has been saved")
	// id 2 is the second row of the list, so its class is even whatever its id is
	h.AssertCrudListRow(body, "even", attachmentsPath+"/2", ":Renamed.txt - User : Admin - Post : Post[2]")

	saved := mustRow[models.Attachment](t, h.DB, "Attachment", 2)
	assertText(t, saved.Filename, "Renamed.txt")
	assertNumber(t, saved.Downloads, 9)
	assertCount(t, *saved.UserID, int64(1))
}

func TestAdminAttachmentsSaveWithoutSaveRedirectsBackToTheShowPageAndKeepsTheDate(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Post(attachmentsPath+"/4", "object.filename", "Renamed.bin", "object.realfilename",
		"probe-large.bin", "object.size", "70000")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, attachmentsPath+"/4")
	h.AssertFlashValue(response, "success", "The Attachment has been saved")

	body := h.Markup(h.Get(attachmentsPath + "/4"))
	// object.at was not posted, so the update leaves the stored date untouched
	h.AssertCrudDateField(body, "at", "2024-01-04", "yyyy-MM-dd format.")
	h.AssertCrudNumberField(body, "size", "70000", attachmentNumericHelp)
}

func TestAdminAttachmentsSaveOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Post(attachmentsPath+"/999", "object.filename", "x.txt")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ delete (DELETE /admin/adminattachments/{id})

func TestAdminAttachmentsDeleteOfAnAttachmentRemovesTheRowAndLeavesTheFileOnDisk(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Delete(attachmentsPath + "/1")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, attachmentsPath)
	h.AssertFlashValue(response, "success", "The Attachment has been deleted")

	body := h.Markup(h.Get(attachmentsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Attachment has been deleted")
	h.AssertCrudRowCount(body, 4, "AdminAttachments")
	h.AssertNotContains(attachmentsPath+"/1", body)

	assertCount(t, tableCount(t, h.DB, "Attachment"), int64(4))
	assertDeleted(t, h.DB, "Attachment", 1)

	// The CRUD module only deletes the row; forum/Attachments.download() is the only reader of the file
	if _, err := os.Stat(filepath.Join(h.Attachments, "probe-report.txt")); err != nil {
		t.Fatalf("expected the file to survive its row: %v", err)
	}
}

func TestAdminAttachmentsDeleteOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Delete(attachmentsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ attachment (GET /admin/adminattachments/{id}/{field})

func TestAdminAttachmentsAttachmentIsNotFoundForARelationFieldBecauseNoFieldIsBinary(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	response := h.Get(attachmentsPath + "/2/post")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

func TestAdminAttachmentsAttachmentIsNotFoundWhenTheRowWasDeletedBeforeTheFieldWasRequested(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	h.Delete(attachmentsPath + "/1")
	// notFoundIfNull(object) fires before the field is looked up
	response := h.Get(attachmentsPath + "/1/post")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

func TestAdminAttachmentsAttachmentFailsForAFieldNameTheEntityDoesNotHave(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	// Play asked object.getClass().getField(field), which raised NoSuchFieldException wrapped in a
	// message carrying "zzz". No entity of this application has a binary field, so Go answers the 404
	// page instead: recorded as a deviation in MIGRATION_PLAN.md.
	response := h.Get(attachmentsPath + "/1/zzz")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ list (GET /admin/adminattachments)

func TestAdminAttachmentsListPagePrintsTheConcatenatedToStringOfEveryAttachment(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	body := h.Markup(h.Get(attachmentsPath))
	h.AssertCrudListBreadcrumb(body, "adminattachments", "AdminAttachments")
	h.AssertCrudAddLink(body, attachmentsPath, "Attachment")
	h.AssertCrudListTitle(body, "AdminAttachments")
	h.AssertCrudSearchForm(body, attachmentsPath)
	h.AssertCrudDefaultTableHead(body, attachmentsPath, "AdminAttachments")
	h.AssertCrudRowCount(body, 5, "AdminAttachments")
	h.AssertNoCrudPagination(body)
	h.AssertCrudListRow(body, "odd", attachmentsPath+"/1", "text/plain:report.txt - User : Bob - Post : Post[1]")
	h.AssertCrudListRow(body, "even", attachmentsPath+"/2", ":no-mime.txt - User : Admin - Post : Post[2]")
	h.AssertCrudListRow(body, "odd", attachmentsPath+"/3",
		"text/plain:absent.txt - User : Moderator - Post : Post[3]")
	h.AssertCrudListRow(body, "even", attachmentsPath+"/4",
		"application/octet-stream:large.bin - User : Admin - Post : Post[4]")
	h.AssertCrudListRow(body, "odd", attachmentsPath+"/5", "text/plain:view-only.txt - User : Bob - Post : Post[7]")
	h.AssertCrudFooter(body)
}

func TestAdminAttachmentsListPageSearchesFilenamesAndLinksTheTotalSize(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	// filename and realfilename are String properties, so lower(...) like '%txt%' matches four rows;
	// large.bin (id 4) is the only one whose two names hold no "txt"
	body := h.Markup(h.Get(attachmentsPath + "?search=txt&searchFields=filename+realfilename"))
	h.AssertCrudSearchFormWithKeywords(body, attachmentsPath, "txt", 5)
	h.AssertCrudDefaultTableHeadWithSearch(body, attachmentsPath, "txt", "AdminAttachments")
	h.AssertCrudRowCount(body, 4, "AdminAttachments")
	h.AssertCrudListRow(body, "odd", attachmentsPath+"/1", "text/plain:report.txt - User : Bob - Post : Post[1]")
	h.AssertCrudListRow(body, "even", attachmentsPath+"/2", ":no-mime.txt - User : Admin - Post : Post[2]")
	h.AssertCrudListRow(body, "odd", attachmentsPath+"/3",
		"text/plain:absent.txt - User : Moderator - Post : Post[3]")
	// the parity follows the position in the filtered list, so id 5 is even here
	h.AssertCrudListRow(body, "even", attachmentsPath+"/5", "text/plain:view-only.txt - User : Bob - Post : Post[7]")
	h.AssertNotContains(attachmentsPath+"/4", body)
}

// CRUD.list passes (String) request.args.get("where") to findPage and count, but the query string is
// parsed into request.params, so ?where=downloads>0 never reaches the JPQL factory and all five
// attachments stay listed even though only two of them have downloads.
func TestAdminAttachmentsWhereClauseOfTheQueryStringIsNeverApplied(t *testing.T) {
	h := apptest.New(t)
	h.LoadAttachments()
	h.LoginAdmin()

	body := h.Markup(h.Get(attachmentsPath + "?where=downloads%3E0"))
	h.AssertCrudDefaultTableHead(body, attachmentsPath, "AdminAttachments")
	h.AssertCrudRowCount(body, 5, "AdminAttachments")
	h.AssertCrudListRow(body, "odd", attachmentsPath+"/1", "text/plain:report.txt - User : Bob - Post : Post[1]")
	h.AssertCrudListRow(body, "even", attachmentsPath+"/2", ":no-mime.txt - User : Admin - Post : Post[2]")
	h.AssertCrudListRow(body, "odd", attachmentsPath+"/3",
		"text/plain:absent.txt - User : Moderator - Post : Post[3]")
	h.AssertCrudListRow(body, "even", attachmentsPath+"/4",
		"application/octet-stream:large.bin - User : Admin - Post : Post[4]")
	h.AssertCrudListRow(body, "odd", attachmentsPath+"/5", "text/plain:view-only.txt - User : Bob - Post : Post[7]")
}
