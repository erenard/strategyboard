// The CRUD admin suite for models.User: test/CrudAdminUsersTest.java, controllers.admin.AdminUsers.
//
// User exposes email (@Email @Required), passwordHash (@Required), name (@Required), group
// (@Required @ManyToOne), uuid, confirmed (default FALSE) and active (default TRUE), so the relation is
// posted as object.group.id and the field ids the templates write are object_email, object_group, ...
// because FastTags._field turns the dots of a field name into underscores.
//
// The ids come from test/data.yml: users 1..4 are Admin, Moderator, Bob and Anonymous, so a user created
// through the form takes id 5 (dbtest.Reset truncates the tables, which restarts the auto increment at 1
// for every suite, as Fixtures.deleteDatabase() did for every test method).
//
// Two deviations, recorded in MIGRATION_PLAN.md: GET /{type}/{id}/{field} with a name the entity does not
// have raised NoSuchFieldException in Play (a 500 carrying "zzz"), and Go answers the 404 page, because no
// entity of this application has a binary field. And ?searchFields is not read: Go searches the entity's
// searchable String properties, which for keyword "bob" and keyword "zeta" is the same set Java's
// searchFields=name+email and searchFields=name select.
package suites_test

import (
	"net/http"
	"strconv"
	"testing"

	"strategyboard/src/models"
	"strategyboard/test/go/apptest"
)

// usersPath is the module's route set for controllers.admin.AdminUsers. A POST carries BaseForumViewTest's
// form() fields as Harness.Post's variadic arguments.
const usersPath = "/admin/adminusers"

func TestAdminUsersBlankFormShowsEveryEditableFieldOfUserWithItsHelpText(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(usersPath + "/new")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudHeader(body)
	h.AssertCrudBlankTitle(body, "User")
	h.AssertCrudBreadcrumb(body, "adminusers", "AdminUsers", usersPath+"/new")
	h.AssertCrudCreateForm(body, usersPath)
	h.AssertCrudBlankButtons(body)
	h.AssertCrudFooter(body)

	// flash.keep() of the login POST, which CRUD/layout.html prints before the form
	h.AssertCrudLoginFlash(body)

	h.AssertCrudTextField(body, "email", "", "Valid email address. Required.")
	h.AssertCrudTextField(body, "passwordHash", "", "Required.")
	h.AssertCrudTextField(body, "name", "", "Required.")
	h.AssertCrudRelationField(body, "group", "(Please select a value)", "Required.", "",
		"1", "Admin", "2", "Moderators", "3", "General", "4", "Anonymous")

	// uuid carries no validation annotation, so its help span stays empty
	h.AssertCrudTextField(body, "uuid", "", "")

	// The declared defaults of confirmed and active are read from the freshly constructed object
	h.AssertCrudCheckbox(body, "confirmed", false)
	h.AssertCrudCheckbox(body, "active", true)

	// Nothing is bound to the form yet
	h.AssertNotContains(`selected="true"`, body)
}

func TestAdminUsersShowFormCarriesTheStoredValuesOfTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(usersPath + "/1")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudShowTitle(body, "User")
	h.AssertCrudBreadcrumbOf(body, "adminusers", "AdminUsers", usersPath+"/1", "Admin")
	h.AssertCrudSaveForm(body, usersPath+"/1")
	h.AssertCrudDeleteForm(body, usersPath+"/1")
	h.AssertCrudShowButtons(body)
	h.AssertCrudDeleteButton(body, "User")
	h.AssertCrudFooter(body)
	// The login POST is the flash this page prints: it is the first request after login()
	h.AssertCrudLoginFlash(body)

	h.AssertCrudTextField(body, "email", "admin@domain.com", "Valid email address. Required.")
	h.AssertCrudTextField(body, "passwordHash", "5ebe2294ecd0e0f08eab7690d2a6ee69", "Required.")
	h.AssertCrudTextField(body, "name", "Admin", "Required.")
	h.AssertCrudRelationField(body, "group", "(Please select a value)", "Required.", "1",
		"1", "Admin", "2", "Moderators", "3", "General", "4", "Anonymous")
	h.AssertCrudCheckbox(body, "confirmed", true)
	h.AssertCrudCheckbox(body, "active", true)

	// Profile.Security.onAuthenticated() writes a four-character uuid on every login, so the value
	// cannot be pinned to a literal
	h.AssertCrudTextFieldMatching(body, "uuid", "[A-Za-z0-9]{4}", "")
}

func TestAdminUsersShowOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(usersPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

func TestAdminUsersCreateWithoutAnyValueReportsEveryRequiredFieldAndKeepsNoCookie(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(usersPath)
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	// CRUD.create puts messages.get('crud.hasErrors') into renderArgs.error, which layout.html prints
	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudBlankTitle(body, "User")

	h.AssertCrudTextFieldError(body, "email", "", "Required", "Valid email address. Required.")
	h.AssertCrudTextFieldError(body, "passwordHash", "", "Required", "Required.")
	h.AssertCrudTextFieldError(body, "name", "", "Required", "Required.")
	h.AssertCrudRelationFieldError(body, "group", "(Please select a value)", "Required.", "Required", "",
		"1", "Admin", "2", "Moderators", "3", "General", "4", "Anonymous")

	// uuid, confirmed and active are not @Required, so they stay clean
	h.AssertNotContains(`object_uuid" class="hasError"`, body)
	h.AssertNotContains(`object_confirmed" class="hasError"`, body)
	h.AssertNotContains(`object_active" class="hasError"`, body)

	// CRUD.create never calls validation.keep(), so the errors are not carried in PLAY_ERRORS
	h.AssertEmptyErrors(response)
	h.AssertCrudRowCount(h.Markup(h.Get(usersPath)), 4, "AdminUsers")
}

func TestAdminUsersCreateWithABadEmailKeepsTheSubmittedValuesOfTheOtherFields(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(usersPath, "object.email", "nope", "object.passwordHash", "hash",
		"object.name", "Fresh", "object.group.id", "2", "object.confirmed", "true", "object.active", "true")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudTextFieldError(body, "email", "nope", "Invalid email address", "Valid email address. Required.")

	// params[field.name] wins over the object value, so the other fields show what was posted
	h.AssertCrudTextField(body, "passwordHash", "hash", "Required.")
	h.AssertCrudTextField(body, "name", "Fresh", "Required.")
	h.AssertCrudRelationField(body, "group", "(Please select a value)", "Required.", "2",
		"1", "Admin", "2", "Moderators", "3", "General", "4", "Anonymous")
	h.AssertCrudCheckbox(body, "confirmed", true)
	h.AssertCrudCheckbox(body, "active", true)
}

func TestAdminUsersCreateWithSaveRedirectsToTheListAndWritesTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(usersPath, "object.email", "fresh@domain.com", "object.passwordHash",
		"freshhash", "object.name", "Fresh", "object.group.id", "2", "object.confirmed", "true",
		"object.active", "true", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, usersPath)
	h.AssertFlashValue(response, "success", "The User has been created")

	body := h.Markup(h.Get(usersPath))
	h.AssertCrudFlash(body, "flashSuccess", "The User has been created")
	h.AssertCrudRowCount(body, 5, "AdminUsers")
	h.AssertCrudListRow(body, "odd", usersPath+"/5", "Fresh")
	assertCount(t, tableCount(t, h.DB, "User"), int64(5))

	fresh := mustRow[models.User](t, h.DB, "User", 5)
	assertText(t, fresh.Email, "fresh@domain.com")
	assertBool(t, bool(fresh.Active), true)
}

func TestAdminUsersCreateWithoutSaveRedirectsToTheNewRowAndKeepsTheDefaultsOfTheFieldsItWasNotGiven(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(usersPath, "object.email", "fresh@domain.com", "object.passwordHash",
		"freshhash", "object.name", "Fresh", "object.group.id", "2")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, usersPath+"/5")
	h.AssertFlashValue(response, "success", "The User has been created")

	// The create POST consumed the login flash, so the target page prints the create flash
	body := h.Markup(h.Get(usersPath + "/5"))
	h.AssertCrudFlash(body, "flashSuccess", "The User has been created")
	h.AssertCrudSaveForm(body, usersPath+"/5")
	h.AssertCrudTextField(body, "name", "Fresh", "Required.")
	// Neither checkbox was posted, so CRUD.create keeps the field initializers of models.User:
	// confirmed = Boolean.FALSE (unchecked) and active = Boolean.TRUE (checked)
	h.AssertCrudCheckbox(body, "confirmed", false)
	h.AssertCrudCheckbox(body, "active", true)
	// CRUD.create constructs the object itself, which never sets uuid
	h.AssertCrudTextField(body, "uuid", "", "")

	fresh := mustRow[models.User](t, h.DB, "User", 5)
	assertBool(t, bool(fresh.Confirmed), false)
	assertBool(t, bool(fresh.Active), true)
	if fresh.UUID != "" {
		t.Errorf("uuid must stay unset, got %q", fresh.UUID)
	}
}

