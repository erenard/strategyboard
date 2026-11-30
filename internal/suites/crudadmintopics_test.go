// The CRUD admin suite for models.forum.Topic: test/CrudAdminTopicsTest.java, controllers.admin.AdminTopics.
//
// Topic has forum (@ManyToOne, no @Required, so crud.relationField offers "(None)"), views (Integer,
// default 0), locked and hidden (Boolean, default FALSE) and posts (@OneToMany, which renders as
// crud_unknown). Nothing is @Required, so an empty POST creates a row instead of reporting errors: the
// branch CRUD.create takes when validation passes with no bound value.
//
// The entity inherits play.db.jpa.Model.toString(), so the breadcrumb and the list rows print Topic[n];
// internal/crud/entities.go reproduces that with keyedLabel("Topic"). test/data.yml provides topics 1..5
// (t1, t2 locked, t3 hidden, news1, news2); a topic created through the form takes id 6.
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

// topicsPath is the module's route set for controllers.admin.AdminTopics.
const topicsPath = "/admin/admintopics"

// forumOptions is the option list crud.relationField builds from Forum rows, ordered by id. Topic.forum is
// optional, so the select opens with "(None)".
var forumOptions = []string{"1", "mainForum1", "2", "mainForum2", "3", "modoForum1", "4", "modoForum2", "5",
	"Home Page"}

const topicViewsHelp = "Numeric."

// ~~~~~~~~~~~~ blank (GET /admin/admintopics/new)

func TestAdminTopicsBlankFormOffersNoneForTheOptionalForumAndZeroForViews(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(topicsPath + "/new")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudHeader(body)
	h.AssertCrudBlankTitle(body, "Topic")
	h.AssertCrudBreadcrumb(body, "admintopics", "AdminTopics", topicsPath+"/new")
	h.AssertCrudCreateForm(body, topicsPath)
	h.AssertCrudBlankButtons(body)
	h.AssertCrudFooter(body)
	h.AssertCrudFlash(body, "flashSuccess", "Welcome back Admin !")

	// forum is not @Required, so crud.none replaces the "(Please select a value)" placeholder
	h.AssertCrudRelationField(body, "forum", "(None)", "", "", forumOptions...)
	h.AssertCrudNumberField(body, "views", "0", topicViewsHelp)
	h.AssertCrudCheckbox(body, "locked", false)
	h.AssertCrudCheckbox(body, "hidden", false)
	h.AssertCrudUnknownField(body, "posts")
}

// ~~~~~~~~~~~~ show (GET /admin/admintopics/{id})

func TestAdminTopicsShowFormCarriesTheForumAndFlagsOfTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(topicsPath + "/2")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudShowTitle(body, "Topic")
	h.AssertCrudBreadcrumbOf(body, "admintopics", "AdminTopics", topicsPath+"/2", "Topic[2]")
	h.AssertCrudSaveForm(body, topicsPath+"/2")
	h.AssertCrudDeleteForm(body, topicsPath+"/2")
	h.AssertCrudShowButtons(body)
	h.AssertCrudDeleteButton(body, "Topic")
	h.AssertCrudFooter(body)
	h.AssertCrudLoginFlash(body)

	h.AssertCrudRelationField(body, "forum", "(None)", "", "1", forumOptions...)
	h.AssertCrudNumberField(body, "views", "0", topicViewsHelp)
	// t2 is the locked fixture
	h.AssertCrudCheckbox(body, "locked", true)
	h.AssertCrudCheckbox(body, "hidden", false)
	h.AssertCrudUnknownField(body, "posts")
}

func TestAdminTopicsShowFormTicksTheHiddenFlagOfTheHiddenTopic(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(topicsPath + "/3"))
	h.AssertCrudBreadcrumbOf(body, "admintopics", "AdminTopics", topicsPath+"/3", "Topic[3]")
	h.AssertCrudCheckbox(body, "locked", false)
	h.AssertCrudCheckbox(body, "hidden", true)

	assertBool(t, bool(mustRow[models.Topic](t, h.DB, "Topic", 3).Hidden), true)
}

func TestAdminTopicsShowOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(topicsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ create (POST /admin/admintopics)

func TestAdminTopicsCreateWithoutAnyValueStillWritesARowBecauseNoFieldIsRequired(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(topicsPath)
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, topicsPath+"/6")
	h.AssertFlashValue(response, "success", "The Topic has been created")
	h.AssertNotContains("Please correct errors", h.Markup(h.Get(topicsPath+"/new")))

	body := h.Markup(h.Get(topicsPath + "/6"))
	// The blank page fetched above already consumed the create flash, so this page shows no flash
	h.AssertNoCrudFlash(body)
	// No forum was posted, so the select falls back to the (None) placeholder
	h.AssertCrudRelationField(body, "forum", "(None)", "", "", forumOptions...)
	h.AssertCrudNumberField(body, "views", "0", topicViewsHelp)
	h.AssertCrudCheckbox(body, "locked", false)
	h.AssertCrudCheckbox(body, "hidden", false)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(6))
	assertNoForeignKey(t, h.DB, "Topic", 6, "forum_id")
}

func TestAdminTopicsCreateIgnoresThePostsCollectionTheFormCannotEdit(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	h.Post(topicsPath, "object.forum.id", "1", "object.views", "7", "object.locked", "true",
		"object.hidden", "false", "object.posts.id", "1", "_save", "Save")

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(6))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))

	// crud_unknown renders no input, so object.posts.id is nothing the binder can read
	created := mustRow[models.Topic](t, h.DB, "Topic", 6)
	assertCount(t, created.ForumID, int64(1))
	assertCount(t, created.Views, int32(7))
	assertBool(t, bool(created.Locked), true)
	assertBool(t, bool(created.Hidden), false)
	assertCount(t, postCountOfTopic(t, h.DB, 6), int64(0))
	assertCount(t, mustRow[models.Post](t, h.DB, "Post", 1).TopicID, int64(1))
}

func TestAdminTopicsCreateWithSaveRedirectsToTheListAndShowsTheNewRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(topicsPath, "object.forum.id", "2", "object.views", "4", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, topicsPath)
	h.AssertFlashValue(response, "success", "The Topic has been created")

	body := h.Markup(h.Get(topicsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Topic has been created")
	h.AssertCrudRowCount(body, 6, "AdminTopics")
	h.AssertCrudListRow(body, "even", topicsPath+"/6", "Topic[6]")

	assertCount(t, mustRow[models.Topic](t, h.DB, "Topic", 6).Views, int32(4))
}

func TestAdminTopicsCreateWithSaveAndAddAnotherRedirectsToBlankAgain(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(topicsPath, "object.forum.id", "2", "_saveAndAddAnother", "Save and create another")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, topicsPath+"/new")
	h.AssertFlashValue(response, "success", "The Topic has been created")

	h.AssertCrudBlankTitle(h.Markup(h.Get(topicsPath+"/new")), "Topic")
	assertCount(t, tableCount(t, h.DB, "Topic"), int64(6))
}

// ~~~~~~~~~~~~ save (POST /admin/admintopics/{id})

func TestAdminTopicsSaveWithSaveRedirectsToTheListAndWritesTheRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(topicsPath+"/1", "object.forum.id", "2", "object.views", "12", "object.locked",
		"false", "object.hidden", "true", "_save", "Save")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, topicsPath)
	h.AssertFlashValue(response, "success", "The Topic has been saved")

	body := h.Markup(h.Get(topicsPath + "/1"))
	h.AssertCrudFlash(body, "flashSuccess", "The Topic has been saved")
	h.AssertCrudRelationField(body, "forum", "(None)", "", "2", forumOptions...)
	h.AssertCrudNumberField(body, "views", "12", topicViewsHelp)
	h.AssertCrudCheckbox(body, "hidden", true)

	moved := mustRow[models.Topic](t, h.DB, "Topic", 1)
	assertCount(t, moved.ForumID, int64(2))
	assertCount(t, moved.Views, int32(12))
	assertBool(t, bool(moved.Hidden), true)
	assertBool(t, bool(moved.Locked), false)
}

