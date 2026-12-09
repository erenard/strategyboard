// Package queries holds every SQL the application runs, so the parity with the Play app's JPQL is
// reviewable in one file.
//
// Two rules throughout:
//   - column names are the legacy ones (postedBy_id, playedGame_id, displayOrder, achivement);
//   - ordering is whatever Play produced. Play's JPQL mostly has no ORDER BY, and InnoDB answers those
//     in id order — the golden captures confirm it (the leaderboard slice, members by name).
//
// Paging mirrors Play's find(...).fetch(page, pageSize): page is 1-based, offset is (page-1)*pageSize.
package queries

import (
	"database/sql"
	"errors"
	"time"

	"gorm.io/gorm"

	"strategyboard/src/auth"
	"strategyboard/src/models"
)

// Store runs the queries against the www database.
type Store struct {
	g *gorm.DB
}

func New(g *gorm.DB) *Store { return &Store{g: g} }

// ErrNotFound is returned by the *ByID lookups for a row that does not exist. Handlers answer 404.
var ErrNotFound = errors.New("queries: no such row")

// offset is Play's firstResult for a 1-based page.
func offset(page, pageSize int) int {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 1
	}
	return (page - 1) * pageSize
}

// ~~~~~~~~~~~~ User

func (s *Store) UserByID(id int64) (*models.User, error) {
	var user models.User
	err := s.g.First(&user, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &user, err
}

func (s *Store) UserByEmail(email string) (*models.User, error) {
	var user models.User
	err := s.g.Where("email = ?", email).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &user, err
}

func (s *Store) UserByName(name string) (*models.User, error) {
	var user models.User
	err := s.g.Where("name = ?", name).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &user, err
}

func (s *Store) UserByUUID(uuid string) (*models.User, error) {
	var user models.User
	err := s.g.Where("uuid = ?", uuid).First(&user).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &user, err
}

func (s *Store) IsEmailAvailable(email string) (bool, error) {
	var n int64
	err := s.g.Model(models.User{}).Where("email = ?", email).Count(&n).Error
	return n == 0, err
}

// CreateUser is new User(email, password, name, group) followed by create(): a row that is active,
// not yet confirmed, and carries a fresh Codec.UUID() until the visitor clicks the confirmation link.
func (s *Store) CreateUser(email, passwordHash, name string, groupID int64) (*models.User, error) {
	user := models.User{
		Email:        email,
		PasswordHash: passwordHash,
		Name:         name,
		UUID:         auth.UUID(),
		Active:       true,
		Confirmed:    false,
		GroupID:      groupID,
	}
	if err := s.g.Create(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

// SaveUser is user.save() after a field mutation: Play's Hibernate session flushed every field of the
// row, so all six mutable columns are written here. uuid goes back as NULL when it is empty, which is
// what user.uuid = null does (the 1215 rows of the production dump that never logged in read back NULL,
// not ”).
func (s *Store) SaveUser(user *models.User) error {
	uuid := any(user.UUID)
	if user.UUID == "" {
		uuid = nil
	}
	return s.g.Model(models.User{}).Where("id = ?", user.ID).Updates(map[string]any{
		"email":        user.Email,
		"name":         user.Name,
		"passwordHash": user.PasswordHash,
		"uuid":         uuid,
		"active":       bool(user.Active),
		"confirmed":    bool(user.Confirmed),
		"group_id":     user.GroupID,
	}).Error
}

func (s *Store) IsUUIDAvailable(uuid string) (bool, error) {
	var n int64
	err := s.g.Model(models.User{}).Where("uuid = ?", uuid).Count(&n).Error
	return n == 0, err
}

// UsersActive is User.findAllActive(): only members who posted or played, ordered by name. This is
// what /users lists, and countActive() must count the same set or the pagination lies.
func (s *Store) UsersActive(page, pageSize int) ([]models.User, error) {
	var out []models.User
	err := s.g.Raw(activeUsersSQL+" ORDER BY u.name LIMIT ? OFFSET ?", pageSize, offset(page, pageSize)).Scan(&out).Error
	return out, err
}

func (s *Store) CountActiveUsers() (int64, error) {
	var n int64
	err := s.g.Raw("SELECT COUNT(*) FROM (" + activeUsersSQL + ") t").Scan(&n).Error
	return n, err
}

// activeUsersSQL is User.findAllActive() and User.countActive(): a member counts when the row is active
// and they have scored a game. Play also counted a member who had posted, which is what made the dump's
// list 776 long; with the forum feature gone the Post branch is dropped, so 11 accounts that posted but
// never played leave the Members page (765 remain).
const activeUsersSQL = `
	SELECT u.id, u.email, u.name, u.passwordHash, u.uuid, u.active, u.confirmed, u.group_id
	  FROM User u
	 WHERE u.active = 1
	   AND u.id IN (SELECT s.user_id FROM PlayedGameScore s)`

func (s *Store) UserGamesCount(userID int64) (int64, error) {
	var n int64
	err := s.g.Model(models.PlayedGameScore{}).Where("user_id = ?", userID).Count(&n).Error
	return n, err
}

func (s *Store) UserRecentGames(userID int64) ([]models.PlayedGame, error) {
	var out []models.PlayedGame
	err := s.g.Raw(`
		SELECT g.id, g.begin, g.end, g.scenario_id
		  FROM PlayedGameScore s JOIN PlayedGame g ON g.id = s.playedGame_id
		 WHERE s.user_id = ?
		 ORDER BY g.end DESC LIMIT 10`, userID).Scan(&out).Error
	return out, err
}

// ~~~~~~~~~~~~ UserGroup

func (s *Store) UserGroupByID(id int64) (*models.UserGroup, error) {
	var group models.UserGroup
	err := s.g.First(&group, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &group, err
}

func (s *Store) UserGroupByName(name string) (*models.UserGroup, error) {
	var group models.UserGroup
	err := s.g.Where("name = ?", name).First(&group).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &group, err
}

func (s *Store) UserGroupUsers(groupID int64, page, pageSize int) ([]models.User, error) {
	var out []models.User
	err := s.g.Where("group_id = ?", groupID).Order("id").
		Limit(pageSize).Offset(offset(page, pageSize)).Find(&out).Error
	return out, err
}

func (s *Store) UserGroupUsersCount(groupID int64) (int64, error) {
	var n int64
	err := s.g.Model(models.User{}).Where("group_id = ?", groupID).Count(&n).Error
	return n, err
}

// ~~~~~~~~~~~~ Leaderboard

func (s *Store) ScenarioByID(id int64) (*models.Scenario, error) {
	var scenario models.Scenario
	err := s.g.First(&scenario, id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	return &scenario, err
}

// LastPlayedGames is PlayedGame.getLastPlayedGames().
func (s *Store) LastPlayedGames() ([]models.PlayedGame, error) {
	var out []models.PlayedGame
	err := s.g.Raw(`SELECT id, begin, end, scenario_id FROM PlayedGame ORDER BY end DESC LIMIT 10`).Scan(&out).Error
	return out, err
}

// BestPlayedGame is one entry of PlayedGame.getBestPlayedGamesForScenarioId(): the game plus the
// achievement HQL's `max(s.achivement) as ma` put beside it. showBestGames prints `(int) playedGame[1]`,
// so the score the page shows is this value truncated.
type BestPlayedGame struct {
	Game        models.PlayedGame `gorm:"embedded"`
	Achievement float64           `gorm:"column:achievement"`
}

// BestGamesForScenario is PlayedGame.getBestPlayedGamesForScenarioId(): each user's best achievement in
// that scenario, best first, 10 games. The SQL mirrors the HQL Hibernate passed through -- one aggregate
// select over the score rows joined to their game, grouped by user. Two details carry Play's output:
// the tie-break is descending user id (MariaDB reverses the group scan when sorting by the max, which is
// what the golden pages show), and only the game id and the max are selected, because adding the game's
// own columns changes MariaDB's plan and it then picks a different game per user. The games are read back
// by id afterwards; the page prints the winner and the end date of that picked game.
func (s *Store) BestGamesForScenario(scenarioID int64) ([]BestPlayedGame, error) {
	var picked []struct {
		GameID      int64   `gorm:"column:game_id"`
		Achievement float64 `gorm:"column:achievement"`
		UserID      int64   `gorm:"column:user_id"`
	}
	if err := s.g.Raw(`
		SELECT g.id AS game_id, MAX(s.achivement) AS achievement, s.user_id
		  FROM PlayedGameScore s
		  JOIN PlayedGame g ON s.playedGame_id = g.id
		 WHERE g.scenario_id = ?
		 GROUP BY s.user_id
		 ORDER BY achievement DESC, s.user_id DESC
		 LIMIT 10`, scenarioID).Scan(&picked).Error; err != nil {
		return nil, err
	}

	ids := make([]int64, len(picked))
	for i, p := range picked {
		ids[i] = p.GameID
	}
	games := map[int64]models.PlayedGame{}
	if len(ids) > 0 {
		var rows []models.PlayedGame
		if err := s.g.Where("id IN ?", ids).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, game := range rows {
			games[game.ID] = game
		}
	}

	out := make([]BestPlayedGame, 0, len(picked))
	for _, p := range picked {
		out = append(out, BestPlayedGame{Game: games[p.GameID], Achievement: p.Achievement})
	}
	return out, nil
}

// PlayerScores is PlayedGameScore.getPlayerScores(from, to, page, pageSize): points is the sum of
// achivement/presenceRatio truncated to an integer, exactly as the HQL cast did.
func (s *Store) PlayerScores(from, to time.Time, page, pageSize int) ([]models.PlayerScore, error) {
	type row struct {
		Points    sql.NullInt64 `gorm:"column:points"`
		GameCount int64         `gorm:"column:games"`
		Player    models.User   `gorm:"embedded"`
	}
	q := `
		SELECT CAST(SUM(s.achivement / s.presenceRatio) AS SIGNED) AS points,
		       COUNT(*) AS games,
		       u.id, u.email, u.name, u.passwordHash, u.uuid, u.active, u.confirmed, u.group_id
		  FROM PlayedGameScore s
		  JOIN PlayedGame g ON g.id = s.playedGame_id
		  JOIN User u ON u.id = s.user_id
		 WHERE g.end >= ? AND g.end < ?
		 GROUP BY s.user_id, u.id, u.email, u.name, u.passwordHash, u.uuid, u.active, u.confirmed, u.group_id
		 ORDER BY points DESC, games DESC, u.id ASC
		 LIMIT ? OFFSET ?`
	var rows []row
	if err := s.g.Raw(q, from, to, pageSize, offset(page, pageSize)).Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]models.PlayerScore, len(rows))
	for i, r := range rows {
		out[i] = models.PlayerScore{
			Index:     int64(offset(page, pageSize)) + int64(i) + 1,
			Player:    r.Player,
			Points:    r.Points,
			GameCount: r.GameCount,
		}
	}
	return out, nil
}

// LastMonthPlayerScores is PlayedGameScore.getLastMonthPlayerScores(): the last month, page 1 of 10. It
// feeds the mini leaderboards of the home page and of the OpenTTD page.
// Java drops the page and pageSize its signature takes and always asks for page 1 of 10, so the arguments
// are gone here. Java reads its own System.currentTimeMillis() for the window; Go takes the app's clock, so
// a gate can freeze it and the leaderboard totals match the instant the oracle was captured.
func (s *Store) LastMonthPlayerScores(now time.Time) ([]models.PlayerScore, error) {
	return s.PlayerScores(now.AddDate(0, -1, 0), now, 1, 10)
}

// ScoreCount is PlayedGameScore.count(from, to): the number of distinct players in the window.
func (s *Store) ScoreCount(from, to time.Time) (int64, error) {
	var n int64
	err := s.g.Raw(`
		SELECT COUNT(DISTINCT s.user_id)
		  FROM PlayedGameScore s JOIN PlayedGame g ON g.id = s.playedGame_id
		 WHERE g.end >= ? AND g.end < ?`, from, to).Scan(&n).Error
	return n, err
}

// WinnerOfGame is PlayedGameScore.getWinner(game): the best achivement/presenceRatio of one game.
func (s *Store) WinnerOfGame(gameID int64) (*models.PlayerScore, error) {
	type row struct {
		Points sql.NullInt64 `gorm:"column:points"`
		Player models.User   `gorm:"embedded"`
	}
	var rows []row
	err := s.g.Raw(`
		SELECT CAST(s.achivement / s.presenceRatio AS SIGNED) AS points,
		       u.id, u.email, u.name, u.passwordHash, u.uuid, u.active, u.confirmed, u.group_id
		  FROM PlayedGameScore s JOIN User u ON u.id = s.user_id
		 WHERE s.playedGame_id = ?
		 ORDER BY points DESC LIMIT 1`, gameID).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &models.PlayerScore{Player: rows[0].Player, Points: rows[0].Points}, nil
}

// FirstScores is PlayedGameScore.all().fetch(10), the rows exportCSV writes.
func (s *Store) FirstScores(n int) ([]models.PlayedGameScore, error) {
	var out []models.PlayedGameScore
	err := s.g.Order("id").Limit(n).Find(&out).Error
	return out, err
}

// ~~~~~~~~~~~~ leaderboard writes

// GameScore is one participant's row of the game saveGame() writes.
type GameScore struct {
	UserID        int64
	Achievement   float64
	PresenceRatio float64
}

// SavePlayedGame is OpenttdService.saveGame()'s transaction: the PlayedGame row and one PlayedGameScore
// per participant, in one transaction. Play's JPA transaction rolled both back together when a write
// failed, and the Go store has no ambient transaction, so this owns the boundary: a game row never
// carries zero score rows. The robot's game starting date is the begin date; a scenario that never ran
// one gets now() (see robot.Service.SaveGame). The column names are the legacy ones, achivement included.
func (s *Store) SavePlayedGame(scenarioID int64, begin, end time.Time, scores []GameScore) (*models.PlayedGame, error) {
	game := &models.PlayedGame{ScenarioID: scenarioID, Begin: begin, End: end}
	err := s.g.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(game).Error; err != nil {
			return err
		}
		for _, score := range scores {
			row := models.PlayedGameScore{
				PlayedGameID:  game.ID,
				UserID:        score.UserID,
				Achivement:    score.Achievement,
				PresenceRatio: score.PresenceRatio,
			}
			if err := tx.Create(&row).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return game, nil
}
