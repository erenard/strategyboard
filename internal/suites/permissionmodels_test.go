// The permission model suite: test/PermissionModelTest.java.
//
// models.forum.Permission.toString() reads the two relations ("group - accessLevel - category"), so Go's
// row - which holds only the two foreign keys - cannot print that string. queries keeps the label on the
// CRUD entity (internal/crud/entities.go's Entity.Label), and permissionLines joins the same names from
// UserGroup and Category, which is what the admin list and this suite assert.
package suites_test

import (
	"errors"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
)

// findPermission is Permission.findByUserGroupAndCategory(): the first row of the pair, or nil. Go's
// ErrNotFound stands for Java's null.
func findPermission(t *testing.T, store *queries.Store, groupID, categoryID int64) *models.Permission {
	t.Helper()
	permission, err := store.PermissionFor(groupID, categoryID)
	if errors.Is(err, queries.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("permission of group %d and category %d: %v", groupID, categoryID, err)
	}
	return permission
}

// mustPermission is findPermission for the pairs the fixtures hold, which every assertion below names.
func mustPermission(t *testing.T, store *queries.Store, groupID, categoryID int64) *models.Permission {
	t.Helper()
	permission := findPermission(t, store, groupID, categoryID)
	if permission == nil {
		t.Fatalf("no permission for group %d and category %d", groupID, categoryID)
	}
	return permission
}

func TestTheAccessLevelsAreTheFiveNumbersTheChecksCompare(t *testing.T) {
	assertCount(t, models.AccessAdministrate, 5)
	assertCount(t, models.AccessModerate, 4)
	assertCount(t, models.AccessPost, 3)
	assertCount(t, models.AccessReply, 2)
	assertCount(t, models.AccessView, 1)
}

func TestToStringIsGroupThenLevelThenCategory(t *testing.T) {
	h := apptest.New(t)

	moderateMain := mustPermission(t, h.Store, 2, 2)
	assertText(t, permissionLabel(t, h.DB, moderateMain), "Moderators - 4 - Main Category")
	assertText(t, groupName(t, h.DB, moderateMain.GroupID), "Moderators")
	assertText(t, rowName(t, h.DB, "Category", moderateMain.CategoryID), "Main Category")
	assertCount(t, moderateMain.AccessLevel, 4)
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(5))

	// Insertion order of data.yml: postMain, moderateMain, postModerators, viewModerators, viewAnonymous.
	assertText(t, permissionLines(t, h.DB, allRows[models.Permission](t, h.DB, "Permission")),
		"[General - 3 - Main Category, Moderators - 4 - Main Category, "+
			"Moderators - 3 - Moderators Category, General - 1 - Moderators Category, "+
			"Anonymous - 1 - Main Category]")
}

func TestFindByUserGroupAndCategoryResolvesEveryPairOfTheFixtures(t *testing.T) {
	h := apptest.New(t)

	assertText(t, permissionLabel(t, h.DB, mustPermission(t, h.Store, 2, 2)), "Moderators - 4 - Main Category")
	assertText(t, permissionLabel(t, h.DB, mustPermission(t, h.Store, 2, 1)), "Moderators - 3 - Moderators Category")
	assertText(t, permissionLabel(t, h.DB, mustPermission(t, h.Store, 3, 2)), "General - 3 - Main Category")
	assertText(t, permissionLabel(t, h.DB, mustPermission(t, h.Store, 3, 1)), "General - 1 - Moderators Category")
	assertText(t, permissionLabel(t, h.DB, mustPermission(t, h.Store, 4, 2)), "Anonymous - 1 - Main Category")

	// No Permission row points at the Admin group, so nothing resolves for it in either category.
	if findPermission(t, h.Store, 1, 2) != nil {
		t.Fatal("the Admin group has no grant in the main category")
	}
	if findPermission(t, h.Store, 1, 1) != nil {
		t.Fatal("the Admin group has no grant in the moderators category")
	}
	// The anonymous group has no grant in the moderators category.
	if findPermission(t, h.Store, 4, 1) != nil {
		t.Fatal("the anonymous group has no grant in the moderators category")
	}
}

func TestTheConstructorDoesNotCreateTheRow(t *testing.T) {
	h := apptest.New(t)

	// Java's constructor fills the three fields and leaves id null; Go's CRUD binding builds the same row
	// as a value that was never inserted, where id is 0 and accessLevel holds what the form posted.
	unsaved := models.Permission{CategoryID: 2, GroupID: 3, AccessLevel: models.AccessReply}

	assertCount(t, unsaved.ID, int64(0))
	assertCount(t, unsaved.AccessLevel, 2)
	assertText(t, groupName(t, h.DB, unsaved.GroupID), "General")
	assertText(t, rowName(t, h.DB, "Category", unsaved.CategoryID), "Main Category")
	// The label of an unsaved row is the same join: the two names come from the rows it points at.
	assertText(t, permissionLabel(t, h.DB, &unsaved), "General - 2 - Main Category")
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(5))
	assertText(t, permissionLabel(t, h.DB, mustPermission(t, h.Store, 3, 2)), "General - 3 - Main Category")
}

func TestCreateAddsASecondGrantForAPairThatAlreadyExists(t *testing.T) {
	h := apptest.New(t)

	created := insert(t, h.DB, &models.Permission{CategoryID: 2, GroupID: 3, AccessLevel: models.AccessReply})

	assertCount(t, created, int64(6))
	assertCount(t, tableCount(t, h.DB, "Permission"), int64(6))

	// The pair now holds two rows and the finder answers the first of them, so the new grant cannot be
	// resolved by group and category alone.
	assertText(t, permissionLabel(t, h.DB, mustPermission(t, h.Store, 3, 2)), "General - 3 - Main Category")
	assertText(t, permissionLines(t, h.DB, permissionsFor(t, h.DB, 3, 2)),
		"[General - 3 - Main Category, General - 2 - Main Category]")
}

func TestDeleteRemovesAGrantWithoutTouchingCategoryOrGroup(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	postMain := permissionsFor(t, h.DB, 3, 2)[0]
	assertCount(t, postMain.ID, int64(1))

	if err := handler.DeleteRow(crudEntity(t, "adminpermissions"), postMain.ID); err != nil {
		t.Fatalf("delete of a grant: %v", err)
	}

	assertCount(t, tableCount(t, h.DB, "Permission"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Category"), int64(2))
	assertCount(t, tableCount(t, h.DB, "UserGroup"), int64(4))
	assertCount(t, userGroupUsersCount(t, h.Store, 3), int64(1))
	if findPermission(t, h.Store, 3, 2) != nil {
		t.Fatal("the removed grant must resolve nothing")
	}
	assertText(t, permissionLines(t, h.DB, allRows[models.Permission](t, h.DB, "Permission")),
		"[Moderators - 4 - Main Category, Moderators - 3 - Moderators Category, "+
			"General - 1 - Moderators Category, Anonymous - 1 - Main Category]")
	// The category the grant pointed at is still readable, with its forums.
	assertText(t, names(categoryForums(t, h.Store, 2, 1, 10)), "[mainForum1, mainForum2, Home Page]")
}