func TestAdminUsersCreateWithSaveAndAddAnotherRedirectsToBlankAgain(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(usersPath, "object.email", "fresh@domain.com", "object.passwordHash",
		"freshhash", "object.name", "Fresh", "object.group.id", "2", "_saveAndAddAnother",
		"Save and create another")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, usersPath+"/new")
	h.AssertFlashValue(response, "success", "The User has been created")

	body := h.Markup(h.Get(usersPath + "/new"))
	h.AssertCrudFlash(body, "flashSuccess", "The User has been created")
	h.AssertCrudBlankTitle(body, "User")
	h.AssertCrudRowCount(h.Markup(h.Get(usersPath)), 5, "AdminUsers")
}

func TestAdminUsersCreateWithSaveAndContinueRedirectsToTheNewRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(usersPath, "object.email", "fresh@domain.com", "object.passwordHash",
		"freshhash", "object.name", "Fresh", "object.group.id", "2", "_saveAndContinue",
		"Save and continue editing")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, usersPath+"/5")
	h.AssertFlashValue(response, "success", "The User has been created")
}

func TestAdminUsersSaveOfAnInvalidEmailRendersTheShowPageAgainWithoutWriting(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(usersPath+"/1", "object.email", "nope", "object.passwordHash", "hash",
		"object.name", "Renamed", "object.group.id", "1")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudShowTitle(body, "User")
	h.AssertCrudTextFieldError(body, "email", "nope", "Invalid email address", "Valid email address. Required.")
	h.AssertCrudDeleteForm(body, usersPath+"/1")

	// The breadcrumb prints object.toString(), and the object Binder mutated is the one Hibernate
	// still holds, so the rejected name appears even though the row was never written
	h.AssertCrudBreadcrumbOf(body, "adminusers", "AdminUsers", usersPath+"/1", "Renamed")

	unchanged := mustRow[models.User](t, h.DB, "User", 1)
	assertText(t, unchanged.Name, "Admin")
	assertText(t, unchanged.Email, "admin@domain.com")
}

func TestAdminUsersSaveWithoutSaveRedirectsBackToTheShowPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(usersPath+"/2", "object.email", "modo@domain.com", "object.passwordHash",
		"hash2", "object.name", "Renamed modo", "object.group.id", "2", "object.confirmed", "true",
		"object.active", "false")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, usersPath+"/2")
	h.AssertFlashValue(response, "success", "The User has been saved")

	body := h.Markup(h.Get(usersPath + "/2"))
	h.AssertCrudFlash(body, "flashSuccess", "The User has been saved")
	h.AssertCrudTextField(body, "name", "Renamed modo", "Required.")
	h.AssertCrudTextField(body, "passwordHash", "hash2", "Required.")
	h.AssertCrudCheckbox(body, "active", false)
}

func TestAdminUsersSaveWithSaveRedirectsToTheList(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(usersPath+"/3", "object.email", "bob@domain.com", "object.passwordHash",
		"hash3", "object.name", "Renamed bob", "object.group.id", "3", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, usersPath)
	h.AssertFlashValue(response, "success", "The User has been saved")

	body := h.Markup(h.Get(usersPath))
	h.AssertCrudFlash(body, "flashSuccess", "The User has been saved")
	h.AssertCrudListRow(body, "odd", usersPath+"/3", "Renamed bob")
}

func TestAdminUsersSaveLeavesTheFieldsTheFormDidNotPostAlone(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	admin := mustRow[models.User](t, h.DB, "User", 1)
	// The login wrote admin's uuid; object.uuid is absent from the body, so Binder.bindBean does not
	// touch it and CRUD.save cannot erase it
	uuid := admin.UUID
	h.AssertMatchesRaw(`[A-Za-z0-9]{4}`, uuid)

	h.Post(usersPath+"/1", "object.email", "admin@domain.com", "object.passwordHash", "hash",
		"object.name", "Renamed", "object.group.id", "1")
	afterSave := mustRow[models.User](t, h.DB, "User", 1)
	assertText(t, afterSave.UUID, uuid)
	assertText(t, afterSave.Name, "Renamed")
}

func TestAdminUsersSaveOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	h.AssertStatus(h.Post(usersPath+"/999", "object.email", "x@domain.com", "object.passwordHash",
		"hash", "object.name", "X", "object.group.id", "1"), http.StatusNotFound)
}

