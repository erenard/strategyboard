// forum.Users: app/controllers/forum/Users.java.
//
// The four actions that send a mail all end the same way in Java: Notifier.welcome()/sendPassword()
// is called inside a try/catch, and controllers.Secure.login() or forgottenPassword() is a nested
// action call whose auto-redirect throws a FastRuntimeException. forum.Users.login() catches Throwable,
// so the body keeps running after the redirect has already been prepared, and the last redirect wins.
// Play writes the flash cookie after the action finishes, so the flash of every branch is what the
// login form shows. In Go the flash writes happen first and the single redirect is returned at the end.
package controllers

import (
	"strings"

	"strategyboard/internal/auth"
	"strategyboard/internal/i18n"
	"strategyboard/internal/models"
	"strategyboard/internal/validation"
	"strategyboard/internal/views"
	"strategyboard/internal/web"
)

// loginRedirect is forum.Users.login(): flash.keep() then controllers.Secure.login(). Secure.login()
// renders Secure/login.html through the auto-redirect, so the visitor lands on GET /login carrying the
// flash (app/views/Secure/login.html reads flash.username, flash.email, flash.errorDetail).
func loginRedirect(ctx *web.Ctx) error {
	ctx.KeepAll()
	return web.Redirect("/login")
}

// uuidParam is the {uuid} route argument of GET /signup/{uuid} and GET /confirmation/{uuid}.
func uuidParam(ctx *web.Ctx) string {
	return ctx.RouteArg("uuid")
}

// UsersIndex is forum.Users.index(Integer page), @Check(Profile.VIEWER).
func UsersIndex(ctx *web.Ctx) error {
	page := ctx.Page()
	users, err := ctx.Store.UsersActive(page, ctx.PageSize)
	if err != nil {
		return err
	}
	total, err := ctx.Store.CountActiveUsers()
	if err != nil {
		return err
	}

	rows := make([]views.UserRow, 0, len(users))
	for _, user := range users {
		topics, err := ctx.Store.UserTopicsCount(user.ID)
		if err != nil {
			return err
		}
		posts, err := ctx.Store.UserPostsCount(user.ID)
		if err != nil {
			return err
		}
		games, err := ctx.Store.UserGamesCount(user.ID)
		if err != nil {
			return err
		}
		rows = append(rows, views.UserRow{User: user, Topics: topics, Posts: posts, Games: games})
	}

	return web.Render(views.UsersIndexPage(views.UsersIndexData{
		Ctx:   ctx,
		Users: rows,
		Total: total,
		Page:  page,
	}))
}

// UsersShow is forum.Users.show(Long id), @Check(Profile.VIEWER).
func UsersShow(ctx *web.Ctx) error {
	id, err := web.ParseID(ctx.RouteArg("id"))
	if err != nil {
		return err
	}
	user, err := ctx.Store.UserByID(id)
	if err404(err, "controllers: no user "+ctx.RouteArg("id")) != nil {
		return err
	}

	games, err := ctx.Store.UserGamesCount(user.ID)
	if err != nil {
		return err
	}
	posts, err := ctx.Store.UserPostsCount(user.ID)
	if err != nil {
		return err
	}
	topics, err := ctx.Store.UserTopicsCount(user.ID)
	if err != nil {
		return err
	}

	recentGames, err := ctx.Store.UserRecentGames(user.ID)
	if err != nil {
		return err
	}
	gameRows := make([]views.GameRow, 0, len(recentGames))
	for _, game := range recentGames {
		row, err := gameRow(ctx, game)
		if err != nil {
			return err
		}
		gameRows = append(gameRows, row)
	}

	recentPosts, err := ctx.Store.UserRecentPosts(user.ID)
	if err != nil {
		return err
	}
	postRows := make([]views.PostRow, 0, len(recentPosts))
	for _, post := range recentPosts {
		row, err := postRow(ctx, post, true)
		if err != nil {
			return err
		}
		postRows = append(postRows, row)
	}

	return web.Render(views.UserShowPage(views.UserShowData{
		Ctx:         ctx,
		User:        *user,
		Games:       games,
		Posts:       posts,
		Topics:      topics,
		RecentGames: gameRows,
		RecentPosts: postRows,
	}))
}

// ResendConfirmation is forum.Users.resendConfirmation(String uuid), @Check(Profile.VIEWER), reached
// as GET /confirmation/{uuid}.
func ResendConfirmation(ctx *web.Ctx) error {
	user, err := ctx.Store.UserByUUID(uuidParam(ctx))
	if err404(err, "controllers: no user for uuid "+uuidParam(ctx)) != nil {
		return err
	}

	if err := ctx.App.Services.Mail.Welcome(ctx.Request.Context(), user.Name, user.Email, user.UUID, welcomeLink(ctx, user.UUID)); err == nil {
		ctx.Success("Please check your emails ...")
		ctx.Put("username", user.Email)
		// Java calls login() here; the redirect it throws is swallowed by Users.login(), and the
		// trailing flash.error("Oops ...") runs anyway.
	}

	ctx.Error("Oops (the email cannot be sent)...")
	ctx.Put("username", user.Email)
	return loginRedirect(ctx)
}

