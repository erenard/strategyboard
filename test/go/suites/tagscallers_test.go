// The tag-caller suite: test/TagsCallersTest.java. The tags of app/views/tags/ reached through the
// templates that call them, so the caller side of each tag variable is covered too:
//   - pluralize: the thousands grouping of ${_size.format('###,###')} on the members page, which needs
//     at least 1000 members.
//   - pagination: nbPages > 5 on the members page, whose page count is driven by the number of members
//     rather than by the literal size:10 of the home page.
//   - forum/Users/show.html: #{if user.recentsGames} in both directions.
//
// showPost and its nested attachments went with the forum feature, so the topic-page case (the false side
// of #{if _showTopic}) and the user-page case (showTopic:true over user.recentsPosts) are gone with them.
//
// Every request is answered anonymously, as the Java suite's getPage() does, and the cache is cleared
// first: the members page caches its total.
//
// The bulk fixtures are 1000 members plus one score row each. User.countActive() only counts members that
// scored a game now, so Java's one post per member is replaced by one PlayedGameScore: a member without a
// score stays invisible on the Members page, which is what the quiet member below pins.
package suites_test

import (
	"fmt"
	"testing"

	"strategyboard/src/i18n"
	"strategyboard/src/models"
	"strategyboard/test/go/apptest"
)

// quietPasswordHash is the md5 of "secret", the value the Java suite writes for the members it seeds.
const quietPasswordHash = "5ebe2294ecd0e0f08eab7690d2a6ee69"

// ~~~~~~~~~~~~ #{if user.recentsGames} on forum/Users/show.html

func TestUserPageRendersOnlyTheRecentGamesSection(t *testing.T) {
	h := apptest.New(t)
	h.LoadOpenttd()
	seedGameForUser(t, h, "bob@domain.com", 3, 5)
	h.ClearCache()

	response := h.Get("/users/3")
	h.AssertStatus(response, 200)
	body := h.Markup(response)

	// the #{if} side: the user has a scored game, so showRecentGames lists it
	h.AssertContains(">Recents games ...</h3>", body)
	h.AssertContains("<a href=\"/users/3\">Bob</a>", body)
	// the recent-posts block is gone with the forum feature, so nothing in the page names a post
	h.AssertNotContains(">Recents posts ...</h3>", body)
	h.AssertNotContains("Posted in", body)
	h.AssertNotContains("fa-solid fa-file", body)
	// the subtitle pluralizes the games count alone
	h.AssertContains("<p class=\"subtitle is-6\">1 game</p>", body)
}

func TestUserPageWithoutGamesOmitsTheRecentSection(t *testing.T) {
	h := apptest.New(t)
	quiet := newQuietUser(t, h)
	h.ClearCache()

	response := h.Get(fmt.Sprintf("/users/%d", quiet.ID))
	h.AssertStatus(response, 200)
	body := h.Markup(response)

	h.AssertNotContains(">Recents games ...</h3>", body)
	h.AssertNotContains("<div class=\"message-body\">", body)
	// the surviving pluralize call takes the plural form of a zero count
	h.AssertContains("<p class=\"subtitle is-6\">0 games</p>", body)
}

// ~~~~~~~~~~~~ pluralize and pagination on forum/Users/index.html

func TestMembersIndexGroupsThousandsOfMembers(t *testing.T) {
	h := apptest.New(t)
	members := seedMembers(t, h, 1000)
	h.ClearCache()

	// ${_size.format('###,###')}: the grouping no other page reaches
	h.AssertContains(i18n.Group(members)+" users", h.Markup(h.Get("/users")))
	if i18n.Group(members) == fmt.Sprintf("%d", members) {
		t.Errorf("expected a thousands grouping of %d", members)
	}
}

func TestMembersIndexSkipsPagesOutsideTheWindowOfTheCurrentOne(t *testing.T) {
	h := apptest.New(t)
	seedMembers(t, h, 1000)
	h.ClearCache()

	// 1000 members on a page of 10 is 100 pages: Java's 1003 counted the three fixture accounts, whose
	// posts made them active, and nothing here scores them any more.
	body := h.Markup(h.Get("/users?page=60"))
	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">60</a></li>", body)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=1\">1</a></li>", body)     // i == 1
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=58\">58</a></li>", body)   // abs(i-page) <= 2
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=62\">62</a></li>", body)   // abs(i-page) <= 2
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=65\">65</a></li>", body)   // i % 5 == 0
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=100\">100</a></li>", body) // i == nbPages
	h.AssertNotContains("<li><a class=\"pagination-link\" href=\"/users?page=57\">57</a></li>", body)
	h.AssertNotContains("<li><a class=\"pagination-link\" href=\"/users?page=63\">63</a></li>", body)
	h.AssertNotContains("<li><a class=\"pagination-link\" href=\"/users?page=3\">3</a></li>", body)
}

// ~~~~~~~~~~~~ fixtures

// newQuietUser is Java's newQuietUser(): a member with no post, no topic and no game, so the recent-games
// section of forum/Users/show.html stays empty.
func newQuietUser(t *testing.T, h *apptest.Harness) *models.User {
	t.Helper()
	group := findGroup(t, h.Store, "General")
	if group == nil {
		t.Fatalf("no General group")
	}
	user := models.User{
		Email:        "quiet@domain.com",
		Name:         "Quiet Member",
		PasswordHash: quietPasswordHash,
		Active:       models.Bit(true),
		Confirmed:    models.Bit(true),
		GroupID:      group.ID,
	}
	insert(t, h.DB, &user)
	return &user
}

// seedMembers is Java's seedMembers(): bulk members, each with one score row on one game so that
// User.countActive() sees them, and the count that page reports. Java wrote a post for each member; the
// forum tables are unmapped now, so a PlayedGameScore is the row that makes a member active.
func seedMembers(t *testing.T, h *apptest.Harness, count int) int64 {
	t.Helper()
	group := findGroup(t, h.Store, "General")
	if group == nil {
		t.Fatalf("no General group")
	}
	h.LoadOpenttd()
	game := newGame(t, h.DB, h.Seed.Scenario(t, "highSpeedScenario"), daysAgo(4))

	for i := 0; i < count; i++ {
		user := models.User{
			Email:        fmt.Sprintf("member%04d@domain.com", i),
			Name:         fmt.Sprintf("Member %04d", i),
			PasswordHash: quietPasswordHash,
			Active:       models.Bit(true),
			Confirmed:    models.Bit(true),
			GroupID:      group.ID,
		}
		userID := insert(t, h.DB, &user)
		newScore(t, h.DB, game, userID, 1.0, 100.0)
	}
	active, err := h.Store.CountActiveUsers()
	if err != nil {
		t.Fatalf("countActive: %v", err)
	}
	return active
}
