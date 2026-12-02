// The user-group model suite: test/UserGroupModelTest.java.
//
// Java reads the permission collection of a managed row; the forum feature is gone, so what is left of
// that collection is the legacy rows the schema still holds. Where Java's blank row answers null, Go
// answers its zero value, and the difference is pinned rather than hidden:
//
//   - admin is a Boolean in Java and a bit(1) column in Go: a row the CRUD form never ticked reads back
//     NULL, which Bit reads as false. Java's fresh row keeps the null field until it is read back.
//   - permissions was a @OneToMany the entity never initialises, so Java's fresh row prints null. There is
//     no collection field in Go, and src/crud/store.go deletes the legacy rows of a group by hand; a suite
//     that wants to see that statement runs it against a Permission row written with raw SQL.
package suites_test

import (
	"testing"

	"gorm.io/gorm"

	"strategyboard/src/models"
	"strategyboard/test/go/apptest"
)

// legacyPermissionFor writes one Permission row of a group with raw SQL. Nothing maps that table any
// more, but production still holds it and src/crud/store.go still clears it, so the cascade needs a row.
// The category column stays NULL: no fixture category exists, and the column is nullable.
func legacyPermissionFor(t *testing.T, db *gorm.DB, groupID int64) int64 {
	t.Helper()
	if err := db.Exec("INSERT INTO Permission (accessLevel, group_id) VALUES (1, ?)", groupID).Error; err != nil {
		t.Fatalf("legacy permission of group %d: %v", groupID, err)
	}
	var id int64
	if err := db.Table("Permission").Where("group_id = ?", groupID).Select("id").Scan(&id).Error; err != nil {
		t.Fatalf("id of the legacy permission of group %d: %v", groupID, err)
	}
	return id
}

func permissionCount(t *testing.T, db *gorm.DB, groupID int64) int64 {
	t.Helper()
	var count int64
	if err := db.Table("Permission").Where("group_id = ?", groupID).Count(&count).Error; err != nil {
		t.Fatalf("permissions of group %d: %v", groupID, err)
	}
	return count
}

func TestTheNameConstantsAreTheNamesOfTheFixtureGroups(t *testing.T) {
	h := apptest.New(t)

	assertText(t, models.GroupNameAnonymous, "Anonymous")
	assertText(t, models.GroupNameGeneral, "General")
	assertText(t, models.GroupNameModerators, "Moderators")
	assertText(t, models.GroupNameAdministrators, "Admin")

	assertCount(t, mustGroup(t, h.Store, models.GroupNameAdministrators).ID, int64(1))
	assertCount(t, mustGroup(t, h.Store, models.GroupNameModerators).ID, int64(2))
	assertCount(t, mustGroup(t, h.Store, models.GroupNameGeneral).ID, int64(3))
	assertCount(t, mustGroup(t, h.Store, models.GroupNameAnonymous).ID, int64(4))

	assertText(t, mustGroup(t, h.Store, models.GroupNameAdministrators).String(), "Admin")
	assertText(t, names(allRows[models.UserGroup](t, h.DB, "UserGroup")), "[Admin, Moderators, General, Anonymous]")
	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
}

func TestOnlyTheAdministratorGroupCarriesTheAdminFlag(t *testing.T) {
	h := apptest.New(t)

	// The flag is the whole of the authorization collapse: the admin group reaches every profile, the
	// other three reach only the ones that ask nothing above VIEWER.
	assertText(t, flagText(groupIsAdmin(t, h.DB, 1)), "true")
	assertText(t, flagText(groupIsAdmin(t, h.DB, 2)), "false")
	assertText(t, flagText(groupIsAdmin(t, h.DB, 3)), "false")
	assertText(t, flagText(groupIsAdmin(t, h.DB, 4)), "false")

	// data.yml gives every group a description; the General one reads back as "General".
	assertText(t, mustGroup(t, h.Store, models.GroupNameGeneral).Description, "General")
	assertText(t, mustGroup(t, h.Store, models.GroupNameAdministrators).Description, "Admin")
}

func TestGroupLookupsIgnoreCaseAndAnswerNilForAnUnknownName(t *testing.T) {
	h := apptest.New(t)

	if findGroup(t, h.Store, "Nope") != nil {
		t.Fatal("an unknown group must resolve nothing")
	}
	if findGroup(t, h.Store, "") != nil {
		t.Fatal("the empty name must resolve nothing")
	}
	if findGroup(t, h.Store, "Moderator") != nil {
		t.Fatal(`"Moderator" is not a stored name: the row is called "Moderators"`)
	}
	// MariaDB's collation is case insensitive, so name = ? matches "General" for "general" and "Admin"
	// for "ADMIN". User.findByEmail() behaves the same way, which is why the login form lowercases nothing.
	assertText(t, mustGroup(t, h.Store, "general").String(), "General")
	assertText(t, mustGroup(t, h.Store, "ADMIN").String(), "Admin")
	assertText(t, mustGroup(t, h.Store, models.GroupNameGeneral).String(), "General")
}

