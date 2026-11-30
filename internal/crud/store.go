// The persistence side of the CRUD module: what CRUD.Factory and object._save()/._delete() did
// through Hibernate. Everything is explicit SQL against the existing schema — no AutoMigrate, and the
// column names come from the descriptors in entities.go (Hibernate's legacy naming: Pascal tables,
// camelCase columns, FK columns named <property>_id).
package crud

import (
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"strategyboard/internal/views"
)

// listRows is CRUD.ObjectType.findPage() plus count(): the page of rows and the filtered count.
// The default sort is id ASC, which is what JPAModelLoader.fetch() falls back to when neither orderBy
// nor order is given.
func (h *Handler) listRows(entity *Entity, search string, fields []string, orderBy, order string, page int) ([]views.CrudRow, int64, error) {
	columns := []string{"id"}
	for _, f := range entity.Fields {
		if f.Kind != KindUnknown && f.Column != "" {
			columns = append(columns, f.Column)
		}
	}
	where, args := searchClause(entity, search, fields)

	orderByColumn := "id"
	if orderBy != "" {
		if column, ok := entity.columnOf(orderBy); ok {
			orderByColumn = column
		}
	}
	if order != "DESC" {
		order = "ASC"
	}

	offset := (page - 1) * h.PageSize
	query := h.DB.Table(entity.Table)
	if where != "" {
		query = query.Where(where, args...)
	}
	rows, err := query.Select(strings.Join(columns, ", ")).
		Order(orderByColumn + " " + order).
		Limit(h.PageSize).
		Offset(offset).
		Rows()
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := []views.CrudRow{}
	for rows.Next() {
		row, err := scanRow(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, views.CrudRow{
			Href:  "/admin/" + entity.ControllerName + "/" + strconv.FormatInt(int64Value(row["id"]), 10),
			Cells: cellsFor(entity, h.DB, row, fields),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	count, err := h.count(entity, search, fields)
	if err != nil {
		return nil, 0, err
	}
	return out, count, nil
}

// count is CRUD.ObjectType.count(): the filtered count. An empty searchable list means no where clause,
// so a search on an entity with no String property counts every row (AdminTopics, AdminPermissions).
func (h *Handler) count(entity *Entity, search string, fields []string) (int64, error) {
	where, args := searchClause(entity, search, fields)
	query := h.DB.Table(entity.Table).Select("count(*)")
	if where != "" {
		query = query.Where(where, args...)
	}
	var count int64
	if err := query.Scan(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// totalCount is CRUD.list()'s totalCount: the count with no search at all, which the "(N total)" link
// next to the search field prints.
func (h *Handler) totalCount(entity *Entity) (int64, error) {
	var count int64
	if err := h.DB.Table(entity.Table).Select("count(*)").Scan(&count).Error; err != nil {
		return 0, err
	}
	return count, nil
}

// searchClause builds JPAModelLoader.getSearchQuery(): "lower(<property>) like ?1 or …" over the
// searchable properties, with the parameter lowercased and wrapped in %.
func searchClause(entity *Entity, search string, fields []string) (string, []any) {
	if search == "" {
		return "", nil
	}
	columns := entity.searchable(fields)
	if len(columns) == 0 {
		return "", nil
	}
	parts := make([]string, 0, len(columns))
	for _, column := range columns {
		parts = append(parts, "LOWER("+column+") LIKE ?")
	}
	// One parameter per LIKE: JPAModelLoader.getSearchQuery binds the same lowercased keyword to every
	// property, and the driver counts the placeholders, so the value is repeated.
	value := "%" + strings.ToLower(search) + "%"
	args := make([]any, len(columns))
	for i := range args {
		args[i] = value
	}
	return strings.Join(parts, " OR "), args
}

// cellsFor is the body of tags/crud/table.html: the overridden field list, or the single toString
// column. Play prints object[field]?.toString() — so a relation column shows the related row's
// toString(), "Post[126]" for a post and a name for a user.
func cellsFor(entity *Entity, db *gorm.DB, row map[string]any, fields []string) []string {
	if len(fields) == 0 {
		return []string{entity.Label(db, row)}
	}
	cells := make([]string, 0, len(fields))
	for _, name := range fields {
		cells = append(cells, cellText(entity, db, row, name))
	}
	return cells
}

// cellText is one <td> of the overridden table. A column the entity has no field for (Category's
// 'description' and 'forums') comes from Entity.Cells; Play raised a NullPointerException on those, so
// the value here is our own, documented in MIGRATION_PLAN.md.
func cellText(entity *Entity, db *gorm.DB, row map[string]any, name string) string {
	if fn, ok := entity.Cells[name]; ok {
		return fn(db, row)
	}
	for _, f := range entity.Fields {
		if f.Name != name {
			continue
		}
		switch f.Kind {
		case KindUnknown:
			return ""
		case KindRelation:
			// A relation column prints the related object's toString(), not the key.
			return labelOf(db, f.RelTable, int64Value(row[f.Column]))
		case KindBoolean:
			if boolValue(row[f.Column]) {
				return "true"
			}
			return "false"
		case KindDate:
			if t, ok := row[f.Column].(time.Time); ok {
				return DateValue(t)
			}
			return ""
		default:
			return textValue(row[f.Column])
		}
	}
	return ""
}

// find is CRUD.ObjectType.findById(): one row, nil when the id has no row.
func (h *Handler) find(entity *Entity, id int64) (*Object, error) {
	columns := []string{"id"}
	for _, f := range entity.Fields {
		if f.Kind != KindUnknown && f.Column != "" {
			columns = append(columns, f.Column)
		}
	}
	rows, err := h.DB.Table(entity.Table).Select(strings.Join(columns, ", ")).Where("id = ?", id).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, nil
	}
	row, err := scanRow(rows)
	if err != nil {
		return nil, err
	}
	object := &Object{
		ID:    int64Value(row["id"]),
		Label: entity.Label(h.DB, row),
		Text:  map[string]string{},
		Bool:  map[string]bool{},
		Key:   map[string]int64{},
	}
	for _, f := range entity.Fields {
		switch f.Kind {
		case KindUnknown:
		case KindBoolean:
			object.Bool[f.Name] = boolValue(row[f.Column])
		case KindRelation:
			object.Key[f.Name] = int64Value(row[f.Column])
		case KindDate:
			if t, ok := row[f.Column].(time.Time); ok {
				object.Text[f.Name] = DateValue(t)
			}
		default:
			object.Text[f.Name] = textValue(row[f.Column])
		}
	}
	return object, nil
}

// insert is object._save() on a new object: an INSERT of the posted columns, then LAST_INSERT_ID() to
// get the key Play reads from object._key(). Both run in one transaction so they share the connection.
func (h *Handler) insert(entity *Entity, object *Object) (int64, error) {
	set, args := objectSet(entity, object)
	if len(set) == 0 {
		return 0, fmt.Errorf("crud: no posted value for %s", entity.Table)
	}
	var id int64
	err := h.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("INSERT INTO "+entity.Table+" SET "+strings.Join(set, ", "), args...).Error; err != nil {
			return err
		}
		return tx.Raw("SELECT LAST_INSERT_ID()").Scan(&id).Error
	})
	if err != nil {
		return 0, err
	}
	return id, nil
}

// update is object._save() on an existing object. Only posted columns are written: Play's Binder
// leaves a property alone when its parameter is absent.
func (h *Handler) update(entity *Entity, id int64, values Values) error {
	set, args := postedSet(entity, values)
	if len(set) == 0 {
		return nil
	}
	args = append(args, id)
	return h.DB.Exec("UPDATE "+entity.Table+" SET "+strings.Join(set, ", ")+" WHERE id = ?", args...).Error
}

// DeleteRow is object._delete(). A foreign key pointing at the row raises, which CRUD.delete() catches
// and turns into flash.error.
//
// cascadeSteps mirrors the CascadeType.ALL chains the entities declare, because the legacy schema has no
// ON DELETE CASCADE: Forum.topics, Topic.posts, Category.forums and UserGroup.permissions have to be
// removed by hand, deepest first, exactly as Hibernate orders the statements of one cascade. The whole cascade runs
// in one transaction, so a refused parent rolls the children back too: Play's transaction is
// rollback-only after the failed flush, and its suites assert that nothing is left removed.
func (h *Handler) DeleteRow(entity *Entity, id int64) error {
	return h.DB.Transaction(func(tx *gorm.DB) error {
		for _, statement := range cascadeSteps[entity.Table] {
			if err := tx.Exec(statement, id).Error; err != nil {
				return err
			}
		}
		return tx.Exec("DELETE FROM "+entity.Table+" WHERE id = ?", id).Error
	})
}

// cascadeSteps is the child tables of one entity, in the order their DELETEs are issued. The placeholder
// is the id of the row being removed.
var cascadeSteps = map[string][]string{
	"Forum": {
		"DELETE FROM Post WHERE topic_id IN (SELECT id FROM Topic WHERE forum_id = ?)",
		"DELETE FROM Topic WHERE forum_id = ?",
	},
	"Topic": {
		"DELETE FROM Post WHERE topic_id = ?",
	},
	"Category": {
		"DELETE FROM Post WHERE topic_id IN (SELECT id FROM Topic WHERE forum_id IN (SELECT id FROM Forum WHERE category_id = ?))",
		"DELETE FROM Topic WHERE forum_id IN (SELECT id FROM Forum WHERE category_id = ?)",
		"DELETE FROM Forum WHERE category_id = ?",
	},
	"UserGroup": {
		// UserGroup.permissions is the only cascade the entity declares. User.group_id is a plain
		// foreign key, so a group that still has a member is refused by MariaDB through User, exactly
		// as Play's suite pins it.
		"DELETE FROM Permission WHERE group_id = ?",
	},
}

// postedSet turns the form into "column = ?" assignments. A field whose parameter was never posted is
// skipped, an empty number or relation is NULL, and an empty date stays NULL rather than the zero
// datetime MariaDB would reject.
func postedSet(entity *Entity, values Values) ([]string, []any) {
	set := []string{}
	args := []any{}
	for _, f := range entity.Fields {
		if f.Kind == KindUnknown || f.Column == "" {
			continue
		}
		name := "object." + f.Name
		if f.Kind == KindRelation {
			name += ".id"
		}
		if !values.Posted(name) {
			continue
		}
		switch f.Kind {
		case KindRelation:
			key, ok := values.Key(name)
			if !ok {
				set = append(set, f.Column+" = ?")
				args = append(args, nil)
				continue
			}
			set = append(set, f.Column+" = ?")
			args = append(args, key)
		case KindBoolean:
			set = append(set, f.Column+" = ?")
			args = append(args, values.Bool(name))
		case KindNumber:
			raw := values.Text(name)
			if raw == "" {
				set = append(set, f.Column+" = ?")
				args = append(args, nil)
				continue
			}
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				continue
			}
			set = append(set, f.Column+" = ?")
			args = append(args, n)
		case KindDate:
			raw := values.Text(name)
			if raw == "" {
				set = append(set, f.Column+" = ?")
				args = append(args, nil)
				continue
			}
			t, err := ParseDate(raw)
			if err != nil {
				continue
			}
			set = append(set, f.Column+" = ?")
			args = append(args, t)
		default:
			set = append(set, f.Column+" = ?")
			args = append(args, values.Text(name))
		}
	}
	return set, args
}

// objectSet is what Hibernate writes for an object CRUD.create() built itself: every column of the
// entity, the posted value when the form sent one and the field initializer otherwise
// (User.active = Boolean.TRUE). postedSet cannot be used here, because it skips a column whose parameter
// is absent, and object._save() on a new object writes the initializers too.
func objectSet(entity *Entity, object *Object) ([]string, []any) {
	set := []string{}
	args := []any{}
	for _, f := range entity.Fields {
		if f.Kind == KindUnknown || f.Column == "" {
			continue
		}
		switch f.Kind {
		case KindRelation:
			key := object.Key[f.Name]
			if key == 0 {
				set = append(set, f.Column+" = ?")
				args = append(args, nil)
				continue
			}
			set = append(set, f.Column+" = ?")
			args = append(args, key)
		case KindBoolean:
			set = append(set, f.Column+" = ?")
			args = append(args, object.Bool[f.Name])
		case KindNumber:
			raw := object.Text[f.Name]
			if raw == "" {
				set = append(set, f.Column+" = ?")
				args = append(args, nil)
				continue
			}
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				continue
			}
			set = append(set, f.Column+" = ?")
			args = append(args, n)
		case KindDate:
			raw := object.Text[f.Name]
			if raw == "" {
				set = append(set, f.Column+" = ?")
				args = append(args, nil)
				continue
			}
			t, err := ParseDate(raw)
			if err != nil {
				continue
			}
			set = append(set, f.Column+" = ?")
			args = append(args, t)
		default:
			set = append(set, f.Column+" = ?")
			args = append(args, object.Text[f.Name])
		}
	}
	return set, args
}

