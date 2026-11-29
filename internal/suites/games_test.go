// The game suite: test/GameModelTest.java, models.leaderboard.Game - the row a set of scenarios belongs to.
//
// Java declares one field, name, and no toString() override, so JPABase.toString() answers "Game[1]". Go's
// models.Game.String() returns the name, which is what the admin page and the scenario label print; the id
// form is asserted through the ID field. The Java reflection assertion lists the entity's public fields
// (id, name, willBeSaved); Go's struct has the two persisted columns, since there is no willBeSaved flag.
//
// delete() never cascades to Scenario in either branch: MariaDB refuses the DELETE through Scenario.game_id.
package suites_test

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"gorm.io/gorm"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// gameRow is BaseModelTest.game(): one Game row by id, nil when the table has none.
func gameRow(t *testing.T, db *gorm.DB, id int64) *models.Game {
	t.Helper()
	var rows []models.Game
	if err := db.Table("Game").Where("id = ?", id).Find(&rows).Error; err != nil {
		t.Fatalf("game %d: %v", id, err)
	}
	if len(rows) == 0 {
		return nil
	}
	return &rows[0]
}

func TestTheFixtureGameIsTheOnlyRowAndPrintsItsName(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	game := gameRow(t, h.DB, 1)
	assertCount(t, game.ID, int64(1))
	assertText(t, game.Name, "OpenTTD goal games")
	// Java answers "Game[1]"; Go prints the name, and the id form is the ID field.
	assertText(t, game.String(), "OpenTTD goal games")
	assertCount(t, tableCount(t, h.DB, "Game"), int64(1))
	assertText(t, names(allRows[models.Game](t, h.DB, "Game")), "[OpenTTD goal games]")

	// name is the only field the row carries besides its id.
	assertText(t, structFieldNames(models.Game{}), "ID,Name")
}

// structFieldNames is the sorted field names of a struct, the Go counterpart of the Java suites' reflection
// over an entity's public fields.
func structFieldNames(row any) string {
	typ := reflect.TypeOf(row)
	names := make([]string, 0, typ.NumField())
	for i := 0; i < typ.NumField(); i++ {
		names = append(names, typ.Field(i).Name)
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

func TestScenariosOfTheFixturePointAtTheOneGame(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(5))
	for id := int64(1); id <= 5; id++ {
		assertCount(t, scenarioRow(t, h.DB, id).GameID, int64(1))
	}
	assertText(t, gameRow(t, h.DB, scenarioRow(t, h.DB, 1).GameID).String(), "OpenTTD goal games")
}

func TestABlankGameBecomesARowOfItsOwnAndCanBeRemoved(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	fresh := insert(t, h.DB, &models.Game{Name: "Fresh Game"})

	assertCount(t, fresh, int64(2))
	assertText(t, gameRow(t, h.DB, fresh).Name, "Fresh Game")
	assertText(t, gameRow(t, h.DB, fresh).String(), "Fresh Game")
	assertCount(t, tableCount(t, h.DB, "Game"), int64(2))
	assertText(t, names(allRows[models.Game](t, h.DB, "Game")), "[OpenTTD goal games, Fresh Game]")

	// Nothing points at this game, so the DELETE is allowed.
	if err := h.DB.Exec("DELETE FROM Game WHERE id = ?", fresh).Error; err != nil {
		t.Fatalf("delete of a game no scenario points at: %v", err)
	}

	assertCount(t, tableCount(t, h.DB, "Game"), int64(1))
	if gameRow(t, h.DB, 2) != nil {
		t.Fatal("game 2 must be gone")
	}
	assertText(t, gameRow(t, h.DB, 1).Name, "OpenTTD goal games")
}

func TestDeleteOfTheGameTheScenariosPointAtIsRefusedByTheScenarioRelation(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(5))
	assertForeignKeyFailure(t, h.DB.Exec("DELETE FROM Game WHERE id = ?", 1).Error, "Scenario")
}

func TestTheGameAndItsFiveScenariosSurviveTheRefusedDelete(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	assertCount(t, tableCount(t, h.DB, "Game"), int64(1))
	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(5))
	assertText(t, gameRow(t, h.DB, 1).Name, "OpenTTD goal games")
	assertText(t, names(allRows[models.Scenario](t, h.DB, "Scenario")),
		"[HighSpeed Scenario, Toyland Scenario, Artic Scenario, Desertic Scenario, Steam Scenario]")
}

func TestAGameWithoutAnyScenarioCanBeRemovedEvenAfterScenariosWereDeleted(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	// The scenarios have to go first, which is what admin/Games cannot do on its own: Scenario.game is a
	// plain foreign key with no cascade on either side.
	if err := h.DB.Exec("DELETE FROM Scenario").Error; err != nil {
		t.Fatalf("delete of every scenario: %v", err)
	}
	if err := h.DB.Exec("DELETE FROM Game WHERE id = ?", 1).Error; err != nil {
		t.Fatalf("delete of the game left alone: %v", err)
	}

	assertCount(t, tableCount(t, h.DB, "Game"), int64(0))
	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(0))
}
