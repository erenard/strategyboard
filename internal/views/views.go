// Package views ports app/views/ to templ. Whitespace between elements is templ's own (it collapses
// the template's indentation); Play's bytes are compared collapsed, and the literals that must stay
// exact are kept literal: &nbsp;, the Bulma column classes, the navbar labels, the burger script.
package views

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/a-h/templ"

	"strategyboard/internal/auth"
	"strategyboard/internal/i18n"
	"strategyboard/internal/models"
	"strategyboard/internal/web"
)

// Page is the layout's data: #{set title /} and #{set subtitle /}, plus the page body.
type Page struct {
	Ctx      *web.Ctx
	Title    string
	Subtitle string
	Body     templ.Component
}

// Poster is the name and id of a post's author, read by showPost, the forum lists and the mailboxes.
type Poster struct {
	ID   int64
	Name string
}

// LastPost is forum.lastPost / topic.lastPost: the cell the forum and topic lists render.
type LastPost struct {
	PostedAt   time.Time
	Poster     Poster
	TopicID    int64
	TopicPosts int64
	ForumID    int64
}

// ForumRow is one row of the category table in forum.Forums.index().
type ForumRow struct {
	Forum         models.Forum
	Posts         int64
	Topics        int64
	VisiblePosts  int64
	VisibleTopics int64
	LastPost      *LastPost
	FullCounts    bool
}

// CategoryRow is #{list items:categories, as:'category'}: a category and its forums.
type CategoryRow struct {
	Category models.Category
	Forums   []ForumRow
}

// TopicRow is one row of the topic table in forum.Forums.show(). The label is the first post's subject.
type TopicRow struct {
	Topic    models.Topic
	Subject  string
	Posts    int64
	LastPost *LastPost
}

// PostRow is #{showPost post /}: a post, its author and its attachments.
type PostRow struct {
	Post   models.Post
	Poster Poster
	// PosterPosts is postedBy.postsCount, the number #{pluralize} prints next to the author's name.
	PosterPosts int64
	Attachments []models.Attachment
	// Topic shows the "Posted in <forum> - <subject>" line, #{showPost arg:post, showTopic:true /}.
	TopicForumID   int64
	TopicForumName string
	TopicID        int64
	TopicSubject   string
	ShowTopic      bool
}

// MessageRow is one row of inbox.html or outbox.html.
type MessageRow struct {
	Subject string
	At      time.Time
	From    Poster
	To      Poster
}

// UserRow is one row of forum/Users/index.html.
type UserRow struct {
	User   models.User
	Topics int64
	Posts  int64
	Games  int64
}

// GameRow is one row of showRecentGames: a finished game with its scenario and winner.
type GameRow struct {
	Game     models.PlayedGame
	Scenario models.Scenario
	Winner   *models.PlayerScore
}

// BestGameRow is one row of showBestGames, which Play passes as [PlayedGame, Integer] pairs.
type BestGameRow struct {
	Game   models.PlayedGame
	Score  int64
	Winner *Poster
}

// ServerStatus is models.openttd.OpenttdServer. A nil status renders the "Server is down :(" cell.
type ServerStatus struct {
	Name        string
	Image       string
	Width       int
	Height      int
	StartedDate string
	CurrentDate string
	Companies   int
	Clients     int
	Goal        string
	Revision    string
}

// NewsData is Application.index().
type NewsData struct {
	Ctx    *web.Ctx
	Scores []models.PlayerScore
	News   []PostRow
	Page   int
}

// ForumsIndexData is forum.Forums.index().
type ForumsIndexData struct {
	Ctx        *web.Ctx
	Categories []CategoryRow
	Posts      int64
	Topics     int64
}

// ForumShowData is forum.Forums.show().
type ForumShowData struct {
	Ctx          *web.Ctx
	Forum        models.Forum
	Posts        int64
	Topics       int64
	TopicsOnPage []TopicRow
	Page         int
}

// TopicShowData is forum.Topics.show().
type TopicShowData struct {
	Ctx     *web.Ctx
	Topic   models.Topic
	Forum   models.Forum
	Subject string
	Posts   int64
	Voices  int64
	OnPage  []PostRow
	Page    int
}

// TopicPostData is forum.Topics.post(): the new-topic form.
type TopicPostData struct {
	Ctx    *web.Ctx
	Forum  models.Forum
	Author string
}

// TopicReplyData is forum.Topics.reply().
type TopicReplyData struct {
	Ctx     *web.Ctx
	Topic   models.Topic
	Forum   models.Forum
	Subject string
	Author  string
}

// UsersIndexData is forum.Users.index().
type UsersIndexData struct {
	Ctx   *web.Ctx
	Users []UserRow
	Total int64
	Page  int
}

