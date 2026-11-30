// The seven admin controllers of app/controllers/admin/, written out. Each one is a bare
//
//	@With(Secure.class) @Check(Profile.ADMINISTRATOR) @CRUD.For(<Entity>.class)
//	class Admin<Entity> extends CRUD {}
//
// so the CRUD module supplied every action and every field from reflection over the entity class
// (CRUD.ObjectType.getFields() over JPAModelLoader.listProperties()). These descriptors are that
// reflection: the field kinds, the declaration order, the annotations, the field initializers a new
// object carries, and the toString() the breadcrumb and the list column print.
//
// Field order is getDeclaredFields() order — the order the fields are declared in
// app/models/forum/<Entity>.java — followed by the inherited ones. The inherited key (Model.id) is
// dropped, because it is @GeneratedValue and ObjectField sets type = null for a generated property.
//
// A @OneToMany collection is not a relation (JPAModelLoader marks only @ManyToOne and a mappedBy-less
// @OneToOne as isRelation), so it stays type "unknown": the field tag renders an empty div, which the
// probe prints as <div class="crudField crud_unknown"> for Category.forums.
package crud

import (
	"database/sql"
	"strconv"
	"strings"

	"gorm.io/gorm"

	"strategyboard/internal/views"
)

// Entities is the crud.types list the module expands for * /admin: one entry per admin controller,
// ordered by controller name (Play sorts crud.types by ObjectType.compareTo, which compares modelName;
// the chooser page is unreachable, so the order only matters to this slice's lookup).
var Entities = []Entity{
	{
		Name:           "AdminAttachments",
		ModelName:      "Attachment",
		ControllerName: "adminattachments",
		Table:          "Attachment",
		Fields: []Field{
			{Name: "post", Kind: KindRelation, Column: "post_id", RelTable: "Post", Choices: keyedChoices("Post")},
			{Name: "message", Kind: KindRelation, Column: "message_id", RelTable: "Message", Choices: keyedChoices("Message")},
			{Name: "user", Kind: KindRelation, Column: "user_id", RelTable: "User", Choices: namedChoices("User")},
			{Name: "mimetype", Kind: KindText, Column: "mimetype"},
			{Name: "description", Kind: KindText, Column: "description"},
			{Name: "downloads", Kind: KindNumber, Column: "downloads"},
			{Name: "filename", Kind: KindText, Column: "filename", Required: true},
			{Name: "at", Kind: KindDate, Column: "at"},
			{Name: "size", Kind: KindNumber, Column: "size"},
			{Name: "realfilename", Kind: KindText, Column: "realfilename", Required: true},
		},
		// Java's toString(): "mimetype:filename - User : <user> - Post : <post> - Message : <message>",
		// where each related object prints its own toString(). The Go row only holds the foreign keys, so
		// the names are resolved here (golden admin-attachments-list pins the text).
		Label: func(db *gorm.DB, row map[string]any) string {
			out := textValue(row["mimetype"]) + ":" + textValue(row["filename"])
			if id := int64Value(row["user_id"]); id != 0 {
				out += " - User : " + labelOf(db, "User", id)
			}
			if id := int64Value(row["post_id"]); id != 0 {
				out += " - Post : " + labelOf(db, "Post", id)
			}
			if id := int64Value(row["message_id"]); id != 0 {
				out += " - Message : " + labelOf(db, "Message", id)
			}
			return out
		},
	},
	{
		Name:           "AdminCategories",
		ModelName:      "Category",
		ControllerName: "admincategories",
		Table:          "Category",
		// app/views/admin/AdminCategories/list.html asks for three columns, and two of them are not
		// properties: Category has no description, and forums is the generated @OneToMany that ObjectField
		// keeps as an unknown field. Play raised NullPointerException: Cannot get property 'type' on null
		// object (golden admin-categories-list is a 500); Go renders the list, with an empty description
		// cell and the forum names in the third one. Recorded as a deviation in MIGRATION_PLAN.md.
		ListFields: []string{"name", "description", "forums"},
		Fields: []Field{
			{Name: "name", Kind: KindText, Column: "name", Required: true, MaxSize: 50},
			{Name: "displayOrder", Kind: KindNumber, Column: "displayOrder", Required: true},
			{Name: "forums", Kind: KindUnknown},
		},
		Label:         nameLabel,
		LabelProperty: "name",
		Cells: map[string]func(*gorm.DB, map[string]any) string{
			"description": func(*gorm.DB, map[string]any) string { return "" },
			"forums":      categoryForums,
		},
	},
	{
		Name:           "AdminForums",
		ModelName:      "Forum",
		ControllerName: "adminforums",
		Table:          "Forum",
		// app/views/admin/AdminForums/list.html overrides the table with two text columns.
		ListFields: []string{"name", "description"},
		Fields: []Field{
			{Name: "name", Kind: KindText, Column: "name", Required: true, MaxSize: 50},
			{Name: "description", Kind: KindLongText, Column: "description", Required: true, MaxSize: 1000},
			{Name: "displayOrder", Kind: KindNumber, Column: "displayOrder", Required: true},
			{Name: "category", Kind: KindRelation, Column: "category_id", RelTable: "Category", Required: true, Choices: namedChoices("Category")},
			{Name: "locked", Kind: KindBoolean, Column: "locked"},
			{Name: "topics", Kind: KindUnknown},
		},
		// Forum.locked = Boolean.FALSE is the field initializer blank() shows.
		Defaults:      map[string]any{"locked": false},
		Label:         nameLabel,
		LabelProperty: "name",
	},
	{
		Name:           "AdminPermissions",
		ModelName:      "Permission",
		ControllerName: "adminpermissions",
		Table:          "Permission",
		// The static final level constants are not fields: ObjectField drops a final property.
		Fields: []Field{
			{Name: "category", Kind: KindRelation, Column: "category_id", RelTable: "Category", Required: true, Choices: namedChoices("Category")},
			{Name: "group", Kind: KindRelation, Column: "group_id", RelTable: "UserGroup", Required: true, Choices: namedChoices("UserGroup")},
			{Name: "accessLevel", Kind: KindNumber, Column: "accessLevel", Required: true},
		},
		// Java's toString(): group.name - accessLevel - category.name, both names joined.
		Label: func(db *gorm.DB, row map[string]any) string {
			return labelOf(db, "UserGroup", int64Value(row["group_id"])) +
				" - " + textValue(row["accessLevel"]) +
				" - " + labelOf(db, "Category", int64Value(row["category_id"]))
		},
	},
	{
		Name:           "AdminTopics",
		ModelName:      "Topic",
		ControllerName: "admintopics",
		Table:          "Topic",
		Fields: []Field{
			{Name: "forum", Kind: KindRelation, Column: "forum_id", RelTable: "Forum", Choices: namedChoices("Forum")},
			{Name: "views", Kind: KindNumber, Column: "views"},
			{Name: "locked", Kind: KindBoolean, Column: "locked"},
			{Name: "hidden", Kind: KindBoolean, Column: "hidden"},
			{Name: "posts", Kind: KindUnknown},
		},
		// views = 0 and the two Boolean.FALSE initializers are what blank() prints (probe topic-new shows
		// value="0" for views and unchecked boxes).
		Defaults: map[string]any{"views": 0, "locked": false, "hidden": false},
		// Topic has no toString(): the enhanced JPABase prints Topic[id].
		Label: keyedLabel("Topic"),
	},
	{
		Name:           "AdminUserGroups",
		ModelName:      "UserGroup",
		ControllerName: "adminusergroups",
		Table:          "UserGroup",
		Fields: []Field{
			{Name: "name", Kind: KindText, Column: "name", Required: true, MaxSize: 50},
			{Name: "description", Kind: KindLongText, Column: "description", MaxSize: 1000},
			{Name: "permissions", Kind: KindUnknown},
			{Name: "admin", Kind: KindBoolean, Column: "admin"},
		},
		Label:         nameLabel,
		LabelProperty: "name",
	},
	{
		Name:           "AdminUsers",
		ModelName:      "User",
		ControllerName: "adminusers",
		Table:          "User",
		Fields: []Field{
			{Name: "email", Kind: KindText, Column: "email", Required: true, Email: true},
			{Name: "passwordHash", Kind: KindText, Column: "passwordHash", Required: true},
			{Name: "name", Kind: KindText, Column: "name", Required: true},
			{Name: "group", Kind: KindRelation, Column: "group_id", RelTable: "UserGroup", Required: true, Choices: namedChoices("UserGroup")},
			{Name: "uuid", Kind: KindText, Column: "uuid"},
			{Name: "confirmed", Kind: KindBoolean, Column: "confirmed"},
			{Name: "active", Kind: KindBoolean, Column: "active"},
		},
		// active = Boolean.TRUE, so the blank form shows the box checked (golden admin-users-new).
		Defaults:      map[string]any{"active": true, "confirmed": false},
		Label:         nameLabel,
		LabelProperty: "name",
	},
}

