// Application and Html5: app/controllers/Application.java and app/controllers/Html5.java.
//
// Neither carries @With(Profile.class), so /, /captcha and /html5* run without Secure.checkAccess:
// no login redirect, no @Check, no anonymous bootstrap. globals() still runs, which is why the navbar
// and the in-game login box see connectedUser.
package controllers

import (
	"time"

	"strategyboard/internal/captcha"
	"strategyboard/internal/views"
	"strategyboard/internal/web"
)

// Index is Application.index(Integer page): the news of the Home Page forum beside the last-month
// leaderboard.
func Index(ctx *web.Ctx) error {
	page := ctx.Page()

	scores, err := ctx.Store.LastMonthPlayerScores(ctx.App.Now())
	if err != nil {
		return err
	}

	forum, err := ctx.Store.ForumByName("Home Page")
	if err != nil {
		// Forum.find("name", "Home Page").first() answers null and index() dereferences it, so a
		// database without that forum is an exception in Play, not a 404.
		return err
	}

	// getVisibleTopics() filters topic.hidden: the home page is public, so a hidden news topic never
	// appears on it, not for a moderator and not for an administrator.
	topics, err := ctx.Store.ForumTopics(forum.ID, page, ctx.PageSize, false)
	if err != nil {
		return err
	}

	news := make([]views.PostRow, 0, len(topics))
	for _, topic := range topics {
		post, err := ctx.Store.TopicFirstPost(topic.ID)
		if err != nil {
			return err
		}
		if post == nil {
			// A topic without a post has no subject to print; Play would raise on topic.firstPost.
			continue
		}
		row, err := postRow(ctx, *post, false)
		if err != nil {
			return err
		}
		news = append(news, row)
	}

	return web.Render(views.NewsPage(views.NewsData{
		Ctx:    ctx,
		Scores: scores,
		News:   news,
		Page:   page,
	}))
}

// Captcha is Application.captcha(String id): play.libs.Images.captcha() renders a PNG whose code is
// kept for ten minutes under the id, which forum.Users.register() compares against. The code goes into
// play.cache.Cache itself - Cache.set(id, code, "10mn") - so a suite that reads Cache.get(uuid) sees the
// same value the signup form was rendered with, and register() reads it back from there.
func Captcha(ctx *web.Ctx) error {
	id := ctx.QueryParam("id")
	code := ctx.App.Services.Captcha.Generate(id)
	ctx.App.Services.Cache.Set(id, code, captcha.TTL)
	png, err := ctx.App.Services.Captcha.PNG(id)
	if err != nil {
		return err
	}
	return web.Binary(png, "image/png")
}

// ~~~~~~~~~~~~ Html5

// Html5Index is Html5.index(): the three demo links, no database access.
func Html5Index(ctx *web.Ctx) error {
	return web.Render(views.Html5IndexPage(ctx))
}

// Html5Life is Html5.life().
func Html5Life(ctx *web.Ctx) error {
	return web.Render(views.Html5LifePage(ctx))
}

// Html5Mandelbrot is Html5.mandelbrot().
func Html5Mandelbrot(ctx *web.Ctx) error {
	return web.Render(views.Html5MandelbrotPage(ctx))
}

// captchaTTL is the "10mn" of Cache.set(id, code, "10mn"). The captcha package keeps its own entries
// for that long, so the value only documents the parity.
const captchaTTL = 10 * time.Minute