// UserShowData is forum.Users.show().
type UserShowData struct {
	Ctx         *web.Ctx
	User        models.User
	Games       int64
	Posts       int64
	Topics      int64
	RecentGames []GameRow
	RecentPosts []PostRow
}

// ProfileData is forum.Users.profile().
type ProfileData struct {
	Ctx  *web.Ctx
	User models.User
}

// SignupData is forum.Users.signup(): uuid is the captcha's challenge id.
type SignupData struct {
	Ctx  *web.Ctx
	UUID string
}

// ForgottenEmailData is forum.Users.forgottenEmail().
type ForgottenEmailData struct {
	Ctx *web.Ctx
}

// ForgottenPasswordData is forum.Users.forgottenPassword().
type ForgottenPasswordData struct {
	Ctx *web.Ctx
}

// MessagesData is forum.Messages.inbox() and outbox().
type MessagesData struct {
	Ctx      *web.Ctx
	User     models.User
	Messages []MessageRow
	Outbox   bool
}

// OpenttdData is openttd.Openttd.index(). The five statuses and the five best-game lists are in the
// order the template renders them: artic, desertic, high speed, steam, toyland (scenario ids 3, 4, 1, 5, 2).
type OpenttdData struct {
	Ctx       *web.Ctx
	Scores    []models.PlayerScore
	Statuses  [5]*ServerStatus
	LastGames []GameRow
	Best      [5][]BestGameRow
}

// ScoresData is openttd.Scores.show().
type ScoresData struct {
	Ctx    *web.Ctx
	Period string
	Scores []models.PlayerScore
	Total  int64
	Page   int
}

// Html5Data is Html5.index(), life() and mandelbrot().
type Html5Data struct {
	Ctx *web.Ctx
}

// csrfField is the hidden input every POST form carries. Play added it inside #{form} only; Go's CSRF
// middleware checks every POST, so each form emits it (see the migration plan, D-2).
func csrfField(ctx *web.Ctx) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		_, err := w.Write([]byte(`<input type="hidden" name="` + auth.CSRFField + `" value="` + escape(ctx.CSRFToken) + `"/>`))
		return err
	})
}

// since is ${date.since()}, and date is ${date.format('MM/dd, yyyy hh:mma')}.
func since(ctx *web.Ctx, t time.Time) templ.Component {
	return templ.Raw(i18n.Since(t, ctx.App.Now()))
}

func date(t time.Time) templ.Component { return templ.Raw(i18n.Date(t)) }

func plural(size int64, word string) templ.Component { return templ.Raw(i18n.Plural(size, word)) }

// navbarClass is Play's `class="navbar-item${request?.controller == 'X' ? ' is-active' : ”}"`.
// Forums is highlighted for forum.Forums and forum.Topics, as main.html does.
func navbarClass(ctx *web.Ctx, controllers ...string) string {
	class := "navbar-item"
	for _, c := range controllers {
		if ctx.Controller == c {
			return class + " is-active"
		}
	}
	return class
}

// newMessagesCount is connectedUser.newMessagesCount, which Play queried while rendering.
func newMessagesCount(ctx *web.Ctx) int64 {
	if ctx.Connected == nil {
		return 0
	}
	n, err := ctx.Store.NewMessagesCount(ctx.Connected.ID)
	if err != nil {
		return 0
	}
	return n
}

// The hrefs below are the urls conf/routes reverse-routes to. Go has no reverse router: the table in
// cmd/strategyboard is the single source, and these are the paths it answers.
func userHref(id int64) string { return fmt.Sprintf("/users/%d", id) }

func forumHref(id int64) string { return fmt.Sprintf("/forums/%d", id) }

// topicHref is @{forum.Topics.show(forumId, topicId)}.
func topicHref(forumID, topicID int64) string {
	return fmt.Sprintf("/forums/%d/topics/%d", forumID, topicID)
}

// topicPageHref is @{forum.Topics.show(forumId, topicId, page)}, the "view" and "last page" links.
func topicPageHref(forumID, topicID int64, page int) string {
	return topicHref(forumID, topicID) + "?page=" + strconv.Itoa(page)
}

// scorePoints is ${score.points} of a PlayerScore. MySQL answers NULL when a score divides by a zero
// presence ratio, and Play prints nothing for a null expression.
func scorePoints(points sql.NullInt64) templ.Component {
	if !points.Valid {
		return templ.Raw("")
	}
	return templ.Raw(i18n.Score(points.Int64))
}

