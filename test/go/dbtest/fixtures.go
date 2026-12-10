// The fixture rows of test/data.yml and its three extra files, transcribed so the ported suites seed the
// same database Play's did.
//
// They are Go data, not YAML: Play parsed the files with SnakeYAML through Fixtures.loadModels(), which
// instantiated each entity and set its fields. A parser here would need a dependency and would still
// have to name every field, and the ordering - the whole point of those files - is clearer as slices.
//
// The forum entities of those files - categories, permissions, forums, topics, posts, attachments and
// messages - are not loaded any more: the feature is gone, and the schema keeps their tables with no
// rows. The rows data.yml still carries are the four UserGroups, its four Users, and the leaderboard
// entities of the extra files.
package dbtest

import (
	"fmt"
	"reflect"
	"testing"

	"gorm.io/gorm"

	"strategyboard/src/models"
)

// PasswordHash is the value test/data.yml stores for every account: hexMD5 of Password.
const PasswordHash = "5ebe2294ecd0e0f08eab7690d2a6ee69"

// Seed holds the primary key of every fixture entity by alias. Play's Fixtures keeps the same cache in a
// static field for the whole JVM run, so a second data file can reference data.yml's aliases; Load and
// the LoadX helpers fill the same maps.
type Seed struct {
	Groups      map[string]int64
	Users       map[string]int64
	Games       map[string]int64
	Scenarios   map[string]int64
	PlayedGames map[string]int64
	Scores      map[string]int64
}

func NewSeed() *Seed {
	return &Seed{
		Groups:      map[string]int64{},
		Users:       map[string]int64{},
		Games:       map[string]int64{},
		Scenarios:   map[string]int64{},
		PlayedGames: map[string]int64{},
		Scores:      map[string]int64{},
	}
}

// ids reads one alias out of a table's map and fails the test when the fixture was never loaded, which
// is the only way an assertion can name an entity by alias.
func (s *Seed) ids(table string) map[string]int64 {
	switch table {
	case "UserGroup":
		return s.Groups
	case "User":
		return s.Users
	case "Game":
		return s.Games
	case "Scenario":
		return s.Scenarios
	case "PlayedGame":
		return s.PlayedGames
	case "PlayedGameScore":
		return s.Scores
	default:
		panic("dbtest: unknown fixture table " + table)
	}
}

// Group, User, Game, Scenario, ... are the ids Play assigned to the named fixtures, so a suite can
// address /users/3 the way the Java one does.
func (s *Seed) Group(t *testing.T, alias string) int64      { return s.alias(t, "UserGroup", alias) }
func (s *Seed) User(t *testing.T, alias string) int64       { return s.alias(t, "User", alias) }
func (s *Seed) Game(t *testing.T, alias string) int64       { return s.alias(t, "Game", alias) }
func (s *Seed) Scenario(t *testing.T, alias string) int64   { return s.alias(t, "Scenario", alias) }
func (s *Seed) PlayedGame(t *testing.T, alias string) int64 { return s.alias(t, "PlayedGame", alias) }
func (s *Seed) Score(t *testing.T, alias string) int64      { return s.alias(t, "PlayedGameScore", alias) }

func (s *Seed) alias(t *testing.T, table, name string) int64 {
	t.Helper()
	id, ok := s.ids(table)[name]
	if !ok {
		t.Fatalf("dbtest: fixture %s(%s) was never loaded", table, name)
	}
	return id
}

// insert writes one row and returns the id MariaDB gave it. GORM takes the primary key from
// LastInsertId, which is what makes the ids of a Reset + Load sequence match Play's. The id is read back
// through reflection because every model names its primary key ID, and the callers pass a pointer to
// each model type in turn.
func insert(t *testing.T, g *gorm.DB, row any, alias string, into map[string]int64) int64 {
	t.Helper()
	if reflect.ValueOf(row).Kind() != reflect.Pointer {
		t.Fatalf("dbtest: insert %s(%s): pass a pointer, GORM writes the primary key into the row", alias, reflect.TypeOf(row).Name())
	}
	if err := g.Create(row).Error; err != nil {
		t.Fatalf("dbtest: insert %s(%s): %v", reflect.TypeOf(row).Elem().Name(), alias, err)
	}
	id := reflect.ValueOf(row).Elem().FieldByName("ID").Int()
	if id == 0 {
		t.Fatalf("dbtest: insert %s(%s): no primary key returned", reflect.TypeOf(row).Elem().Name(), alias)
	}
	into[alias] = id
	return id
}

// ~~~~~~~~~~~~ test/data.yml

