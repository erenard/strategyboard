// Package crud is the Go replacement for the Play CRUD module mounted at /admin
// (tools/play-1.7.1/modules/crud/app/controllers/CRUD.java). The seven admin controllers of the Java
// app are bare "@CRUD.For(Entity)" subclasses, so the module supplied every action and every field:
// the descriptors in entities.go are that reflection, written out.
//
// What the module does and what this does differently:
//
//	Play                                Go
//	/index() on controllers.CRUD        never reached: the module's route file expands `GET /?` once per
//	                                    type before its plain `GET /`, so /admin and /admin/ run the
//	                                    first admin controller's index and render CRUD/index.html
//	                                    (golden admin-chooser).
//	/{type}/{id}/{field}              no entity has a binary field: 404 instead of Play's
//	                                    NoSuchFieldException 500.
//	/{type}/{id}/edit                 CRUD has no edit action, and `{id}/{field}` is the earlier route:
//	                                    Play 500s with NoSuchFieldException (golden admin-users-edit).
//	                                    Go registers no /edit route, so the same path lands on
//	                                    Attachment and answers 404.
//	AdminCategories list.html         asks for 'description' and 'forums', neither of which Category
//	                                    exposes: Play 500s (golden admin-categories-list). Go renders
//	                                    an empty description cell and the forum list text.
//	Binder + validation.valid()       explicit parsing of the posted object.* parameters, with the same
//	                                    annotations the entities carry (@Required, @Email, @MaxSize).
package crud

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"

	"strategyboard/internal/i18n"
	"strategyboard/internal/views"
	"strategyboard/internal/web"
)

// Field kinds, matching CRUD.ObjectField.ObjectField(). unknown is a @OneToMany collection Play keeps
// in the field list but renders as an empty div (probe category-show prints crud_unknown for forums).
const (
	KindText     = "text"
	KindLongText = "longtext"
	KindNumber   = "number"
	KindDate     = "date"
	KindBoolean  = "boolean"
	KindRelation = "relation"
	KindUnknown  = "unknown"
)

// Field is one editable property: CRUD.ObjectField minus the reflection.
type Field struct {
	// Name is the property name, which is also the label the field tag prints.
	Name string
	Kind string
	// Column is the database column: the property name, or the property plus "_id" for a relation
	// (Hibernate's legacy naming, see internal/models). Empty for a KindUnknown field.
	Column string
	// RelTable is the table a relation points at, used to label the cell of a list column and to build
	// the option list.
	RelTable string
	// Required is @Required. On a relation it decides (Please select a value) versus (None).
	Required bool
	// MaxSize is @MaxSize, 0 when the property carries none. Above 100 the text becomes longtext.
	MaxSize int
	// Email is @Email.
	Email bool
	// Choices lists the rows a relation offers: every row of the related table, ordered by id, labeled
	// with that row's toString(). Play's Model$Choices runs "select object from <Class>" once per
	// property, so the select really does list all 1559 users.
	Choices func(db *gorm.DB) ([]views.CrudChoice, error)
}

// Entity is CRUD.ObjectType: the admin controller name, the entity it edits, and its field list.
type Entity struct {
	// Name is type.name (the controller class's simple name), ModelName the entity's simple name.
	Name           string
	ModelName      string
	ControllerName string
	// Table is the Pascal table name of the entity.
	Table string
	// ListFields is the overridden #{crud.table fields:[…]} list, nil when the page uses the module's
	// default single column.
	ListFields []string
	Fields     []Field
	// Defaults are the field initializers of a new object (User.active = Boolean.TRUE), which the blank
	// form shows. Keyed by property name.
	Defaults map[string]any
	// Label builds the text the breadcrumb and the default table column print. Play calls toString() on
	// the entity; rows that need a joined name (Attachment, Permission) resolve it here.
	Label func(db *gorm.DB, row map[string]any) string
	// LabelProperty is the property toString() reads (Category, Forum, User and UserGroup print name).
	// bind() re-computes the label from a posted value, because Play's breadcrumb prints toString() of
	// the object Binder just mutated: a rejected save shows the name the form sent, not the stored one.
	LabelProperty string
	// Cells covers a list column the entity has no field for. Category asks for 'description' and
	// 'forums', neither of which is a property.
	Cells map[string]func(db *gorm.DB, row map[string]any) string
}

