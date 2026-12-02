// The CRUD admin suite for models.UserGroup: test/CrudAdminUserGroupsTest.java,
// controllers.admin.AdminUserGroups.
//
// UserGroup exposes name (@Required @MaxSize(50)), description (@MaxSize(1000)) and admin (Boolean, no
// annotation). Its toString() is the name, which is what the breadcrumb and the list rows print, and the
// generated key is id. The permissions collection the entity also declared belonged to the forum feature
// and is not a field of this application, so no form field stands for it.
//
// test/data.yml provides groups 1..4: Admin (admin=true), Moderators, General and Anonymous (admin=false),
// so a group created through the form takes id 5.
//
// Deleting a group the fixture users belong to is refused by User.group_id. src/crud/store.go issues
// the DELETE on Permission first inside the same transaction, and the refusal rolls it back: Play's
// transaction was rollback-only after the failed flush, so the permissions of group 1 survive here too.
// Permission is a table of the retired feature that production still holds, so the row the cascade needs
// is written with raw SQL (legacyPermissionFor of the user-group model suite).
//
// test/data.yml provides groups 1..4: Admin (admin=true), Moderators, General and Anonymous (admin=false),
// so a group created through the form takes id 5.
//
// Deleting a group the fixture users belong to is refused by User.group_id. src/crud/store.go issues
// the DELETE on Permission first inside the same transaction, and the refusal rolls it back: Play's
// transaction was rollback-only after the failed flush, so the permissions of group 1 survive here too.
//
// Every case fetches a page after LoginAdmin, because Secure.authenticate() leaves a "Welcome back Admin !"
// flash that the first rendered page prints.
package suites_test

import (
	"net/http"
	"testing"

	"strategyboard/src/models"
	"strategyboard/test/go/apptest"
)

// userGroupsPath is the module's route set for controllers.admin.AdminUserGroups.
const userGroupsPath = "/admin/adminusergroups"

const groupNameHelp = "Required. Max length is 50."
const groupDescriptionHelp = "Max length is 1000."

// longGroupName is the @MaxSize(50) violation of the Java suite's LONG_NAME.
const longGroupName = "this name is definitely longer than fifty characters and must fail"

// ~~~~~~~~~~~~ blank (GET /admin/adminusergroups/new)

func TestAdminUserGroupsBlankFormShowsTheTextFieldTheLongTextAndTheUnknownCollection(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(userGroupsPath + "/new")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudHeader(body)
	h.AssertCrudBlankTitle(body, "UserGroup")
	h.AssertCrudBreadcrumb(body, "adminusergroups", "AdminUserGroups", userGroupsPath+"/new")
	h.AssertCrudCreateForm(body, userGroupsPath)
	h.AssertCrudBlankButtons(body)
	h.AssertCrudFooter(body)
	h.AssertCrudFlash(body, "flashSuccess", "Welcome back Admin !")

	h.AssertCrudTextField(body, "name", "", groupNameHelp)
	h.AssertCrudLongTextField(body, "description", "", groupDescriptionHelp)

	// UserGroup.permissions was a one-to-many collection, so ObjectField.type was "unknown" and
	// tags/crud/form.html wrote a bare div for it. The forum feature owned that collection, and the
	// descriptor no longer lists it, so the form renders no crud_unknown field at all.
	h.AssertNotContains(`class="crudField crud_unknown"`, body)

	// admin has no declared default, so the object field is null and the box stays unticked
	h.AssertCrudCheckbox(body, "admin", false)
	h.AssertNotContains(`selected="true"`, body)
}

// ~~~~~~~~~~~~ show (GET /admin/adminusergroups/{id})

func TestAdminUserGroupsShowFormCarriesTheValuesOfTheAdministratorGroup(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(userGroupsPath + "/1")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudShowTitle(body, "UserGroup")
	h.AssertCrudBreadcrumbOf(body, "adminusergroups", "AdminUserGroups", userGroupsPath+"/1", "Admin")
	h.AssertCrudSaveForm(body, userGroupsPath+"/1")
	h.AssertCrudDeleteForm(body, userGroupsPath+"/1")
	h.AssertCrudShowButtons(body)
	h.AssertCrudDeleteButton(body, "UserGroup")
	h.AssertCrudFooter(body)
	// The login POST is the flash this page prints: it is the first request after login()
	h.AssertCrudLoginFlash(body)

	h.AssertCrudTextField(body, "name", "Admin", groupNameHelp)
	h.AssertCrudLongTextField(body, "description", "Admin", groupDescriptionHelp)
	h.AssertNotContains(`class="crudField crud_unknown"`, body)
	h.AssertCrudCheckbox(body, "admin", true)
}

