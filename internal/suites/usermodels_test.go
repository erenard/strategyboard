// The user model suite: test/UserModelTest.java. Every assertion goes through the finders the templates
// read (internal/queries.Store) and through the delete path of admin/Users (internal/crud.Handler).
//
// Java's entity methods are property paths on a managed row; Go has no entity layer, so the three places
// where a Java null has no counterpart are pinned rather than reproduced:
//
//   - passwordHash and uuid are plain strings here. The anonymous fixture row has no hash, so Go reads
//     "" where Java reads null, and auth.Verify answers false where Java raises
//     `Cannot invoke "String.equals(Object)" because "<local3>" is null`. A new account's uuid is
//     stamped; the fixture rows keep "" and queries.SaveUser writes that back as NULL.
//   - checkPassword("") raises inside controllers.legacy.MD5.crypt() ("String to encript cannot be null
//     or zero length"), and a null password raises before any comparison. auth.Hash hashes the empty
//     string, so Go refuses it as a wrong password instead of raising, and no password is ever null.
//   - A blank models.User has Java's field defaults supplied elsewhere: active = Boolean.TRUE comes from
//     crud.Entity.Defaults of adminusers and from queries.CreateUser, so Go's zero value (false) never
//     becomes a row the application writes.
package suites_test

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"strategyboard/internal/apptest"
	"strategyboard/internal/auth"
	"strategyboard/internal/dbtest"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
)

// seedUser and seedScenario name a fixture row by its alias in the data file, the way the Java suites do.
func seedUser(t *testing.T, h *apptest.Harness, alias string) int64 {
	t.Helper()
	return h.Seed.User(t, alias)
}

func seedScenario(t *testing.T, h *apptest.Harness, alias string) int64 {
	t.Helper()
	return h.Seed.Scenario(t, alias)
}

// findUser resolves an address and answers nil when no row holds it, which is what User.findByEmail()
// does. queries.ErrNotFound is the store's version of Play's null.
func findUser(t *testing.T, store *queries.Store, email string) *models.User {
	t.Helper()
	user, err := store.UserByEmail(email)
	if errors.Is(err, queries.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("user %q: %v", email, err)
	}
	return user
}

func findUserByName(t *testing.T, store *queries.Store, name string) *models.User {
	t.Helper()
	user, err := store.UserByName(name)
	if errors.Is(err, queries.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("user named %q: %v", name, err)
	}
	return user
}

func findUserByUUID(t *testing.T, store *queries.Store, uuid string) *models.User {
	t.Helper()
	user, err := store.UserByUUID(uuid)
	if errors.Is(err, queries.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("user with uuid %q: %v", uuid, err)
	}
	return user
}

func findGroup(t *testing.T, store *queries.Store, name string) *models.UserGroup {
	t.Helper()
	group, err := store.UserGroupByName(name)
	if errors.Is(err, queries.ErrNotFound) {
		return nil
	}
	if err != nil {
		t.Fatalf("group %q: %v", name, err)
	}
	return group
}

// flagText is String.valueOf of a Boolean, the form every Java assertion compares.
func flagText(value bool) string { return fmt.Sprintf("%t", value) }

// nonHex is uuid.replaceAll("[0-9a-f]", ""): the dashes of a dashed version-4 UUID, nothing else.
func nonHex(uuid string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("0123456789abcdef", r) {
			return -1
		}
		return r
	}, uuid)
}