// openTTDStatusRows is the body of #{showOpenTTDStatus _arg /}. It is built in Go rather than in templ
// markup because templ reads "@Int" written after "&nbsp;" as literal text, not as a component call, and
// the "&nbsp;" cells are pinned byte-for-byte by OpenttdPageTest. Play's indentation is reproduced so a
// comparison that collapses whitespace touching a tag delimiter sees the same shape.
func openTTDStatusRows(status *ServerStatus) templ.Component {
	if status == nil {
		return templ.Raw("                <tr><td>Server is down :(</td></tr>")
	}
	rows := "<tr><td align=\"center\">" + escape(status.Name) + "</td></tr>\n" +
		"                <tr><td>\n" +
		"                        <div style=\"float: left;\"><img src=\"" + escape(status.Image) + `" alt="mapIcon"></div>&nbsp;` +
		i18n.Score(int64(status.Width)) + "x" + i18n.Score(int64(status.Height)) + "<br>\n" +
		"                        &nbsp;Started: " + escape(status.StartedDate) + ", current: " + escape(status.CurrentDate) + "<br>\n" +
		"                        &nbsp;" + i18n.Score(int64(status.Companies)) + "&nbsp;Companies, " +
		i18n.Score(int64(status.Clients)) + "&nbsp;Clients\n" +
		"                </td></tr>\n" +
		"                <tr><td>" + escape(status.Goal) + "</td></tr>\n" +
		`                <tr><td><a href="http://www.openttd.org/en/download-stable">OpenTTD ` + escape(status.Revision) + `</a></td></tr>`
	return templ.Raw(rows)
}

// attachmentLine is one line of attachments.html. Play glues ": <description>", ", N downloads" and the
// final "." to the text before them; templ drops a whitespace-only gap between two elements, so writing
// the pieces as separate nodes would push each one onto the tag boundary instead. The newline the
// template writes after each line is kept, and the parity comparator removes the whitespace runs that
// touch a tag delimiter on both sides.
func attachmentLine(item models.Attachment) templ.Component {
	line := "<span class=\"icon\"><i class=\"fa-solid fa-file\"></i></span>\n"
	line += "<a href=\"" + escape(fmt.Sprintf("/attachments/%d", item.ID)) + "\">" + escape(item.Filename) + "</a>"
	if item.Description != "" {
		line += ": " + escape(item.Description)
	}
	if item.Downloads != nil && *item.Downloads != 0 {
		line += ", " + i18n.Plural(int64(*item.Downloads), "download")
	}
	line += ".\n<br/>"
	return templ.Raw(line)
}

// scenarioCell is the scenario column of showRecentGames: the train icon, then the scenario name with
// the space the template writes between them. templ drops that whitespace-only gap after an element, so
// the space is part of the raw string.
func scenarioCell(row GameRow) templ.Component {
	return templ.Raw("<img src=\"" + escape(models.ScenarioID(row.Scenario.ID).TrainImage()) +
		`" alt="scenarioTrain" align="middle" class="train_icon"> ` + escape(row.Scenario.Name))
}

// messagesSubtitle is the subtitle inbox.html and outbox.html set.
func messagesSubtitle(outbox bool) string {
	if outbox {
		return "Outbox"
	}
	return "Inbox"
}

// scoreButtonClass is `class="button #{if period == 'last_month'} is-active#{/if}"` of
// openttd/Scores/show.html.
func scoreButtonClass(period, want string) string {
	if period == want {
		return "button is-active"
	}
	return "button"
}

// exceptionID mirrors play.exceptions.PlayException: Play numbers exceptions with an increasing counter
// and prints it in base 26, which is the id the production 500 page shows. The binary numbers its own
// failures the same way, so a log line and the page agree.
func exceptionID() string {
	n := exceptionCounter.Add(1)
	if n == 0 {
		return "0"
	}
	digits := "0123456789abcdefghijklmnop"
	out := ""
	for n > 0 {
		out = string(digits[n%26]) + out
		n /= 26
	}
	return out
}

var exceptionCounter atomic.Int64

// pageOf is JavaExtensions.page(size, pageSize): one-based, rounding up.
func pageOf(size int64, pageSize int) int {
	if pageSize < 1 {
		pageSize = 1
	}
	n := size / int64(pageSize)
	if size%int64(pageSize) > 0 {
		n++
	}
	return int(n)
}

// pageVisible is the #{if} filter of tags/pagination.html.
func pageVisible(i, nbPages, page int) bool {
	if nbPages <= 5 || i == 1 || i == nbPages || i%5 == 0 {
		return true
	}
	diff := i - page
	if diff < 0 {
		diff = -diff
	}
	return diff <= 2
}

// paginationHref is ${request.path}?page=${i}.
func paginationHref(ctx *web.Ctx, i int) string {
	return ctx.RequestPath() + "?page=" + strconv.Itoa(i)
}
