// The data the CRUD admin pages render. Play's CRUD module builds these from reflection over the
// entity class; the Go controllers build them from the descriptors in internal/crud, which carry the
// same field kinds and order.
package views

import (
	"context"
	"io"

	"github.com/a-h/templ"

	"strategyboard/internal/web"
)

// CrudIndexRow is one row of CRUD/index.html: the type's list link and its Add link.
type CrudIndexRow struct {
	TypeName  string // type.name ("AdminForums")
	ModelName string // type.modelName ("Forum"), the name "Add" refers to
	ListHref  string // /admin/adminforums
	BlankHref string // /admin/adminforums/new
}

// CrudIndexData is CRUD/index.html, the page /admin answers with.
type CrudIndexData struct {
	Ctx  *web.Ctx
	Rows []CrudIndexRow
}

// CrudNav is one line of the #{crud.navigation} tag: Home, then the type, then the object being edited, then New
// on the blank and create actions. The layout prints it only when the action is not index.
type CrudNav struct {
	TypeName   string // type.name, e.g. "AdminForums"
	TypeHref   string // /admin/adminforums
	Object     string // object.toString(), escaped by the component
	ObjectHref string // /admin/adminusers/2
	Blank      bool   // action is blank or create
	BlankHref  string // /admin/adminusers/new
}

// CrudPage is CRUD/layout.html: its own document, crud.css, and no main.html around it.
type CrudPage struct {
	Ctx *web.Ctx
	// Title is the message the page set ("Administration", "Edit User", …).
	Title string
	// Nav is nil for index actions, which print no breadcrumb.
	Nav *CrudNav
	// Error is renderArgs' error ("Please correct errors"). The layout prints it in preference to
	// flash.error, as ${error ?: flash.error} does.
	Error string
	Body  templ.Component
}

// CrudRow is one line of the #{crud.table} body. Href is the show link of the first cell; the other
// cells are plain text, empty for a null value.
type CrudRow struct {
	Href  string
	Cells []string
}

// CrudListData is CRUD/list.html.
type CrudListData struct {
	Ctx *web.Ctx
	// TypeName is type.name: the class of the div, the title, and the single column header.
	// ModelName is type.modelName, which the "Add" link names ("Add Forum", not "Add AdminForums").
	TypeName  string
	ModelName string
	// ListHref is the action of the search form and of every pagination link.
	ListHref string
	// Search is params.search, echoed into the search input.
	Search string
	// Columns is the overridden field list; empty means the single toString column.
	Columns []string
	// OrderBy and Order are the current sort, empty when unsorted.
	OrderBy string
	Order   string
	Rows    []CrudRow
	// Count is the filtered count (crudCount and nbPages); Total is the unfiltered one (the total link).
	Count int64
	Total int64
	Page  int
	// PageSize is crud.pageSize.
	PageSize int
	NewHref  string
}

// CrudChoice is one option of a relation or enum field.
type CrudChoice struct {
	Key      string
	Label    string
	Selected bool
}

// CrudAttachment is the download link and delete checkbox a binary field shows for a stored file.
type CrudAttachment struct {
	Href       string
	Label      string
	DeleteName string
}

// CrudFieldView is one #{crud.form} field.
type CrudFieldView struct {
	// Name is the label text and, for relations, the field name part of the input name.
	Name string
	// Kind is Play's field type: text, longtext, number, date, boolean, relation, password, hidden,
	// enum, binary. It drives both the crud_${type} class and the markup.
	Kind string
	// ID is field.id: the arg with dots turned into underscores, "object_email".
	ID string
	// InputName is what the form posts: "object.email", or "object.group.id" for a relation.
	InputName string
	// Value is the submitted value, or the stored one when the field did not fail validation.
	Value string
	// Checked is the boolean checkbox state.
	Checked bool
	// Choices fills relation and enum selects. Required relations print (Please select a value),
	// optional ones print (None).
	Choices  []CrudChoice
	Required bool
	// Multiple is a to-many relation: the select carries multiple="yes" and a preceding empty hidden
	// input, and prints no (None) option.
	Multiple bool
	// ErrorClass is "hasError" when the field failed validation, "" otherwise.
	ErrorClass string
	// Error is the validation message, printed raw like ${field.error.raw()}.
	Error string
	// Help is the crudHelp text: the type hint plus one line per validator.
	Help string
	// Attachment is set for binary fields holding a file.
	Attachment *CrudAttachment
}

// CrudFormData is CRUD/show.html and CRUD/blank.html: the edit form, its buttons, and the delete form.
type CrudFormData struct {
	Ctx *web.Ctx
	// TypeName is type.name (the class of the div), ModelName the entity name used by button labels.
	TypeName  string
	ModelName string
	// Blank selects crudBlank/crud.blank.title and the third submit button.
	Blank bool
	// ListHref and Object/BlankHref build the breadcrumb.
	ListHref   string
	Object     string
	ObjectHref string
	BlankHref  string
	// SaveHref is /admin/adminusers/{id} for show, /admin/adminusers for blank.
	SaveHref string
	Fields   []CrudFieldView
	// DeleteHref is "" on the blank page: only show.html posts a delete.
	DeleteHref string
	// Error is renderArgs' "Please correct errors", printed when validation failed.
	Error string
	// AddAnother adds the third submit button of blank.html.
	AddAnother bool
}

