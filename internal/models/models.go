// Package models maps the 13 tables of the existing www database onto Go structs.
//
// The schema comes from the production dump (/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql),
// which the Play app created with Hibernate's legacy naming: Pascal table names, camelCase columns,
// and FK columns named after the property plus "_id" (postedBy_id, group_id). Nothing here is
// migrated — the application never runs DDL (jpa.ddl=none in Play, and internal/db refuses
// AutoMigrate), so every column name below is an explicit tag rather than a GORM guess.
//
// bit(1) columns are the one type the MySQL driver does not hand over as a Go bool: they arrive as
// a one-byte slice, and a column no fixture wrote arrives as NULL. Bit reads all three forms, with
// NULL as false, which is what Play's Hibernate mapping does for Topic.hidden and friends.
package models

import (
	"database/sql"
	"database/sql/driver"
	"fmt"
	"time"
)

// Bit mirrors a MySQL bit(1) column. NULL reads as false, the byte 0x01 as true.
type Bit bool

// Scan implements sql.Scanner.
func (b *Bit) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		*b = false
	case bool:
		*b = Bit(v)
	case int64:
		*b = Bit(v != 0)
	case uint64:
		*b = Bit(v != 0)
	case []byte:
		*b = Bit(len(v) > 0 && v[0] != 0)
	case string:
		*b = Bit(v != "" && v != "0")
	default:
		return fmt.Errorf("models.Bit: cannot scan %T", src)
	}
	return nil
}

// Value implements driver.Valuer: writes go back as a plain bool, which the driver stores as 1/0.
func (b Bit) Value() (driver.Value, error) { return bool(b), nil }

// Access levels of a Permission row, from models/forum/Permission.java.
const (
	AccessAdministrate = 5
	AccessModerate     = 4
	AccessPost         = 3
	AccessReply        = 2
	AccessView         = 1
)

// UserGroup names, from models/forum/UserGroup.java.
const (
	GroupNameAnonymous      = "Anonymous"
	GroupNameGeneral        = "General"
	GroupNameModerators     = "Moderators"
	GroupNameAdministrators = "Admin"
)

// Attachment is models.forum.Attachment.
type Attachment struct {
	ID           int64     `gorm:"column:id;primaryKey"`
	Mimetype     string    `gorm:"column:mimetype"`
	Filename     string    `gorm:"column:filename"`
	RealFilename string    `gorm:"column:realfilename"`
	Description  string    `gorm:"column:description"`
	Size         int32     `gorm:"column:size"`
	Downloads    *int32    `gorm:"column:downloads"` // NULL means "never counted"
	At           time.Time `gorm:"column:at"`
	PostID       *int64    `gorm:"column:post_id"`
	MessageID    *int64    `gorm:"column:message_id"`
	UserID       *int64    `gorm:"column:user_id"`
}

func (Attachment) TableName() string { return "Attachment" }

// String is what the CRUD admin pages print for a row (Java's toString()).
func (a Attachment) String() string {
	out := a.Mimetype + ":" + a.Filename
	if a.UserID != nil {
		out += " - User : " + itoa(*a.UserID)
	}
	if a.PostID != nil {
		out += " - Post : " + itoa(*a.PostID)
	}
	if a.MessageID != nil {
		out += " - Message : " + itoa(*a.MessageID)
	}
	return out
}

// Category is models.forum.Category. displayOrder is Java's Integer, and test/data.yml never sets it, so
// the column stays NULL: CRUD.show renders an empty number field and a save that omits it fails @Required.
// A plain int32 would read NULL as 0 and make both of those behave differently.
type Category struct {
	ID           int64  `gorm:"column:id;primaryKey"`
	Name         string `gorm:"column:name"`
	DisplayOrder *int32 `gorm:"column:displayOrder"` // NULL means "no order assigned"
}

func (Category) TableName() string { return "Category" }

func (c Category) String() string { return c.Name }

// Forum is models.forum.Forum. There is no visibility flag: a forum is open at whatever level its
// category grants, and Topic.hidden is what hides individual topics.
type Forum struct {
	ID           int64  `gorm:"column:id;primaryKey"`
	Name         string `gorm:"column:name"`
	Description  string `gorm:"column:description"`
	DisplayOrder int32  `gorm:"column:displayOrder"`
	Locked       Bit    `gorm:"column:locked"`
	CategoryID   int64  `gorm:"column:category_id"`
}

