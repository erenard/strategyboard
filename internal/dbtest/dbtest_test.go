// The harness itself: Reset + Load must reproduce Play's Fixtures, so the ids the ported assertions pin
// are checked here before any suite depends on them.
package dbtest_test

import (
	"testing"

	"strategyboard/internal/dbtest"
	"strategyboard/internal/models"
)

func TestLoadAssignsPlaysIds(t *testing.T) {
	cfg := dbtest.Config(t, t.TempDir())
	g := dbtest.Open(t, cfg)
	dbtest.Reset(t, g)
	seed := dbtest.Load(t, g)

	// The ids test/data.yml assigns, in the order its entries appear.
	want := map[string]map[string]int64{
		"UserGroup": {"admin": 1, "moderators": 2, "users": 3, "anonymous": 4},
		"Category":  {"moderatorsCategory": 1, "mainCategory": 2},
		"Permission": {"postMain": 1, "moderateMain": 2, "postModerators": 3, "viewModerators": 4,
			"viewAnonymous": 5},
		"User":   {"admin": 1, "modo": 2, "bob": 3, "anonymous": 4},
		"Forum":  {"mainForum1": 1, "mainForum2": 2, "modoForum1": 3, "modoForum2": 4, "homePage": 5},
		"Topic":  {"t1": 1, "t2": 2, "t3": 3, "news1": 4, "news2": 5},
		"Post":   {"p1": 1, "p2": 2, "p3": 3, "p4": 4, "p5": 5, "p6": 6},
	}
	for table, aliases := range want {
		for alias, id := range aliases {
			got := seedAlias(t, seed, table, alias)
			if got != id {
				t.Errorf("%s(%s): id %d, want %d", table, alias, got, id)
			}
		}
	}
}

// seedAlias reads one fixture id by table name, so one assertion loop covers every table.
func seedAlias(t *testing.T, seed *dbtest.Seed, table, alias string) int64 {
	t.Helper()
	switch table {
	case "UserGroup":
		return seed.Group(t, alias)
	case "Category":
		return seed.Category(t, alias)
	case "Permission":
		return seed.Permission(t, alias)
	case "User":
		return seed.User(t, alias)
	case "Forum":
		return seed.Forum(t, alias)
	case "Topic":
		return seed.Topic(t, alias)
	case "Post":
		return seed.Post(t, alias)
	default:
		t.Fatalf("unknown fixture table %s", table)
		return 0
	}
}

func TestResetRestartsWithFixtureLoad(t *testing.T) {
	cfg := dbtest.Config(t, t.TempDir())
	g := dbtest.Open(t, cfg)
	dbtest.Reset(t, g)
	first := dbtest.Load(t, g)
	dbtest.Reset(t, g)
	second := dbtest.Load(t, g)

	if first.User(t, "admin") != second.User(t, "admin") {
		t.Errorf("Reset must restart the auto increment: admin was %d then %d", first.User(t, "admin"), second.User(t, "admin"))
	}
	// The tables are empty after Reset, so a load of a reset database is the whole content again.
	var users int64
	if err := g.Model(&models.User{}).Count(&users).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if users != 4 {
		t.Errorf("4 users expected after a second load, got %d", users)
	}
}

func TestBitColumnsRoundTrip(t *testing.T) {
	cfg := dbtest.Config(t, t.TempDir())
	g := dbtest.Open(t, cfg)
	dbtest.Reset(t, g)
	seed := dbtest.Load(t, g)

	var topic models.Topic
	if err := g.First(&topic, seed.Topic(t, "t3")).Error; err != nil {
		t.Fatalf("read topic t3: %v", err)
	}
	if !topic.Hidden || topic.Locked {
		t.Errorf("t3 must be hidden and not locked, got hidden=%v locked=%v", topic.Hidden, topic.Locked)
	}

	// A bit(1) column holding NULL scans as false: the anonymous row's confirmed is NULL in Play's data.
	var anonymous models.User
	if err := g.First(&anonymous, seed.User(t, "anonymous")).Error; err != nil {
		t.Fatalf("read user anonymous: %v", err)
	}
	if anonymous.Confirmed {
		t.Errorf("anonymous must not be confirmed")
	}
	if anonymous.PasswordHash != "" {
		t.Errorf("anonymous has no password hash, got %q", anonymous.PasswordHash)
	}
}