func TestAdminTopicsSaveWithoutSaveRedirectsBackToTheShowPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(topicsPath+"/4", "object.forum.id", "5", "object.views", "3")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, topicsPath+"/4")
	h.AssertFlashValue(response, "success", "The Topic has been saved")

	body := h.Markup(h.Get(topicsPath + "/4"))
	h.AssertCrudFlash(body, "flashSuccess", "The Topic has been saved")
	h.AssertCrudBreadcrumbOf(body, "admintopics", "AdminTopics", topicsPath+"/4", "Topic[4]")
	h.AssertCrudNumberField(body, "views", "3", topicViewsHelp)
	// object.locked was not posted, so the hidden false input crud.checkField always writes wrote FALSE
	h.AssertCrudCheckbox(body, "locked", false)

	saved := mustRow[models.Topic](t, h.DB, "Topic", 4)
	assertCount(t, saved.ForumID, int64(5))
	assertCount(t, saved.Views, int32(3))
	assertBool(t, bool(saved.Locked), false)
}

func TestAdminTopicsSaveWithANonNumericViewsRendersTheShowPageWithoutWriting(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(topicsPath+"/2", "object.forum.id", "1", "object.views", "abc")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertCrudFlash(body, "flashError", "Please correct errors")
	h.AssertCrudShowTitle(body, "Topic")
	h.AssertCrudNumberFieldError(body, "views", "abc", "Incorrect value", topicViewsHelp)
	h.AssertCrudDeleteForm(body, topicsPath+"/2")
	// Binder.bind does not call validation.keep(), so nothing lands in the PLAY_ERRORS cookie
	h.AssertEmptyErrors(response)

	assertCount(t, mustRow[models.Topic](t, h.DB, "Topic", 2).Views, int32(0))
}

func TestAdminTopicsSaveOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Post(topicsPath+"/999", "object.views", "1")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ delete (DELETE /admin/admintopics/{id})

// Topic.posts is @OneToMany(cascade = CascadeType.ALL), and the legacy schema has no ON DELETE CASCADE,
// so internal/crud/store.go issues the DELETE on Post itself.
func TestAdminTopicsDeleteOfATopicCascadesOntoItsPosts(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))

	// news2 is topic 5 and owns post p6
	response := h.Delete(topicsPath + "/5")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, topicsPath)
	h.AssertFlashValue(response, "success", "The Topic has been deleted")

	body := h.Markup(h.Get(topicsPath))
	h.AssertCrudFlash(body, "flashSuccess", "The Topic has been deleted")
	h.AssertCrudRowCount(body, 4, "AdminTopics")
	h.AssertNotContains(topicsPath+"/5", body)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(5))
	assertDeleted(t, h.DB, "Topic", 5)
	assertDeleted(t, h.DB, "Post", 6)
	mustRow[models.Post](t, h.DB, "Post", 5)
}

func TestAdminTopicsDeleteOfAHiddenTopicWorksBecauseTheCrudFormIsNotTheForumPage(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Delete(topicsPath + "/3")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, topicsPath)
	h.AssertFlashValue(response, "success", "The Topic has been deleted")

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(4))
	assertDeleted(t, h.DB, "Topic", 3)
}

func TestAdminTopicsDeleteOfAnUnknownIdIsNotFound(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Delete(topicsPath + "/999")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ guards of the write actions

func TestAdminTopicsAnonymousIsRedirectedAndAModeratorIsForbiddenForBothWriteActions(t *testing.T) {
	h := apptest.New(t)

	h.ClearCookies()
	anonymous := h.Post(topicsPath, "object.forum.id", "2", "object.views", "9")
	h.AssertStatus(anonymous, http.StatusFound)
	h.AssertLocation(anonymous, "/login")
	// Secure.checkAccess() redirects to login(), which keeps "/" as the url to come back to
	h.AssertFlashValue(anonymous, "url", "/")
	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))

	h.ClearCookies()
	h.Login("modo@domain.com", "secret")
	moderator := h.Delete(topicsPath + "/1")
	h.AssertStatus(moderator, http.StatusForbidden)
	body := h.Markup(moderator)
	h.AssertForbiddenBody(body)
	// errors/403.html is the app's template, so the kept login flash is an alert, not a crudFlash
	h.AssertSuccessAlert("Welcome back Moderator !", body)
	h.AssertNotContains(`<div id="crudHeader"`, body)

	assertCount(t, tableCount(t, h.DB, "Topic"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))
}

