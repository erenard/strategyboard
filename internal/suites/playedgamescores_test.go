// The played-game-score suite: test/PlayedGameScoreModelTest.java, the row the leaderboard aggregates.
//
// Java's blank row prints "PlayedGameScore[]" through JPABase.toString(), and @Required on playedGame and
// user is a validation annotation rather than a schema constraint, so Java persists a score whose player is
// null. Neither survives in Go, and both are pinned:
//
//   - models.PlayedGameScore has no String(): the leaderboard reads the ratio fields and the ids, so the
//     suite asserts those instead of a label.
//   - UserID is a plain int64, so a row built in code would carry user 0, which MariaDB refuses through the
//     foreign key. The application never builds a score without a player (the robot writes them), and the
//     NULL form is reproducible only through raw SQL - see the test below, where the leaderboard join drops
//     the row Java lists as a player of null.
package suites_test

import (
	"testing"
	"time"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
)

func playerScores(t *testing.T, store *queries.Store, from, to time.Time, page, pageSize int) []models.PlayerScore {
	t.Helper()
	rows, err := store.PlayerScores(from, to, page, pageSize)
	if err != nil {
		t.Fatalf("player scores: %v", err)
	}
	return rows
}

func scoreCount(t *testing.T, store *queries.Store, from, to time.Time) int64 {
	t.Helper()
	count, err := store.ScoreCount(from, to)
	if err != nil {
		t.Fatalf("count of players: %v", err)
	}
	return count
}

func TestABlankScoreCarriesZeroRatiosAndNoRelation(t *testing.T) {
	// presenceRatio and achivement are primitive double in Java, so they are never null; Go's zero value
	// is the same 0.0, and the two relations are 0 ids rather than Java's null references.
	var blank models.PlayedGameScore

	assertCount(t, blank.ID, int64(0))
	assertText(t, doubleText(blank.PresenceRatio), "0.0")
	assertText(t, doubleText(blank.Achivement), "0.0")
	assertCount(t, blank.PlayedGameID, int64(0))
	assertCount(t, blank.UserID, int64(0))

	h := apptest.New(t)
	h.LoadOpenttd()
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(0))
}

func TestAScoreWithoutAPlayerIsStoredOnlyByRawSQLAndDroppedByTheLeaderboard(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	game := newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(1))

	// Go's row cannot express a missing player: UserID is int64, so a value built in code carries 0 and
	// MariaDB refuses it through the foreign key. Java stores NULL, which the row below writes by hand.
	assertForeignKeyFailure(t, h.DB.Exec(
		"INSERT INTO PlayedGameScore (playedGame_id, presenceRatio, achivement, user_id) VALUES (?, 1.0, 42.0, 0)",
		game).Error, "User")

	result := h.DB.Exec(
		"INSERT INTO PlayedGameScore (playedGame_id, presenceRatio, achivement, user_id) VALUES (?, 1.0, 42.0, NULL)",
		game)
	if result.Error != nil {
		t.Fatalf("raw insert of a score without a player: %v", result.Error)
	}
	assertCount(t, result.RowsAffected, int64(1))
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(1))

	// The refused insert above still consumed an auto-increment id, so the row that goes in is 2: Java's
	// names(PlayedGameScore.findAll()) prints "[PlayedGameScore[1]]" for the same single row.
	assertText(t, idList(scoreIDs(t, h.DB)), "[2]")
	assertCount(t, countScores(t, h.DB, game), int64(1))

	// The row joins the game of its own, but the leaderboard - which joins User - drops it, and COUNT(DISTINCT)
	// ignores the NULL, so the period answers no player at all where Java answers one.
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 10)), "[]")
	assertCount(t, scoreCount(t, h.Store, epoch(), daysAgo(-365)), int64(0))
	assertText(t, describeScore(winnerOfGame(t, h.Store, game)), "null")
}

