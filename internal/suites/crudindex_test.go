// The CRUD index suite: test/CrudIndexForbiddenTest.java, controllers.CRUD.index() and the module's
// CRUD/index.html mounted at /admin.
//
// Two ways in, answering differently, exactly as Play's conf/routes did:
//   - GET /crud/index and GET /crud resolve through the catch-all to controllers.CRUD itself. index()
//     forbids because getControllerClass() is CRUD.class, and controllers.CRUD carries neither
//     @With(Secure.class) nor @Check, and Profile is not inherited, so nothing runs first: an anonymous
//     visitor gets 403 with no Location, no username in the session and no url flash. Go mounts that
//     entry as an exempt legacy action (internal/webserver/server.go), which is what keeps the anonymous
//     answer 403 rather than a redirect to /login.
//   - GET /admin/ and GET /admin reach index() through the module mount, where the guard does not fire
//     and the type list renders; the mount is guarded by Secure, so an anonymous visitor gets the
//     redirect to /login with the url kept in the flash.
//
// The module template is not Bulma: CRUD/layout.html never renders main.html, and its markup is written
// by internal/views/crud.templ. Java's needles are the module's markup collapsed to one space per line
// break, and apptest.AssertContains compares whitespace-stripped markup, so they port verbatim; the
// templ output carries no gap where the module's HTML had an indented line, which strips to the same
// string.
package suites_test

import (
	"net/http"
	"testing"

	"strategyboard/internal/apptest"
)

const crudForbiddenTitle = "<title>Strategyboard - Forbidden</title>"

// crudHeader is the module's header, and the Home link every CRUD breadcrumb points at.
const crudHeader = `<div id="crudHeader"> <h1><a href="/admin/">Administration</a></h1> </div>`

func TestAnonymousVisitorIsForbiddenOnCrudIndexWithoutALoginRedirect(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()

	response := h.Get("/crud/index")
	h.AssertStatus(response, http.StatusForbidden)
	h.AssertHeader(response, "Content-Type", contentType)
	if got := h.Location(response); got != "" {
		t.Errorf("expected no Location header, got %q", got)
	}
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected no username in the session, got %q", got)
	}
	// Secure.checkAccess() never runs, so no url flash is written either
	h.AssertEmptyFlash(response)

	body := h.Markup(response)
	h.AssertContains(crudForbiddenTitle, body)
	h.AssertForbiddenBody(body)
	h.AssertNotContains("Welcome back", body)
	h.AssertNotContains(`<div id="crudHeader"`, body)
}

func TestAnonymousVisitorIsForbiddenOnTheBareCrudRoute(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()

	// The `* /{controller} {controller}.index` route gives the same answer as the explicit action path.
	response := h.Get("/crud")
	h.AssertStatus(response, http.StatusForbidden)
	if got := h.Location(response); got != "" {
		t.Errorf("expected no Location header, got %q", got)
	}
	if got := h.SessionUsername(response); got != "" {
		t.Errorf("expected no username in the session, got %q", got)
	}
	h.AssertForbiddenBody(h.Markup(response))
}

func TestTheAdministratorIsForbiddenOnCrudIndex(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	// The administrator passes every Profile check elsewhere, but CRUD.index() forbids before any check.
	response := h.Get("/crud/index")
	h.AssertStatus(response, http.StatusForbidden)
	if got := h.SessionUsername(response); got != "admin@domain.com" {
		t.Errorf("session username: got %q", got)
	}

	body := h.Markup(response)
	h.AssertForbiddenBody(body)
	// the flash the login POST left is consumed by this request and rendered as an alert
	h.AssertSuccessAlert("Welcome back Admin !", body)
}

func TestAReplyerIsForbiddenOnCrudIndex(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("bob@domain.com", "secret")

	response := h.Get("/crud/index")
	h.AssertStatus(response, http.StatusForbidden)
	if got := h.SessionUsername(response); got != "bob@domain.com" {
		t.Errorf("session username: got %q", got)
	}

	body := h.Markup(response)
	h.AssertContains(crudForbiddenTitle, body)
	h.AssertForbiddenBody(body)
	h.AssertSuccessAlert("Welcome back Bob !", body)
}