// nameLabel is the toString() override of Category, Forum, User and UserGroup: it prints the name.
func nameLabel(_ *gorm.DB, row map[string]any) string { return textValue(row["name"]) }

// keyedLabel is the enhanced JPABase toString() of an entity that does not override it: Topic[1].
func keyedLabel(table string) func(*gorm.DB, map[string]any) string {
	return func(_ *gorm.DB, row map[string]any) string {
		return table + "[" + strconv.FormatInt(int64Value(row["id"]), 10) + "]"
	}
}

// labelOf is the text one related object prints: the name for an entity that overrides toString(), the
// enhanced Name[id] for one that does not. A key of 0 is no object, which the tags print as nothing.
func labelOf(db *gorm.DB, table string, id int64) string {
	if id == 0 {
		return ""
	}
	switch table {
	case "Post", "Message", "Topic":
		return table + "[" + strconv.FormatInt(id, 10) + "]"
	}
	var name sql.NullString
	if err := db.Table(table).Select("name").Where("id = ?", id).Scan(&name).Error; err != nil {
		return ""
	}
	return name.String
}

// namedChoices is the option list of a relation to an entity whose toString() prints the name.
// Model$Choices runs "select object from <Class>" per property, so the select really offers every row:
// the User relation lists all 1559 users, and Post all 711 posts.
func namedChoices(table string) func(*gorm.DB) ([]views.CrudChoice, error) {
	return func(db *gorm.DB) ([]views.CrudChoice, error) {
		rows, err := db.Table(table).Select("id, name").Order("id").Rows()
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []views.CrudChoice{}
		for rows.Next() {
			var id int64
			var name sql.NullString
			if err := rows.Scan(&id, &name); err != nil {
				return nil, err
			}
			out = append(out, views.CrudChoice{Key: strconv.FormatInt(id, 10), Label: name.String})
		}
		return out, rows.Err()
	}
}