func (Forum) TableName() string { return "Forum" }

func (f Forum) String() string { return f.Name }

// Game is models.leaderboard.Game — the OpenTTD game a scenario belongs to.
type Game struct {
	ID   int64  `gorm:"column:id;primaryKey"`
	Name string `gorm:"column:name"`
}

func (Game) TableName() string { return "Game" }

func (g Game) String() string { return g.Name }

// Message is a private message between two users. The column is from_id, but "from" is a reserved
// word in SQL, so every query aliases the table (see internal/queries).
type Message struct {
	ID      int64     `gorm:"column:id;primaryKey"`
	Subject string    `gorm:"column:subject"`
	Content string    `gorm:"column:content"`
	At      time.Time `gorm:"column:at"`
	Readed  Bit       `gorm:"column:readed"`
	FromID  int64     `gorm:"column:from_id"`
	ToID    int64     `gorm:"column:to_id"`
}

func (Message) TableName() string { return "Message" }

func (m Message) String() string { return m.Subject }

// Permission is one row per (group, category): the access level a user group has in a category.
type Permission struct {
	ID          int64 `gorm:"column:id;primaryKey"`
	AccessLevel int   `gorm:"column:accessLevel"`
	CategoryID  int64 `gorm:"column:category_id"`
	GroupID     int64 `gorm:"column:group_id"`
}

func (Permission) TableName() string { return "Permission" }

// String is the CRUD navigation label. Java reads group.name and category.name; the row itself
// only holds the ids, so the admin pages render the joined names (queries.PermissionLabel).
func (p Permission) String() string {
	return "group " + itoa(p.GroupID) + " - " + itoa(int64(p.AccessLevel)) + " - category " + itoa(p.CategoryID)
}

// PlayedGame is one finished game of a scenario.
type PlayedGame struct {
	ID         int64     `gorm:"column:id;primaryKey"`
	Begin      time.Time `gorm:"column:begin"`
	End        time.Time `gorm:"column:end"`
	ScenarioID int64     `gorm:"column:scenario_id"`
}

func (PlayedGame) TableName() string { return "PlayedGame" }

func (p PlayedGame) String() string {
	return p.Begin.Format("2006-01-02 15:04") + " - " + p.End.Format("2006-01-02 15:04")
}

// PlayedGameScore is models.leaderboard.PlayedGameScore. Achivement keeps Java's spelling
// (one "h"), which is also the column name.
type PlayedGameScore struct {
	ID            int64   `gorm:"column:id;primaryKey"`
	PresenceRatio float64 `gorm:"column:presenceRatio"`
	Achivement    float64 `gorm:"column:achivement"`
	PlayedGameID  int64   `gorm:"column:playedGame_id"`
	UserID        int64   `gorm:"column:user_id"`
}

func (PlayedGameScore) TableName() string { return "PlayedGameScore" }

// Post is models.forum.Post. The first post of a topic carries its subject: Topic has no label
// column, so every page title comes from Post.subject.
type Post struct {
	ID int64 `gorm:"column:id;primaryKey"`
	// Subject is NULL on the 43 reply posts: forum.Topics.createReply() never sends a subject, so the
	// column stays NULL and #{showPost ...} prints an empty topic line ("Home Page - "). sql.NullString
	// reads NULL as "" and writes NULL back, which string cannot do either way.
	Subject    sql.NullString `gorm:"column:subject"`
	Content    string         `gorm:"column:content"`
	PostedAt   time.Time      `gorm:"column:postedAt"`
	EditedAt   *time.Time     `gorm:"column:editedAt"` // NULL for the 87 posts never edited
	PostedByID int64          `gorm:"column:postedBy_id"`
	TopicID    int64          `gorm:"column:topic_id"`
}

func (Post) TableName() string { return "Post" }

func (p Post) String() string { return p.Subject.String }

// Scenario is models.leaderboard.Scenario. Its id is the scenario id the robot configuration and
// the image paths below are keyed on.
type Scenario struct {
	ID     int64  `gorm:"column:id;primaryKey"`
	Name   string `gorm:"column:name"`
	GameID int64  `gorm:"column:game_id"`
}

func (Scenario) TableName() string { return "Scenario" }

func (s Scenario) String() string { return s.Name }