func TestFixtureUsersCarryTheirIDGroupAndFlags(t *testing.T) {
	h := apptest.New(t)

	admin := mustUser(t, h.Store, "admin@domain.com")
	modo := mustUser(t, h.Store, "modo@domain.com")
	bob := mustUser(t, h.Store, "bob@domain.com")
	anonymous := mustUser(t, h.Store, "anonymous@domain.com")

	assertCount(t, admin.ID, int64(1))
	assertCount(t, modo.ID, int64(2))
	assertCount(t, bob.ID, int64(3))
	assertCount(t, anonymous.ID, int64(4))

	assertText(t, admin.String(), "Admin")
	assertText(t, groupName(t, h.DB, admin.GroupID), "Admin")
	assertText(t, groupName(t, h.DB, modo.GroupID), "Moderators")
	assertText(t, groupName(t, h.DB, bob.GroupID), "General")
	assertText(t, groupName(t, h.DB, anonymous.GroupID), "Anonymous")

	// Only the first group carries the admin flag, which is what User.getCategories() short-circuits on.
	assertText(t, flagText(groupIsAdmin(t, h.DB, admin.GroupID)), "true")
	assertText(t, flagText(groupIsAdmin(t, h.DB, modo.GroupID)), "false")
	assertText(t, flagText(groupIsAdmin(t, h.DB, bob.GroupID)), "false")
	assertText(t, flagText(groupIsAdmin(t, h.DB, anonymous.GroupID)), "false")

	// Every fixture account shares the password "secret", hashed once.
	assertText(t, admin.PasswordHash, dbtest.PasswordHash)
	assertText(t, bob.PasswordHash, dbtest.PasswordHash)
	// The fixtures never write uuid, so the column reads back NULL; Go holds "" for it, and login fills
	// the value in on the first authenticated request the way Java's does.
	assertText(t, admin.UUID, "")
	assertText(t, bob.UUID, "")
	assertText(t, anonymous.UUID, "")

	assertText(t, flagText(bool(admin.Confirmed)), "true")
	assertText(t, flagText(bool(bob.Confirmed)), "true")
	assertText(t, flagText(bool(anonymous.Confirmed)), "false")
	assertText(t, flagText(bool(anonymous.Active)), "true")
	// The anonymous row has no credentials at all, so nothing ever verifies for it.
	assertText(t, anonymous.PasswordHash, "")

	assertCount(t, tableCount(t, h.DB, "User"), int64(4))
	assertText(t, names(allRows[models.User](t, h.DB, "User")), "[Admin, Moderator, Bob, Anonymous]")
}

func TestCheckPasswordAcceptsTheHashOfThePasswordAndRejectsAnythingElse(t *testing.T) {
	h := apptest.New(t)
	admin := mustUser(t, h.Store, "admin@domain.com")

	if !auth.Verify("secret", admin.PasswordHash) {
		t.Fatal(`the stored hash of "secret" must be accepted`)
	}
	if auth.Verify("nope", admin.PasswordHash) {
		t.Fatal("a wrong password must be refused")
	}
	if auth.Verify("SECRET", admin.PasswordHash) {
		t.Fatal("the hash is case sensitive, so SECRET must be refused")
	}
	// Java raises "String to encript cannot be null or zero length" for an empty password inside
	// controllers.legacy.MD5.crypt(); auth.Hash hashes the empty string and the comparison refuses it, so
	// Go answers the refusal instead of raising. A null password cannot occur here: the form value is a
	// Go string, and "" is the same case.
	if auth.Verify("", admin.PasswordHash) {
		t.Fatal("an empty password must be refused")
	}
}

func TestCheckPasswordOfAnAccountWithoutAPasswordHashIsRefused(t *testing.T) {
	h := apptest.New(t)
	anonymous := mustUser(t, h.Store, "anonymous@domain.com")

	// Java's passwordHash is null, so its first equals() raises and no branch can answer false. Go's
	// column is a plain string that reads back as "", and hmac.Equal against "" refuses every password:
	// the row is never authenticated, which is the behaviour both sides pin.
	if auth.Verify("secret", anonymous.PasswordHash) {
		t.Fatal("a row without a hash must refuse the fixture password")
	}
	if auth.Verify("", anonymous.PasswordHash) {
		t.Fatal("a row without a hash must refuse an empty password")
	}
}