// Load inserts the rows of test/data.yml, in the order the file lists them. Reset must run first: the
// auto increment has to start at 1, so the ids the assertions pin (admin=1, modo=2, bob=3, anonymous=4,
// the scenarios 1..5) hold.
//
// data.yml's categories, permissions, forums, topics and posts are the forum rows of the file: they
// graded access through Permission.accessLevel and fed the news column of the home page, and neither
// exists any more. The file's ordering note - mainCategory as the SECOND category, because
// Profile.Security.check() fell back to Category.findById(2) - goes with that fallback.
func Load(t *testing.T, g *gorm.DB) *Seed {
	t.Helper()
	s := NewSeed()

	// UserGroups 1..4. data.yml names them admin, moderators, users, anonymous; the rows hold the
	// names the app prints (Admin, Moderators, General, Anonymous). Only the admin flag decides a
	// profile now, so Admin is the group that reaches moderation.
	groups := []models.UserGroup{
		{Name: "Admin", Description: "Admin", Admin: models.Bit(true)},
		{Name: "Moderators", Description: "Moderators"},
		{Name: "General", Description: "General"},
		{Name: "Anonymous", Description: "Anonymous"},
	}
	for i, alias := range []string{"admin", "moderators", "users", "anonymous"} {
		insert(t, g, &groups[i], alias, s.Groups)
	}

	// Users 1..4. confirmed defaults to false, so the logged-in accounts opt in explicitly. The
	// anonymous row must match the anonymous.email key: Profile.checkAccess() puts that email in the
	// session and Profile.Security.check() looks the user up by it.
	users := []models.User{
		{Email: "admin@domain.com", PasswordHash: PasswordHash, Name: "Admin", GroupID: s.Groups["admin"],
			Active: models.Bit(true), Confirmed: models.Bit(true)},
		{Email: "modo@domain.com", PasswordHash: PasswordHash, Name: "Moderator", GroupID: s.Groups["moderators"],
			Active: models.Bit(true), Confirmed: models.Bit(true)},
		{Email: "bob@domain.com", PasswordHash: PasswordHash, Name: "Bob", GroupID: s.Groups["users"],
			Active: models.Bit(true), Confirmed: models.Bit(true)},
		{Email: "anonymous@domain.com", Name: "Anonymous", GroupID: s.Groups["anonymous"],
			Active: models.Bit(true)},
	}
	for i, alias := range []string{"admin", "modo", "bob", "anonymous"} {
		id := insert(t, g, &users[i], alias, s.Users)
		nullUUID(t, g, id)
	}

	return s
}

// ~~~~~~~~~~~~ test/index-data.yml

// LoadIndex adds the two accounts of test/index-data.yml. The counters of data.yml continue - nothing
// deletes rows between the two loads - so they are users 5 and 6.
//
// The file's news topics, posts, attachments and message went with the forum feature; the home page
// reads the leaderboard alone, and the suite seeds the scores it asserts.
func LoadIndex(t *testing.T, g *gorm.DB, s *Seed) {
	t.Helper()
	users := []models.User{
		{Email: "index@domain.com", PasswordHash: PasswordHash, Name: "Index User", GroupID: s.Groups["users"],
			Active: models.Bit(true), Confirmed: models.Bit(true)},
		{Email: "news@domain.com", PasswordHash: PasswordHash, Name: "News Author", GroupID: s.Groups["users"],
			Active: models.Bit(true), Confirmed: models.Bit(true)},
	}
	for i, alias := range []string{"indexUser", "newsAuthor"} {
		id := insert(t, g, &users[i], alias, s.Users)
		nullUUID(t, g, id)
	}
}

// ~~~~~~~~~~~~ test/openttd-data.yml

// LoadOpenttd adds the rows of test/openttd-data.yml: one Game and the five scenarios, whose ids must be
// 1..5 because Scenario.getImage() switches on Id.fromValue(id) (HighSpeed=1, Toyland=2, Artic=3,
// Desertic=4, Steam=5). Played games and their scores are created in the suites with dates relative to
// now, since showRecentGames and showBestGames render end.since().
func LoadOpenttd(t *testing.T, g *gorm.DB, s *Seed) {
	t.Helper()
	game := insert(t, g, &models.Game{Name: "OpenTTD goal games"}, "openttdGame", s.Games)
	scenarios := []models.Scenario{
		{Name: "HighSpeed Scenario", GameID: game},
		{Name: "Toyland Scenario", GameID: game},
		{Name: "Artic Scenario", GameID: game},
		{Name: "Desertic Scenario", GameID: game},
		{Name: "Steam Scenario", GameID: game},
	}
	for i, alias := range []string{"highSpeedScenario", "toylandScenario", "articScenario", "deserticScenario", "steamScenario"} {
		insert(t, g, &scenarios[i], alias, s.Scenarios)
	}
}

// ~~~~~~~~~~~~ test/scores-data.yml

// LoadScores adds the twelve players of test/scores-data.yml, deliberately without any PlayedGameScore:
// the empty list path of the template is the default state and each test seeds only the scores it
// asserts. Their ids follow data.yml's four users, so they are 5..16 in the order below, which makes
// getPlayerScores()' "order by 1 desc, 3 desc, 2 asc" tie-break (user id ascending) assertable.
func LoadScores(t *testing.T, g *gorm.DB, s *Seed) {
	t.Helper()
	for i := 1; i <= 12; i++ {
		alias := fmt.Sprintf("scorePlayer%02d", i)
		user := models.User{
			Email:        fmt.Sprintf("player%02d@domain.com", i),
			PasswordHash: PasswordHash,
			Name:         fmt.Sprintf("Score Player %02d", i),
			GroupID:      s.Groups["users"],
			Active:       models.Bit(true),
			Confirmed:    models.Bit(true),
		}
		id := insert(t, g, &user, alias, s.Users)
		nullUUID(t, g, id)
	}
}

// ~~~~~~~~~~~~ helpers

// nullUUID writes the uuid column of a fresh user back as NULL. The data files never set uuid, so
// Hibernate persisted NULL; GORM's Create writes "" for the zero value of the Go string, and "" is what
// makes User.findByUUID("") and checkUuid("") answer a row that Java's find() does not. The application
// itself keeps uuid a plain string: a NULL column scans back as "", and queries.SaveUser puts "" back as
// NULL, which is what user.uuid = null does.
func nullUUID(t *testing.T, g *gorm.DB, userID int64) {
	t.Helper()
	if err := g.Exec("UPDATE User SET uuid = NULL WHERE id = ?", userID).Error; err != nil {
		t.Fatalf("dbtest: null uuid of user %d: %v", userID, err)
	}
}
