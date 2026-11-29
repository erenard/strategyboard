// The user-group model suite: test/UserGroupModelTest.java.
//
// Java reads the permission collection of a managed row; Go has no collection, so the size and the label
// of that collection are asserted through Permission rows (permissionLines joins the two names the way
// models.forum.Permission.toString() does). Where Java's blank row answers null, Go answers its zero
// value, and the difference is pinned rather than hidden:
//
//   - admin is a Boolean in Java and a bit(1) column in Go: a row the CRUD form never ticked reads back
//     NULL, which Bit reads as false. Java's fresh row keeps the null field until it is read back.
//   - permissions is a @OneToMany the entity never initialises, so Java's fresh row prints null; the
//     equivalent question in Go is "how many Permission rows point at this group", which answers 0.
package suites_test

import (
	"testing"

	"gorm.io/gorm"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// groupPermissions is UserGroup.permissions: every grant of a group in insertion order, which is id order.
func groupPermissions(t *testing.T, db *gorm.DB, groupID int64) []models.Permission {
	t.Helper()
	var out []models.Permission
	if err := db.Where("group_id = ?", groupID).Order("id").Find(&out).Error; err != nil {
		t.Fatalf("permissions of group %d: %v", groupID, err)
	}
	return out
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

func TestPermissionCollectionsOfTheFixtureGroups(t *testing.T) {
	h := apptest.New(t)

	// The Admin group has no Permission row, which is why Category.forUser() answers [] for it.
	assertCount(t, permissionCount(t, h.DB, 1), int64(0))
	assertCount(t, permissionCount(t, h.DB, 2), int64(2))
	assertCount(t, permissionCount(t, h.DB, 3), int64(2))
	assertCount(t, permissionCount(t, h.DB, 4), int64(1))

	assertText(t, permissionLines(t, h.DB, groupPermissions(t, h.DB, 2)),
		"[Moderators - 4 - Main Category, Moderators - 3 - Moderators Category]")
	assertText(t, permissionLines(t, h.DB, groupPermissions(t, h.DB, 3)),
		"[General - 3 - Main Category, General - 1 - Moderators Category]")
	assertText(t, permissionLines(t, h.DB, groupPermissions(t, h.DB, 4)), "[Anonymous - 1 - Main Category]")
}

func TestABlankGroupHasNoAdminFlagNoDescriptionAndNoGrant(t *testing.T) {
	h := apptest.New(t)

	// Java's fresh row keeps admin, description and permissions null. Go's zero value is false for the
	// bit column, "" for the string, and there is no collection field, so the grant question is asked of
	// the Permission table and answers 0 rows.
	var blank models.UserGroup
	blank.Name = "Fresh Group"
	id := insert(t, h.DB, &blank)

	assertCount(t, id, int64(5))
	assertText(t, blank.String(), "Fresh Group")
	assertText(t, flagText(groupIsAdmin(t, h.DB, id)), "false")
	assertText(t, mustGroup(t, h.Store, "Fresh Group").Description, "")
	assertCount(t, permissionCount(t, h.DB, id), int64(0))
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

func TestDeleteOfAGroupThatHoldsPermissionsRemovesThemToo(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	flagged := insert(t, h.DB, &models.UserGroup{
		Name: "Flagged Group", Admin: models.Bit(true), Description: "Flagged description",
	})
	insert(t, h.DB, &models.Permission{CategoryID: 2, GroupID: flagged, AccessLevel: models.AccessView})

	assertCount(t, tableCount(t, h.DB, "Permission"), int64(6))
	assertText(t, permissionLines(t, h.DB, groupPermissions(t, h.DB, flagged)),
		"[Flagged Group - 1 - Main Category]")
	assertText(t, flagText(groupIsAdmin(t, h.DB, flagged)), "true")
	assertText(t, mustGroup(t, h.Store, "Flagged Group").Description, "Flagged description")

	// UserGroup.permissions is the cascade the entity declares, and no User row points at the group.
	if err := handler.DeleteRow(crudEntity(t, "adminusergroups"), flagged); err != nil {
		t.Fatalf("delete of a group holding permissions: %v", err)
	}

	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(5))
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
	assertText(t, permissionLines(t, h.DB, groupPermissions(t, h.DB, 3)),
		"[General - 3 - Main Category, General - 1 - Moderators Category]")
	assertForeignKeyFailure(t, handler.DeleteRow(crudEntity(t, "adminusergroups"), 3), "User")
}

func TestTheGroupAndItsPermissionsSurviveTheRefusedDelete(t *testing.T) {
	h := apptest.New(t)

	// The transaction of the refused delete is rolled back, so nothing of it reached the database.
	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(5))
	assertCount(t, tableCount(t, h.DB, "User"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))
	assertText(t, mustGroup(t, h.Store, models.GroupNameGeneral).String(), "General")
	assertText(t, permissionLines(t, h.DB, groupPermissions(t, h.DB, 3)),
		"[General - 3 - Main Category, General - 1 - Moderators Category]")
}

func TestCategoryForumsOfTheMainCategoryAreListedInInsertionOrder(t *testing.T) {
	h := apptest.New(t)

	assertText(t, names(categoryForums(t, h.Store, 2, 1, 10)), "[mainForum1, mainForum2, Home Page]")
	assertText(t, names(categoryForums(t, h.Store, 1, 1, 10)), "[modoForum1, modoForum2]")
	assertCount(t, categoryForumCount(t, h.DB, 2), int64(3))
	assertCount(t, categoryForumCount(t, h.DB, 1), int64(2))
}
