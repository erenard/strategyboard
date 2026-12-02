// Package controllers is app/controllers/ rewritten in Go: one handler per Play action.
//
// A handler returns an error. Two shapes of error mean two different responses: a *web.Result (a
// render, a redirect, the 403 page, the 404 page) is applied by src/web, and any other error is
// the 500 page, which is what an exception was in Play. So the helpers below turn a failed lookup
// into a *web.Result and let every other error through.
//
// The bodies mirror the Java in order, including the quirks: a nested action call is a redirect, not
// a call (play.mvc.ControllersEnhancer inserts redirect("<controller>.<action>") in front of every
// public static void action), forum.Users.login() swallows that redirect so its trailing flash.error()
// still runs, and validation.keep() + params.flash() precede every "Please correct these errors !".
package controllers

import (
	"errors"
	"fmt"
	"strings"

	"strategyboard/src/auth"
	"strategyboard/src/models"
	"strategyboard/src/queries"
	"strategyboard/src/views"
	"strategyboard/src/web"
)

// err404 is notFoundIfNull(): a row that does not exist answers errors/404.html. msg is the text Play
// passes to notFound(), which errors/404.html ignores; it is kept for the log.
// err404 turns a missing row into Play's notFoundIfNull() answer. Callers assign through err, so the
// result - not the lookup's ErrNotFound - is what the handler returns: returning the raw error lands on
// the 500 page instead of the 404 page.
func err404(err error, msg string) error {
	if errors.Is(err, queries.ErrNotFound) {
		return web.NotFound(msg)
	}
	return err
}

// orNoRow is find(...).first(): no row is null, not an error. Users.sendPassword() and
// Users.showEmail() read a lookup this way and reject the form when nothing answers.
func orNoRow(err error) error {
	if errors.Is(err, queries.ErrNotFound) {
		return nil
	}
	return err
}

// notFoundIfNull answers the 404 page for a nil row, nil when the row is there.
func notFoundIfNull[T any](row *T, msg string) error {
	if row == nil {
		return web.NotFound(msg)
	}
	return nil
}

// ~~~~~~~~~~~~ urls
//
// Play reverse-routes nested calls and template links; Go has no reverse router, so the paths are
// written here, matching the route table src/cmd/strategyboard/main.go installs.

func userPath(id int64) string { return fmt.Sprintf("/users/%d", id) }

func signupPath(uuid string) string { return "/signup/" + uuid }

// backToPreviousPage is Application.backToPreviousPage(): send a visitor with no real user back to the
// page that referred it here, or to the home page.
//
// Play tests url.startsWith(Play.ctxPath), and ctxPath is "" (the framework normalizes "/" to ""), so
// that test is always true; only the "not the current path" test does anything. The referer header is
// read the way PlayHandler.getHeaders() left it: lowercased name, which Go's textproto canonicalizes
// to "Referer".
func backToPreviousPage(ctx *web.Ctx) error {
	referer := ctx.Request.Header.Get("Referer")
	if referer != "" && !strings.Contains(referer, ctx.RequestPath()) {
		return web.Redirect(referer)
	}
	// Application.index(null) is a nested call: the auto-redirect turns it into Location: /.
	return web.Redirect("/")
}

// ~~~~~~~~~~~~ people

// gameRow is one row of showRecentGames: a finished game, its scenario and its winner. The winner is
// PlayedGameScore.getWinner(game), not the player the query grouped on.
func gameRow(ctx *web.Ctx, game models.PlayedGame) (views.GameRow, error) {
	scenario, err := ctx.Store.ScenarioByID(game.ScenarioID)
	if err != nil {
		return views.GameRow{}, err
	}
	winner, err := ctx.Store.WinnerOfGame(game.ID)
	if err != nil {
		return views.GameRow{}, err
	}
	row := views.GameRow{Game: game, Winner: winner}
	if scenario != nil {
		row.Scenario = *scenario
	}
	return row, nil
}

// bestGameRows is PlayedGame.getBestPlayedGamesForScenarioId() rendered: showBestGames prints
// (int) playedGame[1], the achievement truncated, and playedGame[0].winner, the best player of that
// whole game.
func bestGameRows(ctx *web.Ctx, rows []queries.BestPlayedGame) ([]views.BestGameRow, error) {
	out := make([]views.BestGameRow, 0, len(rows))
	for _, r := range rows {
		winner, err := ctx.Store.WinnerOfGame(r.Game.ID)
		if err != nil {
			return nil, err
		}
		row := views.BestGameRow{Game: r.Game, Score: int64(r.Achievement), Winner: winner}
		out = append(out, row)
	}
	return out, nil
}

// connectedOrBack is the guard forum.Users.profile() puts in front of its body: the anonymous session
// passes @Check(LOGGED) but has no real user.
func connectedOrBack(ctx *web.Ctx) (*models.User, error) {
	if ctx.Connected == nil {
		return nil, backToPreviousPage(ctx)
	}
	return ctx.Connected, nil
}

// welcomeLink is @@{forum.Users.confirmRegistration(uuid)}: the absolute url of the confirmation link
// in the welcome mail, built from the request that triggered it.
func welcomeLink(ctx *web.Ctx, uuid string) string {
	return web.AbsoluteURL(ctx.Request, signupPath(uuid))
}

// rememberDuration is secure.rememberme.duration: Play parsed "30d" with Time.parseDuration; internal
// config reads the same key as a number of days.
func rememberDuration(ctx *web.Ctx) (days int) {
	if ctx.App.Config.RememberMeDays > 0 {
		return ctx.App.Config.RememberMeDays
	}
	return 30
}

// anonymousEmail is Profile.ANONYMOUS_EMAIL.
func anonymousEmail(ctx *web.Ctx) string { return ctx.App.Config.AnonymousEmail }

// authUUID is Codec.UUID(), and randomAlnum is org.apache.commons.lang.RandomStringUtils.random(4,
// true, true): four characters drawn from [A-Za-z0-9].
func authUUID() string { return auth.UUID() }
