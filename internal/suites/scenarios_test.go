// The scenario suite: test/ScenarioModelTest.java, models.leaderboard.Scenario and its nested enum Id.
//
// toString() is the name in both branches, so the five labels match. Two places deviate:
//
//   - Java's getImage()/getTrainImage() switch on Id.fromValue(id), which answers null for any id outside
//     1..5; switching on a null enum raises before the default label is read, so Java never returns the
//     openttdLogo.png default and never returns the HighSpeed train. Go's ScenarioID.Image()/TrainImage()
//     take the default branch, which is the behaviour the Java comment describes but the code never reaches.
//   - Id.fromValue(6) is null and String.valueOf(null enum) prints "null". Go has no null enum value, so
//     ScenarioID.Name() answers "" for the ids outside the five.
//   - PlayedGame cascades to its scores in Java, so deleting a game takes its score rows with it. Go has no
//     cascade for that relation (crud.cascadeSteps covers only the four forum/group relations), so MariaDB
//     refuses the DELETE of a game that holds scores: the score rows have to go first, which is the order
//     the last test below follows.
package suites_test

import (
	"strings"
	"testing"

	"gorm.io/gorm"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

// scenarioRow is BaseModelTest.scenario(): one Scenario row by id, nil when the table has none.
func scenarioRow(t *testing.T, db *gorm.DB, id int64) *models.Scenario {
	t.Helper()
	var rows []models.Scenario
	if err := db.Table("Scenario").Where("id = ?", id).Find(&rows).Error; err != nil {
		t.Fatalf("scenario %d: %v", id, err)
	}
	if len(rows) == 0 {
		return nil
	}
	return &rows[0]
}

func TestTheFiveFixtureScenariosAreNamedInEnumOrder(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(5))
	assertText(t, names(allRows[models.Scenario](t, h.DB, "Scenario")),
		"[HighSpeed Scenario, Toyland Scenario, Artic Scenario, Desertic Scenario, Steam Scenario]")

	assertCount(t, scenarioRow(t, h.DB, 1).ID, int64(1))
	assertText(t, scenarioRow(t, h.DB, 1).String(), "HighSpeed Scenario")
	assertText(t, scenarioRow(t, h.DB, 2).String(), "Toyland Scenario")
	assertText(t, scenarioRow(t, h.DB, 3).String(), "Artic Scenario")
	assertText(t, scenarioRow(t, h.DB, 4).String(), "Desertic Scenario")
	assertText(t, scenarioRow(t, h.DB, 5).String(), "Steam Scenario")
}

func TestImagesFollowTheIdOfTheScenarioNotItsName(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	assertText(t, models.ScenarioID(1).Image(), "/images/openttd/highSpeed_on.gif")
	assertText(t, models.ScenarioID(2).Image(), "/images/openttd/toyland_on.gif")
	assertText(t, models.ScenarioID(3).Image(), "/images/openttd/artic_on.gif")
	assertText(t, models.ScenarioID(4).Image(), "/images/openttd/desertic_on.gif")
	assertText(t, models.ScenarioID(5).Image(), "/images/openttd/steam_on.gif")

	assertText(t, models.ScenarioID(1).TrainImage(), "/images/openttd/high_speed_train.gif")
	assertText(t, models.ScenarioID(2).TrainImage(), "/images/openttd/toyland_train.gif")
	assertText(t, models.ScenarioID(3).TrainImage(), "/images/openttd/artic_train.gif")
	assertText(t, models.ScenarioID(4).TrainImage(), "/images/openttd/desertic_train.gif")
	assertText(t, models.ScenarioID(5).TrainImage(), "/images/openttd/steam_train.gif")

	// The path is keyed on the id of the row, which is what the page reads.
	assertText(t, models.ScenarioID(scenarioRow(t, h.DB, 3).ID).Image(), "/images/openttd/artic_on.gif")
}

func TestAScenarioOutsideTheEnumTakesTheDefaultBranchJavaNeverReaches(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	extra := insert(t, h.DB, &models.Scenario{Name: "Extra Scenario", GameID: 1})
	assertCount(t, extra, int64(6))
	assertText(t, scenarioRow(t, h.DB, extra).String(), "Extra Scenario")

	// Java raises `Cannot invoke "models.leaderboard.Scenario$Id.ordinal()" because the return value of
	// ...fromValue(long) is null` for both methods, so neither default is ever returned. Go answers the
	// defaults, which is the branch the Java source declares but cannot reach.
	assertText(t, models.ScenarioID(extra).Image(), "/images/openttd/openttdLogo.png")
	assertText(t, models.ScenarioID(extra).TrainImage(), "/images/openttd/high_speed_train.gif")
	// Same for the ids below the enum: 0 is what a missing id binds to.
	assertText(t, models.ScenarioID(0).Image(), "/images/openttd/openttdLogo.png")
	assertText(t, models.ScenarioID(0).TrainImage(), "/images/openttd/high_speed_train.gif")
	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(6))
}

