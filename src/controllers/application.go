// Application and Html5: app/controllers/Application.java and app/controllers/Html5.java.
//
// Neither carries @With(Profile.class), so /captcha, /news and /html5* run without Secure.checkAccess:
// no login redirect, no @Check, no anonymous bootstrap. globals() still runs, which is why the navbar
// and the in-game login box see connectedUser. The landing page / is openttd.Openttd.index()'s, not
// this module's.
package controllers

import (
	"time"

	"strategyboard/src/captcha"
	"strategyboard/src/views"
	"strategyboard/src/web"
)

// Index is Application.index(Integer page): the last-month leaderboard, served at /news. The news
// column of index.html read the topics of the Home Page forum; it is gone with the forum feature, so
// only the leaderboard panel and the pagination block render.
func Index(ctx *web.Ctx) error {
	page := ctx.Page()

	scores, err := ctx.Store.LastMonthPlayerScores(ctx.App.Now())
	if err != nil {
		return err
	}

	return web.Render(views.HomePage(views.HomeData{
		Ctx:    ctx,
		Scores: scores,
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