// ScenarioID is models.leaderboard.Scenario.Id, the five ids the server runs.
type ScenarioID int64

const (
	ScenarioHighSpeed ScenarioID = 1
	ScenarioToyland   ScenarioID = 2
	ScenarioArtic     ScenarioID = 3
	ScenarioDesertic  ScenarioID = 4
	ScenarioSteam     ScenarioID = 5
)

// ScenarioIDs is Scenario.Id.values(): the five constants in the order the enum declares them.
var ScenarioIDs = []ScenarioID{ScenarioHighSpeed, ScenarioToyland, ScenarioArtic, ScenarioDesertic, ScenarioSteam}

// Name is the enum constant's name, which Java prints through the enum's toString(). An id outside the five
// has no constant, so it answers "" where Id.fromValue() answers null.
func (id ScenarioID) Name() string {
	switch id {
	case ScenarioHighSpeed:
		return "HighSpeed"
	case ScenarioToyland:
		return "Toyland"
	case ScenarioArtic:
		return "Artic"
	case ScenarioDesertic:
		return "Desertic"
	case ScenarioSteam:
		return "Steam"
	default:
		return ""
	}
}

// Image is Scenario.getImage(): the scenario banner, falling back to the OpenTTD logo.
func (id ScenarioID) Image() string {
	switch id {
	case ScenarioHighSpeed:
		return "/images/openttd/highSpeed_on.gif"
	case ScenarioToyland:
		return "/images/openttd/toyland_on.gif"
	case ScenarioArtic:
		return "/images/openttd/artic_on.gif"
	case ScenarioDesertic:
		return "/images/openttd/desertic_on.gif"
	case ScenarioSteam:
		return "/images/openttd/steam_on.gif"
	default:
		return "/images/openttd/openttdLogo.png"
	}
}

// TrainImage is Scenario.getTrainImage(): the train icon, defaulting to High Speed.
func (id ScenarioID) TrainImage() string {
	switch id {
	case ScenarioToyland:
		return "/images/openttd/toyland_train.gif"
	case ScenarioArtic:
		return "/images/openttd/artic_train.gif"
	case ScenarioDesertic:
		return "/images/openttd/desertic_train.gif"
	case ScenarioSteam:
		return "/images/openttd/steam_train.gif"
	default:
		return "/images/openttd/high_speed_train.gif"
	}
}

// Topic is models.forum.Topic: only a flag set, a view counter and its forum.
type Topic struct {
	ID      int64 `gorm:"column:id;primaryKey"`
	Views   int32 `gorm:"column:views"`
	Hidden  Bit   `gorm:"column:hidden"`
	Locked  Bit   `gorm:"column:locked"`
	ForumID int64 `gorm:"column:forum_id"`
}

func (Topic) TableName() string { return "Topic" }

// User is models.forum.User. passwordHash holds either Codec.hexMD5(password) or the legacy
// crypt form, so verifying a password compares against both (see internal/auth).
type User struct {
	ID           int64  `gorm:"column:id;primaryKey"`
	Email        string `gorm:"column:email"`
	Name         string `gorm:"column:name"`
	PasswordHash string `gorm:"column:passwordHash"`
	UUID         string `gorm:"column:uuid"`
	Active       Bit    `gorm:"column:active"`
	Confirmed    Bit    `gorm:"column:confirmed"`
	GroupID      int64  `gorm:"column:group_id"`
}

func (User) TableName() string { return "User" }

func (u User) String() string { return u.Name }

// UserGroup is models.forum.UserGroup. admin is the bypass: an admin group passes every category.
type UserGroup struct {
	ID          int64  `gorm:"column:id;primaryKey"`
	Name        string `gorm:"column:name"`
	Description string `gorm:"column:description"`
	Admin       Bit    `gorm:"column:admin"`
}

func (UserGroup) TableName() string { return "UserGroup" }

func (g UserGroup) String() string { return g.Name }

// PlayerScore is models.leaderboard.PlayerScore, the leaderboard row DTO. Points is nullable
// because MySQL returns NULL when a score divides by a zero presence ratio.
type PlayerScore struct {
	Index     int64
	Player    User
	Points    sql.NullInt64
	GameCount int64
}

// itoa formats an id for the admin pages' toString() text.
func itoa(v int64) string { return fmt.Sprintf("%d", v) }