// Object is what show() and blank() render: the key, the text the breadcrumb prints, and the stored
// value of every field.
type Object struct {
	ID    int64
	Label string
	Text  map[string]string
	Bool  map[string]bool
	Key   map[string]int64
}

// newObject is CRUD.blank()'s "constructor.newInstance()": defaults only, no id.
func (e *Entity) newObject() *Object {
	object := &Object{
		Text: map[string]string{},
		Bool: map[string]bool{},
		Key:  map[string]int64{},
	}
	object.Text["id"] = ""
	for _, f := range e.Fields {
		switch v := e.Defaults[f.Name].(type) {
		case bool:
			object.Bool[f.Name] = v
		case int:
			object.Text[f.Name] = strconv.Itoa(v)
		case int32:
			object.Text[f.Name] = strconv.FormatInt(int64(v), 10)
		case int64:
			object.Text[f.Name] = strconv.FormatInt(v, 10)
		case string:
			object.Text[f.Name] = v
		}
	}
	return object
}

// Values is the posted form, keyed by the Play parameter name ("object.email"). Play's Params keeps
// every value of a repeated key, which is how the boolean checkbox/hidden pair works: the checkbox
// comes first, so a checked box is "true" and an unchecked one only has the hidden "false".
type Values struct {
	params map[string][]string
}

// ValuesFrom reads the form of an Echo request. Multipart uploads are parsed first, because the
// module's form is enctype="multipart/form-data".
func ValuesFrom(e echo.Context) Values {
	v := Values{params: map[string][]string{}}
	if form, err := e.FormParams(); err == nil {
		for key, list := range form {
			v.params[key] = list
		}
	}
	return v
}

// Text is params[field.name]: the first posted value, "" when the field was not posted.
func (v Values) Text(name string) string {
	list := v.params[name]
	if len(list) == 0 {
		return ""
	}
	return list[0]
}

// Posted is whether the parameter appeared at all, which is what Groovy's truthiness of
// params[field.name] decides for a checkbox.
func (v Values) Posted(name string) bool {
	return len(v.params[name]) > 0
}

// Bool is the boolean pair: true when the checkbox posted "true".
func (v Values) Bool(name string) bool {
	return v.Text(name) == "true"
}

// Key is a relation's posted key, and whether a key was posted at all.
func (v Values) Key(name string) (int64, bool) {
	raw := v.Text(name)
	if raw == "" {
		return 0, false
	}
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, false
	}
	return id, true
}

// Handler holds what the module read from configuration: crud.pageSize.
type Handler struct {
	DB       *gorm.DB
	PageSize int
}

// entityOf finds the descriptor for a controller name ("adminforums"). The pointer is into the
// Entities slice, so it stays valid for the life of the process.
func (h *Handler) entityOf(name string) (*Entity, bool) {
	for i := range Entities {
		if Entities[i].ControllerName == name {
			return &Entities[i], true
		}
	}
	return nil, false
}

// Index is CRUD.index(). The module forbids only when the action's controller is controllers.CRUD
// itself, and /admin never is: the module's route file expands `GET /?` once per type before its plain
// `GET /`, so /admin and /admin/ (the pattern makes the trailing slash optional) land on the first
// admin controller and render the chooser — golden admin-chooser pins that page. Rows follow CRUD's own
// order, ObjectType.compareTo, which compares modelName: AdminUsers precedes AdminUserGroups.
func (h *Handler) Index(ctx *web.Ctx) error {
	rows := make([]views.CrudIndexRow, 0, len(Entities))
	for _, entity := range Entities {
		base := "/admin/" + entity.ControllerName
		rows = append(rows, views.CrudIndexRow{
			TypeName:  entity.Name,
			ModelName: entity.ModelName,
			ListHref:  base,
			BlankHref: base + "/new",
		})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].ModelName < rows[j].ModelName })
	return web.Render(views.CrudIndexPage(views.CrudIndexData{Ctx: ctx, Rows: rows}))
}