// crudHref appends query parameters in Play's order, dropping the empty ones: Router.add() skips null
// values, so Play's pagination links carry only the parameters that are actually set.
func crudHref(base string, kv ...crudParam) string {
	query := ""
	for _, p := range kv {
		if p.value == "" {
			continue
		}
		if query != "" {
			query += "&"
		}
		query += p.key + "=" + p.value
	}
	if query == "" {
		return base
	}
	return base + "?" + query
}

// crudParam is one query parameter of a CRUD link.
type crudParam struct {
	key   string
	value string
}

// crudSortLink is the header anchor of tags/crud/table.html: class="${...}", so the attribute is written
// even when the class is empty. crudPageLink is pagination.html's anchor, which has no class attribute.
// Both write the href verbatim: Play's @{list().add('search', ...)} puts a bare "&" in the attribute, and
// templ escapes an href={ ... } expression to "&amp;".
func crudSortLink(class, href string, inner templ.Component) templ.Component {
	return rawAnchor{open: `<a class="` + class + `" href="` + href + `">`, inner: inner}
}

func crudPageLink(href string, inner templ.Component) templ.Component {
	return rawAnchor{open: `<a href="` + href + `">`, inner: inner}
}

// rawAnchor writes an opening tag verbatim, then the inner component. templ escapes attribute
// expressions, so the CRUD links whose href carries a bare "&" are written through it.
type rawAnchor struct {
	open  string
	inner templ.Component
}

func (a rawAnchor) Render(ctx context.Context, w io.Writer) error {
	if _, err := w.Write([]byte(a.open)); err != nil {
		return err
	}
	if err := a.inner.Render(ctx, w); err != nil {
		return err
	}
	_, err := w.Write([]byte("</a>"))
	return err
}

// crudSortClass is the header link class of an overridden column: the sorted column shows
// crudSortedAsc or crudSortedDesc, every other column shows no class at all.
func crudSortClass(orderBy, order, column string) string {
	if orderBy != column {
		return ""
	}
	if order == "DESC" {
		return "crudSortedDesc"
	}
	return "crudSortedAsc"
}

// crudDefaultSortClass is the class of the module's single toString column, which tags/crud/table.html
// derives from _caller.order alone: it never compares orderBy, because the column is not a property.
func crudDefaultSortClass(order string) string {
	if order == "DESC" {
		return "crudSortedDesc"
	}
	return "crudSortedAsc"
}

// crudDefaultSortOrder is the order the single column asks for: ASC when the page is already DESC,
// DESC otherwise (an unsorted page asks for DESC, golden admin-users-list).
func crudDefaultSortOrder(order string) string {
	if order == "DESC" {
		return "ASC"
	}
	return "DESC"
}

// crudSortOrder is the order the header link asks for: DESC only when the column is already ASC.
func crudSortOrder(orderBy, order, column string) string {
	if orderBy == column && order == "ASC" {
		return "DESC"
	}
	return "ASC"
}

// crudFormTitleKey is the message the show and blank pages set as their title.
func crudFormTitleKey(blank bool) string {
	if blank {
		return "crud.blank.title"
	}
	return "crud.show.title"
}

// crudFormDivID and crudFormH2ID are the ids CRUD/blank.html and CRUD/show.html give their blocks.
func crudFormDivID(blank bool) string {
	if blank {
		return "crudBlank"
	}
	return "crudShow"
}

func crudFormH2ID(blank bool) string {
	if blank {
		return "crudBlankTitle"
	}
	return "crudShowTitle"
}

// pageWindow is the pagination state crud/pagination.html computes: the page count from the filtered
// count and crud.pageSize, plus the visible window around the current page.
type pageWindow struct {
	NbPages int
	Start   int
	End     int
}

func crudWindow(count int64, pageSize, page int) pageWindow {
	nbPages := pageOf(count, pageSize)
	start, end := crudPageWindow(page, nbPages)
	return pageWindow{NbPages: nbPages, Start: start, End: end}
}

// crudPageWindow is the #{if} block of crud/pagination.html: a 10-page window around the current
// page, extended when it runs off either end of the range.
func crudPageWindow(page, nbPages int) (start, end int) {
	limit := 10
	start = page - limit/2
	if limit%2 == 0 {
		start++
	}
	end = page + limit/2
	if start < 1 {
		extra := 1 - start
		if end+extra < nbPages {
			end += extra
		} else {
			end = nbPages
		}
		start = 1
	} else if end > nbPages {
		extra := end - nbPages
		if start-extra > 1 {
			start -= extra
		} else {
			start = 1
		}
		end = nbPages
	}
	return start, end
}
