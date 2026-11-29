// The played-game suite: test/PlayedGameModelTest.java.
//
// Java's JPABase.toString() answers "PlayedGame[id]" and the entity keeps a loaded `scores` collection;
// neither has a counterpart in Go, and both are pinned:
//
//   - models.PlayedGame.String() prints "begin - end", the pair the leaderboard pages show, because the
//     Go app has no entity label to print and the dates are what a game is about.
//   - scores is a collection Hibernate loads on demand. Go has no collection, so "how many score rows does
//     this game have" is answered by counting PlayedGameScore (countScores).
//   - The cascade Java declares (CascadeType.ALL on scores) exists only in Go for the CRUD controllers,
//     and none of them is a game: MariaDB refuses the DELETE of any game that holds score rows, loaded or
//     not, and a score-less game goes away. Java's loaded-collection case has no Go counterpart.
//   - getBestPlayedGamesForScenarioId() returns Object[] rows in Java (three columns, declared as
//     List<PlayedGame>). Go's queries.BestPlayedGame is the typed version: the game and the aggregated
//     achievement, and controllers.helpers.bestGameRows resolves the winner of the picked game instead of
//     the player column the HQL grouped by.
package suites_test

import (
	"testing"
	"time"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
)

// seedGames is PlayedGameModelTest.seedGames(): the twelve players, the five scenarios, two games and
// five scores.
func seedGames(t *testing.T, h *apptest.Harness) {
	t.Helper()
	h.LoadScores()
	h.LoadOpenttd()

	first := newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(3))
	second := newGame(t, h.DB, seedScenario(t, h, "toylandScenario"), daysAgo(1))
	newScore(t, h.DB, first, seedUser(t, h, "scorePlayer01"), 1.0, 100.0)
	newScore(t, h.DB, first, seedUser(t, h, "scorePlayer02"), 0.5, 40.0)
	newScore(t, h.DB, second, seedUser(t, h, "scorePlayer01"), 0.5, 90.0)
	newScore(t, h.DB, second, seedUser(t, h, "scorePlayer02"), 1.0, 10.0)
	newScore(t, h.DB, second, seedUser(t, h, "scorePlayer03"), 0.25, 30.0)
}

func lastPlayedGames(t *testing.T, store *queries.Store) []models.PlayedGame {
	t.Helper()
	games, err := store.LastPlayedGames()
	if err != nil {
		t.Fatalf("last played games: %v", err)
	}
	return games
}

func winnerOfGame(t *testing.T, store *queries.Store, gameID int64) *models.PlayerScore {
	t.Helper()
	winner, err := store.WinnerOfGame(gameID)
	if err != nil {
		t.Fatalf("winner of game %d: %v", gameID, err)
	}
	return winner
}

func bestGames(t *testing.T, store *queries.Store, scenarioID int64) []queries.BestPlayedGame {
	t.Helper()
	rows, err := store.BestGamesForScenario(scenarioID)
	if err != nil {
		t.Fatalf("best games of scenario %d: %v", scenarioID, err)
	}
	return rows
}

func TestAGameOfItsOwnCarriesItsScenarioItsTwoDatesAndNoScore(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	end := time.Now()
	id := newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), end)

	assertCount(t, id, int64(1))
	scenario := mustRow[models.Scenario](t, h.DB, "Scenario", 1)
	assertText(t, scenario.String(), "HighSpeed Scenario")
	assertCount(t, scenario.ID, int64(1))

	game := mustRow[models.PlayedGame](t, h.DB, "PlayedGame", id)
	// newGame() ends the game now and begins it an hour earlier. MariaDB keeps DATETIME to the second,
	// so the gap survives the round trip exactly.
	if !game.Begin.Before(game.End) {
		t.Fatalf("begin %s must be before end %s", game.Begin, game.End)
	}
	assertCount(t, int64(game.End.Sub(game.Begin).Seconds()), int64(3600))

	// Go prints the two dates, where Java prints "PlayedGame[1]": openttd/Openttd/index.html shows the
	// scenario name beside the game, so the game itself never renders a Java label.
	assertText(t, game.String(),
		game.Begin.Format("2006-01-02 15:04")+" - "+game.End.Format("2006-01-02 15:04"))

	assertCount(t, countScores(t, h.DB, id), int64(0))
	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(1))
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(0))
}

func TestScoresOfACreatedGameAreCountedNotCollected(t *testing.T) {
	h := apptest.New(t)
	seedGamesOnly(t, h)

	game := newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(1))
	score := newScore(t, h.DB, game, seedUser(t, h, "scorePlayer01"), 1.0, 10.0)

	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(1))
	assertCount(t, countScores(t, h.DB, game), int64(1))
	// Java's names(loaded.scores) prints "PlayedGameScore[1]"; Go prints the id of the same row.
	assertText(t, idList(scoreIDs(t, h.DB)), "[1]")
	assertCount(t, score, int64(1))
}

func seedGamesOnly(t *testing.T, h *apptest.Harness) {
	t.Helper()
	h.LoadScores()
	h.LoadOpenttd()
}

