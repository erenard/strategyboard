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

	"strategyboard/src/auth"
	"strategyboard/src/i18n"
	"strategyboard/src/models"
	"strategyboard/src/web"
)

// Page is the layout's data: #{set title /} and #{set subtitle /}, plus the page body.
type Page struct {
	Ctx      *web.Ctx
	Title    string
	Subtitle string
	Body     templ.Component
}

// UserRow is one row of forum/Users/index.html.
type UserRow struct {
	User  models.User
	Games int64
}

// GameRow is one row of showRecentGames: a finished game with its scenario and winner.
type GameRow struct {
	Game     models.PlayedGame
	Scenario models.Scenario
	Winner   *models.PlayerScore
}

// BestGameRow is one row of showBestGames, which Play passes as [PlayedGame, Integer] pairs. The winner
// is PlayedGameScore.getWinner(game), whose player supplies the name and the /users/{id} link.
type BestGameRow struct {
	Game   models.PlayedGame
	Score  int64
	Winner *models.PlayerScore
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

// HomeData is Application.index(): the last-month leaderboard beside the pagination block.
type HomeData struct {
	Ctx    *web.Ctx
	Scores []models.PlayerScore
	Page   int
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
	RecentGames []GameRow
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

// since is ${date.since()}.
func since(ctx *web.Ctx, t time.Time) templ.Component {
	return templ.Raw(i18n.Since(t, ctx.App.Now()))
}

// navbarClass is Play's `class="navbar-item${request?.controller == 'X' ? ' is-active' : ”}"`.
func navbarClass(ctx *web.Ctx, controllers ...string) string {
	class := "navbar-item"
	for _, c := range controllers {
		if ctx.Controller == c {
			return class + " is-active"
		}
	}
	return class
}

// The hrefs below are the urls conf/routes reverse-routes to. Go has no reverse router: the table in
// src/cmd/strategyboard is the single source, and these are the paths it answers.
func userHref(id int64) string { return fmt.Sprintf("/users/%d", id) }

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

// scenarioCell is the scenario column of showRecentGames: the train icon, then the scenario name with
// the space the template writes between them. templ drops that whitespace-only gap after an element, so
// the space is part of the raw string.
func scenarioCell(row GameRow) templ.Component {
	return templ.Raw("<img src=\"" + escape(models.ScenarioID(row.Scenario.ID).TrainImage()) +
		`" alt="scenarioTrain" align="middle" class="train_icon"> ` + escape(row.Scenario.Name))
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