func TestAdminUsersDeleteOfAUserThatHasPostsIsRefusedAndRedirectsToTheShowPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// Bob owns a post, so the foreign key Post.postedBy blocks the delete. The forum tables are unmapped,
	// so the row that blocks it is written with raw SQL: production still holds 711 posts.
	legacyPostBy(t, h.DB, 3)
	response := h.Delete(usersPath + "/3")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, usersPath+"/3")
	h.AssertFlashValue(response, "error", "Cannot delete this object")

	body := h.Markup(h.Get(usersPath + "/3"))
	h.AssertCrudFlash(body, "flashError", "Cannot delete this object")
	h.AssertCrudShowTitle(body, "User")
	assertCount(t, tableCount(t, h.DB, "User"), int64(4))

	// CRUD.delete redirects from inside its catch, so the success flash below it is never written
	h.AssertNotContains("The User has been deleted", body)
}

func TestAdminUsersDeleteOfAnUnreferencedUserRemovesTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	h.Post(usersPath, "object.email", "fresh@domain.com", "object.passwordHash", "freshhash",
		"object.name", "Fresh", "object.group.id", "2")
	assertCount(t, tableCount(t, h.DB, "User"), int64(5))

	response := h.Delete(usersPath + "/5")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, usersPath)
	h.AssertFlashValue(response, "success", "The User has been deleted")

	body := h.Markup(h.Get(usersPath))
	h.AssertCrudFlash(body, "flashSuccess", "The User has been deleted")
	h.AssertCrudRowCount(body, 4, "AdminUsers")
	h.AssertNotContains(usersPath+"/5", body)
	assertCount(t, tableCount(t, h.DB, "User"), int64(4))
}

func TestAdminUsersDeleteOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	h.AssertStatus(h.Delete(usersPath+"/999"), http.StatusNotFound)
}

func TestAdminUsersAttachmentIsNotFoundForAFieldThatIsNotABinaryAttachment(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(usersPath + "/1/email")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

func TestAdminUsersAttachmentFailsForAFieldNameTheEntityDoesNotHave(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// Play asked object.getClass().getField(field), which raised NoSuchFieldException and answered 500
	// with "zzz" in the message and in the cause. No entity of this application has a binary field, so Go
	// answers the 404 page instead: recorded as a deviation in MIGRATION_PLAN.md (the same shape as the
	// golden admin-users-edit, 500 -> 404).
	response := h.Get(usersPath + "/1/zzz")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

func TestAdminUsersListPageOrdersByTheGeneratedKeyAndCountsTheRows(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(usersPath))
	h.AssertCrudListTitle(body, "AdminUsers")
	h.AssertCrudSearchForm(body, usersPath)
	h.AssertCrudListBreadcrumb(body, "adminusers", "AdminUsers")
	h.AssertCrudAddLink(body, usersPath, "User")
	h.AssertCrudDefaultTableHead(body, usersPath, "AdminUsers")
	h.AssertCrudRowCount(body, 4, "AdminUsers")
	h.AssertNoCrudPagination(body)
	h.AssertCrudListRow(body, "odd", usersPath+"/1", "Admin")
	h.AssertCrudListRow(body, "even", usersPath+"/2", "Moderator")
	h.AssertCrudListRow(body, "odd", usersPath+"/3", "Bob")
	h.AssertCrudListRow(body, "even", usersPath+"/4", "Anonymous")
	h.AssertCrudFooter(body)
}

func TestAdminUsersListPageTurnsPageZeroIntoTheFirstPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// CRUD.list clamps page to 1, so ?page=0 renders the first page
	body := h.Markup(h.Get(usersPath + "?page=0"))
	h.AssertCrudRowCount(body, 4, "AdminUsers")
	h.AssertCrudDefaultTableHead(body, usersPath, "AdminUsers")
	h.AssertCrudListRow(body, "odd", usersPath+"/1", "Admin")
}

func TestAdminUsersListPageSortsTheGeneratedKeyDescendingWhenAsked(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// ?order=DESC on the generated key: tags/crud/table.html marks the column as sorted descending and its
	// link asks for ASC again, and the fetch reverses the rows. The odd/even classes follow the position in
	// the list, not the id, so the first row of the reversed list is odd.
	body := h.Markup(h.Get(usersPath + "?order=DESC"))
	h.AssertCrudSortedDescColumn(body, usersPath, "AdminUsers")
	h.AssertCrudRowCount(body, 4, "AdminUsers")
	h.AssertCrudListRow(body, "odd", usersPath+"/4", "Anonymous")
	h.AssertCrudListRow(body, "even", usersPath+"/3", "Bob")
	h.AssertCrudListRow(body, "odd", usersPath+"/2", "Moderator")
	h.AssertCrudListRow(body, "even", usersPath+"/1", "Admin")
}

