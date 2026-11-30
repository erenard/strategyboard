// The CRUD admin suite for models.forum.Permission: test/CrudAdminPermissionsTest.java,
// controllers.admin.AdminPermissions.
//
// Permission has three fields, all @Required: category and group (@ManyToOne, so they are posted as
// object.category.id and object.group.id) and accessLevel (Integer, crud_number). Its toString() is
// "<group name> - <accessLevel> - <category name>", which is what the breadcrumb and the list rows print;
// internal/crud/entities.go joins the two names resolved from the foreign keys.
//
// test/data.yml provides permissions 1..5: postMain (General 3 Main Category), moderateMain (Moderators 4
// Main Category), postModerators (Moderators 3 Moderators Category), viewModerators (General 1 Moderators
// Category) and viewAnonymous (Anonymous 1 Main Category). A permission created through the form takes id 6.
//
// Only String properties are searchable, so a search of this entity filters nothing: relations are not
// String and accessLevel is an Integer. Both cases are pinned at the end of the suite.
//
// Every case fetches a page after LoginAdmin, because Secure.authenticate() leaves a "Welcome back Admin !"
// flash that the first rendered page prints.
package suites_test

import (
	"net/http"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// permissionsPath is the module's route set for controllers.admin.AdminPermissions.
const permissionsPath = "/admin/adminpermissions"

const permissionAccessLevelHelp = "Numeric. Required."

// categoryOptions and groupOptions are the id, label pairs crud.relationField lists, ordered by id.
var permissionCategoryOptions = []string{"1", "Moderators Category", "2", "Main Category"}
var permissionGroupOptions = []string{"1", "Admin", "2", "Moderators", "3", "General", "4", "Anonymous"}

// ~~~~~~~~~~~~ blank (GET /admin/adminpermissions/new)

func TestAdminPermissionsBlankFormAsksForBothRelationsAndTheNumericAccessLevel(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(permissionsPath + "/new")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudHeader(body)
	h.AssertCrudBlankTitle(body, "Permission")
	h.AssertCrudBreadcrumb(body, "adminpermissions", "AdminPermissions", permissionsPath+"/new")
	h.AssertCrudCreateForm(body, permissionsPath)
	h.AssertCrudBlankButtons(body)
	h.AssertCrudFooter(body)

	// Both relations are @Required, so crud.selectValue prints the placeholder that has no id
	h.AssertCrudRelationField(body, "category", "(Please select a value)", "Required.", "", permissionCategoryOptions...)
	h.AssertCrudRelationField(body, "group", "(Please select a value)", "Required.", "", permissionGroupOptions...)
	h.AssertCrudNumberField(body, "accessLevel", "", permissionAccessLevelHelp)
	h.AssertNotContains(`selected="true"`, body)
}

// ~~~~~~~~~~~~ show (GET /admin/adminpermissions/{id})

func TestAdminPermissionsShowFormSelectsTheStoredCategoryAndGroup(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(permissionsPath + "/1")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudShowTitle(body, "Permission")
	h.AssertCrudBreadcrumbOf(body, "adminpermissions", "AdminPermissions", permissionsPath+"/1",
		"General - 3 - Main Category")
	h.AssertCrudSaveForm(body, permissionsPath+"/1")
	h.AssertCrudDeleteForm(body, permissionsPath+"/1")
	h.AssertCrudShowButtons(body)
	h.AssertCrudDeleteButton(body, "Permission")
	h.AssertCrudFooter(body)
	// The login POST is the flash this page prints: it is the first request after login()
	h.AssertCrudLoginFlash(body)

	h.AssertCrudRelationField(body, "category", "(Please select a value)", "Required.", "2", permissionCategoryOptions...)
	h.AssertCrudRelationField(body, "group", "(Please select a value)", "Required.", "3", permissionGroupOptions...)
	h.AssertCrudNumberField(body, "accessLevel", "3", permissionAccessLevelHelp)
}

func TestAdminPermissionsShowOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(permissionsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ create (POST /admin/adminpermissions)

func TestAdminPermissionsCreateWithoutAnyValueReportsEveryFieldAsRequired(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(permissionsPath)
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudBlankTitle(body, "Permission")
	h.AssertCrudRelationFieldError(body, "category", "(Please select a value)", "Required.", "Required", "",
		permissionCategoryOptions...)
	h.AssertCrudRelationFieldError(body, "group", "(Please select a value)", "Required.", "Required", "",
		permissionGroupOptions...)
	h.AssertCrudNumberFieldError(body, "accessLevel", "", "Required", permissionAccessLevelHelp)
	h.AssertEmptyErrors(response)

	assertCount(t, tableCount(t, h.DB, "Permission"), int64(5))
}

func TestAdminPermissionsCreateWithANonNumericAccessLevelReportsIncorrectValueAndKeepsThePostedSelections(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(permissionsPath, "object.category.id", "2", "object.group.id", "3",
		"object.accessLevel", "abc")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	// the relation ids are bound before validation fails, so the selects show the posted choice
	h.AssertCrudRelationField(body, "category", "(Please select a value)", "Required.", "2", permissionCategoryOptions...)
	h.AssertCrudRelationField(body, "group", "(Please select a value)", "Required.", "3", permissionGroupOptions...)
	h.AssertCrudNumberFieldError(body, "accessLevel", "abc", "Incorrect value", permissionAccessLevelHelp)

	assertCount(t, tableCount(t, h.DB, "Permission"), int64(5))
}

func TestAdminPermissionsCreateWithSaveRedirectsToTheListAndWritesTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(permissionsPath, "object.category.id", "2", "object.group.id", "3",
		"object.accessLevel", "2", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, permissionsPath)
	h.AssertFlashValue(response, "success", "The Permission has been created")

	body := h.Markup(h.Get(permissionsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Permission has been created")
	h.AssertCrudRowCount(body, 6, "AdminPermissions")
	h.AssertCrudListRow(body, "even", permissionsPath+"/6", "General - 2 - Main Category")

	assertCount(t, mustRow[models.Permission](t, h.DB, "Permission", 6).AccessLevel, int(2))
}

func TestAdminPermissionsCreateWithoutSaveRedirectsToTheNewRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(permissionsPath, "object.category.id", "1", "object.group.id", "4",
		"object.accessLevel", "1")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, permissionsPath+"/6")
	h.AssertFlashValue(response, "success", "The Permission has been created")

	body := h.Markup(h.Get(permissionsPath + "/6"))
	h.AssertCrudFlash(body, "flashSuccess", "The Permission has been created")
	h.AssertCrudBreadcrumbOf(body, "adminpermissions", "AdminPermissions", permissionsPath+"/6",
		"Anonymous - 1 - Moderators Category")
	h.AssertCrudRelationField(body, "category", "(Please select a value)", "Required.", "1", permissionCategoryOptions...)
	h.AssertCrudRelationField(body, "group", "(Please select a value)", "Required.", "4", permissionGroupOptions...)
	h.AssertCrudNumberField(body, "accessLevel", "1", permissionAccessLevelHelp)
}

func TestAdminPermissionsCreateWithSaveAndAddAnotherRedirectsToBlankAgain(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(permissionsPath, "object.category.id", "2", "object.group.id", "3",
		"object.accessLevel", "2", "_saveAndAddAnother", "Save and create another")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, permissionsPath+"/new")
	h.AssertFlashValue(response, "success", "The Permission has been created")

	h.AssertCrudBlankTitle(h.Markup(h.Get(permissionsPath+"/new")), "Permission")
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(6))
}