// List is CRUD.list(): page 1 when asked for less, then the filtered rows, the counts, and the
// module's list.html.
func (h *Handler) List(ctx *web.Ctx, entity *Entity) error {
	page := ctx.Page()
	if page < 1 {
		page = 1
	}
	search := ctx.QueryParam("search")
	orderBy := ctx.QueryParam("orderBy")
	order := strings.ToUpper(ctx.QueryParam("order"))
	rows, count, err := h.listRows(entity, search, entity.ListFields, orderBy, order, page)
	if err != nil {
		return err
	}
	total, err := h.totalCount(entity)
	if err != nil {
		return err
	}
	base := "/admin/" + entity.ControllerName
	return web.Render(views.CrudListPage(views.CrudListData{
		Ctx:       ctx,
		TypeName:  entity.Name,
		ModelName: entity.ModelName,
		ListHref:  base,
		Search:    search,
		Columns:   entity.ListFields,
		OrderBy:   orderBy,
		Order:     order,
		Rows:      rows,
		Count:     count,
		Total:     total,
		Page:      page,
		PageSize:  h.PageSize,
		NewHref:   base + "/new",
	}))
}

// Show is CRUD.show(): the edit form of one object, 404 when the id has no row.
func (h *Handler) Show(ctx *web.Ctx, entity *Entity, id int64) error {
	object, err := h.find(entity, id)
	if err != nil {
		return err
	}
	if object == nil {
		return web.NotFound("No object found for id " + strconv.FormatInt(id, 10))
	}
	return web.Render(views.CrudFormPage(h.formPage(ctx, entity, object, false, nil, "")))
}

// Blank is CRUD.blank(): the creation form, every field at the entity's own initializer.
func (h *Handler) Blank(ctx *web.Ctx, entity *Entity) error {
	return web.Render(views.CrudFormPage(h.formPage(ctx, entity, entity.newObject(), true, nil, "")))
}

// Save is CRUD.save(): bind, validate, store, then redirect. Play renders the show page again with
// renderArgs' error when validation fails.
func (h *Handler) Save(ctx *web.Ctx, entity *Entity, id int64) error {
	object, err := h.find(entity, id)
	if err != nil {
		return err
	}
	if object == nil {
		return web.NotFound("No object found for id " + strconv.FormatInt(id, 10))
	}
	values := ValuesFrom(ctx.Echo)
	fields, failed := h.bind(entity, object, values)
	if failed {
		return web.Render(views.CrudFormPage(h.formPage(ctx, entity, object, false, fields, i18n.Get("crud.hasErrors"))))
	}
	if err := h.update(entity, id, values); err != nil {
		return err
	}
	ctx.Success(i18n.T("crud.saved", entity.ModelName))
	if values.Text("_save") != "" {
		return web.Redirect("/admin/" + entity.ControllerName)
	}
	return web.Redirect("/admin/" + entity.ControllerName + "/" + strconv.FormatInt(id, 10))
}

// Create is CRUD.create(). _save goes to the list, _saveAndAddAnother back to the blank form.
func (h *Handler) Create(ctx *web.Ctx, entity *Entity) error {
	values := ValuesFrom(ctx.Echo)
	object := entity.newObject()
	fields, failed := h.bind(entity, object, values)
	if failed {
		return web.Render(views.CrudFormPage(h.formPage(ctx, entity, object, true, fields, i18n.Get("crud.hasErrors"))))
	}
	id, err := h.insert(entity, object)
	if err != nil {
		return err
	}
	ctx.Success(i18n.T("crud.created", entity.ModelName))
	base := "/admin/" + entity.ControllerName
	if values.Text("_save") != "" {
		return web.Redirect(base)
	}
	if values.Text("_saveAndAddAnother") != "" {
		return web.Redirect(base + "/new")
	}
	return web.Redirect(base + "/" + strconv.FormatInt(id, 10))
}

// Delete is CRUD.delete(): the row is removed, and a failure flashes the module's error and goes back
// to the show page. Play catches any exception from object._delete(), which for these entities means
// a foreign key still pointing at the row.
func (h *Handler) Delete(ctx *web.Ctx, entity *Entity, id int64) error {
	object, err := h.find(entity, id)
	if err != nil {
		return err
	}
	if object == nil {
		return web.NotFound("No object found for id " + strconv.FormatInt(id, 10))
	}
	if err := h.DeleteRow(entity, id); err != nil {
		ctx.Error(i18n.T("crud.delete.error", entity.ModelName))
		return web.Redirect("/admin/" + entity.ControllerName + "/" + strconv.FormatInt(id, 10))
	}
	ctx.Success(i18n.T("crud.deleted", entity.ModelName))
	return web.Redirect("/admin/" + entity.ControllerName)
}