func TestTheRatiosOfTheRowsAreStoredExactlyAsTheyWereGiven(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	game := newGame(t, h.DB, seedScenario(t, h, "articScenario"), daysAgo(2))

	score := newScore(t, h.DB, game, seedUser(t, h, "admin"), 0.25, 30.0)

	assertCount(t, score, int64(1))
	row := mustRow[models.PlayedGameScore](t, h.DB, "PlayedGameScore", score)
	assertText(t, doubleText(row.PresenceRatio), "0.25")
	assertText(t, doubleText(row.Achivement), "30.0")
	assertText(t, scenarioName(t, h.Store, mustRow[models.PlayedGame](t, h.DB, "PlayedGame", row.PlayedGameID).ScenarioID),
		"Artic Scenario")
	assertText(t, userByID(t, h.Store, row.UserID).String(), "Admin")

	// The game's score rows are counted, not collected: Java's collection stays empty until the entity is
	// read back, and the count answers 1 either way.
	assertCount(t, countScores(t, h.DB, game), int64(1))
	assertText(t, idList(scoreIDs(t, h.DB)), "[1]")
}

func TestWinnerIgnoresARowWhosePresenceRatioIsZero(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	// 0.0 / 0.0 divides by zero, which MariaDB answers NULL: the row neither adds points, since SUM() skips
	// NULL, nor wins, since ORDER BY points DESC puts NULL last.
	newScore(t, h.DB, 1, seedUser(t, h, "scorePlayer03"), 0.0, 0.0)
	assertCount(t, countScores(t, h.DB, 1), int64(3))

	assertText(t, describeScore(winnerOfGame(t, h.Store, 1)),
		"index=0 player=Score Player 01 id=5 points=100 games=null")
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 10)),
		"[index=1 player=Score Player 01 id=5 points=280 games=2, "+
			"index=2 player=Score Player 03 id=7 points=120 games=2, "+
			"index=3 player=Score Player 02 id=6 points=90 games=2]")

	// Ending the window at the end of the first game keeps only the row that divides by zero, so the sum of
	// that player is NULL: MariaDB still lists the player, with null points, sorted last.
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(2), 1, 10)),
		"[index=1 player=Score Player 01 id=5 points=100 games=1, "+
			"index=2 player=Score Player 02 id=6 points=80 games=1, "+
			"index=3 player=Score Player 03 id=7 points=null games=1]")

	// count() counts players, so the player of null points is counted here.
	assertCount(t, scoreCount(t, h.Store, epoch(), daysAgo(2)), int64(3))
}

func TestPlayerScoresSumTheRatiosOfEveryGameOfThePlayerInTheWindow(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 10)),
		"[index=1 player=Score Player 01 id=5 points=280 games=2, "+
			"index=2 player=Score Player 03 id=7 points=120 games=1, "+
			"index=3 player=Score Player 02 id=6 points=90 games=2]")

	// Upper bound exclusive: a window ending two days ago keeps game 1 only, so 100 and 80.
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(2), 1, 10)),
		"[index=1 player=Score Player 01 id=5 points=100 games=1, "+
			"index=2 player=Score Player 02 id=6 points=80 games=1]")

	// A window ending before the oldest game answers nothing at all.
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(4), 1, 10)), "[]")
	assertCount(t, scoreCount(t, h.Store, epoch(), daysAgo(4)), int64(0))

	// Java's null from is the epoch and null to is now; Go has no null arguments, so the suite passes the
	// same two instants and the three rows come back unchanged.
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), time.Now(), 1, 10)),
		"[index=1 player=Score Player 01 id=5 points=280 games=2, "+
			"index=2 player=Score Player 03 id=7 points=120 games=1, "+
			"index=3 player=Score Player 02 id=6 points=90 games=2]")
}

func TestPlayerScoresPageByOffsetAndNumberTheIndexFromThePageStart(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 2)),
		"[index=1 player=Score Player 01 id=5 points=280 games=2, "+
			"index=2 player=Score Player 03 id=7 points=120 games=1]")
	// The index of page 2 continues where page 1 stopped, because it is 1 + (page - 1) * pageSize.
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 2, 2)),
		"[index=3 player=Score Player 02 id=6 points=90 games=2]")
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 3, 2)), "[]")
}

