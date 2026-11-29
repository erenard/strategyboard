// The tag-caller suite: test/TagsCallersTest.java. The tags of app/views/tags/ reached through the
// templates that call them, so the caller side of each tag variable is covered too:
//   - ShowPost: forum/Topics/show.html calls it without the topic link (the false side of
//     #{if _showTopic}), forum/Users/show.html passes showTopic:true and reads the loop variable of
//     #{list items:user.recentsPosts, as:'post'}.
//   - Attachments: reached through showPost on a topic page, not only through showNews.
//   - pluralize: the thousands grouping of ${_size.format('###,###')} on forum/Users/index.html, which
//     needs at least 1000 members.
//   - pagination: nbPages > 5 on forum/Users/index.html, whose page count is driven by the number of
//     members rather than by the literal size:10 of Application/index.html.
//   - forum/Users/show.html: #{if user.recentsGames} and #{if user.recentsPosts} in both directions.
//
// Every request is answered anonymously, as the Java suite's getPage() does, and the cache is cleared
// first: the forum pages cache their totals.
//
// The bulk fixtures are 1000 members plus one post each. User.countActive() only counts members that
// posted or played a game, so a member without a post stays invisible on the Members page; the three
// fixture accounts also posted, so the count is 1003 and the grouping is what ${_size.format} prints.
package suites_test

import (
	"database/sql"
	"fmt"
	"testing"

	"strategyboard/internal/apptest"
	"strategyboard/internal/i18n"
	"strategyboard/internal/models"
)

// quietPasswordHash is the md5 of "secret", the value the Java suite writes for the members it seeds.
const quietPasswordHash = "5ebe2294ecd0e0f08eab7690d2a6ee69"

// int32p points at a downloads count: Attachment.downloads is a pointer because NULL means "never
// counted", and a downloaded attachment carries a real number.
func int32p(value int32) *int32 { return &value }

// ~~~~~~~~~~~~ #{showPost post /} and #{attachments _arg /} on a topic page

func TestTopicPageRendersShowPostWithoutTheTopicLink(t *testing.T) {
	h := apptest.New(t)
	h.ClearCache()

	response := h.Get("/forums/1/topics/1")
	h.AssertStatus(response, 200)
	body := h.Markup(response)

	// the #{else} side of #{if _showTopic}
	h.AssertNotContains("Posted in", body)
	h.AssertContains("<a href=\"/users/3\">Bob</a>", body)
	h.AssertContains("First post of the normal topic.", body)
	// pluralize of the poster's post count: bob has one post, modo has three
	h.AssertContains("1 post", body)
	h.AssertContains("3 posts", body)
	h.AssertContains("<p class=\"date\">01/01, 2024 ", body)
	h.AssertContains("<p class=\"date\">01/02, 2024 ", body)
	// no attachment on any of the fixture posts -> attachments' empty branch
	h.AssertNotContains("<div class=\"box\">", body)
	h.AssertNotContains("fa-solid fa-file", body)
}

func TestTopicPageRendersTheAttachmentBlockOfAReply(t *testing.T) {
	h := apptest.New(t)
	seedReplyWithAttachment(t, h, "modo@domain.com")
	h.ClearCache()

	body := h.Markup(h.Get("/forums/1/topics/1"))
	h.AssertContains("<div class=\"box\">", body)
	h.AssertContains("<span class=\"icon\"><i class=\"fa-solid fa-file\"></i></span>", body)
	h.AssertContains(">report.txt</a>", body)
	h.AssertContains("2 downloads", body)
	// nl2br escapes the markup, raw() keeps the break real
	h.AssertContains("&lt;em&gt;x&lt;/em&gt;", body)
	h.AssertContains("First line<br/>Second line", body)
	h.AssertNotContains("Posted in", body)
}

// ~~~~~~~~~~~~ #{showPost arg:post, showTopic:true /} on a user page

