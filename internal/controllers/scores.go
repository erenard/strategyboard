// openttd.Scores: app/controllers/openttd/Scores.java.
package controllers

import (
	"time"

	"strategyboard/internal/views"
	"strategyboard/internal/web"
)

// The two periods openttd.Scores declares. Any other value the {period} argument carries is normalized
// to last_month, which is why GET /scores/exportCSV renders a leaderboard page in Play: conf/routes
// declares GET /scores/{period} before GET /scores/exportCSV, so the first route wins and show() is
// called with period "exportCSV". The Go route table keeps the same order and the same effect, and
// Scores.exportAsCSV() is therefore never reached - the "Export as CSV" link stays in the page because
// Play's template has it.
const (
	periodLastMonth = "last_month"
	periodForever   = "forever"
)

// ScoresIndex is openttd.Scores.index(), @Check(value={Profile.VIEWER}). show(period_last_month, 1) is
// a nested call, so the answer is the redirect the reverse router produces for that call.
func ScoresIndex(ctx *web.Ctx) error {
	return web.Redirect("/scores/last_month?page=1")
}

// ScoresShow is openttd.Scores.show(String period, Integer page), @Check(value={Profile.VIEWER}).
func ScoresShow(ctx *web.Ctx) error {
	period := ctx.RouteArg("period")
	page := ctx.Page()

	// The cache key concatenates the raw Integer page, null included, so a request without ?page is
	// keyed "..._null" and a request with a page outside ctx.Page()'s range keeps its own key.
	pageLabel := ctx.QueryParam("page")
	if pageLabel == "" {
		pageLabel = "null"
	}
	key := "playerScores_" + period + "_" + pageLabel

	from := ctx.App.Now()
	to := ctx.App.Now()
	if period == periodForever {
		from = time.Unix(0, 0)
	} else {
		period = periodLastMonth
		from = from.AddDate(0, -1, 0)
	}

	scores, ok := cachedPlayerScores(ctx.App.Services.Cache, key)
	if !ok {
		var err error
		scores, err = ctx.Store.PlayerScores(from, to, page, ctx.PageSize)
		if err != nil {
			return err
		}
		ctx.App.Services.Cache.Set(key, scores, scoresTTL)
	}

	total, err := ctx.Store.ScoreCount(from, to)
	if err != nil {
		return err
	}

	return web.Render(views.ScoresPage(views.ScoresData{
		Ctx:    ctx,
		Period: period,
		Scores: scores,
		Total:  total,
		Page:   page,
	}))
}

// scoresTTL is Cache.set(..., "5s") in Scores.show().
const scoresTTL = 5 * time.Second

// ExportScoresCSV is openttd.Scores.exportAsCSV(), @Check(value={Profile.MODERATOR}), documented as
// unreachable: the route table's GET /scores/{period} comes first, exactly as Play's does, so the url
// lands in ScoresShow with period "exportCSV". A Go route for it would change what the link renders.
//
// The Java body streams PlayedGameScore.all().fetch(10) through tasks.ExportScoresCsvGenerator with
// response.contentType = "text/csv", concatenating score.id with no separator and no newline. The
// migration plan keeps the link and drops the endpoint (decision D-4), because the bytes are only
// reachable through a period that is normalized to last_month anyway.
func ExportScoresCSV(ctx *web.Ctx) error {
	_ = ctx
	return web.NotFound("openttd.Scores.exportAsCSV is not routed")
}