func TestEqualPointsBreakOnTheGameCountThenOnTheUserId(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.LoadOpenttd()

	// Three players of one game, all answering 50 points, so the points column cannot separate them and the
	// user ids decide: Score Player 04 = 8, 05 = 9, 06 = 10.
	game := newGame(t, h.DB, seedScenario(t, h, "deserticScenario"), daysAgo(1))
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer04"), 1.0, 50.0)
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer05"), 2.0, 100.0)
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer06"), 1.0, 50.0)

	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 10)),
		"[index=1 player=Score Player 04 id=8 points=50 games=1, "+
			"index=2 player=Score Player 05 id=9 points=50 games=1, "+
			"index=3 player=Score Player 06 id=10 points=50 games=1]")

	// getWinner() orders by the same single column, so its answer is the first user id too: MariaDB scans the
	// rows of the game in the order they were inserted, which is the order Java's driver answered.
	assertText(t, describeScore(winnerOfGame(t, h.Store, game)),
		"index=0 player=Score Player 04 id=8 points=50 games=null")
}

func TestCountOfAPeriodCountsThePlayersNotTheScoreRows(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	// Five rows over two games, three distinct players: nbScores of the leaderboard is this number.
	assertCount(t, scoreCount(t, h.Store, epoch(), daysAgo(-365)), int64(3))
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(5))
	assertCount(t, scoreCount(t, h.Store, epoch(), daysAgo(2)), int64(2))
	assertCount(t, scoreCount(t, h.Store, daysAgo(365), daysAgo(364)), int64(0))
}

func TestLastMonthPlayerScoresIgnoreTheirPageAndPageSize(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	// Java drops the page and pageSize its signature takes and always asks for page 1 of 10, so Go drops the
	// arguments from the signature: the sidebar of openttd/Scores/show.html never paginates. Java reads its
	// own System.currentTimeMillis() for the window; Go takes the clock, so a page test can freeze it.
	lastMonth := lastMonthPlayerScores(t, h.Store)
	assertText(t, scoreLines(lastMonth),
		"[index=1 player=Score Player 01 id=5 points=280 games=2, "+
			"index=2 player=Score Player 03 id=7 points=120 games=1, "+
			"index=3 player=Score Player 02 id=6 points=90 games=2]")
	assertText(t, scoreLines(lastMonth),
		scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 10)))
	assertCount(t, len(lastMonth), 3)
}

func lastMonthPlayerScores(t *testing.T, store *queries.Store) []models.PlayerScore {
	t.Helper()
	rows, err := store.LastMonthPlayerScores(time.Now())
	if err != nil {
		t.Fatalf("last month player scores: %v", err)
	}
	return rows
}

func TestDeleteRemovesTheScoreAndLeavesItsGameAndPlayer(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	game := newGame(t, h.DB, seedScenario(t, h, "toylandScenario"), daysAgo(1))
	score := newScore(t, h.DB, game, seedUser(t, h, "admin"), 1.0, 50.0)

	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(1))
	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(1))

	if err := h.DB.Exec("DELETE FROM PlayedGameScore WHERE id = ?", score).Error; err != nil {
		t.Fatalf("delete of a score: %v", err)
	}

	// The game keeps its row, with no score beside it, and its winner becomes null.
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(0))
	assertCount(t, tableCount(t, h.DB, "PlayedGame"), int64(1))
	assertCount(t, tableCount(t, h.DB, "Scenario"), int64(5))
	assertCount(t, tableCount(t, h.DB, "User"), int64(4))
	assertCount(t, countScores(t, h.DB, game), int64(0))
	if winner := winnerOfGame(t, h.Store, game); winner != nil {
		t.Fatalf("a game without scores must have no winner: %v", describeScore(winner))
	}
}

func TestTheScoreRowsOfAPlayerAreDeletedBeforeThePlayer(t *testing.T) {
	h := apptest.New(t)
	seedGames(t, h)

	// PlayedGameScore.user_id is a plain foreign key with no cascade, so a player that scored cannot be
	// removed until its rows are gone - the order admin/Users would have to follow.
	assertForeignKeyFailure(t, h.DB.Exec("DELETE FROM User WHERE id = ?", seedUser(t, h, "scorePlayer01")).Error, "PlayedGameScore")

	if err := h.DB.Exec("DELETE FROM PlayedGameScore WHERE user_id = ?", seedUser(t, h, "scorePlayer01")).Error; err != nil {
		t.Fatalf("delete of the scores of player01: %v", err)
	}
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(3))
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 10)),
		"[index=1 player=Score Player 03 id=7 points=120 games=1, "+
			"index=2 player=Score Player 02 id=6 points=90 games=2]")
}