// keyedChoices is the same list for an entity printed as Name[id]: only the key is read.
func keyedChoices(table string) func(*gorm.DB) ([]views.CrudChoice, error) {
	return func(db *gorm.DB) ([]views.CrudChoice, error) {
		rows, err := db.Table(table).Select("id").Order("id").Rows()
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []views.CrudChoice{}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				return nil, err
			}
			out = append(out, views.CrudChoice{
				Key:   strconv.FormatInt(id, 10),
				Label: table + "[" + strconv.FormatInt(id, 10) + "]",
			})
		}
		return out, rows.Err()
	}
}

// categoryForums is AdminCategories' third column. Play could not render it at all; the text here is
// Java's List.toString() of the category's forums, which is what the tag would have printed had the
// field been resolvable: [Home Page, OpenTTD].
func categoryForums(db *gorm.DB, row map[string]any) string {
	rows, err := db.Table("Forum").Select("name").Where("category_id = ?", int64Value(row["id"])).Order("id").Rows()
	if err != nil {
		return ""
	}
	defer rows.Close()
	names := []string{}
	for rows.Next() {
		var name sql.NullString
		if err := rows.Scan(&name); err != nil {
			return ""
		}
		names = append(names, name.String)
	}
	if err := rows.Err(); err != nil {
		return ""
	}
	return "[" + strings.Join(names, ", ") + "]"
}
