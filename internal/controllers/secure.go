// controllers.Secure: modules/secure/app/controllers/Secure.java, plus the Security subclass the app
// overrides in app/controllers/Profile.java.
//
// The three actions are exempt from the access interceptor (@Before unless={login, signup, authenticate,
// logout}), so they run with no session, no profile check and no globals.
package controllers

import (
	"crypto/hmac"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"strategyboard/internal/auth"
	"strategyboard/internal/i18n"
	"strategyboard/internal/validation"
	"strategyboard/internal/web"
)

// SecureLogin is controllers.Secure.login(), reached as GET /login.
//
// A rememberme cookie signed with this app's secret logs the visitor straight in; an expired one answers
// the nested logout() call, which is only the redirect to /logout - logout() never runs. An unsigned
// cookie is ignored and the form is shown, and a cookie whose timestamp is not a number raises, as
// Long.parseLong does in Java.
func SecureLogin(ctx *web.Ctx) error {
	username, expired, signed, err := rememberCookie(ctx)
	if err != nil {
		return err
	}
	if expired {
		// logout() is a nested action call: ControllersEnhancer turns it into redirect("Secure.logout"),
		// so logout()'s body never runs - the session is untouched, the cookie is not dropped, the uuid is
		// not cleared, and no flash is written. LogoutFlowTest pins 302 /logout with an empty flash.
		return web.Redirect("/logout")
	}
	if signed {
		auth.SetUsername(ctx.Session, username)
		return redirectToOriginalURL(ctx)
	}

	// flash.keep("url"): the page Secure.checkAccess() sent the visitor away from survives the form.
	ctx.Keep("url")
	return web.Render(ctx.App.Pages.Login(ctx))
}

// SecureAuthenticate is controllers.Secure.authenticate(@Required String username, String password,
// boolean remember), reached as POST /login.
func SecureAuthenticate(ctx *web.Ctx) error {
	ctx.ApplyRules([]validation.Rule{
		{Field: "username", Kind: validation.KindRequired},
	})

	username := ctx.FormValue("username")
	allowed, err := securityAuthenticate(ctx, username, ctx.FormValue("password"))
	if err != nil {
		return err
	}

	if ctx.HasErrors() || !allowed {
		ctx.Keep("url")
		ctx.Error(i18n.T("secure.error"))
		ctx.ParamsFlash()
		// login() is a nested action call: its auto-redirect is the answer, so nothing below runs.
		return web.Redirect("/login")
	}

	auth.SetUsername(ctx.Session, username)
	if rememberFormValue(ctx.FormValue("remember")) {
		duration := time.Duration(ctx.App.Config.RememberMeDays) * 24 * time.Hour
		ctx.App.Auth.RememberMe(ctx.Echo.Response(), ctx.Request, username, ctx.App.Now().Add(duration), duration)
	}

	return redirectToOriginalURL(ctx)
}

// SecureLogout is controllers.Secure.logout(), reached as GET /logout.
//
// onDisconnected() is a nested call to Application.index(null), so its redirect to / is the answer and
// the trailing flash.success("secure.logout") never runs. The golden logout.golden pins 302 / with
// flash.success "You've been logged out".
func SecureLogout(ctx *web.Ctx) error {
	if err := onDisconnect(ctx); err != nil {
		return err
	}
	// session.clear() then response.removeCookie("rememberme").
	ctx.App.Auth.Clear(ctx.Session)
	if ctx.Echo != nil {
		ctx.App.Auth.DropRememberMe(ctx.Echo.Response())
	}

	ctx.Success("You've been logged out")
	return web.Redirect("/")
}

// redirectToOriginalURL is controllers.Secure.redirectToOriginalURL(): onAuthenticated() first, then
// redirect(flash.url) - and Play.ctxPath is "" in this app, so the default is "/".
func redirectToOriginalURL(ctx *web.Ctx) error {
	if err := onAuthenticated(ctx); err != nil {
		return err
	}
	url := ctx.FlashGet("url")
	if url == "" {
		url = "/"
	}
	return web.Redirect(url)
}