func TestConstructorHashesThePasswordStampsAnUUIDAndCreatesTheRow(t *testing.T) {
	h := apptest.New(t)

	fresh, err := h.Store.CreateUser("fresh@domain.com", auth.Hash("legacy"), "Fresh User", h.Seed.Group(t, "users"))
	if err != nil {
		t.Fatal(err)
	}

	assertCount(t, fresh.ID, int64(5))
	assertText(t, fresh.Email, "fresh@domain.com")
	assertText(t, fresh.Name, "Fresh User")
	assertText(t, groupName(t, h.DB, fresh.GroupID), "General")
	assertText(t, fresh.PasswordHash, auth.Hash("legacy"))
	assertText(t, fresh.PasswordHash, "228c70bfc5589c58c044e03fff0e17eb")

	// auth.UUID() is Codec.UUID(): a dashed version-4 UUID, 36 characters and 4 dashes.
	assertCount(t, len(fresh.UUID), 36)
	assertText(t, nonHex(fresh.UUID), "----")
	if user := findUserByUUID(t, h.Store, fresh.UUID); user == nil {
		t.Fatal("the stamped uuid must resolve a row")
	}

	// Nothing in the constructor touches confirmed; active is what CreateUser sets.
	assertText(t, flagText(bool(fresh.Confirmed)), "false")
	assertText(t, flagText(bool(fresh.Active)), "true")
	assertText(t, fresh.String(), "Fresh User")
	if !auth.Verify("legacy", fresh.PasswordHash) {
		t.Fatal("the password the row was built with must verify")
	}
	if auth.Verify("nope", fresh.PasswordHash) {
		t.Fatal("a wrong password must still be refused")
	}
	assertCount(t, tableCount(t, h.DB, "User"), int64(5))
}

func TestBlankUserRowHoldsNoRowOfItsOwn(t *testing.T) {
	h := apptest.New(t)

	// admin/Users and the CRUD binding start from a blank row. Java's defaults are active = Boolean.TRUE
	// and confirmed = Boolean.FALSE; Go's zero value is false for both, and the application supplies
	// Java's default from crud.Entity.Defaults of adminusers, so the blank struct never becomes a row.
	var blank models.User
	assertCount(t, blank.ID, int64(0))
	assertText(t, blank.Email, "")
	assertText(t, blank.PasswordHash, "")
	assertText(t, blank.Name, "")
	assertCount(t, blank.GroupID, int64(0))
	assertText(t, blank.UUID, "")
	assertText(t, flagText(bool(blank.Confirmed)), "false")
	assertText(t, flagText(bool(blank.Active)), "false")

	assertCount(t, h.Cfg.CrudPageSize, 30)
	assertCount(t, h.Cfg.PageSize, 10)
	assertCount(t, tableCount(t, h.DB, "User"), int64(4))
}

func TestRecentPostsAreWindowedToTenAndOrderedByPostedAtDescending(t *testing.T) {
	h := apptest.New(t)

	legacy, err := h.Store.CreateUser("legacy@domain.com", auth.Hash("legacy"), "Legacy User", h.Seed.Group(t, "users"))
	if err != nil {
		t.Fatal(err)
	}
	// Dates a few seconds apart, so the order of the window is decided by postedAt alone. MariaDB keeps
	// DATETIME to the second, and one second per post is what survives that truncation.
	for i := 0; i < 12; i++ {
		insert(t, h.DB, &models.Post{
			Subject:    sql.NullString{String: fmt.Sprintf("Bulk %d", i), Valid: true},
			Content:    "body",
			PostedAt:   time.Now().Add(time.Duration(i) * time.Second),
			PostedByID: legacy.ID,
			TopicID:    1,
		})
	}

	recents := userRecentPosts(t, h.Store, legacy.ID)
	assertCount(t, len(recents), 10)
	assertText(t, fmt.Sprintf("%d:%s", recents[0].ID, recents[0].Subject.String), "18:Bulk 11")
	assertText(t, fmt.Sprintf("%d:%s", recents[9].ID, recents[9].Subject.String), "9:Bulk 2")

	// The window hides two of the twelve posts, the counts do not.
	assertCount(t, userPostsCount(t, h.Store, legacy.ID), int64(12))
	assertCount(t, userTopicsCount(t, h.Store, legacy.ID), int64(1))
}