func TestAdminUserGroupsShowFormOfAGroupWithoutAdministratorRightsLeavesTheCheckboxUnticked(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(userGroupsPath + "/4"))
	h.AssertCrudBreadcrumbOf(body, "adminusergroups", "AdminUserGroups", userGroupsPath+"/4", "Anonymous")
	h.AssertCrudTextField(body, "name", "Anonymous", groupNameHelp)
	h.AssertCrudLongTextField(body, "description", "Anonymous", groupDescriptionHelp)
	h.AssertCrudCheckbox(body, "admin", false)
}

func TestAdminUserGroupsShowOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(userGroupsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ create (POST /admin/adminusergroups)

func TestAdminUserGroupsCreateWithoutAnyValueReportsOnlyTheRequiredField(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(userGroupsPath)
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudBlankTitle(body, "UserGroup")
	h.AssertCrudTextFieldError(body, "name", "", "Required", groupNameHelp)

	// description is only @MaxSize and admin has no annotation, so neither is reported
	h.AssertNotContains(`object_description" class="hasError"`, body)
	h.AssertNotContains(`object_admin" class="hasError"`, body)
	h.AssertEmptyErrors(response)

	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
}

func TestAdminUserGroupsCreateWithANameOverTheMaxSizeReportsTheSizeAndKeepsTheValue(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(userGroupsPath, "object.name", longGroupName, "object.description", "x")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudTextFieldError(body, "name", longGroupName, "Maximum size is 50", groupNameHelp)
	h.AssertCrudLongTextField(body, "description", "x", groupDescriptionHelp)

	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
}

func TestAdminUserGroupsCreateWithSaveRedirectsToTheListAndWritesTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(userGroupsPath, "object.name", "Extra", "object.description", "Extra group",
		"object.admin", "true", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, userGroupsPath)
	h.AssertFlashValue(response, "success", "The UserGroup has been created")

	body := h.Markup(h.Get(userGroupsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The UserGroup has been created")
	h.AssertCrudRowCount(body, 5, "AdminUserGroups")
	h.AssertCrudListRow(body, "odd", userGroupsPath+"/5", "Extra")

	assertBool(t, bool(mustRow[models.UserGroup](t, h.DB, "UserGroup", 5).Admin), true)
}

func TestAdminUserGroupsCreateWithoutSaveRedirectsToTheNewRowAndTheHiddenInputDecidesTheCheckbox(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(userGroupsPath, "object.name", "Extra", "object.description", "Extra group")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, userGroupsPath+"/5")
	h.AssertFlashValue(response, "success", "The UserGroup has been created")

	body := h.Markup(h.Get(userGroupsPath + "/5"))
	h.AssertCrudFlash(body, "flashSuccess", "The UserGroup has been created")
	h.AssertCrudBreadcrumbOf(body, "adminusergroups", "AdminUserGroups", userGroupsPath+"/5", "Extra")
	h.AssertCrudTextField(body, "name", "Extra", groupNameHelp)
	// object.admin was not posted, so only crud.checkField's hidden false input reached the binder
	h.AssertCrudCheckbox(body, "admin", false)
}

func TestAdminUserGroupsCreateWithSaveAndAddAnotherRedirectsToBlankAgain(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(userGroupsPath, "object.name", "Extra", "_saveAndAddAnother", "Save and create another")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, userGroupsPath+"/new")
	h.AssertFlashValue(response, "success", "The UserGroup has been created")

	h.AssertCrudBlankTitle(h.Markup(h.Get(userGroupsPath+"/new")), "UserGroup")
	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(5))
}

func TestAdminUserGroupsCreateIgnoresAParameterTheEntityHasNoFieldFor(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// permissions is not a field of the descriptor, so object.permissions.id is nothing the binder
	// writes: the row is created with its own columns alone, and the legacy table stays empty for it.
	h.Post(userGroupsPath, "object.name", "Extra", "object.permissions.id", "1")

	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(5))
	assertCount(t, countRowsWhere(t, h.DB, "Permission", "group_id", 5), int64(0))
}