// securityAuthenticate is controllers.Profile.Security.authenticate(): the address must resolve, the
// password must match the stored hash, and the row must be active and confirmed. Each refusal writes the
// detail the login form shows above the fields. A database fault is reported, as Play's would be.
func securityAuthenticate(ctx *web.Ctx, username, password string) (bool, error) {
	user, err := ctx.Store.UserByEmail(username)
	if orNoRow(err) != nil {
		return false, err
	}
	if user == nil || !auth.Verify(password, user.PasswordHash) {
		ctx.Put("errorDetail", "Bad email or bad password")
		return false, nil
	}
	if !user.Active {
		ctx.Put("errorDetail", "This account is not active")
		return false, nil
	}
	if !user.Confirmed {
		// Java writes both flash values here: the detail above the fields, and the regenerated uuid the
		// resend link is built from.
		user.UUID = auth.UUID()
		if err := ctx.Store.SaveUser(user); err != nil {
			return false, err
		}
		ctx.Put("errorDetail", "This account is not confirmed")
		ctx.Put("notconfirmed", user.UUID)
		return false, nil
	}
	ctx.Success(i18n.T("Welcome back %s !", user.Name))
	return true, nil
}

// connectedEmail is Profile.Security.connected(): the session's address with the anonymous one filtered
// out. "" means nobody is connected.
func connectedEmail(ctx *web.Ctx) string {
	username, ok := auth.Connected(ctx.Session, ctx.App.Config.AnonymousEmail)
	if !ok {
		return ""
	}
	return username
}

// onAuthenticated is controllers.Profile.Security.onAuthenticated(): the signed-in row gets a fresh
// four-character uuid, which is what the robot reports as the player's login token.
func onAuthenticated(ctx *web.Ctx) error {
	uuid, err := freshShortUUID(ctx)
	if err != nil {
		return err
	}
	email := connectedEmail(ctx)
	user, err := ctx.Store.UserByEmail(email)
	if err != nil {
		return err
	}
	if user == nil {
		// Java raises a NullPointerException here (PropertiesEnhancer's "Try to read email on null"),
		// which is the 500 page. It is reachable only through a signed remember-me cookie whose address
		// no longer resolves.
		return errors.New("controllers: no user for " + email)
	}
	user.UUID = uuid
	return ctx.Store.SaveUser(user)
}

// onDisconnect is controllers.Profile.Security.onDisconnect(): the signed-in row's uuid is cleared.
func onDisconnect(ctx *web.Ctx) error {
	email := connectedEmail(ctx)
	if email == "" {
		return nil
	}
	user, err := ctx.Store.UserByEmail(email)
	if orNoRow(err) != nil {
		return nil
	}
	if user == nil {
		return nil
	}
	user.UUID = ""
	return ctx.Store.SaveUser(user)
}

// freshShortUUID is RandomStringUtils.random(4, true, true) repeated until no row carries it. Java
// loops forever on a collision; the retry is capped so a database full of four-character uuids answers
// an error instead of spinning. 62^4 combinations against 1559 rows makes that unreachable.
func freshShortUUID(ctx *web.Ctx) (string, error) {
	for attempt := 0; attempt < 4096; attempt++ {
		uuid := auth.RandomAlnum(4)
		available, err := ctx.Store.IsUUIDAvailable(uuid)
		if err != nil {
			return "", err
		}
		if available {
			return uuid, nil
		}
	}
	return "", fmt.Errorf("controllers: no free 4-character uuid after %d attempts", 4096)
}

// rememberCookie reads the rememberme cookie the way Secure.login() parses it.
//
// expired reports a cookie whose timestamp is in the past, which logout() answers; signed reports a
// cookie whose signature matches the payload "username-expiry". A cookie whose timestamp is not a number
// raises, because Long.parseLong throws in Java and the request becomes a 500.
func rememberCookie(ctx *web.Ctx) (username string, expired, signed bool, err error) {
	c, err := ctx.Request.Cookie("rememberme")
	if err != nil || c.Value == "" {
		return "", false, false, nil
	}
	first := strings.Index(c.Value, "-")
	last := strings.LastIndex(c.Value, "-")
	if last <= first {
		return "", false, false, nil
	}
	sign := c.Value[:first]
	rest := c.Value[first+1:]
	username = c.Value[first+1 : last]
	label := c.Value[last+1:]

	at, err := strconv.ParseInt(label, 10, 64)
	if err != nil {
		return "", false, false, fmt.Errorf("controllers: rememberme expiry is not a number: %q", label)
	}
	if at == 0 || time.Unix(at, 0).Before(ctx.App.Now()) {
		return username, true, false, nil
	}
	return username, false, hmac.Equal([]byte(sign), []byte(ctx.App.Auth.Sign(rest))), nil
}

// rememberFormValue is Play's binding of the boolean parameter. The login form's checkbox carries
// value="true", and a box the visitor did not tick sends nothing at all, which binds false.
func rememberFormValue(value string) bool {
	switch value {
	case "true", "on", "1", "yes":
		return true
	default:
		return false
	}
}