func TestRecentPostsOfTheFixtureUsersAreThePostsTheyWroteInPostedAtOrder(t *testing.T) {
	h := apptest.New(t)

	// The fixture dates print with the zone the MySQL driver applies, so January reads 01:00:00 as
	// Play's java.sql.Timestamp did, without Java's trailing ".0".
	assertText(t, postLines(userRecentPosts(t, h.Store, seedUser(t, h, "bob"))),
		"[1:Topic Normal@2024-01-01 01:00:00]")
	assertText(t, postLines(userRecentPosts(t, h.Store, seedUser(t, h, "admin"))),
		"[6:Second news@2024-01-06 01:00:00, 5:First news@2024-01-05 01:00:00]")
	assertText(t, postLines(userRecentPosts(t, h.Store, seedUser(t, h, "modo"))),
		"[3:Topic Locked@2024-01-03 01:00:00, 2:Topic Normal reply@2024-01-02 01:00:00]")
	assertText(t, postLines(userRecentPosts(t, h.Store, seedUser(t, h, "anonymous"))), "[]")

	assertCount(t, userPostsCount(t, h.Store, seedUser(t, h, "bob")), int64(1))
	assertCount(t, userPostsCount(t, h.Store, seedUser(t, h, "admin")), int64(2))
	assertCount(t, userPostsCount(t, h.Store, seedUser(t, h, "modo")), int64(3))
	assertCount(t, userPostsCount(t, h.Store, seedUser(t, h, "anonymous")), int64(0))

	// UserTopicsCount counts distinct topics through Post.topic, so Bob's single topic answers 1.
	assertCount(t, userTopicsCount(t, h.Store, seedUser(t, h, "bob")), int64(1))
	assertCount(t, userTopicsCount(t, h.Store, seedUser(t, h, "admin")), int64(2))
	// The moderator started t2 and t3 and replied in t1: three topics, the hidden t3 included.
	assertCount(t, userTopicsCount(t, h.Store, seedUser(t, h, "modo")), int64(3))
}

func userRecentPosts(t *testing.T, store *queries.Store, userID int64) []models.Post {
	t.Helper()
	posts, err := store.UserRecentPosts(userID)
	if err != nil {
		t.Fatalf("recent posts of user %d: %v", userID, err)
	}
	return posts
}

func userPostsCount(t *testing.T, store *queries.Store, userID int64) int64 {
	t.Helper()
	count, err := store.UserPostsCount(userID)
	if err != nil {
		t.Fatalf("posts of user %d: %v", userID, err)
	}
	return count
}

func userTopicsCount(t *testing.T, store *queries.Store, userID int64) int64 {
	t.Helper()
	count, err := store.UserTopicsCount(userID)
	if err != nil {
		t.Fatalf("topics of user %d: %v", userID, err)
	}
	return count
}

func TestARecentPostOfAHiddenTopicIsMissingWhileTheCountsStillSeeIt(t *testing.T) {
	h := apptest.New(t)

	// Post 4 belongs to the hidden topic t3 and is the moderator's newest post, so the window starts at
	// post 3 instead. UserPostsCount has no hidden filter and still counts 3.
	modo := seedUser(t, h, "modo")
	assertText(t, postLines(userRecentPosts(t, h.Store, modo)),
		"[3:Topic Locked@2024-01-03 01:00:00, 2:Topic Normal reply@2024-01-02 01:00:00]")
	assertCount(t, userPostsCount(t, h.Store, modo), int64(3))

	post := mustRow[models.Post](t, h.DB, "Post", 4)
	assertCount(t, post.TopicID, int64(3))
	topic := mustRow[models.Topic](t, h.DB, "Topic", 3)
	assertText(t, flagText(bool(topic.Hidden)), "true")
}

func TestCategoriesOfAnAdministratorAreAllTheCategoriesOfTheForum(t *testing.T) {
	h := apptest.New(t)

	// The group flag short-circuits the permission query, so every category comes back in id order:
	// Moderators Category then Main Category.
	admin := mustUser(t, h.Store, "admin@domain.com")
	assertText(t, names(userCategories(t, h.Store, admin.GroupID, groupIsAdmin(t, h.DB, admin.GroupID))),
		"[Moderators Category, Main Category]")

	// Category.forUser() needs a Permission row, and the Admin group of the fixtures has none.
	forUser, err := h.Store.CategoriesForUser("admin@domain.com")
	if err != nil {
		t.Fatal(err)
	}
	assertText(t, names(forUser), "[]")

	// The other three go through Permission, which carries no order by, so an unordered pair is compared
	// as a set.
	modo := mustUser(t, h.Store, "modo@domain.com")
	bob := mustUser(t, h.Store, "bob@domain.com")
	anonymous := mustUser(t, h.Store, "anonymous@domain.com")
	assertText(t, sortedNames(userCategories(t, h.Store, modo.GroupID, false)),
		"[Main Category, Moderators Category]")
	assertText(t, sortedNames(userCategories(t, h.Store, bob.GroupID, false)),
		"[Main Category, Moderators Category]")
	assertText(t, names(userCategories(t, h.Store, anonymous.GroupID, false)), "[Main Category]")
}