// Attachment is CRUD.attachment(). No entity of this application has a binary field, so nothing is
// ever served: Play raised NoSuchFieldException (a 500), and the answer here is the 404 page.
func (h *Handler) Attachment(ctx *web.Ctx, entity *Entity, id int64, field string) error {
	return web.NotFound("No attachment named " + field)
}

// Dispatch is the POST handler for /admin/{name} and /admin/{name}/{id}. Play's routes separate
// create/save/delete by method, and the delete form posts with ?x-http-method-override=DELETE, which
// Router honours; the override is what decides between save and delete here.
func (h *Handler) Dispatch(ctx *web.Ctx, name string, id int64) error {
	entity, ok := h.entityOf(name)
	if !ok {
		return web.NotFound("No admin controller named " + name)
	}
	if ctx.QueryParam("x-http-method-override") == "DELETE" {
		return h.Delete(ctx, entity, id)
	}
	if id == 0 {
		return h.Create(ctx, entity)
	}
	return h.Save(ctx, entity, id)
}

// Get is the GET handler for /admin/{name} and /admin/{name}/{id}: list, show, blank, and the dead
// attachment route.
func (h *Handler) Get(ctx *web.Ctx, name string, id int64, field string) error {
	entity, ok := h.entityOf(name)
	if !ok {
		return web.NotFound("No admin controller named " + name)
	}
	switch {
	case field != "":
		return h.Attachment(ctx, entity, id, field)
	case id == 0:
		return h.List(ctx, entity)
	default:
		return h.Show(ctx, entity, id)
	}
}

// BlankRoute is the GET /admin/{name}/new action.
func (h *Handler) BlankRoute(ctx *web.Ctx, name string) error {
	entity, ok := h.entityOf(name)
	if !ok {
		return web.NotFound("No admin controller named " + name)
	}
	return h.Blank(ctx, entity)
}

// formPage assembles the show/blank view: the breadcrumb, the field list, and the delete form on show.
func (h *Handler) formPage(ctx *web.Ctx, entity *Entity, object *Object, blank bool, fields []views.CrudFieldView, errs string) views.CrudFormData {
	base := "/admin/" + entity.ControllerName
	data := views.CrudFormData{
		Ctx:        ctx,
		TypeName:   entity.Name,
		ModelName:  entity.ModelName,
		Blank:      blank,
		ListHref:   base,
		SaveHref:   base,
		Error:      errs,
		AddAnother: blank,
	}
	if blank {
		data.BlankHref = base + "/new"
	} else {
		data.Object = object.Label
		data.ObjectHref = base + "/" + strconv.FormatInt(object.ID, 10)
		data.SaveHref = base + "/" + strconv.FormatInt(object.ID, 10)
		data.DeleteHref = data.SaveHref + "?x-http-method-override=DELETE"
	}
	if fields == nil {
		fields = h.fields(entity, object, nil)
	}
	data.Fields = fields
	return data
}

