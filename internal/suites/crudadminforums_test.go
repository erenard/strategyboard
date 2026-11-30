// The CRUD admin suite for models.forum.Forum: test/CrudAdminForumsTest.java, controllers.admin.AdminForums.
//
// Forum exposes name (@Required @MaxSize(50)), description (@Required @MaxSize(1000), so longtext),
// displayOrder (@Required Integer), category (@Required @ManyToOne), locked (Boolean, default FALSE) and
// topics (@OneToMany, which is not a relation of this entity and therefore renders as crud_unknown).
// Forum.toString() is the name, which is what the breadcrumb and the first list column print.
//
// Unlike the other five entities, AdminForums overrides the module's list template
// (app/views/admin/AdminForums/list.html asks #{crud.table} for name and description), so the redirect
// targets of its actions are readable: the two-column head and the name-plus-description rows below come
// from that override. CrudAdminPagesTest pins the same markup.
//
// Every case fetches a page after LoginAdmin, because Secure.authenticate() leaves a "Welcome back Admin !"
// flash that the first rendered page prints. Cases that want a page without a flash consume it earlier.
package suites_test

import (
	"net/http"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// forumsPath is the module's route set for controllers.admin.AdminForums.
const forumsPath = "/admin/adminforums"

// forumCategoryOptions is the option list crud.relationField builds from Category rows, ordered by id:
// test/data.yml inserts moderatorsCategory first, so it is option 1 and Main Category is 2.
var forumCategoryOptions = []string{"1", "Moderators Category", "2", "Main Category"}

const (
	forumNameHelp         = "Required. Max length is 50."
	forumDescriptionHelp  = "Required. Max length is 1000."
	forumDisplayOrderHelp = "Numeric. Required."
	forumCategoryHelp     = "Required."
)

// ~~~~~~~~~~~~ blank (GET /admin/adminforums/new)

func TestAdminForumsBlankFormOffersTheFiveEditableFieldsAndTheTopicsCollectionItCannotEdit(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(forumsPath + "/new")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudHeader(body)
	h.AssertCrudBlankTitle(body, "Forum")
	h.AssertCrudBreadcrumb(body, "adminforums", "AdminForums", forumsPath+"/new")
	h.AssertCrudCreateForm(body, forumsPath)
	h.AssertCrudBlankButtons(body)
	h.AssertCrudFooter(body)
	// CRUD/blank.html is the module template: the app overrides only list.html
	h.AssertCrudLoginFlash(body)

	h.AssertCrudTextField(body, "name", "", forumNameHelp)
	h.AssertCrudLongTextField(body, "description", "", forumDescriptionHelp)
	h.AssertCrudNumberField(body, "displayOrder", "", forumDisplayOrderHelp)
	h.AssertCrudRelationField(body, "category", "(Please select a value)", forumCategoryHelp, "",
		forumCategoryOptions...)
	// Forum.locked = Boolean.FALSE, so the box starts unticked and the hidden input carries the false
	// value crud.checkField always posts
	h.AssertCrudCheckbox(body, "locked", false)
	h.AssertCrudUnknownField(body, "topics")
}

// ~~~~~~~~~~~~ show (GET /admin/adminforums/{id})

func TestAdminForumsShowFormCarriesTheStoredValuesOfTheForum(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(forumsPath + "/1")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudShowTitle(body, "Forum")
	h.AssertCrudBreadcrumbOf(body, "adminforums", "AdminForums", forumsPath+"/1", "mainForum1")
	h.AssertCrudSaveForm(body, forumsPath+"/1")
	h.AssertCrudDeleteForm(body, forumsPath+"/1")
	h.AssertCrudShowButtons(body)
	h.AssertCrudDeleteButton(body, "Forum")
	h.AssertCrudFooter(body)
	h.AssertCrudLoginFlash(body)

	h.AssertCrudTextField(body, "name", "mainForum1", forumNameHelp)
	h.AssertCrudLongTextField(body, "description", "Main forum 1 description", forumDescriptionHelp)
	h.AssertCrudNumberField(body, "displayOrder", "1", forumDisplayOrderHelp)
	// test/data.yml gives mainForum1 the second Category, so option 2 is the selected one
	h.AssertCrudRelationField(body, "category", "(Please select a value)", forumCategoryHelp, "2",
		forumCategoryOptions...)
	h.AssertCrudCheckbox(body, "locked", false)
	h.AssertCrudUnknownField(body, "topics")
}

func TestAdminForumsShowFormTicksTheBoxOfAForumStoredAsLocked(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	h.Post(forumsPath+"/3", "object.name", "modoForum1", "object.description",
		"Moderators forum 1 description", "object.displayOrder", "3", "object.category.id", "1",
		"object.locked", "true")

	body := h.Markup(h.Get(forumsPath + "/3"))
	h.AssertCrudCheckbox(body, "locked", true)

	forum := mustRow[models.Forum](t, h.DB, "Forum", 3)
	assertBool(t, bool(forum.Locked), true)
}

func TestAdminForumsShowOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(forumsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ create (POST /admin/adminforums)

func TestAdminForumsCreateWithoutAnyValueReportsEveryRequiredField(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(forumsPath)
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudBlankTitle(body, "Forum")
	// CRUD.create never calls validation.keep(), so nothing lands in the PLAY_ERRORS cookie
	h.AssertEmptyErrors(response)

	h.AssertCrudTextFieldError(body, "name", "", "Required", forumNameHelp)
	h.AssertCrudLongTextFieldError(body, "description", "", "Required", forumDescriptionHelp)
	h.AssertCrudNumberFieldError(body, "displayOrder", "", "Required", forumDisplayOrderHelp)
	h.AssertCrudRelationFieldError(body, "category", "(Please select a value)", forumCategoryHelp, "Required",
		"", forumCategoryOptions...)
	h.AssertCrudCheckbox(body, "locked", false)
	h.AssertCrudUnknownField(body, "topics")

	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))
}