func userCategories(t *testing.T, store *queries.Store, groupID int64, admin bool) []models.Category {
	t.Helper()
	categories, err := store.UserCategories(groupID, admin)
	if err != nil {
		t.Fatalf("categories of group %d: %v", groupID, err)
	}
	return categories
}

func TestLookupsAnswerNilForAnythingTheFixturesDoNotHold(t *testing.T) {
	h := apptest.New(t)

	if findUser(t, h.Store, "nope@domain.com") != nil {
		t.Fatal("an unknown address must resolve nothing")
	}
	if findUser(t, h.Store, "") != nil {
		t.Fatal("the empty address must resolve nothing here: the fixtures all carry an address")
	}
	// The collation is case insensitive, so an address written in upper case finds the same row, which is
	// why IsEmailAvailable cannot tell BOB@DOMAIN.COM from bob@domain.com.
	assertText(t, mustUser(t, h.Store, "BOB@DOMAIN.COM").String(), "Bob")
	if available, err := h.Store.IsEmailAvailable("BOB@DOMAIN.COM"); err != nil || available {
		t.Fatalf("BOB@DOMAIN.COM must not be reported available: %v", err)
	}
	assertText(t, findUserByName(t, h.Store, "Bob").String(), "Bob")
	if findUserByName(t, h.Store, "Nope") != nil {
		t.Fatal("an unknown name must resolve nothing")
	}

	// A fixture row's uuid column is NULL, so the lookup on "" matches no row - not even the rows whose
	// uuid is itself NULL - and answers nothing instead of raising.
	if findUserByUUID(t, h.Store, "") != nil {
		t.Fatal("the empty uuid must resolve nothing")
	}
	if findUserByUUID(t, h.Store, "zzzz") != nil {
		t.Fatal("an unknown uuid must resolve nothing")
	}

	fresh, err := h.Store.CreateUser("fresh@domain.com", auth.Hash("legacy"), "Fresh User", h.Seed.Group(t, "users"))
	if err != nil {
		t.Fatal(err)
	}
	assertText(t, findUserByUUID(t, h.Store, fresh.UUID).String(), "Fresh User")
}

func TestGroupsResolveByNameAndCarryTheirMembers(t *testing.T) {
	h := apptest.New(t)

	// findByName is case insensitive, and the group name the app stores is "Admin", not "Administrators".
	assertText(t, mustGroup(t, h.Store, "Admin").String(), "Admin")
	assertText(t, mustGroup(t, h.Store, "ADMIN").String(), "Admin")
	assertText(t, mustGroup(t, h.Store, "general").String(), "General")
	if findGroup(t, h.Store, "Administrators") != nil {
		t.Fatal(`"Administrators" is not a stored name, so it must resolve nothing`)
	}

	assertCount(t, userGroupUsersCount(t, h.Store, 1), int64(1))
	assertCount(t, userGroupUsersCount(t, h.Store, 2), int64(1))
	assertCount(t, userGroupUsersCount(t, h.Store, 3), int64(1))
	assertCount(t, userGroupUsersCount(t, h.Store, 4), int64(1))
	assertText(t, names(userGroupUsers(t, h.Store, 1, 1, 10)), "[Admin]")
	assertText(t, names(userGroupUsers(t, h.Store, 3, 1, 10)), "[Bob]")
	assertText(t, names(userGroupUsers(t, h.Store, 4, 1, 10)), "[Anonymous]")
}

func mustGroup(t *testing.T, store *queries.Store, name string) *models.UserGroup {
	t.Helper()
	group, err := store.UserGroupByName(name)
	if err != nil {
		t.Fatalf("group %q: %v", name, err)
	}
	return group
}

func userGroupUsers(t *testing.T, store *queries.Store, groupID int64, page, pageSize int) []models.User {
	t.Helper()
	users, err := store.UserGroupUsers(groupID, page, pageSize)
	if err != nil {
		t.Fatalf("users of group %d: %v", groupID, err)
	}
	return users
}