func TestAdminUsersListPageSearchesTheFieldsItKnowsAboutAndLinksTheTotalSize(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(usersPath + "?search=bob&searchFields=name+email")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudSearchFormWithKeywords(body, usersPath, "bob", 4)
	h.AssertCrudDefaultTableHeadWithSearch(body, usersPath, "bob", "AdminUsers")
	h.AssertCrudRowCount(body, 1, "AdminUsers")
	h.AssertCrudListRow(body, "odd", usersPath+"/3", "Bob")
	h.AssertNotContains(usersPath+"/1", body)
}

func TestAdminUsersListPageSearchWithoutAMatchKeepsTheHeadAndTheTotalLink(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// A keyword no String property contains: the count drops to 0 while the head stays.
	body := h.Markup(h.Get(usersPath + "?search=zeta&searchFields=name"))
	h.AssertCrudSearchFormWithKeywords(body, usersPath, "zeta", 4)
	h.AssertCrudDefaultTableHeadWithSearch(body, usersPath, "zeta", "AdminUsers")
	h.AssertCrudRowCount(body, 0, "AdminUsers")
	h.AssertNotContains(`<tr class="odd">`, body)
	h.AssertNotContains(`<tr class="even">`, body)
}

func TestAdminUsersListPagePaginatesOnceTheRowsOverflowThePageSize(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// crud.pageSize is 30 (CRUD.getPageSize() falls back to the default), so 31 rows make two pages
	for i := 0; i < 27; i++ {
		h.Post(usersPath, "object.email", "extra"+strconv.Itoa(i)+"@domain.com", "object.passwordHash",
			"hash"+strconv.Itoa(i), "object.name", "Extra"+strconv.Itoa(i), "object.group.id", "3")
	}
	assertCount(t, tableCount(t, h.DB, "User"), int64(31))

	first := h.Markup(h.Get(usersPath))
	h.AssertCrudRowCount(first, 31, "AdminUsers")
	h.AssertCrudFirstPagePagination(first, usersPath)
	h.AssertCrudListRow(first, "even", usersPath+"/30", "Extra25")
	h.AssertNotContains(usersPath+"/31", first)

	second := h.Markup(h.Get(usersPath + "?page=2"))
	h.AssertCrudRowCount(second, 31, "AdminUsers")
	h.AssertCrudLastPagePagination(second, usersPath)
	h.AssertCrudListRow(second, "odd", usersPath+"/31", "Extra26")
	h.AssertNotContains(usersPath+"/30", second)
}

func TestAdminUsersListPageBeyondTheRowsKeepsTheHeadAndCountsWithoutAnyRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// A page beyond the rows keeps the count, the total link and the table head, and prints no row: the
	// query is offset past the last result, and #{crud.pagination} writes nothing because the table holds
	// fewer rows than crud.pageSize.
	body := h.Markup(h.Get(usersPath + "?page=2"))
	h.AssertCrudDefaultTableHead(body, usersPath, "AdminUsers")
	h.AssertCrudRowCount(body, 4, "AdminUsers")
	h.AssertNotContains(`<tr class="odd">`, body)
	h.AssertNotContains(`<tr class="even">`, body)
	h.AssertNoCrudPagination(body)
}

func TestAdminUsersWhereClauseOfTheQueryStringIsNeverApplied(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// CRUD.list passes (String) request.args.get("where") to findPage and count, but a query string is
	// parsed into request.params, not request.args, so ?where=... is never a condition and the whole table
	// is listed whatever clause is asked for.
	// A clause that would keep every row, and one that would keep none: both list the four users
	all := h.Markup(h.Get(usersPath + "?where=active%3Dtrue"))
	h.AssertCrudRowCount(all, 4, "AdminUsers")
	h.AssertCrudListRow(all, "even", usersPath+"/4", "Anonymous")

	unfiltered := h.Markup(h.Get(usersPath + "?where=active%3Dfalse"))
	h.AssertCrudRowCount(unfiltered, 4, "AdminUsers")
	h.AssertCrudDefaultTableHead(unfiltered, usersPath, "AdminUsers")
	h.AssertCrudListRow(unfiltered, "odd", usersPath+"/1", "Admin")
	h.AssertCrudListRow(unfiltered, "even", usersPath+"/4", "Anonymous")
}