func TestUserPageRendersShowPostWithItsTopicLink(t *testing.T) {
	h := apptest.New(t)
	seedReplyWithAttachment(t, h, "bob@domain.com")
	h.ClearCache()

	response := h.Get("/users/3")
	h.AssertStatus(response, 200)
	body := h.Markup(response)

	// the #{if} side: forum/Users/show.html passes showTopic:true
	h.AssertContains("Posted in <a href=\"/forums/1/topics/1\">mainForum1 - Reply with attachments</a>", body)
	h.AssertContains("<div class=\"box\">", body)
	h.AssertContains(">report.txt</a>", body)
	h.AssertContains(">Recents posts ...</h3>", body)
	// #{if user.recentsGames} false side: bob has no PlayedGameScore in this suite
	h.AssertNotContains(">Recents games ...</h3>", body)
	// pluralize on the subtitle: 0 games, 2 posts, 1 topic
	h.AssertContains("<p class=\"subtitle is-6\">0 games, 2 posts in 1 topic</p>", body)
}

func TestUserPageWithoutPostsOrGamesOmitsBothSections(t *testing.T) {
	h := apptest.New(t)
	quiet := newQuietUser(t, h)
	h.ClearCache()

	response := h.Get(fmt.Sprintf("/users/%d", quiet.ID))
	h.AssertStatus(response, 200)
	body := h.Markup(response)

	h.AssertNotContains(">Recents posts ...</h3>", body)
	h.AssertNotContains(">Recents games ...</h3>", body)
	h.AssertNotContains("<div class=\"message-body\">", body)
	h.AssertNotContains("Posted in", body)
	// all three pluralize calls take the plural form of a zero count
	h.AssertContains("<p class=\"subtitle is-6\">0 games, 0 posts in 0 topics</p>", body)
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

	body := h.Markup(h.Get("/users?page=60"))
	h.AssertContains("<li><a class=\"pagination-link is-current\" href=\"#\">60</a></li>", body)
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=1\">1</a></li>", body)     // i == 1
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=58\">58</a></li>", body)   // abs(i-page) <= 2
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=62\">62</a></li>", body)   // abs(i-page) <= 2
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=65\">65</a></li>", body)   // i % 5 == 0
	h.AssertContains("<li><a class=\"pagination-link\" href=\"/users?page=101\">101</a></li>", body) // i == nbPages
	h.AssertNotContains("<li><a class=\"pagination-link\" href=\"/users?page=57\">57</a></li>", body)
	h.AssertNotContains("<li><a class=\"pagination-link\" href=\"/users?page=63\">63</a></li>", body)
	h.AssertNotContains("<li><a class=\"pagination-link\" href=\"/users?page=3\">3</a></li>", body)
}

// ~~~~~~~~~~~~ fixtures

// seedReplyWithAttachment is Java's seedReplyWithAttachment(): a reply on topic 1 with a two-line
// content and one attachment carrying a description and two downloads. It answers the post's id, which
// TagsTest needs to build the #{showPost} argument.
func seedReplyWithAttachment(t *testing.T, h *apptest.Harness, email string) int64 {
	t.Helper()
	author := mustUser(t, h.Store, email)
	post := models.Post{
		TopicID:    1,
		PostedByID: author.ID,
		Subject:    sql.NullString{String: "Reply with attachments", Valid: true},
		Content:    "First line\nSecond line <em>x</em>",
		PostedAt:   daysAgo(3),
	}
	id := insert(t, h.DB, &post)
	insert(t, h.DB, &models.Attachment{
		Mimetype:     "text/plain",
		Filename:     "report.txt",
		RealFilename: "report.txt",
		Description:  "Attachment report",
		Size:         12,
		Downloads:    int32p(2),
		At:           daysAgo(3),
		PostID:       &id,
		UserID:       &author.ID,
	})
	return id
}

// newQuietUser is Java's newQuietUser(): a member with no post, no topic and no game, so both #{if}
// sections of forum/Users/show.html stay empty.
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

// seedMembers is Java's seedMembers(): bulk members, each with one post on topic 1 so that
// User.countActive() sees them, and the count that page reports.
func seedMembers(t *testing.T, h *apptest.Harness, count int) int64 {
	t.Helper()
	group := findGroup(t, h.Store, "General")
	if group == nil {
		t.Fatalf("no General group")
	}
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
		insert(t, h.DB, &models.Post{
			TopicID:    1,
			PostedByID: userID,
			Subject:    sql.NullString{String: fmt.Sprintf("Post %04d", i), Valid: true},
			Content:    "A post by a bulk member.",
			PostedAt:   daysAgo(4),
		})
	}
	active, err := h.Store.CountActiveUsers()
	if err != nil {
		t.Fatalf("countActive: %v", err)
	}
	return active
}