func userGroupUsersCount(t *testing.T, store *queries.Store, groupID int64) int64 {
	t.Helper()
	count, err := store.UserGroupUsersCount(groupID)
	if err != nil {
		t.Fatalf("count of users of group %d: %v", groupID, err)
	}
	return count
}

func TestUsersActiveKeepsTheUsersThatPostedOrScoredOrderedByName(t *testing.T) {
	h := apptest.New(t)

	// Bob, the moderator and Admin posted; the anonymous user wrote nothing, so it is absent even though
	// its active flag is true. count() counts the same selection, not every row of the table.
	assertText(t, names(usersActive(t, h.Store, 1, 10)), "[Admin, Bob, Moderator]")
	assertCount(t, activeUserCount(t, h.Store), int64(3))
	assertCount(t, tableCount(t, h.DB, "User"), int64(4))

	// Ordered by name, so page 2 of a window of 3 is empty.
	assertText(t, names(usersActive(t, h.Store, 1, 3)), "[Admin, Bob, Moderator]")
	assertText(t, names(usersActive(t, h.Store, 2, 3)), "[]")
}

func TestUsersActiveFollowsNewPostsAndDropsAnInactiveUser(t *testing.T) {
	h := apptest.New(t)

	legacy, err := h.Store.CreateUser("legacy@domain.com", auth.Hash("legacy"), "Legacy User", h.Seed.Group(t, "users"))
	if err != nil {
		t.Fatal(err)
	}
	insert(t, h.DB, &models.Post{
		Subject:    sql.NullString{String: "Bulk 0", Valid: true},
		Content:    "body",
		PostedAt:   time.Now(),
		PostedByID: legacy.ID,
		TopicID:    1,
	})

	assertText(t, names(usersActive(t, h.Store, 1, 10)), "[Admin, Bob, Legacy User, Moderator]")
	assertCount(t, activeUserCount(t, h.Store), int64(4))

	// active is the flag moderation flips; the query filters on it and the name order is unchanged.
	legacy.Active = false
	if err := h.Store.SaveUser(legacy); err != nil {
		t.Fatal(err)
	}

	assertText(t, names(usersActive(t, h.Store, 1, 10)), "[Admin, Bob, Moderator]")
	assertCount(t, activeUserCount(t, h.Store), int64(3))
	assertCount(t, tableCount(t, h.DB, "User"), int64(5))

	// A player that only ever scored is active too, so the score side of the union is exercised.
	h.LoadScores()
	h.LoadOpenttd()
	game := newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(1))
	newScore(t, h.DB, game, seedUser(t, h, "scorePlayer01"), 1.0, 100.0)
	assertText(t, names(usersActive(t, h.Store, 1, 10)), "[Admin, Bob, Moderator, Score Player 01]")
	assertCount(t, activeUserCount(t, h.Store), int64(4))
}

func usersActive(t *testing.T, store *queries.Store, page, pageSize int) []models.User {
	t.Helper()
	users, err := store.UsersActive(page, pageSize)
	if err != nil {
		t.Fatalf("active users: %v", err)
	}
	return users
}

func activeUserCount(t *testing.T, store *queries.Store) int64 {
	t.Helper()
	count, err := store.CountActiveUsers()
	if err != nil {
		t.Fatalf("count of active users: %v", err)
	}
	return count
}

