// The two admin controllers that survive the forum feature, the counterparts of
// app/controllers/admin/AdminUsers.java and AdminUserGroups.java. Each one was a bare
//
//	@With(Secure.class) @Check(Profile.ADMINISTRATOR) @CRUD.For(<Entity>.class)
//	class Admin<Entity> extends CRUD {}
//
// so the CRUD module supplied every action and every action field from reflection over the entity class
// (CRUD.ObjectType.getFields() over JPAModelLoader.listProperties()). These descriptors are that
// reflection: the field kinds, the declaration order, the annotations, the field initializers a new
// object carries, and the toString() the breadcrumb and the list column print.
//
// Field order is getDeclaredFields() order — the order the fields are declared in
// app/models/forum/<Entity>.java — followed by the inherited ones. The inherited key (Model.id) is
// dropped, because it is @GeneratedValue and ObjectField sets type = null for a generated property.
//
// A @OneToMany collection is not a relation (JPAModelLoader marks only @ManyToOne and a mappedBy-less
// @OneToOne as isRelation), so it stays type "unknown" and the field tag renders an empty div. UserGroup
// carried one of those, permissions, which the forum feature owned; it is not a field of this
// application any more, so the descriptor does not list it. src/crud/store.go still clears the legacy
// rows of a group by hand, because production holds the table.
package crud

import (
	"database/sql"
	"strconv"

	"gorm.io/gorm"

	"strategyboard/src/views"
)

// Entities is the crud.types list the module expands for * /admin: one entry per admin controller. Play's
// first type was AdminAttachments, which is the controller /admin answered CRUD.index() on; the chooser
// now opens on AdminUsers, so it comes first.
var Entities = []Entity{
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
	{
		Name:           "AdminUserGroups",
		ModelName:      "UserGroup",
		ControllerName: "adminusergroups",
		Table:          "UserGroup",
		Fields: []Field{
			{Name: "name", Kind: KindText, Column: "name", Required: true, MaxSize: 50},
			{Name: "description", Kind: KindLongText, Column: "description", MaxSize: 1000},
			{Name: "admin", Kind: KindBoolean, Column: "admin"},
		},
		Label:         nameLabel,
		LabelProperty: "name",
	},
}

// nameLabel is the toString() override of User and UserGroup: it prints the name.
func nameLabel(_ *gorm.DB, row map[string]any) string { return textValue(row["name"]) }

// labelOf is the text one related object prints: the name of the row behind the key, which is what the
// entity's toString() answers for every relation this application has. A key of 0 is no object, which
// the tags print as nothing.
func labelOf(db *gorm.DB, table string, id int64) string {
	if id == 0 {
		return ""
	}
	var name sql.NullString
	if err := db.Table(table).Select("name").Where("id = ?", id).Scan(&name).Error; err != nil {
		return ""
	}
	return name.String
}

// namedChoices is the option list of a relation to an entity whose toString() prints the name.
// Model$Choices runs "select object from <Class>" per property, so the select really offers every row:
// the group relation of admin/Users lists every group.
func namedChoices(table string) func(*gorm.DB) ([]views.CrudChoice, error) {
	return func(db *gorm.DB) ([]views.CrudChoice, error) {
		rows, err := db.Table(table).Select("id, name").Order("id").Rows()
		if err != nil {
			return nil, err
		}
		// The loop below consumes every row, so Close's error is the read error rows.Err()
		// already reports; the close itself is what releases the connection.
		defer func() { _ = rows.Close() }()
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
