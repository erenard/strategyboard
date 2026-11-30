// The CRUD list-template suite: test/CrudAdminPagesTest.java.
//
// app/views/admin/AdminForums/list.html and app/views/admin/AdminCategories/list.html are the two CRUD list
// templates the application overrides, and they differ from the module's default in the column list passed
// to #{crud.table}: ['name', 'description'] for a forum, ['name', 'description', 'forums'] for a category.
// The module mounts its routes at /admin, so GET /admin/{controllerName} reaches {controller}.list; both
// controllers are @With(Secure.class) + @Check(Profile.ADMINISTRATOR).
//
// The Java suite could not reach AdminCategories.list with a request: the table tag reads
// type.getField(field).type for every field after the first, and models.forum.Category has no description,
// so Play raised "Cannot get property 'type' on null object" and answered 500 (golden admin-categories-list
// pins that page). Its markup was then produced by a direct render driven by TemplateStandIns, which
// supplies the missing descriptor. internal/views/crud.templ keeps the same three columns and prints an
// empty cell for the missing description, so Go answers 200 and every case below is a real request: that
// deviation is recorded in MIGRATION_PLAN.md.
//
// The Java suite's last case, the CRUD index page, is ported in crudindex_test.go as
// TestTheRootOfTheAdminMountListsTheSevenObjectTypesTheAdminControllersExpose.
//
// The links of a sorted or searched list carry their parameters in the order tags/crud/table.html and
// tags/crud/pagination.html add them (search, orderBy, order, and page, search, orderBy, order). Play's
// reverse routing iterates its argument map, so its rendered links came out in another order
// (orderBy=name&search=Main&page=1&order=DESC). Only the parameter set carries meaning, so Go's order is
// asserted here and recorded as a deviation in MIGRATION_PLAN.md.
package suites_test

