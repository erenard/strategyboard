// Package models maps the tables the application reads onto Go structs: Game, PlayedGame,
// PlayedGameScore, Scenario, User, UserGroup, plus the leaderboard row DTO.
//
// The schema comes from the production dump (/home/eric/backup/mysql_dump-www-2026-11-22-17h57.sql),
// which the Play app created with Hibernate's legacy naming: Pascal table names, camelCase columns,
// and FK columns named after the property plus "_id" (postedBy_id, group_id). Nothing here is
// migrated — the application never runs DDL (jpa.ddl=none in Play, and website/db refuses
// AutoMigrate), so every column name below is an explicit tag rather than a GORM guess. Forum, Topic,
// Post, Attachment, Category, Permission and Message stay in the schema with their rows and are mapped
// by no struct: the forum feature is gone, and the legacy foreign keys still reference User, which is
// what keeps /admin user deletion blocked.
//
// bit(1) columns are the one type the MySQL driver does not hand over as a Go bool: they arrive as
// a one-byte slice, and a column no fixture wrote arrives as NULL. Bit reads all three forms, with
// NULL as false, which is what Play's Hibernate mapping does for User.confirmed and UserGroup.admin.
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

// UserGroup names, from models/forum/UserGroup.java.
const (
	GroupNameAnonymous      = "Anonymous"
	GroupNameGeneral        = "General"
	GroupNameModerators     = "Moderators"
	GroupNameAdministrators = "Admin"
)

// Game is models.leaderboard.Game — the OpenTTD game a scenario belongs to.
type Game struct {
	ID   int64  `gorm:"column:id;primaryKey"`
	Name string `gorm:"column:name"`
}

func (Game) TableName() string { return "Game" }

func (g Game) String() string { return g.Name }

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

// User is models.forum.User. passwordHash holds either Codec.hexMD5(password) or the legacy
// crypt form, so verifying a password compares against both (see website/auth).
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
