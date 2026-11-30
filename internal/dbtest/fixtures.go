// The fixture rows of test/data.yml and its four extra files, transcribed so the ported suites seed the
// same database Play's did.
//
// They are Go data, not YAML: Play parsed the files with SnakeYAML through Fixtures.loadModels(), which
// instantiated each entity and set its fields. A parser here would need a dependency and would still
// have to name every field, and the ordering - the whole point of those files - is clearer as slices.
//
// Two keys of the YAML files are dropped because the schema has no column for them: Category.description
// and Topic.subject. Hibernate maps persistent fields only, so Play ignored them; on the Go side a
// topic's label lives on its first Post, exactly as the templates read it.
package dbtest

import (
	"database/sql"
	"fmt"
	"reflect"
	"testing"
	"time"

	"gorm.io/gorm"

	"strategyboard/internal/models"
)

// PasswordHash is the value test/data.yml stores for every account: hexMD5 of Password.
const PasswordHash = "5ebe2294ecd0e0f08eab7690d2a6ee69"

// Seed holds the primary key of every fixture entity by alias. Play's Fixtures keeps the same cache in a
// static field for the whole JVM run, so a second data file can reference data.yml's aliases; Load and
// the LoadX helpers fill the same maps.
type Seed struct {
	Groups      map[string]int64
	Categories  map[string]int64
	Permissions map[string]int64
	Users       map[string]int64
	Forums      map[string]int64
	Topics      map[string]int64
	Posts       map[string]int64
	Messages    map[string]int64
	Attachments map[string]int64
	Games       map[string]int64
	Scenarios   map[string]int64
	PlayedGames map[string]int64
	Scores      map[string]int64
}