func TestGamesCountAndRecentGamesComeFromTheScoresOfThePlayer(t *testing.T) {
	h := apptest.New(t)
	h.LoadScores()
	h.LoadOpenttd()

	older := newGame(t, h.DB, seedScenario(t, h, "highSpeedScenario"), daysAgo(5))
	newer := newGame(t, h.DB, seedScenario(t, h, "toylandScenario"), daysAgo(1))
	newScore(t, h.DB, older, seedUser(t, h, "scorePlayer01"), 1.0, 100.0)
	newScore(t, h.DB, newer, seedUser(t, h, "scorePlayer01"), 1.0, 50.0)
	newScore(t, h.DB, newer, seedUser(t, h, "scorePlayer05"), 1.0, 70.0)

	// getGamesCount() counts the score rows, not the games: two players in one game is two rows.
	assertCount(t, userGamesCount(t, h.Store, seedUser(t, h, "scorePlayer01")), int64(2))
	assertCount(t, userGamesCount(t, h.Store, seedUser(t, h, "scorePlayer05")), int64(1))
	assertCount(t, userGamesCount(t, h.Store, seedUser(t, h, "bob")), int64(0))

	// UserRecentGames selects the game of each score row, so the games come back without their scores:
	// Java's unloaded bag prints scores=0, and the rows a game really has are counted separately below.
	assertText(t, gameLines(t, h.Store, userRecentGames(t, h.Store, seedUser(t, h, "scorePlayer01"))),
		"[2:Toyland Scenario scores=0, 1:HighSpeed Scenario scores=0]")
	assertText(t, gameLines(t, h.Store, userRecentGames(t, h.Store, seedUser(t, h, "scorePlayer05"))),
		"[2:Toyland Scenario scores=0]")
	assertText(t, gameLines(t, h.Store, userRecentGames(t, h.Store, seedUser(t, h, "bob"))), "[]")

	// The window of getRecentsGames() is 10 rows; two games is below it.
	assertCount(t, len(userRecentGames(t, h.Store, seedUser(t, h, "scorePlayer01"))), 2)
	assertCount(t, tableCount(t, h.DB, "PlayedGameScore"), int64(3))
	assertText(t, idList(scoreIDs(t, h.DB)), "[1, 2, 3]")
	assertCount(t, countScores(t, h.DB, newer), int64(2))
	assertCount(t, countScores(t, h.DB, older), int64(1))
}

func userGamesCount(t *testing.T, store *queries.Store, userID int64) int64 {
	t.Helper()
	count, err := store.UserGamesCount(userID)
	if err != nil {
		t.Fatalf("games of user %d: %v", userID, err)
	}
	return count
}

func userRecentGames(t *testing.T, store *queries.Store, userID int64) []models.PlayedGame {
	t.Helper()
	games, err := store.UserRecentGames(userID)
	if err != nil {
		t.Fatalf("recent games of user %d: %v", userID, err)
	}
	return games
}

func scoreIDs(t *testing.T, db *gorm.DB) []int64 {
	t.Helper()
	rows := allRows[models.PlayedGameScore](t, db, "PlayedGameScore")
	out := make([]int64, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.ID)
	}
	return out
}

func TestNewMessagesCountIsTheUnreadMessagesAddressedToTheUser(t *testing.T) {
	h := apptest.New(t)

	// data.yml has no Message row, so every user answers 0. The round trip is in the message suite.
	assertCount(t, newMessagesCount(t, h.Store, seedUser(t, h, "admin")), int64(0))
	assertCount(t, newMessagesCount(t, h.Store, seedUser(t, h, "bob")), int64(0))
}

func newMessagesCount(t *testing.T, store *queries.Store, userID int64) int64 {
	t.Helper()
	count, err := store.NewMessagesCount(userID)
	if err != nil {
		t.Fatalf("unread messages of user %d: %v", userID, err)
	}
	return count
}

func TestIsEmailAvailableAndCheckUuidAnswerTrueOnlyForUnusedValues(t *testing.T) {
	h := apptest.New(t)

	if available, err := h.Store.IsEmailAvailable("admin@domain.com"); err != nil || available {
		t.Fatalf("admin@domain.com must not be available: %v", err)
	}
	if available, err := h.Store.IsEmailAvailable("bob@domain.com"); err != nil || available {
		t.Fatalf("bob@domain.com must not be available: %v", err)
	}
	if available, err := h.Store.IsEmailAvailable("fresh@domain.com"); err != nil || !available {
		t.Fatalf("fresh@domain.com must be available: %v", err)
	}
	if available, err := h.Store.IsEmailAvailable(""); err != nil || !available {
		t.Fatalf("the empty address must be available: %v", err)
	}

	// The fixture rows' uuid column is NULL, and a lookup on "" matches no row, so every uuid the
	// fixtures do not hold - including the empty one - is reported available.
	if available, err := h.Store.IsUUIDAvailable(""); err != nil || !available {
		t.Fatalf("the empty uuid must be reported available: %v", err)
	}
	if available, err := h.Store.IsUUIDAvailable("zzzz"); err != nil || !available {
		t.Fatalf("an unknown uuid must be reported available: %v", err)
	}

	fresh, err := h.Store.CreateUser("fresh@domain.com", auth.Hash("legacy"), "Fresh User", h.Seed.Group(t, "users"))
	if err != nil {
		t.Fatal(err)
	}
	if available, err := h.Store.IsUUIDAvailable(fresh.UUID); err != nil || available {
		t.Fatalf("the uuid of a row must not be available: %v", err)
	}
}