import (
	"fmt"
	"net/http"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// ~~~~~~~~~~~~ admin/AdminForums/list.html

func TestAdminForumsListPageListsTheForumsWithTwoFields(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	response := h.Get("/admin/adminforums")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertContains(`<div id="crudList" class="AdminForums">`, body)
	h.AssertContains(`<h2 id="crudListTitle">AdminForums</h2>`, body)
	h.AssertContains(`<div id="crudListSearch">`, body)
	h.AssertContains(`<div id="crudListTable">`, body)
	h.AssertContains(`<div id="crudListPagination">`, body)
	h.AssertContains(`<p id="crudListAdd"> <a href="/admin/adminforums/new">Add Forum</a> </p>`, body)
	h.AssertCrudFooter(body)

	// #{crud.table fields:['name', 'description']}: name is the first column and links to show(id)
	h.AssertCrudNameAndDescriptionTableHead(body, "/admin/adminforums")
	h.AssertNotContains(`<th> <a class="" href="/admin/adminforums?orderBy=forums&order=ASC"> forums </a> </th>`, body)

	// the five fixture forums, in the odd/even rows the table tag writes
	h.AssertCrudForumListRow(body, "odd", "/admin/adminforums/1", "mainForum1", "Main forum 1 description")
	h.AssertCrudForumListRow(body, "even", "/admin/adminforums/2", "mainForum2", "Main forum 2 description")
	h.AssertCrudForumListRow(body, "odd", "/admin/adminforums/3", "modoForum1", "Moderators forum 1 description")
	h.AssertCrudForumListRow(body, "even", "/admin/adminforums/4", "modoForum2", "Moderators forum 2 description")
	h.AssertCrudForumListRow(body, "odd", "/admin/adminforums/5", "Home Page", "News, shown on the home page")

	// 5 objects, fewer than crud.pageSize -> #{crud.pagination} writes no page list
	h.AssertCrudRowCount(body, 5, "AdminForums")
	h.AssertNotContains(`<p class="crudPages">`, body)

	// CRUD/layout.html has its own header, so no main.html nav bar appears on this page
	h.AssertCrudHeader(body)
	h.AssertCrudListBreadcrumb(body, "adminforums", "AdminForums")
	h.AssertNotContains(`<li><a href="/">News</a></li>`, body)
}

func TestAdminForumsListPageSearchesAndShowsTheTotalSizeLink(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	response := h.Get("/admin/adminforums?search=main&searchFields=name+description")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	// #{crud.search} fills the box with the keyword and adds the total link because it is set
	h.AssertContains(`<input type="text" name="search" value="main" /> <input type="submit" value="Search" /> `+
		`(<a href="/admin/adminforums">5 total</a>)`, body)
	// the search keeps the orderBy links of the table head
	h.AssertContains(`<th> <a class="" href="/admin/adminforums?search=main&orderBy=name&order=ASC"> name </a> </th>`, body)
	// the filtered count is the count line, the whole table is the total link
	h.AssertCrudRowCount(body, 2, "AdminForums")
	h.AssertCrudForumListRow(body, "odd", "/admin/adminforums/1", "mainForum1", "Main forum 1 description")
	h.AssertCrudForumListRow(body, "even", "/admin/adminforums/2", "mainForum2", "Main forum 2 description")
	h.AssertNotContains("modoForum1", body)
}

func TestAdminForumsListPageMarksTheSortedColumnAndListsNothingOnAFarPage(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	response := h.Get("/admin/adminforums?orderBy=name&order=DESC&page=2")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	// orderBy == name and order == DESC -> the table tag writes crudSortedDesc and the link asks for ASC
	h.AssertCrudNameSortedTableHead(body, "/admin/adminforums", "")
	// page 2 of 5 objects with pageSize 30 -> #{list objects} renders no row but the head stays
	h.AssertContains(`<thead> <tr>`, body)
	h.AssertNotContains(`<tr class="odd">`, body)
	h.AssertNotContains(`<tr class="even">`, body)
	h.AssertCrudRowCount(body, 5, "AdminForums")
}

// ~~~~~~~~~~~~ admin/AdminCategories/list.html

// Play answered 500 here: #{crud.table} reads the descriptor of "description", which the entity does not
// have. Go renders the column empty, so the page is readable and the assertions below are made on a real
// response instead of the Java suite's direct render.
func TestAdminCategoriesListPageIsRenderedAlthoughTheEntityHasNoDescription(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	response := h.Get("/admin/admincategories")
	h.AssertStatus(response, http.StatusOK)
	body := h.Markup(response)

	h.AssertContains(`<div id="crudList" class="AdminCategories">`, body)
	h.AssertContains(`<th> <a class="" href="/admin/admincategories?orderBy=description&order=ASC"> description </a> </th>`, body)
	h.AssertNotContains("Cannot get property", body)
}

func TestAdminCategoriesListPageListsTheThreeFieldsOfTheTable(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	body := h.Markup(h.Get("/admin/admincategories"))

	// CRUD/layout.html breadcrumbs, which name the type the render arguments carry
	h.AssertCrudListBreadcrumb(body, "admincategories", "AdminCategories")
	h.AssertContains(`<div id="crudList" class="AdminCategories">`, body)
	h.AssertContains(`<h2 id="crudListTitle">AdminCategories</h2>`, body)
	h.AssertCrudSearchForm(body, "/admin/admincategories")
	h.AssertCrudAddLink(body, "/admin/admincategories", "Category")
	h.AssertCrudFooter(body)

	// the three fields of the overridden template, none of them sorted by default
	h.AssertCrudCategoryTableHead(body, "/admin/admincategories", "", false)

	// the entity has no description, so that cell is empty; the forums cell lists the forum names by id
	h.AssertCrudCategoryListRow(body, "odd", "/admin/admincategories/1", "Moderators Category", "",
		"[modoForum1, modoForum2]")
	h.AssertCrudCategoryListRow(body, "even", "/admin/admincategories/2", "Main Category", "",
		"[mainForum1, mainForum2, Home Page]")
	h.AssertCrudRowCount(body, 2, "AdminCategories")
	h.AssertNotContains(`<p class="crudPages">`, body)
}

// 31 matching rows over crud.pageSize (30) -> two pages, and the caller is on the second one. The Java
// suite passed synthetic rows to the template; Go inserts the rows it needs, every one of them named so
// that the keyword "Main" keeps it.
func TestAdminCategoriesListPageSearchesAndPaginatesAndMarksTheSortedColumn(t *testing.T) {
	h := apptest.New(t)
	h.ClearCookies()
	h.Login("admin@domain.com", "secret")

	for i := 1; i <= 30; i++ {
		insert(t, h.DB, &models.Category{Name: fmt.Sprintf("Main annex %02d", i)})
	}

	body := h.Markup(h.Get("/admin/admincategories?search=Main&orderBy=name&order=DESC&page=2"))

	h.AssertContains(`<input type="text" name="search" value="Main" /> <input type="submit" value="Search" /> `+
		`(<a href="/admin/admincategories">32 total</a>)`, body)
	h.AssertCrudCategoryTableHead(body, "/admin/admincategories", "Main", true)
	// 31 rows match the keyword out of the 32 the table holds
	h.AssertCrudRowCount(body, 31, "AdminCategories")

	// #{crud.pagination}: the active page is a <strong>, the others are links, plus a previous link
	h.AssertContains(`<span class="previous"> <a href="/admin/admincategories?page=1&search=Main&orderBy=name&order=DESC" >« Previous</a> </span>`, body)
	h.AssertContains(`<span class="page"> <a href="/admin/admincategories?page=1&search=Main&orderBy=name&order=DESC" >1</a> </span>`, body)
	h.AssertContains(`<span class="page"> <strong>2</strong> </span>`, body)

	// Descending by name compares in the table's case-insensitive collation, so "Main Category" leads and
	// the last row of the window is the alphabetically smallest annex, which lands on page 2.
	h.AssertCrudCategoryListRow(body, "odd", "/admin/admincategories/3", "Main annex 01", "", "[]")
	h.AssertNotContains("/admin/admincategories/2", body)
}

// ~~~~~~~~~~~~ the guard of both overridden pages

func TestBothOverriddenCrudListPagesNeedAnAdministrator(t *testing.T) {
	h := apptest.New(t)

	// Nobody logged in: Secure.checkAccess() redirects to /login
	h.ClearCookies()
	response := h.Get("/admin/adminforums")
	h.AssertStatus(response, http.StatusFound)
	h.AssertLocation(response, "/login")

	// A logged-in non-administrator gets errors/403.html (see errorpages_test.go for its content)
	h.ClearCookies()
	h.Login("modo@domain.com", "secret")
	forbiddenForums := h.Get("/admin/adminforums")
	h.AssertStatus(forbiddenForums, http.StatusForbidden)
	h.AssertForbiddenBody(h.Markup(forbiddenForums))

	forbiddenCategories := h.Get("/admin/admincategories")
	h.AssertStatus(forbiddenCategories, http.StatusForbidden)
	h.AssertForbiddenBody(h.Markup(forbiddenCategories))
}