func NewSeed() *Seed {
	return &Seed{
		Groups:      map[string]int64{},
		Categories:  map[string]int64{},
		Permissions: map[string]int64{},
		Users:       map[string]int64{},
		Forums:      map[string]int64{},
		Topics:      map[string]int64{},
		Posts:       map[string]int64{},
		Messages:    map[string]int64{},
		Attachments: map[string]int64{},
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
	case "Category":
		return s.Categories
	case "Permission":
		return s.Permissions
	case "User":
		return s.Users
	case "Forum":
		return s.Forums
	case "Topic":
		return s.Topics
	case "Post":
		return s.Posts
	case "Message":
		return s.Messages
	case "Attachment":
		return s.Attachments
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

// Group, Category, User, Forum, Topic, Post, ... are the ids Play assigned to the named fixtures, so a
// suite can address /forums/1 or /users/3 the way the Java one does.
func (s *Seed) Group(t *testing.T, alias string) int64      { return s.alias(t, "UserGroup", alias) }
func (s *Seed) Category(t *testing.T, alias string) int64   { return s.alias(t, "Category", alias) }
func (s *Seed) Permission(t *testing.T, alias string) int64 { return s.alias(t, "Permission", alias) }
func (s *Seed) User(t *testing.T, alias string) int64       { return s.alias(t, "User", alias) }
func (s *Seed) Forum(t *testing.T, alias string) int64      { return s.alias(t, "Forum", alias) }
func (s *Seed) Topic(t *testing.T, alias string) int64      { return s.alias(t, "Topic", alias) }
func (s *Seed) Post(t *testing.T, alias string) int64       { return s.alias(t, "Post", alias) }
func (s *Seed) Message(t *testing.T, alias string) int64    { return s.alias(t, "Message", alias) }
func (s *Seed) Attachment(t *testing.T, alias string) int64 { return s.alias(t, "Attachment", alias) }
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
	if reflect.ValueOf(row).Kind() != reflect.Ptr {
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
// The order is load-bearing and the file says so: mainCategory must be the SECOND category, because
// Profile.Security.check() falls back to Category.findById(2) when a route carries no forumId.
func Load(t *testing.T, g *gorm.DB) *Seed {
	t.Helper()
	s := NewSeed()

	// UserGroups 1..4. data.yml names them admin, moderators, users, anonymous; the rows hold the
	// names the app prints (Admin, Moderators, General, Anonymous).
	groups := []models.UserGroup{
		{Name: "Admin", Description: "Admin", Admin: models.Bit(true)},
		{Name: "Moderators", Description: "Moderators"},
		{Name: "General", Description: "General"},
		{Name: "Anonymous", Description: "Anonymous"},
	}
	for i, alias := range []string{"admin", "moderators", "users", "anonymous"} {
		insert(t, g, &groups[i], alias, s.Groups)
	}

	// Categories 1..2: moderatorsCategory first, mainCategory second. data.yml carries no displayOrder for
	// them, so the column stays NULL, which is what CRUD shows and validates against.
	categories := []models.Category{
		{Name: "Moderators Category"},
		{Name: "Main Category"},
	}
	for i, alias := range []string{"moderatorsCategory", "mainCategory"} {
		insert(t, g, &categories[i], alias, s.Categories)
	}

	// Permissions 1..5, in the order the file lists them.
	permissions := []models.Permission{
		{CategoryID: s.Categories["mainCategory"], GroupID: s.Groups["users"], AccessLevel: models.AccessPost},
		{CategoryID: s.Categories["mainCategory"], GroupID: s.Groups["moderators"], AccessLevel: models.AccessModerate},
		{CategoryID: s.Categories["moderatorsCategory"], GroupID: s.Groups["moderators"], AccessLevel: models.AccessPost},
		{CategoryID: s.Categories["moderatorsCategory"], GroupID: s.Groups["users"], AccessLevel: models.AccessView},
		{CategoryID: s.Categories["mainCategory"], GroupID: s.Groups["anonymous"], AccessLevel: models.AccessView},
	}
	for i, alias := range []string{"postMain", "moderateMain", "postModerators", "viewModerators", "viewAnonymous"} {
		insert(t, g, &permissions[i], alias, s.Permissions)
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

	// Forums 1..5: mainForum1, mainForum2, modoForum1, modoForum2, homePage.
	forums := []models.Forum{
		{Name: "mainForum1", Description: "Main forum 1 description", CategoryID: s.Categories["mainCategory"], DisplayOrder: 1},
		{Name: "mainForum2", Description: "Main forum 2 description", CategoryID: s.Categories["mainCategory"], DisplayOrder: 2},
		{Name: "modoForum1", Description: "Moderators forum 1 description", CategoryID: s.Categories["moderatorsCategory"], DisplayOrder: 3},
		{Name: "modoForum2", Description: "Moderators forum 2 description", CategoryID: s.Categories["moderatorsCategory"], DisplayOrder: 4},
		{Name: "Home Page", Description: "News, shown on the home page", CategoryID: s.Categories["mainCategory"], DisplayOrder: 5},
	}
	for i, alias := range []string{"mainForum1", "mainForum2", "modoForum1", "modoForum2", "homePage"} {
		insert(t, g, &forums[i], alias, s.Forums)
	}

	// Topics 1..5: t1 normal, t2 locked, t3 hidden, then the two news topics of homePage.
	topics := []models.Topic{
		{ForumID: s.Forums["mainForum1"]},
		{ForumID: s.Forums["mainForum1"], Locked: models.Bit(true)},
		{ForumID: s.Forums["mainForum1"], Hidden: models.Bit(true)},
		{ForumID: s.Forums["homePage"]},
		{ForumID: s.Forums["homePage"]},
	}
	for i, alias := range []string{"t1", "t2", "t3", "news1", "news2"} {
		insert(t, g, &topics[i], alias, s.Topics)
	}

	// Posts 1..6. Forum.getTopics() and Topic.getPosts() join on Post, so every topic needs one, and the
	// label of a topic is the subject of its first post.
	posts := []models.Post{
		post("Topic Normal", "First post of the normal topic.", "2024-01-01", s.Users["bob"], s.Topics["t1"]),
		post("Topic Normal reply", "Second post of the normal topic.", "2024-01-02", s.Users["modo"], s.Topics["t1"]),
		post("Topic Locked", "First post of the locked topic.", "2024-01-03", s.Users["modo"], s.Topics["t2"]),
		post("Topic Hidden", "First post of the hidden topic.", "2024-01-04", s.Users["modo"], s.Topics["t3"]),
		post("First news", "Body of the first news post.", "2024-01-05", s.Users["admin"], s.Topics["news1"]),
		post("Second news", "Body of the second news post.", "2024-01-06", s.Users["admin"], s.Topics["news2"]),
	}
	for i, alias := range []string{"p1", "p2", "p3", "p4", "p5", "p6"} {
		insert(t, g, &posts[i], alias, s.Posts)
	}

	return s
}

// ~~~~~~~~~~~~ test/index-data.yml

// LoadIndex adds the rows of test/index-data.yml. The counters of data.yml continue - nothing deletes
// rows between the two loads - so the users are 5 and 6, the topics 6 and 7, the posts 7 and 8, and the
// message 1.
//
// The newest topic with attachments covers both branches of attachments.html (description, downloads)
// and both forms of pluralize.html; plainTopic is the newest news and deliberately has none.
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

	topic := models.Topic{ForumID: s.Forums["homePage"]}
	newsTopic := insert(t, g, &topic, "newsTopic", s.Topics)

	author := s.Users["newsAuthor"]
	postRow := post("News with attachments", "Body of the news post carrying attachments.", "2024-01-07",
		author, newsTopic)
	newsPost := insert(t, g, &postRow, "newsPost", s.Posts)

	attachments := []models.Attachment{
		{PostID: &newsPost, UserID: &author, Filename: "report.txt", RealFilename: "report.txt",
			Mimetype: "text/plain", Description: "Attachment report", Downloads: int32p(2), Size: 12, At: day("2024-01-07")},
		{PostID: &newsPost, UserID: &author, Filename: "chart.png", RealFilename: "chart.png",
			Downloads: int32p(0), Size: 40, At: day("2024-01-07")},
		{PostID: &newsPost, UserID: &author, Filename: "single.txt", RealFilename: "single.txt",
			Downloads: int32p(1), Size: 8, At: day("2024-01-07")},
	}
	for i, alias := range []string{"withDescriptionAndTwoDownloads", "withoutDescriptionAndNoDownloads", "singleDownload"} {
		insert(t, g, &attachments[i], alias, s.Attachments)
	}

	plainTopic := insert(t, g, &models.Topic{ForumID: s.Forums["homePage"]}, "plainTopic", s.Topics)
	plain := post("Plain news", "First line of the plain news\nSecond line of the plain news", "2024-01-08",
		s.Users["newsAuthor"], plainTopic)
	insert(t, g, &plain, "plainPost", s.Posts)

	insert(t, g, &models.Message{Subject: "Unread message", Content: "Read me", At: day("2024-01-01"),
		FromID: s.Users["newsAuthor"], ToID: s.Users["indexUser"]}, "unreadForIndexUser", s.Messages)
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

// ~~~~~~~~~~~~ test/attachments-data.yml

// LoadAttachments adds the rows of test/attachments-data.yml. data.yml has no Attachment row, so these
// get ids 1..5 in the order below; the Topic and Post inserted before attachment 5 continue the
// counters of data.yml, so that row's relations point at topic 6 and post 7.
//
// The files live in the attachments directory of the test (Config gives it its own), and each suite
// writes them in its setup.
func LoadAttachments(t *testing.T, g *gorm.DB, s *Seed) {
	t.Helper()
	attachment := func(alias, filename, realFilename, mimetype, description string, downloads, size int32, date string, postID int64, userID int64) {
		insert(t, g, &models.Attachment{
			PostID: &postID, UserID: &userID, Filename: filename, RealFilename: realFilename,
			Mimetype: mimetype, Description: description, Downloads: &downloads, Size: size, At: day(date),
		}, alias, s.Attachments)
	}
	// 1: a small file that is on disk. Play's download loop always writes the whole 64 KB buffer, so the
	// body of that response is 65536 bytes: 12 bytes of content plus NUL padding.
	attachment("smallFile", "report.txt", "probe-report.txt", "text/plain", "Small attachment", 1, 12, "2024-01-01", s.Posts["p1"], s.Users["bob"])
	// 2: no mimetype, the branch where response.setContentTypeIfNotSet() leaves the content type unset.
	attachment("noMimetype", "no-mime.txt", "probe-report.txt", "", "", 0, 12, "2024-01-02", s.Posts["p2"], s.Users["admin"])
	// 3: a row whose file is never written, so opening it fails.
	attachment("fileAbsent", "absent.txt", "probe-absent.txt", "text/plain", "Attachment with no file on disk", 0, 8, "2024-01-03", s.Posts["p3"], s.Users["modo"])
	// 4: bigger than the 64 KB read buffer, so the read loop runs twice.
	attachment("largeFile", "large.bin", "probe-large.bin", "application/octet-stream", "", 2, 70000, "2024-01-04", s.Posts["p4"], s.Users["admin"])

	// A topic in modoForum1, a view-only forum for the General group. forum.Attachments.download() is
	// @Check(REPLYER), but its route has no forumId argument, so Profile.Security.check() falls back to
	// Category 2 (Main Category), where the General group has reply permission.
	modoTopic := insert(t, g, &models.Topic{ForumID: s.Forums["modoForum1"]}, "modoTopic", s.Topics)
	// insert needs a pointer: GORM writes the primary key back into the row, so a value handed to it is
	// unaddressable and panics inside reflect.
	modoPostRow := post("Moderators topic", "First post of the moderators topic.", "2024-01-05",
		s.Users["modo"], modoTopic)
	modoPost := insert(t, g, &modoPostRow, "modoPost", s.Posts)

	// 5: the attachment in that view-only forum.
	attachment("viewOnlyForum", "view-only.txt", "probe-report.txt", "text/plain", "", 0, 12, "2024-01-05", modoPost, s.Users["bob"])
}

// ~~~~~~~~~~~~ helpers

func post(subject, content, date string, userID, topicID int64) models.Post {
	return models.Post{
		Subject:    sql.NullString{String: subject, Valid: true},
		Content:    content,
		PostedAt:   day(date),
		PostedByID: userID,
		TopicID:    topicID,
	}
}

func int32p(value int32) *int32 { return &value }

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

// day parses one of the YYYY-MM-DD dates the data files carry. Play parsed them as java.util.Date at
// midnight, which is what Post.postedAt, Attachment.at and Message.at hold.
func day(date string) time.Time {
	at, err := time.Parse("2006-01-02", date)
	if err != nil {
		panic("dbtest: bad fixture date " + date)
	}
	return at
}