// Signup is forum.Users.signup(), @Check(Profile.VIEWER): the form, with a fresh captcha challenge id.
func Signup(ctx *web.Ctx) error {
	return web.Render(views.SignupPage(views.SignupData{Ctx: ctx, UUID: auth.UUID()}))
}

// Register is forum.Users.register(...), @Check(Profile.VIEWER).
func Register(ctx *web.Ctx) error {
	// The annotations in the Java signature's order: each parameter's own checks in declaration order,
	// and the parameters themselves in signature order. ValidationPlugin ran them before the body.
	ctx.ApplyRules([]validation.Rule{
		{Field: "email", Kind: validation.KindRequired},
		{Field: "email", Kind: validation.KindEmail},
		{Field: "password", Kind: validation.KindRequired},
		{Field: "password", Kind: validation.KindMinSize, Limit: 5},
		{Field: "password2", Kind: validation.KindEquals, Other: "password"},
		{Field: "name", Kind: validation.KindRequired},
		{Field: "code", Kind: validation.KindRequired},
		{Field: "uuid", Kind: validation.KindRequired},
	})

	// validation.equals(code, Cache.get(uuid)): Play derives the field name from the local variable
	// (code) and the other name from the second operand, which is a method call and therefore "" - the
	// message is overridden, so the variables never print.
	ctx.Check(ctx.Equals("code", ctx.FormValue("code"), "", ctx.App.Services.Captcha.Code(ctx.FormValue("uuid")))).
		Message("Invalid code. Please type it again")

	email := ctx.FormValue("email")
	available, err := ctx.Store.IsEmailAvailable(email)
	if err != nil {
		return err
	}
	if !available {
		ctx.Reject("email", "This email is already registered.")
	}

	if ctx.HasErrors() {
		ctx.KeepErrors()
		ctx.ParamsFlash()
		ctx.Error("Please correct these errors !")
		return web.Redirect("/signup")
	}

	group, err := ctx.Store.UserGroupByName(models.GroupNameGeneral)
	if err != nil {
		return err
	}
	if group == nil {
		// UserGroup.findByName(GENERAL) is null and new User(..., null) fails at create() in Play too.
		return web.NotFound("no user group named " + models.GroupNameGeneral)
	}

	user, err := ctx.Store.CreateUser(email, auth.Hash(ctx.FormValue("password")), ctx.FormValue("name"), group.ID)
	if err != nil {
		return err
	}

	if err := ctx.App.Services.Mail.Welcome(ctx.Request.Context(), user.Name, user.Email, user.UUID, welcomeLink(ctx, user.UUID)); err == nil {
		ctx.Success("Your account is created. Please check your emails ...")
	}

	ctx.Error("Oops ... (the email cannot be sent)")
	return loginRedirect(ctx)
}

// ConfirmRegistration is forum.Users.confirmRegistration(String uuid), @Check(Profile.VIEWER), reached
// as GET /signup/{uuid}.
func ConfirmRegistration(ctx *web.Ctx) error {
	user, err := ctx.Store.UserByUUID(uuidParam(ctx))
	if err404(err, "controllers: no user for uuid "+uuidParam(ctx)) != nil {
		return err
	}

	user.UUID = ""
	user.Confirmed = true
	if err := ctx.Store.SaveUser(user); err != nil {
		return err
	}

	ctx.Success(i18n.T("Welcome %s !", user.Name))
	ctx.Put("username", user.Email)
	return loginRedirect(ctx)
}

// ForgottenPassword is forum.Users.forgottenPassword(), @Check(Profile.VIEWER).
func ForgottenPassword(ctx *web.Ctx) error {
	return web.Render(views.ForgottenPasswordPage(ctx))
}