// The four scalar fields survive a failed create while the relation is reported: CRUD.create binds the
// posted values onto the object it constructed, and #{crud.form} reads them from that object, so only
// object.category.id stays empty.
func TestAdminForumsCreateWithoutTheCategoryRelationReportsTheRelationAndKeepsThePostedValues(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(forumsPath, "object.name", "Fresh", "object.description", "Fresh forum",
		"object.displayOrder", "6", "object.locked", "true")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudTextField(body, "name", "Fresh", forumNameHelp)
	h.AssertCrudLongTextField(body, "description", "Fresh forum", forumDescriptionHelp)
	h.AssertCrudNumberField(body, "displayOrder", "6", forumDisplayOrderHelp)
	h.AssertCrudRelationFieldError(body, "category", "(Please select a value)", forumCategoryHelp, "Required",
		"", forumCategoryOptions...)
	// The flag is read back from the object CRUD.create constructed, not from a row
	h.AssertCrudCheckbox(body, "locked", true)

	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))
}

func TestAdminForumsCreateWithSaveRedirectsToTheListAndListsTheNewRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(forumsPath, "object.name", "Fresh", "object.description", "Fresh forum",
		"object.displayOrder", "6", "object.category.id", "2", "object.locked", "false", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, forumsPath)
	h.AssertFlashValue(response, "success", "The Forum has been created")

	// app/views/admin/AdminForums/list.html renders, so the redirect target can be followed
	body := h.Markup(h.Get(forumsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Forum has been created")
	h.AssertCrudListTitle(body, "AdminForums")
	h.AssertCrudListBreadcrumb(body, "adminforums", "AdminForums")
	h.AssertCrudNameAndDescriptionTableHead(body, forumsPath)
	h.AssertCrudRowCount(body, 6, "AdminForums")
	h.AssertNoCrudPagination(body)
	h.AssertCrudForumListRow(body, "odd", forumsPath+"/1", "mainForum1", "Main forum 1 description")
	h.AssertCrudForumListRow(body, "even", forumsPath+"/2", "mainForum2", "Main forum 2 description")
	h.AssertCrudForumListRow(body, "odd", forumsPath+"/3", "modoForum1", "Moderators forum 1 description")
	h.AssertCrudForumListRow(body, "even", forumsPath+"/4", "modoForum2", "Moderators forum 2 description")
	h.AssertCrudForumListRow(body, "odd", forumsPath+"/5", "Home Page", "News, shown on the home page")
	h.AssertCrudForumListRow(body, "even", forumsPath+"/6", "Fresh", "Fresh forum")
	h.AssertCrudAddLink(body, forumsPath, "Forum")
	h.AssertCrudFooter(body)

	created := mustRow[models.Forum](t, h.DB, "Forum", 6)
	assertText(t, created.Name, "Fresh")
	assertCount(t, created.DisplayOrder, int32(6))
	assertCount(t, created.CategoryID, int64(2))
	assertBool(t, bool(created.Locked), false)
}

func TestAdminForumsCreateWithoutSaveRedirectsToTheNewRowAndIgnoresTheTopicsCollection(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(forumsPath, "object.name", "Fresh", "object.description", "Fresh forum",
		"object.displayOrder", "6", "object.category.id", "2", "object.topics.id", "1")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, forumsPath+"/6")
	h.AssertFlashValue(response, "success", "The Forum has been created")

	body := h.Markup(h.Get(forumsPath + "/6"))
	h.AssertCrudFlash(body, "flashSuccess", "The Forum has been created")
	h.AssertCrudBreadcrumbOf(body, "adminforums", "AdminForums", forumsPath+"/6", "Fresh")
	h.AssertCrudTextField(body, "name", "Fresh", forumNameHelp)
	h.AssertCrudLongTextField(body, "description", "Fresh forum", forumDescriptionHelp)
	h.AssertCrudNumberField(body, "displayOrder", "6", forumDisplayOrderHelp)
	h.AssertCrudRelationField(body, "category", "(Please select a value)", forumCategoryHelp, "2",
		forumCategoryOptions...)
	// object.locked was not posted, so the hidden false input crud.checkField always writes decided it
	h.AssertCrudCheckbox(body, "locked", false)

	assertCount(t, tableCount(t, h.DB, "Forum"), int64(6))
	created := mustRow[models.Forum](t, h.DB, "Forum", 6)
	assertBool(t, bool(created.Locked), false)

	// crud_unknown renders no input, so object.topics.id is nothing the binder can read
	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	topic := mustRow[models.Topic](t, h.DB, "Topic", 1)
	assertCount(t, topic.ForumID, int64(1))
}