func TestLastPlayedGamesAreOrderedByTheirEndDate(t *testing.T) {
	h := apptest.New(t)
	seedGamesOnly(t, h)

	newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(5))
	newGame(t, h.DB, seedScenario(t, h, "toylandScenario"), daysAgo(2))
	newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(1))

	// Ordered by end descending: the newest of the three comes back first.
	assertText(t, gameLines(t, h.Store, lastPlayedGames(t, h.Store)),
		"[3:HighSpeed Scenario scores=0, 2:Toyland Scenario scores=0, 1:HighSpeed Scenario scores=0]")
	// The same rows as ids, which pins the order without the dates of the moment of creation.
	assertText(t, gameIds(lastPlayedGames(t, h.Store)), "[3, 2, 1]")
	assertCount(t, len(lastPlayedGames(t, h.Store)), 3)
	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(3))
	// Three games is below the 10-row window, so none is dropped.
	assertCount(t, lastPlayedGames(t, h.Store)[0].ID, int64(3))
	assertCount(t, lastPlayedGames(t, h.Store)[1].ID, int64(2))
	assertCount(t, lastPlayedGames(t, h.Store)[2].ID, int64(1))

	// The scenario beside each row, which is what the page prints.
	assertText(t, scenarioName(t, h.Store, lastPlayedGames(t, h.Store)[0].ScenarioID), "HighSpeed Scenario")
	assertText(t, scenarioName(t, h.Store, lastPlayedGames(t, h.Store)[1].ScenarioID), "Toyland Scenario")
	assertText(t, scenarioName(t, h.Store, lastPlayedGames(t, h.Store)[2].ScenarioID), "HighSpeed Scenario")
}

func scenarioName(t *testing.T, store *queries.Store, scenarioID int64) string {
	t.Helper()
	scenario, err := store.ScenarioByID(scenarioID)
	if err != nil {
		t.Fatalf("scenario %d: %v", scenarioID, err)
	}
	if scenario == nil {
		t.Fatalf("no scenario %d", scenarioID)
	}
	return scenario.String()
}

func TestWinnerIsNullForAGameWithoutAnyScore(t *testing.T) {
	h := apptest.New(t)
	seedGamesOnly(t, h)

	id := newGame(t, h.DB, seedScenario(t, h, "articScenario"), daysAgo(1))

	// getWinner() answers null, and describeScore() renders that null as the string "null".
	if winner := winnerOfGame(t, h.Store, id); winner != nil {
		t.Fatalf("a game without scores must have no winner: %v", describeScore(winner))
	}
	assertText(t, describeScore(nil), "null")
}

func TestWinnerIsThePlayerWithTheBestAchievementPerPresence(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	// Game 1: player01 scores 100 at presence 1.0 (quotient 100), player02 40 at 0.5 (80).
	// Game 2: player01 90 at 0.5 (180), player02 10 at 1.0 (10), player03 30 at 0.25 (120).
	assertText(t, describeScore(winnerOfGame(t, h.Store, 1)),
		"index=0 player=Score Player 01 id=5 points=100 games=null")
	assertText(t, describeScore(winnerOfGame(t, h.Store, 2)),
		"index=0 player=Score Player 01 id=5 points=180 games=null")
}

func TestBestGamesForAScenarioAreGameAndAchievementRows(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	high := bestGames(t, h.Store, int64(models.ScenarioHighSpeed))
	assertCount(t, len(high), 2)
	// The player with the best achievement of game 1 comes first, then the second player. Java prints
	// "[PlayedGame[1], 100.0, Score Player 01]"; Go prints the game id and the aggregated achievement.
	assertText(t, bestLines(high), "[1:100.0, 1:40.0]")
	assertText(t, doubleText(high[0].Achievement), "100.0")
	assertText(t, doubleText(high[1].Achievement), "40.0")

	toyland := bestGames(t, h.Store, int64(models.ScenarioToyland))
	assertText(t, bestLines(toyland), "[2:90.0, 2:30.0, 2:10.0]")

	// The winner helpers bestGameRows resolves is the best player of the whole picked game, which is the
	// row the page shows beside the achievement.
	assertText(t, describeScore(winnerOfGame(t, h.Store, high[0].Game.ID)),
		"index=0 player=Score Player 01 id=5 points=100 games=null")
}

func TestBestGamesOfAScenarioNobodyPlayedAnswerNoRows(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	steam := bestGames(t, h.Store, int64(models.ScenarioSteam))
	assertCount(t, len(steam), 0)
	assertText(t, bestLines(steam), "[]")
}

func TestDeleteOfAGameThatHasScoresIsRefusedByTheScoreRelation(t *testing.T) {
	h := apptest.New(t)
	seedGamesOnly(t, h)

	game := newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(1))
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer01"), 1.0, 10.0)

	assertCount(t, countScores(t, h.DB, game), int64(1))
	assertForeignKeyFailure(t, h.DB.Exec("DELETE FROM PlayedGame WHERE id = ?", game).Error, "PlayedGameScore")
}

func TestDeleteOfAGameWithoutScoresRemovesIt(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	game := newGame(t, h.DB, seedScenario(t, h, "deserticScenario"), daysAgo(2))
	assertCount(t, countScores(t, h.DB, game), int64(0))

	if err := h.DB.Exec("DELETE FROM PlayedGame WHERE id = ?", game).Error; err != nil {
		t.Fatalf("delete of a score-less game: %v", err)
	}
	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(0))

	// The scenario survives its game.
	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(5))
}

func TestTheGameAndItsScoresSurviveTheRefusedDelete(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(2))
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(5))
	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(5))
	// test/data.yml (4 accounts) plus test/scores-data.yml (12 players).
	assertCount(t, tableCount(t, h.DB, "User"), int64(16))
}
