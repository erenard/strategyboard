// The CRUD admin suite for models.forum.Category: test/CrudAdminCategoriesTest.java,
// controllers.admin.AdminCategories.
//
// Category exposes name (@Required @MaxSize(50)), displayOrder (@Required Integer) and forums
// (@OneToMany), so crud.form renders a text field, a number field and one crud_unknown block: a collection
// has no ObjectField.type, which is why posting object.forums.id changes nothing. Category.toString() is
// the name, which is what the breadcrumb and the show title print.
//
// The two fixture categories of test/data.yml carry no displayOrder, so the column stays NULL: CRUD.show
// renders an empty number field and CRUD.save of one of them without object.displayOrder fails validation.
//
// app/controllers/admin/AdminCategories.java declares no template of its own, but
// app/views/admin/AdminCategories/list.html overrides the module's list template and asks
// #{crud.table fields:['name', 'description', 'forums']}. models.forum.Category has no description, so
// tags/crud/table.html reads type.getField('description').type on null and Play answered 500 - golden
// admin-categories-list pins that page. internal/crud/entities.go keeps the same three columns and renders
// an empty description cell plus the forum names, so the redirect targets of its actions are readable
// here; the deviation is recorded in MIGRATION_PLAN.md.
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

// categoriesPath is the module's route set for controllers.admin.AdminCategories.
const categoriesPath = "/admin/admincategories"

const (
	categoryNameHelp         = "Required. Max length is 50."
	categoryDisplayOrderHelp = "Numeric. Required."
)

// categoryOptions is the option list crud.relationField builds from Category rows, ordered by id:
// test/data.yml inserts moderatorsCategory first, so it is option 1 and Main Category is 2.
var categoryOptions = []string{"1", "Moderators Category", "2", "Main Category"}

// ~~~~~~~~~~~~ blank (GET /admin/admincategories/new)

func TestAdminCategoriesBlankFormOffersNameDisplayOrderAndTheForumsCollectionItCannotEdit(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(categoriesPath + "/new")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudHeader(body)
	h.AssertCrudBlankTitle(body, "Category")
	h.AssertCrudBreadcrumb(body, "admincategories", "AdminCategories", categoriesPath+"/new")
	h.AssertCrudCreateForm(body, categoriesPath)
	h.AssertCrudBlankButtons(body)
	h.AssertCrudFooter(body)
	// CRUD/blank.html is the module template: AdminCategories has no views of its own
	h.AssertCrudLoginFlash(body)

	h.AssertCrudTextField(body, "name", "", categoryNameHelp)
	h.AssertCrudNumberField(body, "displayOrder", "", categoryDisplayOrderHelp)
	h.AssertCrudUnknownField(body, "forums")
}

// ~~~~~~~~~~~~ show (GET /admin/admincategories/{id})

func TestAdminCategoriesShowFormOfACategoryWithoutDisplayOrderPrintsAnEmptyNumberField(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(categoriesPath + "/2")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudShowTitle(body, "Category")
	h.AssertCrudBreadcrumbOf(body, "admincategories", "AdminCategories", categoriesPath+"/2", "Main Category")
	h.AssertCrudSaveForm(body, categoriesPath+"/2")
	h.AssertCrudDeleteForm(body, categoriesPath+"/2")
	h.AssertCrudShowButtons(body)
	h.AssertCrudDeleteButton(body, "Category")
	h.AssertCrudFooter(body)
	h.AssertCrudLoginFlash(body)

	h.AssertCrudTextField(body, "name", "Main Category", categoryNameHelp)
	// test/data.yml gives the fixture categories no displayOrder, and the entity has no initializer
	h.AssertCrudNumberField(body, "displayOrder", "", categoryDisplayOrderHelp)
	h.AssertCrudUnknownField(body, "forums")

	assertNoNumber(t, mustRow[models.Category](t, h.DB, "Category", 2).DisplayOrder)
}

func TestAdminCategoriesShowOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(categoriesPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ create (POST /admin/admincategories)

func TestAdminCategoriesCreateWithoutAnyValueReportsBothRequiredFields(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(categoriesPath)
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudBlankTitle(body, "Category")
	// CRUD.create never calls validation.keep(), so nothing lands in the PLAY_ERRORS cookie
	h.AssertEmptyErrors(response)
	h.AssertCrudTextFieldError(body, "name", "", "Required", categoryNameHelp)
	h.AssertCrudNumberFieldError(body, "displayOrder", "", "Required", categoryDisplayOrderHelp)
	h.AssertCrudUnknownField(body, "forums")

	assertCount(t, tableCount(t, h.DB, "Category"), int64(2))
}

func TestAdminCategoriesCreateWithSaveRedirectsToTheListAndListsTheNewRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(categoriesPath, "object.name", "Fresh Category", "object.displayOrder", "6",
		"_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, categoriesPath)
	h.AssertFlashValue(response, "success", "The Category has been created")

	created := mustRow[models.Category](t, h.DB, "Category", 3)
	assertText(t, created.Name, "Fresh Category")
	assertNumber(t, created.DisplayOrder, 6)

	// Play could not render this page: the list template asks for a description the entity does not have.
	// Go renders the three columns with an empty description cell, so the redirect target is readable.
	body := h.Markup(h.Get(categoriesPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Category has been created")
	h.AssertCrudListTitle(body, "AdminCategories")
	h.AssertCrudListBreadcrumb(body, "admincategories", "AdminCategories")
	h.AssertCrudCategoryTableHead(body, categoriesPath, "", false)
	h.AssertCrudRowCount(body, 3, "AdminCategories")
	h.AssertNoCrudPagination(body)
	h.AssertCrudCategoryListRow(body, "odd", categoriesPath+"/1", "Moderators Category", "",
		"[modoForum1, modoForum2]")
	h.AssertCrudCategoryListRow(body, "even", categoriesPath+"/2", "Main Category", "",
		"[mainForum1, mainForum2, Home Page]")
	h.AssertCrudCategoryListRow(body, "odd", categoriesPath+"/3", "Fresh Category", "", "[]")
	h.AssertCrudAddLink(body, categoriesPath, "Category")
	h.AssertCrudFooter(body)
}

func TestAdminCategoriesCreateWithoutSaveRedirectsToTheNewRowAndIgnoresTheForumsCollection(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(categoriesPath, "object.name", "Fresh Category", "object.displayOrder", "6",
		"object.forums.id", "1")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, categoriesPath+"/3")
	h.AssertFlashValue(response, "success", "The Category has been created")

	body := h.Markup(h.Get(categoriesPath + "/3"))
	h.AssertCrudFlash(body, "flashSuccess", "The Category has been created")
	h.AssertCrudBreadcrumbOf(body, "admincategories", "AdminCategories", categoriesPath+"/3", "Fresh Category")
	h.AssertCrudTextField(body, "name", "Fresh Category", categoryNameHelp)
	h.AssertCrudNumberField(body, "displayOrder", "6", categoryDisplayOrderHelp)

	// crud_unknown renders no input, so object.forums.id is not read and forum 1 keeps its category
	assertCount(t, mustRow[models.Forum](t, h.DB, "Forum", 1).CategoryID, int64(2))
	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Category"), int64(3))
}

// ~~~~~~~~~~~~ save (POST /admin/admincategories/{id})

func TestAdminCategoriesSaveWithSaveRedirectsToTheListAndWritesBothFields(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(categoriesPath+"/1", "object.name", "Renamed Category", "object.displayOrder", "9",
		"_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, categoriesPath)
	h.AssertFlashValue(response, "success", "The Category has been saved")
	h.AssertEmptyErrors(response)

	renamed := mustRow[models.Category](t, h.DB, "Category", 1)
	assertText(t, renamed.Name, "Renamed Category")
	assertNumber(t, renamed.DisplayOrder, 9)

	body := h.Markup(h.Get(categoriesPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Category has been saved")
	h.AssertCrudCategoryListRow(body, "odd", categoriesPath+"/1", "Renamed Category", "",
		"[modoForum1, modoForum2]")
}

// The fixture row has no displayOrder, so @Required fails and object.name is not saved either: CRUD.save
// validates the bound object before writing anything.
func TestAdminCategoriesSaveWithoutTheDisplayOrderReportsTheMissingNumberFieldAndWritesNothing(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(categoriesPath+"/2", "object.name", "Renamed main")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudShowTitle(body, "Category")
	h.AssertCrudTextField(body, "name", "Renamed main", categoryNameHelp)
	h.AssertCrudNumberFieldError(body, "displayOrder", "", "Required", categoryDisplayOrderHelp)
	h.AssertEmptyErrors(response)

	untouched := mustRow[models.Category](t, h.DB, "Category", 2)
	assertText(t, untouched.Name, "Main Category")
	assertNoNumber(t, untouched.DisplayOrder)
}

func TestAdminCategoriesSaveWithoutSaveRedirectsBackToTheShowPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(categoriesPath+"/1", "object.name", "Renamed Category", "object.displayOrder", "9")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, categoriesPath+"/1")
	h.AssertFlashValue(response, "success", "The Category has been saved")

	body := h.Markup(h.Get(categoriesPath + "/1"))
	h.AssertCrudFlash(body, "flashSuccess", "The Category has been saved")
	h.AssertCrudBreadcrumbOf(body, "admincategories", "AdminCategories", categoriesPath+"/1",
		"Renamed Category")
	h.AssertCrudTextField(body, "name", "Renamed Category", categoryNameHelp)
	h.AssertCrudNumberField(body, "displayOrder", "9", categoryDisplayOrderHelp)
}

func TestAdminCategoriesSaveOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(categoriesPath+"/999", "object.name", "X", "object.displayOrder", "1")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ delete (DELETE /admin/admincategories/{id})

// Every fixture forum points at a category, so Forum.category_id refuses the delete. The cascade in
// internal/crud/store.go removes the forums inside the same transaction, and the refusal rolls them back:
// Play's transaction was rollback-only after the failed flush, and nothing survives either way.
func TestAdminCategoriesDeleteOfACategoryThatHasForumsIsRefusedAndRedirectsToTheShowPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Delete(categoriesPath + "/1")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, categoriesPath+"/1")
	h.AssertFlashValue(response, "error", "Cannot delete this object")

	body := h.Markup(h.Get(categoriesPath + "/1"))
	h.AssertCrudFlash(body, "flashError", "Cannot delete this object")
	h.AssertCrudShowTitle(body, "Category")
	// CRUD.delete redirects from inside its catch, so the success flash under it is never written
	h.AssertNotContains("The Category has been deleted", body)

	assertCount(t, tableCount(t, h.DB, "Category"), int64(2))
	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))
	mustRow[models.Forum](t, h.DB, "Forum", 3)
}