// ~~~~~~~~~~~~ save (POST /admin/adminforums/{id})

func TestAdminForumsSaveWithSaveRedirectsToTheListAndRewritesEveryField(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(forumsPath+"/5", "object.name", "Renamed home", "object.description",
		"Renamed news forum", "object.displayOrder", "5", "object.category.id", "1", "object.locked",
		"true", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, forumsPath)
	h.AssertFlashValue(response, "success", "The Forum has been saved")
	h.AssertEmptyErrors(response)

	body := h.Markup(h.Get(forumsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Forum has been saved")
	h.AssertCrudRowCount(body, 5, "AdminForums")
	// forum 5 is the fifth row of the list, so its class is odd
	h.AssertCrudForumListRow(body, "odd", forumsPath+"/5", "Renamed home", "Renamed news forum")

	renamed := mustRow[models.Forum](t, h.DB, "Forum", 5)
	assertText(t, renamed.Name, "Renamed home")
	assertText(t, renamed.Description, "Renamed news forum")
	assertCount(t, renamed.CategoryID, int64(1))
	assertBool(t, bool(renamed.Locked), true)
}

// Without _save, CRUD.save redirects back to show(id). object.locked is absent from the body, and
// crud.checkField always posts a hidden input with the false value, so the box is unticked in the form
// and the row ends with locked = false.
func TestAdminForumsSaveWithoutSaveAndWithoutTheCheckboxRedirectsToTheShowPageAndWritesFalse(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(forumsPath+"/2", "object.name", "Renamed main2", "object.description",
		"Renamed description", "object.displayOrder", "3", "object.category.id", "1")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, forumsPath+"/2")
	h.AssertFlashValue(response, "success", "The Forum has been saved")

	body := h.Markup(h.Get(forumsPath + "/2"))
	h.AssertCrudFlash(body, "flashSuccess", "The Forum has been saved")
	h.AssertCrudBreadcrumbOf(body, "adminforums", "AdminForums", forumsPath+"/2", "Renamed main2")
	h.AssertCrudTextField(body, "name", "Renamed main2", forumNameHelp)
	h.AssertCrudLongTextField(body, "description", "Renamed description", forumDescriptionHelp)
	h.AssertCrudNumberField(body, "displayOrder", "3", forumDisplayOrderHelp)
	h.AssertCrudRelationField(body, "category", "(Please select a value)", forumCategoryHelp, "1",
		forumCategoryOptions...)
	h.AssertCrudCheckbox(body, "locked", false)

	saved := mustRow[models.Forum](t, h.DB, "Forum", 2)
	assertText(t, saved.Name, "Renamed main2")
	assertCount(t, saved.CategoryID, int64(1))
	assertBool(t, bool(saved.Locked), false)
}

// An omitted @Required scalar is not reported either: CRUD.save binds the posted values onto the row
// loaded by GenericModel.edit(), and Validation.valid() runs on that object, whose displayOrder is still
// the one read from the database. Only the posted fields are written.
func TestAdminForumsSaveWithoutTheDisplayOrderStillWritesBecauseTheLoadedRowIsValid(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(forumsPath+"/1", "object.name", "Renamed forum", "object.description",
		"Renamed description", "object.category.id", "1")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, forumsPath+"/1")
	h.AssertFlashValue(response, "success", "The Forum has been saved")
	h.AssertEmptyErrors(response)

	body := h.Markup(h.Get(forumsPath + "/1"))
	h.AssertCrudFlash(body, "flashSuccess", "The Forum has been saved")
	h.AssertCrudTextField(body, "name", "Renamed forum", forumNameHelp)
	h.AssertCrudLongTextField(body, "description", "Renamed description", forumDescriptionHelp)
	// displayOrder was never posted, so the form still shows the value read from the row
	h.AssertCrudNumberField(body, "displayOrder", "1", forumDisplayOrderHelp)
	h.AssertCrudRelationField(body, "category", "(Please select a value)", forumCategoryHelp, "1",
		forumCategoryOptions...)

	saved := mustRow[models.Forum](t, h.DB, "Forum", 1)
	assertText(t, saved.Name, "Renamed forum")
	assertText(t, saved.Description, "Renamed description")
	assertCount(t, saved.DisplayOrder, int32(1))
	assertCount(t, saved.CategoryID, int64(1))
}

func TestAdminForumsSaveOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(forumsPath+"/999", "object.name", "X", "object.description", "X forum",
		"object.displayOrder", "1", "object.category.id", "2")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ delete (DELETE /admin/adminforums/{id})

// Forum.topics is @OneToMany(cascade = CascadeType.ALL), so removing homePage takes its two news topics
// with them, and Topic.posts cascades further down to their posts. The legacy schema carries no
// ON DELETE CASCADE, so internal/crud/store.go issues those DELETEs itself.
func TestAdminForumsDeleteOfAForumWithTopicsCascadesToTheTopicsAndTheirPosts(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))

	response := h.Delete(forumsPath + "/5")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, forumsPath)
	h.AssertFlashValue(response, "success", "The Forum has been deleted")

	assertCount(t, tableCount(t, h.DB, "Forum"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Topic"), int64(3))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(4))
	assertDeleted(t, h.DB, "Forum", 5)
	assertDeleted(t, h.DB, "Topic", 4)
	assertDeleted(t, h.DB, "Topic", 5)
	assertDeleted(t, h.DB, "Post", 5)
	assertDeleted(t, h.DB, "Post", 6)

	body := h.Markup(h.Get(forumsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Forum has been deleted")
	h.AssertCrudRowCount(body, 4, "AdminForums")
	h.AssertCrudForumListRow(body, "odd", forumsPath+"/1", "mainForum1", "Main forum 1 description")
	h.AssertCrudForumListRow(body, "even", forumsPath+"/2", "mainForum2", "Main forum 2 description")
	h.AssertCrudForumListRow(body, "odd", forumsPath+"/3", "modoForum1", "Moderators forum 1 description")
	h.AssertCrudForumListRow(body, "even", forumsPath+"/4", "modoForum2", "Moderators forum 2 description")
	h.AssertNotContains(forumsPath+"/5", body)
}

func TestAdminForumsDeleteOfAForumWithoutTopicsLeavesTheTopicsAndPostsAlone(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Delete(forumsPath + "/2")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, forumsPath)
	h.AssertFlashValue(response, "success", "The Forum has been deleted")

	assertCount(t, tableCount(t, h.DB, "Forum"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))
	assertDeleted(t, h.DB, "Forum", 2)
	mustRow[models.Topic](t, h.DB, "Topic", 1)
	mustRow[models.Post](t, h.DB, "Post", 1)

	body := h.Markup(h.Get(forumsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Forum has been deleted")
	h.AssertCrudRowCount(body, 4, "AdminForums")
	h.AssertCrudForumListRow(body, "odd", forumsPath+"/1", "mainForum1", "Main forum 1 description")
	// the parity follows the position in the list, so forum 3 lands on the second row and is even
	h.AssertCrudForumListRow(body, "even", forumsPath+"/3", "modoForum1", "Moderators forum 1 description")
	h.AssertCrudForumListRow(body, "odd", forumsPath+"/4", "modoForum2", "Moderators forum 2 description")
	h.AssertCrudForumListRow(body, "even", forumsPath+"/5", "Home Page", "News, shown on the home page")
	h.AssertNotContains(forumsPath+"/2", body)
}

func TestAdminForumsDeleteOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Delete(forumsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ guards of the write actions

func TestAdminForumsAnonymousIsRedirectedAndAModeratorIsForbiddenForBothWriteActions(t *testing.T) {
	h := apptest.New(t)

	h.ClearCookies()
	anonymous := h.Post(forumsPath, "object.name", "Nope", "object.description", "Nope forum",
		"object.displayOrder", "6", "object.category.id", "2")
	h.AssertStatus(anonymous, http.StatusFound)
	h.AssertLocation(anonymous, "/login")
	// Secure.checkAccess() redirects to login(), which keeps "/" as the url to come back to
	h.AssertFlashValue(anonymous, "url", "/")
	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))

	h.ClearCookies()
	h.Login("modo@domain.com", "secret")
	moderator := h.Delete(forumsPath + "/1")
	h.AssertStatus(moderator, http.StatusForbidden)
	body := h.Markup(moderator)
	h.AssertForbiddenBody(body)
	// errors/403.html is the app's template, so the kept login flash is an alert, not a crudFlash
	h.AssertSuccessAlert("Welcome back Moderator !", body)
	h.AssertNotContains(`<div id="crudHeader"`, body)

	assertCount(t, tableCount(t, h.DB, "Forum"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
}

// ~~~~~~~~~~~~ attachment (GET /admin/adminforums/{id}/{field})

func TestAdminForumsAttachmentIsNotFoundForAFieldThatIsNotABinaryAttachment(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(forumsPath + "/1/name")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// CRUD.attachment reads the field by reflection and only streams Model.BinaryField or the deprecated
// play.db.jpa.FileAttachment; Forum has neither, so every field of this entity ends with notFound().
func TestAdminForumsAttachmentIsNotFoundForTheCollectionField(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	h.AssertStatus(h.Get(forumsPath+"/1/topics"), http.StatusNotFound)
}

func TestAdminForumsAttachmentFailsForAFieldNameTheEntityDoesNotHave(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// Play asked object.getClass().getField(field), which raised NoSuchFieldException wrapped in a
	// JavaExecutionException carrying "zzz". No entity of this application has a binary field, so Go
	// answers the 404 page instead: recorded as a deviation in MIGRATION_PLAN.md.
	response := h.Get(forumsPath + "/1/zzz")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// The forum relation of models.forum.Topic, offered by AdminTopics.show, lists the same rows.
func TestAdminForumsTheForumOptionsOfTheTopicFormAreOrderedById(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get("/admin/admintopics/1"))
	// Topic.forum is a @ManyToOne without @Required, so crud.relationField offers "(None)"
	h.AssertCrudRelationField(body, "forum", "(None)", "", "1", "1", "mainForum1", "2", "mainForum2", "3",
		"modoForum1", "4", "modoForum2", "5", "Home Page")
}