// ~~~~~~~~~~~~ save (POST /admin/adminpermissions/{id})

func TestAdminPermissionsSaveWithSaveRedirectsToTheListAndWritesTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(permissionsPath+"/2", "object.category.id", "2", "object.group.id", "3",
		"object.accessLevel", "5", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, permissionsPath)
	h.AssertFlashValue(response, "success", "The Permission has been saved")

	body := h.Markup(h.Get(permissionsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Permission has been saved")
	// The row label is Permission.toString(), so the new accessLevel is visible in the list
	h.AssertCrudListRow(body, "even", permissionsPath+"/2", "General - 5 - Main Category")

	saved := mustRow[models.Permission](t, h.DB, "Permission", 2)
	assertCount(t, saved.AccessLevel, int(5))
	assertCount(t, saved.GroupID, int64(3))
}

func TestAdminPermissionsSaveWithoutSaveRedirectsBackToTheShowPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(permissionsPath+"/3", "object.category.id", "2", "object.group.id", "1",
		"object.accessLevel", "5")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, permissionsPath+"/3")
	h.AssertFlashValue(response, "success", "The Permission has been saved")

	body := h.Markup(h.Get(permissionsPath + "/3"))
	h.AssertCrudFlash(body, "flashSuccess", "The Permission has been saved")
	h.AssertCrudBreadcrumbOf(body, "adminpermissions", "AdminPermissions", permissionsPath+"/3",
		"Admin - 5 - Main Category")
}

// An omitted @Required relation is not reported as an error: CRUD.save binds the posted values onto the row
// it loaded, and validation runs on that object, whose group is still the one read from the database, so
// validation passes and only the posted columns are written.
func TestAdminPermissionsSaveWithoutTheRelationStillWritesBecauseTheLoadedRowIsValid(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(permissionsPath+"/1", "object.category.id", "2", "object.accessLevel", "4")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, permissionsPath+"/1")
	h.AssertFlashValue(response, "success", "The Permission has been saved")
	h.AssertEmptyErrors(response)

	body := h.Markup(h.Get(permissionsPath + "/1"))
	h.AssertCrudFlash(body, "flashSuccess", "The Permission has been saved")
	h.AssertCrudRelationField(body, "group", "(Please select a value)", "Required.", "3", permissionGroupOptions...)
	h.AssertCrudRelationField(body, "category", "(Please select a value)", "Required.", "2", permissionCategoryOptions...)
	h.AssertCrudNumberField(body, "accessLevel", "4", permissionAccessLevelHelp)

	saved := mustRow[models.Permission](t, h.DB, "Permission", 1)
	assertCount(t, saved.AccessLevel, int(4))
	assertCount(t, saved.GroupID, int64(3))
	assertCount(t, saved.CategoryID, int64(2))
}

func TestAdminPermissionsSaveOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(permissionsPath+"/999", "object.category.id", "2", "object.group.id", "3",
		"object.accessLevel", "1")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ delete (DELETE /admin/adminpermissions/{id})

func TestAdminPermissionsDeleteOfAPermissionRemovesTheRowBecauseNothingReferencesIt(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Delete(permissionsPath + "/5")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, permissionsPath)
	h.AssertFlashValue(response, "success", "The Permission has been deleted")

	body := h.Markup(h.Get(permissionsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Permission has been deleted")
	h.AssertCrudRowCount(body, 4, "AdminPermissions")
	h.AssertNotContains(permissionsPath+"/5", body)

	assertCount(t, tableCount(t, h.DB, "Permission"), int64(4))
	assertDeleted(t, h.DB, "Permission", 5)
}

func TestAdminPermissionsDeleteOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Delete(permissionsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ attachment (GET /admin/adminpermissions/{id}/{field})

func TestAdminPermissionsAttachmentIsNotFoundForAFieldThatIsNotABinaryAttachment(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(permissionsPath + "/1/accessLevel")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

func TestAdminPermissionsAttachmentFailsForAFieldNameTheEntityDoesNotHave(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// Play asked object.getClass().getField(field) and reported a message carrying "zzz". No entity of
	// this application has a binary field, so Go answers the 404 page instead: recorded as a deviation in
	// MIGRATION_PLAN.md.
	response := h.Get(permissionsPath + "/1/zzz")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ list (GET /admin/adminpermissions)

func TestAdminPermissionsListPagePrintsTheToStringOfEveryPermission(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(permissionsPath))
	h.AssertCrudListBreadcrumb(body, "adminpermissions", "AdminPermissions")
	h.AssertCrudAddLink(body, permissionsPath, "Permission")
	h.AssertCrudListTitle(body, "AdminPermissions")
	h.AssertCrudSearchForm(body, permissionsPath)
	h.AssertCrudDefaultTableHead(body, permissionsPath, "AdminPermissions")
	h.AssertCrudRowCount(body, 5, "AdminPermissions")
	h.AssertNoCrudPagination(body)
	h.AssertCrudListRow(body, "odd", permissionsPath+"/1", "General - 3 - Main Category")
	h.AssertCrudListRow(body, "even", permissionsPath+"/2", "Moderators - 4 - Main Category")
	h.AssertCrudListRow(body, "odd", permissionsPath+"/3", "Moderators - 3 - Moderators Category")
	h.AssertCrudListRow(body, "even", permissionsPath+"/4", "General - 1 - Moderators Category")
	h.AssertCrudListRow(body, "odd", permissionsPath+"/5", "Anonymous - 1 - Main Category")
	h.AssertCrudFooter(body)
}

// searchFields=group+category names two relation properties, which JPAModelLoader.buildProperty marks
// searchable only for String types, so the search adds no condition: the keyword filters nothing, count
// equals totalCount and every row is listed.
func TestAdminPermissionsListPageSearchOnRelationFieldsFiltersNothingAndListsEveryRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(permissionsPath + "?search=moderators&searchFields=group+category"))
	h.AssertCrudSearchFormWithKeywords(body, permissionsPath, "moderators", 5)
	h.AssertCrudDefaultTableHeadWithSearch(body, permissionsPath, "moderators", "AdminPermissions")
	h.AssertCrudRowCount(body, 5, "AdminPermissions")
	h.AssertCrudListRow(body, "odd", permissionsPath+"/1", "General - 3 - Main Category")
	h.AssertCrudListRow(body, "even", permissionsPath+"/2", "Moderators - 4 - Main Category")
	h.AssertCrudListRow(body, "odd", permissionsPath+"/3", "Moderators - 3 - Moderators Category")
	h.AssertCrudListRow(body, "even", permissionsPath+"/4", "General - 1 - Moderators Category")
	h.AssertCrudListRow(body, "odd", permissionsPath+"/5", "Anonymous - 1 - Main Category")
}

// A keyword searched against a String property does filter, but accessLevel is an Integer and Permission has
// no String field at all, so nothing matches and all five rows stay.
func TestAdminPermissionsListPageSearchOfANonStringFieldFiltersNothing(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(permissionsPath + "?search=3&searchFields=accessLevel"))
	h.AssertCrudSearchFormWithKeywords(body, permissionsPath, "3", 5)
	h.AssertCrudRowCount(body, 5, "AdminPermissions")
}