func TestAdminCategoriesDeleteOfACategoryWithoutForumsRemovesTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	h.Post(categoriesPath, "object.name", "Bare", "object.displayOrder", "7")
	assertCount(t, tableCount(t, h.DB, "Category"), int64(3))

	response := h.Delete(categoriesPath + "/3")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, categoriesPath)
	h.AssertFlashValue(response, "success", "The Category has been deleted")

	assertCount(t, tableCount(t, h.DB, "Category"), int64(2))
	assertDeleted(t, h.DB, "Category", 3)

	body := h.Markup(h.Get(categoriesPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Category has been deleted")
	h.AssertCrudRowCount(body, 2, "AdminCategories")
	h.AssertNotContains(categoriesPath+"/3", body)
}

func TestAdminCategoriesDeleteOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Delete(categoriesPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ guards of the write actions

func TestAdminCategoriesAnonymousIsRedirectedAndAModeratorIsForbiddenForBothWriteActions(t *testing.T) {
	h := apptest.New(t)

	h.ClearCookies()
	anonymous := h.Post(categoriesPath, "object.name", "Nope", "object.displayOrder", "9")
	h.AssertStatus(anonymous, http.StatusFound)
	h.AssertLocation(anonymous, "/login")
	// Secure.checkAccess() redirects to login(), which keeps "/" as the url to come back to
	h.AssertFlashValue(anonymous, "url", "/")
	assertCount(t, tableCount(t, h.DB, "Category"), int64(2))

	h.ClearCookies()
	h.Login("modo@domain.com", "secret")
	moderator := h.Delete(categoriesPath + "/1")
	h.AssertStatus(moderator, http.StatusForbidden)
	body := h.Markup(moderator)
	h.AssertForbiddenBody(body)
	// errors/403.html is the app's template, so the kept login flash is an alert, not a crudFlash
	h.AssertSuccessAlert("Welcome back Moderator !", body)
	h.AssertNotContains(`<div id="crudHeader"`, body)

	assertCount(t, tableCount(t, h.DB, "Category"), int64(2))
}

// ~~~~~~~~~~~~ attachment (GET /admin/admincategories/{id}/{field})

func TestAdminCategoriesAttachmentIsNotFoundForAFieldThatIsNotABinaryAttachment(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(categoriesPath + "/1/name")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// CRUD.attachment reads the field by reflection and only streams Model.BinaryField or the deprecated
// play.db.jpa.FileAttachment; Category has neither, so every field of this entity ends with notFound().
func TestAdminCategoriesAttachmentIsNotFoundForTheCollectionField(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	h.AssertStatus(h.Get(categoriesPath+"/1/forums"), http.StatusNotFound)
}

func TestAdminCategoriesAttachmentFailsForAFieldNameTheEntityDoesNotHave(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// Play asked object.getClass().getField(field), which raised NoSuchFieldException wrapped in a
	// JavaExecutionException carrying "zzz". No entity of this application has a binary field, so Go
	// answers the 404 page instead: recorded as a deviation in MIGRATION_PLAN.md.
	response := h.Get(categoriesPath + "/1/zzz")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// The category relation of models.forum.Forum, offered by AdminForums.show, is the same entity.
func TestAdminCategoriesTheCategoryOptionsOfTheForumFormAreOrderedById(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get("/admin/adminforums/1"))
	// Forum.category is @Required, so the select opens with the placeholder rather than "(None)"
	h.AssertCrudRelationField(body, "category", "(Please select a value)", "Required.", "2", categoryOptions...)
}
