// The harness itself: Reset + Load must reproduce Play's Fixtures, so the ids the ported assertions pin
// are checked here before any suite depends on them.
package dbtest_test

import (
	"testing"

	"strategyboard/src/models"
	"strategyboard/test/go/dbtest"
)

func TestLoadAssignsPlaysIds(t *testing.T) {
	cfg := dbtest.Config(t)
	g := dbtest.Open(t, cfg)
	dbtest.Reset(t, g)
	seed := dbtest.Load(t, g)

	// The ids test/data.yml assigns, in the order its entries appear. The forum entities of the file are
	// not loaded any more, so only the groups and users of data.yml are pinned here.
	want := map[string]map[string]int64{
		"UserGroup": {"admin": 1, "moderators": 2, "users": 3, "anonymous": 4},
		"User":      {"admin": 1, "modo": 2, "bob": 3, "anonymous": 4},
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
	case "User":
		return seed.User(t, alias)
	default:
		t.Fatalf("unknown fixture table %s", table)
		return 0
	}
}

func TestResetRestartsWithFixtureLoad(t *testing.T) {
	cfg := dbtest.Config(t)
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
	cfg := dbtest.Config(t)
	g := dbtest.Open(t, cfg)
	dbtest.Reset(t, g)
	seed := dbtest.Load(t, g)

	// A bit(1) column written as true reads back as true: UserGroup.admin is the only flag the app
	// decides a profile on now.
	var adminGroup models.UserGroup
	if err := g.First(&adminGroup, seed.Group(t, "admin")).Error; err != nil {
		t.Fatalf("read group admin: %v", err)
	}
	if !adminGroup.Admin {
		t.Errorf("the Admin group must carry admin = true")
	}
	var generalGroup models.UserGroup
	if err := g.First(&generalGroup, seed.Group(t, "users")).Error; err != nil {
		t.Fatalf("read group users: %v", err)
	}
	if generalGroup.Admin {
		t.Errorf("the General group must not be an admin one")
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