// fields renders every field of the entity. The value follows Play's field tags exactly: the posted
// value when it is non-empty, the stored value otherwise, and nothing when the field failed
// validation.required (textField's ?: chain, and Groovy reads "" as false).
func (h *Handler) fields(entity *Entity, object *Object, posted *Values) []views.CrudFieldView {
	out := make([]views.CrudFieldView, 0, len(entity.Fields))
	for _, f := range entity.Fields {
		view := views.CrudFieldView{
			Name:       f.Name,
			Kind:       f.Kind,
			ID:         "object_" + f.Name,
			InputName:  "object." + f.Name,
			Required:   f.Required,
			ErrorClass: "",
			Help:       helpText(f),
		}
		switch f.Kind {
		case KindRelation:
			view.InputName = "object." + f.Name + ".id"
			key := object.Key[f.Name]
			if posted != nil && posted.Posted(view.InputName) {
				if k, ok := posted.Key(view.InputName); ok {
					key = k
				}
			}
			view.Value = strconv.FormatInt(key, 10)
			choices, err := f.Choices(h.DB)
			if err != nil {
				return nil
			}
			for i := range choices {
				choices[i].Selected = choices[i].Key == strconv.FormatInt(key, 10)
			}
			view.Choices = choices
		case KindBoolean:
			checked := object.Bool[f.Name]
			if posted != nil && posted.Posted(view.InputName) {
				checked = posted.Bool(view.InputName)
			}
			view.Checked = checked
		case KindDate:
			// dateField prints _value?.format() only: the posted value is never echoed back.
			view.Value = object.Text[f.Name]
		case KindUnknown:
		default:
			value := object.Text[f.Name]
			if posted != nil {
				if raw := posted.Text(view.InputName); raw != "" {
					value = raw
				}
			}
			view.Value = value
		}
		out = append(out, view)
	}
	return out
}

// bind mirrors Binder.bindBean + validation.valid(object). Posted values are reflected into the object
// first, because Play renders the bound object on the error path: a date field shows the date that was
// posted, and a relation shows the posted key.
//
// A parameter that is absent from the body leaves the property alone - Binder binds only the parameters
// it received - so on save() an unposted field keeps the value read from the row, and a create() keeps
// the entity's own initializer. An empty value is a real parameter: the placeholder option of a relation
// posts object.category.id="" and Binder resolves it to null, which clears the loaded value.
func (h *Handler) bind(entity *Entity, object *Object, values Values) ([]views.CrudFieldView, bool) {
	for _, f := range entity.Fields {
		name := "object." + f.Name
		if f.Kind == KindRelation {
			name += ".id"
		}
		if !values.Posted(name) {
			continue
		}
		switch f.Kind {
		case KindRelation:
			key, _ := values.Key(name)
			object.Key[f.Name] = key
		case KindBoolean:
			object.Bool[f.Name] = values.Bool(name)
		case KindDate:
			raw := values.Text(name)
			if raw == "" {
				object.Text[f.Name] = ""
				continue
			}
			if t, err := ParseDate(raw); err == nil {
				object.Text[f.Name] = DateValue(t)
			}
		default:
			object.Text[f.Name] = values.Text(name)
		}
	}
	// The breadcrumb prints object.toString(), which reads the property Binder mutated, so a rejected
	// save shows the name the form posted rather than the stored one.
	if entity.LabelProperty != "" && values.Posted("object."+entity.LabelProperty) {
		object.Label = values.Text("object." + entity.LabelProperty)
	}
	fields := h.fields(entity, object, &values)
	failed := false
	for i, f := range entity.Fields {
		message := validate(f, object, values)
		if message == "" {
			continue
		}
		failed = true
		field := &fields[i]
		field.ErrorClass = "hasError"
		field.Error = message
		// validation.required clears the value and the selection (textField's ?: chain, and
		// relationField's "if(field.error?.message != 'validation.required')").
		if message == i18n.Get("validation.required") {
			field.Value = ""
			field.Checked = false
			for j := range field.Choices {
				field.Choices[j].Selected = false
			}
		}
	}
	return fields, failed
}

