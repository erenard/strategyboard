// The player-score suite: test/PlayerScoreTest.java, models.leaderboard.PlayerScore - the value object the
// leaderboard templates render.
//
// It is not an entity in either branch: nothing saves, refreshes or deletes one. Both getPlayerScores() and
// getWinner() build one per row of their query, and the templates read index, player, points and gameCount.
//
//   - Java's four fields are uninitialised, so a blank row answers 0 for index and null for player, points
//     and gameCount. Go's zero value answers 0 for the three numbers too, and describeScore turns the two
//     Java nulls back into "null": an unset player is id 0, an unset gameCount is 0 because a real COUNT(*)
//     is never 0. Points is a sql.NullInt64, the one field that keeps null as null.
//   - Java has no toString() override, so the string is the identity hash of the object; Go has no String()
//     at all, which is the same fact: no template ever prints a PlayerScore directly.
//   - getWinner() fills only points and player, so the winner line never shows a rank or a game count.
package suites_test

import (
	"reflect"
	"strconv"
	"testing"
	"time"

	"strategyboard/internal/apptest"
	"strategyboard/internal/models"
)

func TestABlankScoreHasNoPlayerNoPointsNoGameCountAndIndexZero(t *testing.T) {
	var blank models.PlayerScore

	assertCount(t, blank.Index, int64(0))
	assertCount(t, blank.Player.ID, int64(0))
	assertText(t, blank.Player.String(), "")
	assertText(t, flagText(blank.Points.Valid), "false")
	assertCount(t, blank.GameCount, int64(0))

	// The four fields are the whole struct: nothing is inherited and nothing is computed.
	assertText(t, structFieldNames(models.PlayerScore{}), "GameCount,Index,Player,Points")
	// Java prints index 0 as 0 and the three references as null, which describeScore reproduces.
	assertText(t, describeScore(&blank), "index=0 player=null id=null points=null games=null")
}

func TestTheScoreIsNotAnEntityAndHasNoStringOverride(t *testing.T) {
	var blank models.PlayerScore

	// A plain struct, so no save/refresh/delete is available on it, and no String() method exists either:
	// Java's Object.toString() is the class name plus the identity hash, which no template can print usefully.
	assertText(t, reflect.TypeOf(blank).String(), "models.PlayerScore")
	assertCount(t, reflect.TypeOf(blank).NumMethod(), 0)
	assertText(t, flagText(reflect.TypeOf(blank).Implements(reflect.TypeOf((*named)(nil)).Elem())), "false")
}

func TestGetPlayerScoresFillsEveryFieldOfTheScore(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.LoadOpenttd()

	game := newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(1))
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer01"), 1.0, 100.0)
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer02"), 2.0, 100.0)

	rows := playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 10)
	assertCount(t, len(rows), 2)

	assertCount(t, rows[0].Index, int64(1))
	assertCount(t, rows[1].Index, int64(2))
	// Both players answer 50 and 100 points, so the points separate them here.
	assertText(t, rows[0].Player.String(), "Score Player 01")
	assertText(t, rows[1].Player.String(), "Score Player 02")
	assertText(t, describeScore(&rows[0]), "index=1 player=Score Player 01 id=5 points=100 games=1")
	assertText(t, describeScore(&rows[1]), "index=2 player=Score Player 02 id=6 points=50 games=1")
	assertText(t, strconvFormat(rows[0].Points.Int64), "100")
	assertText(t, strconvFormat(rows[1].Points.Int64), "50")
	assertText(t, strconvFormat(rows[1].GameCount), "1")

	// The player of a score is the User row itself, so the template reads its name and address.
	assertText(t, rows[0].Player.Email, "player01@domain.com")
	assertText(t, rows[0].Player.Name, "Score Player 01")
}

func TestGetWinnerFillsOnlyThePointsAndThePlayerOfTheScore(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.LoadOpenttd()

	game := newGame(t, h.DB, seedScenario(t, h, "toylandScenario"), daysAgo(2))
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer03"), 0.5, 60.0)
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer04"), 1.0, 40.0)

	winner := winnerOfGame(t, h.Store, game)
	assertText(t, describeScore(winner), "index=0 player=Score Player 03 id=7 points=120 games=null")

	// getWinner() never numbers the row nor counts the games: the query is per game, not per period.
	assertCount(t, winner.Index, int64(0))
	assertCount(t, winner.GameCount, int64(0))
	assertText(t, winner.Player.Name, "Score Player 03")
}

func TestPointsStayNullWhenTheQuotientOfTheOnlyScoreIsNotNullable(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.LoadOpenttd()

	// achivement / presenceRatio divides by zero, MariaDB answers NULL, and SUM(NULL) stays NULL, so the row
	// is listed with no points but with its game count.
	game := newGame(t, h.DB, seedScenario(t, h, "toylandScenario"), daysAgo(1))
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer12"), 0.0, 75.0)

	rows := playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 10)
	assertText(t, scoreLines(rows), "[index=1 player=Score Player 12 id=16 points=null games=1]")
	assertText(t, flagText(rows[0].Points.Valid), "false")

	// The game still has a winner, because getWinner() reads the quotient of the row itself.
	assertText(t, describeScore(winnerOfGame(t, h.Store, game)),
		"index=0 player=Score Player 12 id=16 points=null games=null")
}

func TestAScoreOfAGameWithoutRowsIsNeverBuilt(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()

	empty := newGame(t, h.DB, seedScenario(t, h, "articScenario"), daysAgo(1))

	// getWinner() answers nil rather than an empty PlayerScore, so the template checks for nil.
	if winner := winnerOfGame(t, h.Store, empty); winner != nil {
		t.Fatalf("a game without scores must have no winner: %v", describeScore(winner))
	}
	assertText(t, describeScore(nil), "null")
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), daysAgo(-365), 1, 10)), "[]")
	assertCount(t, countScores(t, h.DB, empty), int64(0))
}

// strconvFormat is String.valueOf of a number, which is what the Java suites print for points and gameCount.
func strconvFormat(value int64) string {
	return strconv.FormatInt(value, 10)
}

func TestScoresReadBackTheirWindowAsSecondsNotAsStrings(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.LoadOpenttd()

	// The window bound is a DATETIME comparison, so the second is the finest resolution a game end can have:
	// MariaDB truncates the sub-second part of daysAgo(1), and the stored value reads back equal to it.
	id := newGame(t, h.DB, seedScenario(t, h, "steamScenario"), daysAgo(1))
	game := mustRow[models.PlayedGame](t, h.DB, "PlayedGame", id)
	newScore(t, h.DB, id, seedUser(t, h, "scorePlayer05"), 1.0, 20.0)

	rows := playerScores(t, h.Store, game.End.Add(-time.Second), game.End.Add(time.Second), 1, 10)
	assertText(t, scoreLines(rows), "[index=1 player=Score Player 05 id=9 points=20 games=1]")
	// The upper bound is exclusive, so the same game drops out at its own end instant, while the lower bound
	// is inclusive and keeps it.
	assertText(t, scoreLines(playerScores(t, h.Store, epoch(), game.End, 1, 10)), "[]")
	assertText(t, scoreLines(playerScores(t, h.Store, game.End, game.End.Add(time.Hour), 1, 10)),
		"[index=1 player=Score Player 05 id=9 points=20 games=1]")
}