// SendPassword is forum.Users.sendPassword(@Required @Email String email), @Check(Profile.VIEWER).
func SendPassword(ctx *web.Ctx) error {
	ctx.ApplyRules([]validation.Rule{
		{Field: "email", Kind: validation.KindRequired},
		{Field: "email", Kind: validation.KindEmail},
	})

	email := ctx.FormValue("email")
	user, err := ctx.Store.UserByEmail(email)
	if orNoRow(err) != nil {
		return err
	}
	if user == nil {
		ctx.Reject("email", "Unkown email: "+email)
	}

	if ctx.HasErrors() {
		ctx.KeepErrors()
		ctx.ParamsFlash()
		ctx.Error("Please correct these errors !")
		return web.Redirect("/forgottenPassword")
	}

	password := auth.RandomAlnum(8)
	if err := ctx.App.Services.Mail.SendPassword(ctx.Request.Context(), user.Name, user.Email, password); err == nil {
		user.PasswordHash = auth.Hash(password)
		if err := ctx.Store.SaveUser(user); err != nil {
			return err
		}
		ctx.Success("A new password has been sent to you !")
		ctx.Put("email", user.Email)
		// login() is nested: its redirect is swallowed, and the trailing forgottenPassword() replaces
		// it, so the visitor lands back on the form with both flashes.
	}

	ctx.Error("Oops ... (the email cannot be sent)")
	return web.Redirect("/forgottenPassword")
}

// ForgottenEmail is forum.Users.forgottenEmail(), @Check(Profile.VIEWER).
func ForgottenEmail(ctx *web.Ctx) error {
	return web.Render(views.ForgottenEmailPage(ctx))
}

// ShowEmail is forum.Users.showEmail(@Required String pseudo, @Required String password),
// @Check(Profile.VIEWER).
func ShowEmail(ctx *web.Ctx) error {
	ctx.ApplyRules([]validation.Rule{
		{Field: "pseudo", Kind: validation.KindRequired},
		{Field: "password", Kind: validation.KindRequired},
	})

	if ctx.HasErrors() {
		ctx.KeepErrors()
		ctx.ParamsFlash()
		ctx.Error("Please correct these errors !")
		return web.Redirect("/forgottenEmail")
	}

	user, err := ctx.Store.UserByName(ctx.FormValue("pseudo"))
	if orNoRow(err) != nil {
		return err
	}
	if user == nil || user.PasswordHash != auth.Hash(ctx.FormValue("password")) {
		ctx.Error("Incorrect pseudo or password !")
		return web.Redirect("/forgottenEmail")
	}

	ctx.Success("Your email is " + user.Email)
	ctx.Put("email", user.Email)
	return loginRedirect(ctx)
}

// Profile is forum.Users.profile(), @Check(Profile.LOGGED): the anonymous session passes the check but
// has no connected user, so it goes back where it came from.
func Profile(ctx *web.Ctx) error {
	user, err := connectedOrBack(ctx)
	if err != nil {
		return err
	}
	return web.Render(views.ProfilePage(views.ProfileData{Ctx: ctx, User: *user}))
}

// Update is forum.Users.update(...), @Check(Profile.LOGGED).
func Update(ctx *web.Ctx) error {
	ctx.ApplyRules([]validation.Rule{
		{Field: "password", Kind: validation.KindRequired},
		{Field: "password", Kind: validation.KindMinSize, Limit: 5},
		{Field: "email", Kind: validation.KindRequired},
		{Field: "email", Kind: validation.KindEmail},
		{Field: "email2", Kind: validation.KindEquals, Other: "email"},
		{Field: "newPassword", Kind: validation.KindMinSize, Limit: 5},
		{Field: "newPassword2", Kind: validation.KindEquals, Other: "newPassword"},
	})

	user, err := connectedOrBack(ctx)
	if err != nil {
		return err
	}

	if user.PasswordHash != auth.Hash(ctx.FormValue("password")) {
		ctx.Reject("password", "Wrong password")
	}

	email := ctx.FormValue("email")
	if email != user.Email {
		available, err := ctx.Store.IsEmailAvailable(email)
		if err != nil {
			return err
		}
		if !available {
			ctx.Reject("email", "This email ("+email+") is already registered.")
		}
	}

	if ctx.HasErrors() {
		ctx.KeepErrors()
		ctx.ParamsFlash()
		ctx.Error("Please correct these errors !")
		return web.Redirect("/profile")
	}

	emailSentence := ""
	accountUpdated := false
	if email != user.Email {
		user.Email = email
		user.Confirmed = false
		user.UUID = auth.UUID()
		if err := ctx.App.Services.Mail.Welcome(ctx.Request.Context(), user.Name, user.Email, user.UUID, welcomeLink(ctx, user.UUID)); err == nil {
			emailSentence = " Please check your emails ..."
			accountUpdated = true
		} else {
			ctx.Error("Oops ... (the email cannot be sent)")
		}
		auth.SetUsername(ctx.Session, email)
	}

	newPassword := ctx.FormValue("newPassword")
	if strings.TrimSpace(newPassword) != "" {
		user.PasswordHash = auth.Hash(newPassword)
		accountUpdated = true
	}

	if accountUpdated {
		if err := ctx.Store.SaveUser(user); err != nil {
			return err
		}
		ctx.Success("Your account has been updated." + emailSentence)
	}

	return web.Redirect("/profile")
}