func TestSaveUserWritesEveryMutableColumnBack(t *testing.T) {
	h := apptest.New(t)

	bob := mustUser(t, h.Store, "bob@domain.com")
	bob.Name = "Bob Junior"
	bob.Email = "junior@domain.com"
	bob.PasswordHash = auth.Hash("legacy")
	bob.UUID = "11111111-1111-1111-1111-111111111111"
	bob.Confirmed = false
	bob.Active = false
	if err := h.Store.SaveUser(bob); err != nil {
		t.Fatal(err)
	}

	edited := mustRow[models.User](t, h.DB, "User", bob.ID)
	assertText(t, edited.Name, "Bob Junior")
	assertText(t, edited.Email, "junior@domain.com")
	assertText(t, edited.PasswordHash, "228c70bfc5589c58c044e03fff0e17eb")
	assertText(t, edited.UUID, "11111111-1111-1111-1111-111111111111")
	assertText(t, flagText(bool(edited.Confirmed)), "false")
	assertText(t, flagText(bool(edited.Active)), "false")
	assertCount(t, edited.GroupID, int64(3))

	// An empty uuid goes back as NULL, which is what user.uuid = null does: the 1215 rows of the
	// production dump that never logged in read back NULL, not "".
	bob.UUID = ""
	if err := h.Store.SaveUser(bob); err != nil {
		t.Fatal(err)
	}
	var uuid sql.NullString
	if err := h.DB.Table("User").Select("uuid").Where("id = ?", bob.ID).Scan(&uuid).Error; err != nil {
		t.Fatal(err)
	}
	assertText(t, fmt.Sprintf("%t", uuid.Valid), "false")
	assertText(t, uuid.String, "")
}

func TestDeleteRemovesAUserNothingPointsAt(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	fresh, err := h.Store.CreateUser("fresh@domain.com", auth.Hash("legacy"), "Fresh User", h.Seed.Group(t, "users"))
	if err != nil {
		t.Fatal(err)
	}
	if err := handler.DeleteRow(crudEntity(t, "adminusers"), fresh.ID); err != nil {
		t.Fatalf("delete of a fresh user: %v", err)
	}

	assertCount(t, tableCount(t, h.DB, "User"), int64(4))
	if findUser(t, h.Store, "fresh@domain.com") != nil {
		t.Fatal("the removed address must resolve nothing")
	}
	if findUserByUUID(t, h.Store, fresh.UUID) != nil {
		t.Fatal("the removed uuid must resolve nothing")
	}
}

func TestDeleteOfAUserThatWroteAPostIsRefusedByThePostRelation(t *testing.T) {
	h := apptest.New(t)
	handler := crudHandler(t, h)

	// Post.postedBy is a @OneToOne with no cascade, so MariaDB refuses the DELETE of Bob, owner of post 1.
	assertCount(t, userPostsCount(t, h.Store, seedUser(t, h, "bob")), int64(1))
	assertForeignKeyFailure(t, handler.DeleteRow(crudEntity(t, "adminusers"), seedUser(t, h, "bob")), "Post")
}

func TestTheRefusedDeleteOfAUserLeavesTheRowsOfItsPostsUntouched(t *testing.T) {
	h := apptest.New(t)

	// The transaction of the refused delete is rolled back, so nothing of it reached the database.
	assertCount(t, tableCount(t, h.DB, "User"), int64(4))
	assertCount(t, tableCount(t, h.DB, "Post"), int64(6))
	assertText(t, mustUser(t, h.Store, "bob@domain.com").String(), "Bob")
	assertCount(t, userPostsCount(t, h.Store, seedUser(t, h, "bob")), int64(1))
}