func TestIdEnumMapsTheStoredValuesAndAnswersNothingOutOfRange(t *testing.T) {
	assertText(t, models.ScenarioID(1).Name(), "HighSpeed")
	assertText(t, models.ScenarioID(2).Name(), "Toyland")
	assertText(t, models.ScenarioID(3).Name(), "Artic")
	assertText(t, models.ScenarioID(4).Name(), "Desertic")
	assertText(t, models.ScenarioID(5).Name(), "Steam")
	assertText(t, models.ScenarioID(6).Name(), "")
	assertText(t, models.ScenarioID(0).Name(), "")
	assertText(t, models.ScenarioID(-1).Name(), "")

	assertCount(t, int64(models.ScenarioHighSpeed), int64(1))
	assertCount(t, int64(models.ScenarioToyland), int64(2))
	assertCount(t, int64(models.ScenarioArtic), int64(3))
	assertCount(t, int64(models.ScenarioDesertic), int64(4))
	assertCount(t, int64(models.ScenarioSteam), int64(5))

	// values() in the order the enum declares its constants, which is the order the robot lists its servers.
	assertText(t, scenarioIDNames(), "[HighSpeed, Toyland, Artic, Desertic, Steam]")
	assertCount(t, len(models.ScenarioIDs), 5)
}

// scenarioIDNames is java.util.Arrays.toString(Scenario.Id.values()) of the five constants.
func scenarioIDNames() string {
	out := make([]string, 0, len(models.ScenarioIDs))
	for _, id := range models.ScenarioIDs {
		out = append(out, id.Name())
	}
	return "[" + strings.Join(out, ", ") + "]"
}

func TestDeleteOfAScenarioAPlayedGamePointsAtIsRefusedByThePlayedGameRelation(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	h.LoadScores()

	game := newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(1))
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer01"), 1.0, 10.0)

	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(1))
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(1))

	assertForeignKeyFailure(t, h.DB.Exec("DELETE FROM Scenario WHERE id = ?", 1).Error, "PlayedGame")
}

func TestTheScenarioAndItsGameSurviveTheRefusedDelete(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	// The suite above's refused delete leaves the five rows in place; this is the state afterwards, with no
	// PlayedGame pointing at any of them.
	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(5))
	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(0))
	assertText(t, scenarioRow(t, h.DB, 1).String(), "HighSpeed Scenario")
	assertText(t, models.ScenarioID(1).Image(), "/images/openttd/highSpeed_on.gif")
}

func TestDeleteOfAScenarioNothingPointsAtRemovesItAndKeepsTheIdsOfTheOthers(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(5))
	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(0))

	if err := h.DB.Exec("DELETE FROM Scenario WHERE id = ?", 1).Error; err != nil {
		t.Fatalf("delete of a scenario nothing points at: %v", err)
	}

	// The remaining rows keep their ids, so the image of id 2 is still the Toyland one.
	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(4))
	assertText(t, names(allRows[models.Scenario](t, h.DB, "Scenario")),
		"[Toyland Scenario, Artic Scenario, Desertic Scenario, Steam Scenario]")
	if scenarioRow(t, h.DB, 1) != nil {
		t.Fatal("scenario 1 must be gone")
	}
	assertText(t, models.ScenarioID(2).Image(), "/images/openttd/toyland_on.gif")
	assertText(t, models.ScenarioID(2).TrainImage(), "/images/openttd/toyland_train.gif")
	assertCount(t, tableCount(t, h.DB, "Game"), int64(1))
}

func TestAScenarioMadeInGoIsUsableOnceItsScoresAndGameAreGone(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	h.LoadScores()

	toyland := scenarioRow(t, h.DB, 2)
	game := newGame(t, h.DB, toyland.ID, daysAgo(1))
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer01"), 1.0, 10.0)

	// Java's PlayedGame cascades to its scores, so game.delete() removes both rows. Go has no cascade for
	// that relation, so the DELETE of the game is refused while a score row points at it, and the scores go
	// first.
	assertForeignKeyFailure(t, h.DB.Exec("DELETE FROM PlayedGame WHERE id = ?", game).Error, "PlayedGameScore")
	if err := h.DB.Exec("DELETE FROM PlayedGameScore WHERE playedGame_id = ?", game).Error; err != nil {
		t.Fatalf("delete of the scores of game %d: %v", game, err)
	}
	if err := h.DB.Exec("DELETE FROM PlayedGame WHERE id = ?", game).Error; err != nil {
		t.Fatalf("delete of the score-less game: %v", err)
	}

	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(0))
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(0))

	if err := h.DB.Exec("DELETE FROM Scenario WHERE id = ?", toyland.ID).Error; err != nil {
		t.Fatalf("delete of the scenario whose games are gone: %v", err)
	}
	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(4))
	if scenarioRow(t, h.DB, 2) != nil {
		t.Fatal("scenario 2 must be gone")
	}
}