// ~~~~~~~~~~~~ save (POST /admin/adminusergroups/{id})

func TestAdminUserGroupsSaveWithSaveRedirectsToTheListAndWritesTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(userGroupsPath+"/3", "object.name", "Renamed general", "object.description",
		"Renamed general group", "object.admin", "true", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, userGroupsPath)
	h.AssertFlashValue(response, "success", "The UserGroup has been saved")

	body := h.Markup(h.Get(userGroupsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The UserGroup has been saved")
	h.AssertCrudListRow(body, "odd", userGroupsPath+"/3", "Renamed general")

	assertBool(t, bool(mustRow[models.UserGroup](t, h.DB, "UserGroup", 3).Admin), true)
}

func TestAdminUserGroupsSaveWithoutSaveRedirectsBackToTheShowPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(userGroupsPath+"/2", "object.name", "Renamed moderators", "object.description",
		"Renamed moderators group")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, userGroupsPath+"/2")
	h.AssertFlashValue(response, "success", "The UserGroup has been saved")

	body := h.Markup(h.Get(userGroupsPath + "/2"))
	h.AssertCrudFlash(body, "flashSuccess", "The UserGroup has been saved")
	h.AssertCrudLongTextField(body, "description", "Renamed moderators group", groupDescriptionHelp)
	h.AssertCrudCheckbox(body, "admin", false)
}

func TestAdminUserGroupsSaveWithANameOverTheMaxSizeRendersTheShowPageWithoutWriting(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(userGroupsPath+"/1", "object.name", longGroupName, "object.description", "Admin")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudShowTitle(body, "UserGroup")
	h.AssertCrudTextFieldError(body, "name", longGroupName, "Maximum size is 50", groupNameHelp)
	h.AssertCrudDeleteForm(body, userGroupsPath+"/1")

	// The breadcrumb prints the mutated object, exactly as the rejected name is in the input
	h.AssertCrudBreadcrumbOf(body, "adminusergroups", "AdminUserGroups", userGroupsPath+"/1", longGroupName)

	assertText(t, mustRow[models.UserGroup](t, h.DB, "UserGroup", 1).Name, "Admin")
}

func TestAdminUserGroupsSaveOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(userGroupsPath+"/999", "object.name", "X")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ delete (DELETE /admin/adminusergroups/{id})

// User.group is a @ManyToOne to this row, so the foreign key blocks the delete. The cascade in
// src/crud/store.go removes the legacy Permission rows of the group first, and the refusal rolls them
// back. Nothing maps that table any more, so the row the cascade needs is written with raw SQL.
func TestAdminUserGroupsDeleteOfAGroupThatUsersBelongToIsRefusedAndRedirectsToTheShowPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()
	legacyPermissionFor(t, h.DB, 1)

	response := h.Delete(userGroupsPath + "/1")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, userGroupsPath+"/1")
	h.AssertFlashValue(response, "error", "Cannot delete this object")

	body := h.Markup(h.Get(userGroupsPath + "/1"))
	h.AssertCrudFlash(body, "flashError", "Cannot delete this object")
	h.AssertCrudShowTitle(body, "UserGroup")
	// CRUD.delete redirects from inside its catch, so the success flash under it is never written
	h.AssertNotContains("The UserGroup has been deleted", body)

	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(1))
}

func TestAdminUserGroupsDeleteOfAGroupNobodyBelongsToRemovesTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	h.Post(userGroupsPath, "object.name", "Extra")
	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(5))
	// The cascade of store.go clears the legacy permissions of the group before the DELETE of the row.
	legacyPermissionFor(t, h.DB, 5)
	assertCount(t, permissionCount(t, h.DB, 5), int64(1))

	response := h.Delete(userGroupsPath + "/5")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, userGroupsPath)
	h.AssertFlashValue(response, "success", "The UserGroup has been deleted")

	body := h.Markup(h.Get(userGroupsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The UserGroup has been deleted")
	h.AssertCrudRowCount(body, 4, "AdminUserGroups")
	h.AssertNotContains(userGroupsPath+"/5", body)

	assertDeleted(t, h.DB, "UserGroup", 5)
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(0))
}

func TestAdminUserGroupsDeleteOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Delete(userGroupsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ attachment (GET /admin/adminusergroups/{id}/{field})

func TestAdminUserGroupsAttachmentIsNotFoundForAFieldThatIsNotABinaryAttachment(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(userGroupsPath + "/1/name")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

func TestAdminUserGroupsAttachmentFailsForAFieldNameTheEntityDoesNotHave(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// Play asked object.getClass().getField(field) and reported a message carrying "zzz". No entity of
	// this application has a binary field, so Go answers the 404 page instead: recorded as a deviation in
	// MIGRATION_PLAN.md.
	response := h.Get(userGroupsPath + "/1/zzz")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ list (GET /admin/adminusergroups)

func TestAdminUserGroupsListPageCountsTheGroupsAndLinksEveryRowToItsShowPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(userGroupsPath))
	h.AssertCrudListTitle(body, "AdminUserGroups")
	h.AssertCrudSearchForm(body, userGroupsPath)
	h.AssertCrudListBreadcrumb(body, "adminusergroups", "AdminUserGroups")
	h.AssertCrudAddLink(body, userGroupsPath, "UserGroup")
	h.AssertCrudDefaultTableHead(body, userGroupsPath, "AdminUserGroups")
	h.AssertCrudRowCount(body, 4, "AdminUserGroups")
	h.AssertNoCrudPagination(body)
	h.AssertCrudListRow(body, "odd", userGroupsPath+"/1", "Admin")
	h.AssertCrudListRow(body, "even", userGroupsPath+"/2", "Moderators")
	h.AssertCrudListRow(body, "odd", userGroupsPath+"/3", "General")
	h.AssertCrudListRow(body, "even", userGroupsPath+"/4", "Anonymous")
	h.AssertCrudFooter(body)
}

func TestAdminUserGroupsListPageSearchesTheKeywordsItIsGiven(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// "modo" is not a substring of any name or description: lower(name) like '%modo%' finds nobody,
	// because the fixture rows spell "Moderators" (m-o-d-e), not "Modo"
	none := h.Markup(h.Get(userGroupsPath + "?search=modo&searchFields=name+description"))
	h.AssertCrudSearchFormWithKeywords(none, userGroupsPath, "modo", 4)
	h.AssertCrudDefaultTableHeadWithSearch(none, userGroupsPath, "modo", "AdminUserGroups")
	h.AssertCrudRowCount(none, 0, "AdminUserGroups")
	h.AssertNotContains(userGroupsPath+"/1", none)

	// "mod" does match: one row, and the total link still counts the whole table
	one := h.Markup(h.Get(userGroupsPath + "?search=mod&searchFields=name+description"))
	h.AssertCrudSearchFormWithKeywords(one, userGroupsPath, "mod", 4)
	h.AssertCrudDefaultTableHeadWithSearch(one, userGroupsPath, "mod", "AdminUserGroups")
	h.AssertCrudRowCount(one, 1, "AdminUserGroups")
	h.AssertCrudListRow(one, "odd", userGroupsPath+"/2", "Moderators")
	h.AssertNotContains(userGroupsPath+"/1", one)
}

// CRUD.list passes (String) request.args.get("where") to findPage and count, but a query string is parsed
// into request.params, so ?where=... never reaches the JPQL factory and cannot filter the rows: admin=true
// would keep one row and admin=false three, both list all four groups.
func TestAdminUserGroupsWhereClauseOfTheQueryStringIsNeverApplied(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	wouldKeepOne := h.Markup(h.Get(userGroupsPath + "?where=admin%3Dtrue"))
	h.AssertCrudRowCount(wouldKeepOne, 4, "AdminUserGroups")
	h.AssertCrudListRow(wouldKeepOne, "odd", userGroupsPath+"/1", "Admin")
	h.AssertCrudListRow(wouldKeepOne, "even", userGroupsPath+"/4", "Anonymous")

	wouldDropOne := h.Markup(h.Get(userGroupsPath + "?where=admin%3Dfalse"))
	h.AssertCrudRowCount(wouldDropOne, 4, "AdminUserGroups")
	h.AssertCrudListRow(wouldDropOne, "odd", userGroupsPath+"/1", "Admin")
}