// scanRow reads one row into a map keyed by column name.
func scanRow(rows *sql.Rows) (map[string]any, error) {
	columns, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	values := make([]any, len(columns))
	pointers := make([]any, len(columns))
	for i := range values {
		pointers[i] = &values[i]
	}
	if err := rows.Scan(pointers...); err != nil {
		return nil, err
	}
	row := make(map[string]any, len(columns))
	for i, column := range columns {
		row[column] = values[i]
	}
	return row, nil
}

// textValue is what Groovy prints for a column: "" for NULL, the bytes for text, the digits for a
// number. MariaDB hands most columns back as []byte.
func textValue(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(x)
	case string:
		return x
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	case time.Time:
		return DateValue(x)
	default:
		return fmt.Sprintf("%v", x)
	}
}

// int64Value reads a key or number column, NULL as 0.
func int64Value(v any) int64 {
	switch x := v.(type) {
	case nil:
		return 0
	case int64:
		return x
	case uint64:
		return int64(x)
	case int:
		return int64(x)
	case []byte:
		n, _ := strconv.ParseInt(string(x), 10, 64)
		return n
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	default:
		return 0
	}
}

// boolValue reads a bit(1) column: the byte 0x01 is true, 0x00 and NULL are false (AGENTS.md notes
// MariaDB prints bit(1) as a byte).
func boolValue(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int64:
		return x != 0
	case uint64:
		return x != 0
	case []byte:
		return len(x) > 0 && x[0] != 0
	case string:
		return x != "" && x != "0"
	default:
		return false
	}
}