func TestAnonymousVisitorIsSentToLoginFromTheRootOfTheAdminMount(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()

	withSlash := h.Get("/admin/")
	h.AssertStatus(withSlash, http.StatusFound)
	h.AssertLocation(withSlash, "/login")
	h.AssertFlashValue(withSlash, "url", "/admin/")
	if got := h.SessionUsername(h.Get("/")); got != "" {
		t.Errorf("GET / must carry no username, got %q", got)
	}

	h.ClearCookies()
	withoutSlash := h.Get("/admin")
	h.AssertStatus(withoutSlash, http.StatusFound)
	h.AssertLocation(withoutSlash, "/login")
	h.AssertFlashValue(withoutSlash, "url", "/admin")
}

func TestTheRootOfTheAdminMountListsTheSevenObjectTypesTheAdminControllersExpose(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	response := h.Get("/admin/")
	h.AssertStatus(response, http.StatusOK)
	h.AssertHeader(response, "Content-Type", contentType)
	if got := h.SessionUsername(response); got != "admin@domain.com" {
		t.Errorf("session username: got %q", got)
	}

	body := h.Markup(response)
	h.AssertContains("<title>Administration</title>", body)
	h.AssertContains(crudHeader, body)
	h.AssertContains(`<div class="crudFlash flashSuccess"> Welcome back Admin ! </div>`, body)
	h.AssertContains("<h2>Choose the object to edit</h2>", body)
	for _, entry := range crudTypeRows {
		h.AssertContains(entry.row(), body)
	}
	h.AssertContains(`<div id="crudFooter"> Generated by the Play CRUD module. `+
		`<a href="https://www.playframework.com/documentation/1.1/crud">Learn how to customize it !</a> </div>`, body)
	// CRUD/index.html is the module template, so it does not extend main.html and prints no page header
	h.AssertNotContains("You don't have the permission to access this page.", body)
}

func TestTheRootOfTheAdminMountWithoutTheTrailingSlashAnswersTheSamePage(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	response := h.Get("/admin")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)
	h.AssertContains("<title>Administration</title>", body)
	h.AssertContains("<h2>Choose the object to edit</h2>", body)
}

func TestTheListPageOfARealObjectTypeIsStillReachable(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	// consumes the login flash, so the list page fetched next renders no flash box at all
	h.AssertStatus(h.Get("/admin/adminusers"), http.StatusOK)

	response := h.Get("/admin/adminusers")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)
	h.AssertContains(crudHeader, body)
	h.AssertNotContains(`<div class="crudFlash`, body)
	h.AssertContains(`<div id="crudBreadcrumb"> <ul> <li><a href="/admin/">Home</a></li> `+
		`<li>&gt; <a href="/admin/adminusers">AdminUsers</a></li> </ul> </div>`, body)
}

// crudTypeRow is one chooser entry, and crudTypeRows are the seven types the module lists, in the order
// CRUD.types() emits: the admin controllers in alphabetical order of their controller names.
type crudTypeRow struct {
	url  string
	name string
}

var crudTypeRows = []crudTypeRow{
	{"adminattachments", "AdminAttachments"},
	{"admincategories", "AdminCategories"},
	{"adminforums", "AdminForums"},
	{"adminpermissions", "AdminPermissions"},
	{"admintopics", "AdminTopics"},
	{"adminusers", "AdminUsers"},
	{"adminusergroups", "AdminUserGroups"},
}

// row is Java's verbatim needle for one chooser row, the module's markup collapsed to one space.
func (e crudTypeRow) row() string {
	return `<tr> <td> <a href="/admin/` + e.url + `">` + e.name + `</a> </td> ` +
		`<td class="crudNew" > <a href="/admin/` + e.url + `/new">Add</a> </td> </tr>`
}