// validate is validation.valid() plus the rejection Binder adds for a value it cannot parse. It reads the
// bound object, not the form: on save() an unposted @Required property still holds the row's value, so
// CrudAdminForumsTest's saveWithoutTheDisplayOrder passes validation, while on create() the same property
// holds the entity's initializer (or null) and is reported.
//
// A posted value Binder could not turn into a number or a date is reported as validation.invalid and
// leaves the property untouched, exactly as Binder.bind's failure does.
func validate(f Field, object *Object, values Values) string {
	// object's maps are keyed by the property name; the form parameter carries the object. prefix.
	param := "object." + f.Name
	if f.Kind == KindRelation {
		param += ".id"
	}
	switch f.Kind {
	case KindUnknown, KindBoolean:
		return ""
	case KindRelation:
		if f.Required && object.Key[f.Name] == 0 {
			return i18n.Get("validation.required")
		}
		return ""
	case KindNumber:
		if values.Posted(param) {
			if raw := values.Text(param); raw != "" {
				if _, err := strconv.ParseInt(raw, 10, 64); err != nil {
					return i18n.Get("validation.invalid")
				}
			}
		}
		if object.Text[f.Name] == "" {
			if f.Required {
				return i18n.Get("validation.required")
			}
			return ""
		}
		if _, err := strconv.ParseInt(object.Text[f.Name], 10, 64); err != nil {
			return i18n.Get("validation.invalid")
		}
		return ""
	case KindDate:
		if values.Posted(param) {
			if raw := values.Text(param); raw != "" {
				if _, err := ParseDate(raw); err != nil {
					return i18n.Get("validation.invalid")
				}
			}
		}
		if object.Text[f.Name] == "" {
			if f.Required {
				return i18n.Get("validation.required")
			}
			return ""
		}
		if _, err := ParseDate(object.Text[f.Name]); err != nil {
			return i18n.Get("validation.invalid")
		}
		return ""
	default:
		raw := object.Text[f.Name]
		if raw == "" {
			if f.Required {
				return i18n.Get("validation.required")
			}
			return ""
		}
		if f.Email && !strings.Contains(raw, "@") {
			return i18n.Get("validation.email")
		}
		if f.MaxSize > 0 && len([]rune(raw)) > f.MaxSize {
			// Validation.Error.message() puts the field name at args[0] and the check's variables after
			// it, so "Maximum size is %2$d" reads the size as the second argument.
			return i18n.T("validation.maxSize", f.Name, f.MaxSize)
		}
		return ""
	}
}

// helpText is the crudHelp span: the type hint first (&{am}), then one line per validator annotation in
// the order Validation.getValidators() returns them, which is the declaration order on the entity.
func helpText(f Field) string {
	lines := []string{}
	switch f.Kind {
	case KindNumber:
		lines = append(lines, i18n.Get("crud.help.numeric"))
	case KindDate:
		lines = append(lines, i18n.T("crud.help.dateformat", DateFormat))
	}
	if f.Email {
		lines = append(lines, i18n.Get("crud.help.email"))
	}
	if f.Required {
		lines = append(lines, i18n.Get("crud.help.required"))
	}
	if f.MaxSize > 0 {
		lines = append(lines, i18n.T("crud.help.maxlength", f.MaxSize))
	}
	return strings.Join(lines, "\n")
}

// DateFormat is play.libs.I18N.getDateFormat() with no date.format key in conf/application.conf:
// "yyyy-MM-dd", which the date field prints and the crud.help.dateformat line names.
const DateFormat = "yyyy-MM-dd"

// dateLayout is Go's equivalent of that pattern.
const dateLayout = "2006-01-02"

// DateValue is the text of a stored date in the form's field, Groovy's Date.format().
func DateValue(t time.Time) string { return t.Format(dateLayout) }

// ParseDate reads the posted value with the same pattern. The @As("yyyy-MM-dd") annotation is what
// Play's Binder uses for date properties, so a value with a clock part is rejected.
func ParseDate(raw string) (time.Time, error) {
	t, err := time.ParseInLocation(dateLayout, raw, time.Local)
	if err != nil {
		return time.Time{}, err
	}
	return t, nil
}

// searchable returns the columns a search matches: the listed fields that are searchable, or every
// searchable field when the list is empty (JPAModelLoader.getSearchQuery()). Only String properties
// are searchable, so AdminTopics and AdminPermissions ignore a search entirely.
func (e *Entity) searchable(fields []string) []string {
	out := []string{}
	for _, f := range e.Fields {
		if f.Kind != KindText && f.Kind != KindLongText {
			continue
		}
		if len(fields) > 0 && !contains(fields, f.Name) {
			continue
		}
		out = append(out, f.Column)
	}
	return out
}

// columnOf maps a property name to its column, which is what an orderBy parameter names.
func (e *Entity) columnOf(name string) (string, bool) {
	for _, f := range e.Fields {
		if f.Name == name {
			if f.Kind == KindUnknown {
				return "", false
			}
			return f.Column, true
		}
	}
	return "", false
}

func contains(list []string, value string) bool {
	for _, v := range list {
		if v == value {
			return true
		}
	}
	return false
}