// ~~~~~~~~~~~~ attachment (GET /admin/admintopics/{id}/{field})

func TestAdminTopicsAttachmentIsNotFoundForAFieldThatIsNotABinaryAttachment(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	response := h.Get(topicsPath + "/1/forum")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

func TestAdminTopicsAttachmentFailsForAFieldNameTheEntityDoesNotHave(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	// Play asked object.getClass().getField(field) and reported a message carrying "zzz". No entity of
	// this application has a binary field, so Go answers the 404 page instead: recorded as a deviation in
	// MIGRATION_PLAN.md.
	response := h.Get(topicsPath + "/1/zzz")
	h.AssertStatus(response, http.StatusNotFound)
	h.AssertNotFoundBody(h.Markup(response))
}

// ~~~~~~~~~~~~ list (GET /admin/admintopics)

func TestAdminTopicsListPageListsEveryTopicIncludingTheHiddenAndLockedOnes(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(topicsPath))
	h.AssertCrudListBreadcrumb(body, "admintopics", "AdminTopics")
	h.AssertCrudAddLink(body, topicsPath, "Topic")
	h.AssertCrudListTitle(body, "AdminTopics")
	h.AssertCrudSearchForm(body, topicsPath)
	h.AssertCrudDefaultTableHead(body, topicsPath, "AdminTopics")
	h.AssertCrudRowCount(body, 5, "AdminTopics")
	h.AssertNoCrudPagination(body)
	h.AssertCrudListRow(body, "odd", topicsPath+"/1", "Topic[1]")
	h.AssertCrudListRow(body, "even", topicsPath+"/2", "Topic[2]")
	h.AssertCrudListRow(body, "odd", topicsPath+"/3", "Topic[3]")
	h.AssertCrudListRow(body, "even", topicsPath+"/4", "Topic[4]")
	h.AssertCrudListRow(body, "odd", topicsPath+"/5", "Topic[5]")
	h.AssertCrudFooter(body)
}

// CRUD.list passes (String) request.args.get("where") to findPage and count, but the query string is
// parsed into request.params, so ?where=views>0 is never a condition: the five fixture topics stay.
func TestAdminTopicsWhereClauseOfTheQueryStringIsNeverApplied(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(topicsPath + "?where=views%3E0"))
	h.AssertCrudDefaultTableHead(body, topicsPath, "AdminTopics")
	h.AssertCrudRowCount(body, 5, "AdminTopics")
	h.AssertCrudListRow(body, "odd", topicsPath+"/1", "Topic[1]")
	h.AssertCrudListRow(body, "even", topicsPath+"/2", "Topic[2]")
	h.AssertCrudListRow(body, "odd", topicsPath+"/3", "Topic[3]")
	h.AssertCrudListRow(body, "even", topicsPath+"/4", "Topic[4]")
	h.AssertCrudListRow(body, "odd", topicsPath+"/5", "Topic[5]")
}

// A page beyond the rows keeps the count and the table head and prints no row; #{crud.pagination} stays
// silent because Topic has fewer rows than crud.pageSize (30).
func TestAdminTopicsListPageBeyondTheRowsKeepsTheHeadAndCountsWithoutAnyRow(t *testing.T) {
	h := apptest.New(t)
	h.LoginAdmin()

	body := h.Markup(h.Get(topicsPath + "?page=2"))
	h.AssertCrudDefaultTableHead(body, topicsPath, "AdminTopics")
	h.AssertCrudRowCount(body, 5, "AdminTopics")
	h.AssertNotContains(`<tr class="odd">`, body)
	h.AssertNotContains(`<tr class="even">`, body)
	h.AssertNoCrudPagination(body)
}