func TestUsersOfAGroupAreListedInInsertionOrder(t *testing.T) {
	h := apptest.New(t)

	assertCount(t, userGroupUsersCount(t, h.Store, 1), int64(1))
	assertCount(t, userGroupUsersCount(t, h.Store, 2), int64(1))
	assertCount(t, userGroupUsersCount(t, h.Store, 3), int64(1))
	assertCount(t, userGroupUsersCount(t, h.Store, 4), int64(1))

	assertText(t, names(userGroupUsers(t, h.Store, 1, 1, 10)), "[Admin]")
	assertText(t, names(userGroupUsers(t, h.Store, 2, 1, 10)), "[Moderator]")
	assertText(t, names(userGroupUsers(t, h.Store, 3, 1, 10)), "[Bob]")
	assertText(t, names(userGroupUsers(t, h.Store, 4, 1, 10)), "[Anonymous]")

	// One member per group, so page 2 of a window of one is empty.
	assertText(t, names(userGroupUsers(t, h.Store, 3, 1, 1)), "[Bob]")
	assertText(t, names(userGroupUsers(t, h.Store, 3, 2, 1)), "[]")
}

func TestABlankGroupHasNoAdminFlagAndNoDescription(t *testing.T) {
	h := apptest.New(t)

	// Java's fresh row keeps admin and description null. Go's zero value is false for the bit column and
	// "" for the string, and there is no collection field at all.
	var blank models.UserGroup
	blank.Name = "Fresh Group"
	id := insert(t, h.DB, &blank)

	assertCount(t, id, int64(5))
	assertText(t, blank.String(), "Fresh Group")
	assertText(t, flagText(groupIsAdmin(t, h.DB, id)), "false")
	assertText(t, mustGroup(t, h.Store, "Fresh Group").Description, "")
	assertCount(t, userGroupUsersCount(t, h.Store, id), int64(0))
	assertText(t, names(userGroupUsers(t, h.Store, id, 1, 10)), "[]")
	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(5))
	assertText(t, names(allRows[models.UserGroup](t, h.DB, "UserGroup")),
		"[Admin, Moderators, General, Anonymous, Fresh Group]")
}

func TestDeleteRemovesAGroupNothingPointsAt(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	id := insert(t, h.DB, &models.UserGroup{Name: "Fresh Group"})
	if err := handler.DeleteRow(crudEntity(t, "adminusergroups"), id); err != nil {
		t.Fatalf("delete of a fresh group: %v", err)
	}

	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
	if findGroup(t, h.Store, "Fresh Group") != nil {
		t.Fatal("the removed group must resolve nothing")
	}
}

// The schema declares no ON DELETE CASCADE, so src/crud/store.go issues DELETE FROM Permission for the
// group before the row of UserGroup. This is the statement that keeps deleting a group from failing on
// the legacy rows of the retired feature.
func TestDeleteOfAGroupThatHoldsLegacyPermissionsRemovesThemToo(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	flagged := insert(t, h.DB, &models.UserGroup{
		Name: "Flagged Group", Admin: models.Bit(true), Description: "Flagged description",
	})
	legacyPermissionFor(t, h.DB, flagged)

	assertCount(t, tableCount(t, h.DB, "Permission"), int64(1))
	assertCount(t, permissionCount(t, h.DB, flagged), int64(1))
	assertText(t, flagText(groupIsAdmin(t, h.DB, flagged)), "true")
	assertText(t, mustGroup(t, h.Store, "Flagged Group").Description, "Flagged description")

	// No User row points at the group, so the cascade and the DELETE both succeed.
	if err := handler.DeleteRow(crudEntity(t, "adminusergroups"), flagged); err != nil {
		t.Fatalf("delete of a group holding permissions: %v", err)
	}

	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(0))
	assertCount(t, tableCount(t, h.DB, "User"), int64(4))
	if findGroup(t, h.Store, "Flagged Group") != nil {
		t.Fatal("the removed group must resolve nothing")
	}
	assertCount(t, permissionCount(t, h.DB, flagged), int64(0))
}

func TestDeleteOfAGroupThatHasAMemberIsRefusedByTheUserRelation(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	// User.group_id is a plain foreign key with no cascade, so MariaDB refuses the DELETE of the General
	// group, which holds Bob.
	assertCount(t, userGroupUsersCount(t, h.Store, 3), int64(1))
	assertText(t, names(userGroupUsers(t, h.Store, 3, 1, 10)), "[Bob]")
	assertForeignKeyFailure(t, handler.DeleteRow(crudEntity(t, "adminusergroups"), 3), "User")
}

func TestTheGroupAndItsLegacyPermissionsSurviveTheRefusedDelete(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)
	legacyPermissionFor(t, h.DB, 3)

	assertForeignKeyFailure(t, handler.DeleteRow(crudEntity(t, "adminusergroups"), 3), "User")

	// The transaction of the refused delete is rolled back, so the permissions the cascade removed come
	// back with the group.
	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(1))
	assertCount(t, tableCount(t, h.DB, "User"), int64(4))
	assertCount(t, permissionCount(t, h.DB, 3), int64(1))
	assertText(t, mustGroup(t, h.Store, models.GroupNameGeneral).String(), "General")
}
