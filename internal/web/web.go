// Package web is the request pipeline: the replacement for Play's @Before interceptors
// (controllers.Application.globals, controllers.Profile.checkAccess, controllers.Secure.checkAccess),
// for the play.mvc.results.* outcomes (render, redirect, forbidden, notFound, renderBinary), and for
// the flash map that travels between two requests.
//
// An action is a func(*web.Ctx) error. It returns a *Result to answer the request, or an ordinary
// error, which becomes the 500 page. This mirrors Play exactly: an action throws a Result subclass and
// PlayHandler applies it, so a handler never writes the response itself.
package web

import (
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/a-h/templ"
	gsessions "github.com/gorilla/sessions"
	"github.com/labstack/echo/v4"
	"gorm.io/gorm"

	"strategyboard/internal/auth"
	"strategyboard/internal/cache"
	"strategyboard/internal/captcha"
	"strategyboard/internal/config"
	"strategyboard/internal/db"
	"strategyboard/internal/i18n"
	"strategyboard/internal/mail"
	"strategyboard/internal/models"
	"strategyboard/internal/queries"
	"strategyboard/internal/robot"
	"strategyboard/internal/validation"
)

// ResultKind selects which part of Result answers the request.
type ResultKind int

const (
	// ResultHTML renders a templ component as text/html; charset=utf-8.
	ResultHTML ResultKind = iota
	// ResultRedirect is Play's Redirect: 302 with an absolute Location and an empty text/plain body.
	ResultRedirect
	// ResultForbidden is Play's Forbidden: the 403 page.
	ResultForbidden
	// ResultNotFound is Play's notFoundIfNull: the 404 page.
	ResultNotFound
	// ResultBinary streams a file (an attachment download, the captcha image).
	ResultBinary
)

// Result is the outcome of one request.
type Result struct {
	Kind        ResultKind
	Status      int
	Location    string
	Component   templ.Component
	Body        []byte
	ContentType string
	// Message is the text Play passes to forbidden(msg) / notFound(msg). errors/403.html and
	// errors/404.html ignore it; it is kept for the log.
	Message string
	// Err is what the 500 page prints.
	Err error
	// Filename sets Content-Disposition on ResultBinary.
	Filename string
}

func (r *Result) Error() string {
	if r.Err != nil {
		return r.Err.Error()
	}
	if r.Message != "" {
		return r.Message
	}
	return "web: result " + strconv.Itoa(int(r.Kind))
}

// Render answers with a templ component (Play's render()).
func Render(component templ.Component) *Result {
	return &Result{Kind: ResultHTML, Status: 200, Component: component}
}

// RenderStatus answers with a component and an explicit status. Play only ever renders 200, 403 and
// 404 pages, and those go through Forbidden/NotFound below.
func RenderStatus(status int, component templ.Component) *Result {
	return &Result{Kind: ResultHTML, Status: status, Component: component}
}

// Redirect is Play's redirect(url). The url is made absolute against the request, as Redirect.apply()
// does, so a bare "/" becomes http://host[:port]/.
func Redirect(url string) *Result {
	return &Result{Kind: ResultRedirect, Status: 302, Location: url}
}

// Forbidden is Play's forbidden(msg): errors/403.html.
func Forbidden(msg string) *Result {
	return &Result{Kind: ResultForbidden, Status: 403, Message: msg}
}

// NotFound is Play's notFoundIfNull / notFound(msg): errors/404.html.
func NotFound(msg string) *Result {
	return &Result{Kind: ResultNotFound, Status: 404, Message: msg}
}

// Binary streams bytes with a mimetype (Play's renderBinary).
func Binary(body []byte, contentType string) *Result {
	return &Result{Kind: ResultBinary, Status: 200, Body: body, ContentType: contentType}
}

// File streams a file as an attachment download: Content-Type from the row's mimetype and
// Content-Disposition: attachment;filename=..., which forum.Attachments.download() sets.
func File(body []byte, contentType, filename string) *Result {
	return &Result{Kind: ResultBinary, Status: 200, Body: body, ContentType: contentType, Filename: filename}
}

// Pages renders the three pages no action produces itself. It is an interface so internal/web does not
// import internal/views while views imports web for Ctx.
type Pages interface {
	Forbidden(c *Ctx) templ.Component
	NotFound(c *Ctx) templ.Component
	Login(c *Ctx) templ.Component
	InternalError(c *Ctx, err error) templ.Component
}

// Services are the collaborators an action reads besides the database. Play reached them through
// statics: play.cache.Cache for the 5-second score cache, play.libs.Images.captcha() for the captcha,
// notifiers.Notifier for the two mails, and OpenttdAdminHandler.getInstance() for the game director.
type Services struct {
	Cache   *cache.Cache
	Captcha *captcha.Captcha
	Mail    *mail.Notifier
	Robot   *robot.Supervisor
}

// App is the dependency set every action reads: the Play app held these as statics.
type App struct {
	Config   config.Config
	DB       *gorm.DB
	Store    *queries.Store
	Auth     *auth.Manager
	Pages    Pages
	Services Services

	// Now is the clock the views read for Date.since(), and the instant the leaderboard windows are built
	// around - Java reads System.currentTimeMillis() for both. Tests substitute a fixed instant so the
	// "16 years ago" cells stay deterministic, and SB_NOW pins it for a gate replaying a golden captured at
	// an instant (config.Config.Clock).
	Now func() time.Time
}

// New builds the app around an opened database.
func New(cfg config.Config, g *gorm.DB, manager *auth.Manager, pages Pages, services Services) *App {
	return &App{
		Config:   cfg,
		DB:       g,
		Store:    queries.New(g),
		Auth:     manager,
		Pages:    pages,
		Services: services,
		Now:      cfg.Clock(),
	}
}

// Ctx is one request: the session, the user resolved from it, the flash carried from the previous
// request, and the values globals() put in renderArgs.
type Ctx struct {
	Echo  echo.Context
	App   *App
	Store *queries.Store

	// Request is the bare http.Request behind Echo, kept so a page rendered outside an Echo handler
	// (the 403 and 404 pages, the CSRF rejection) can still read request.path and request.url.
	Request *http.Request

	Session *gsessions.Session
	// Flash holds the values the previous request wrote. Play's Flash constructor reads them and
	// resets the session's flash, so the map is read-only here; FlashNow collects this request's.
	Flash map[string]string
	// FlashNow collects what this request writes for the next one.
	FlashNow map[string]string

	// User is User.findByEmail(session.username). It is the Anonymous row on an anonymous page, which
	// is why @Check(LOGGED) actions run with a user and still have no connectedUser.
	User *models.User
	// Connected is Application.connectedUser(): nil for the anonymous row.
	Connected *models.User

	// PageSize is forum.pageSize, the renderArg every paginated template reads.
	PageSize int

	// CSRFToken is what every POST form must carry as a hidden input.
	CSRFToken string

	// ForumID is the route's forumId argument, which Profile.Security.check() resolves to the
	// category the permission lookup uses. -1 when the route has none, which triggers Play's
	// Category id 2 fallback.
	ForumID int64

	// Controller is the Play controller name the navbar highlights ("Application", "forum.Forums", ...).
	Controller string

	// errors is play.data.validation.Validation.current(): the rejections the previous request kept,
	// then this request's annotation checks, then the handler's validation.addError calls, in order.
	// #{ifError 'name'} and #{error 'name' /} read it.
	errors validation.Errors

	// accessLevel is renderArgs.accessLevel, set by Profile.Security.check() on the request that ran a
	// check: the Permission row's level, or Permission.administrate for an admin group.
	accessLevel int
}

// Rejection is one validation error: the field name, the message key, and the check's variables. It is
// play.data.validation.Error, aliased for the callers that read a request's error list.
type Rejection = validation.Error

// AccessLevel is Application.accessLevel().
func (c *Ctx) AccessLevel() int { return c.accessLevel }

// Page is Play's `page == null ? 1 : page`, read from the query string.
func (c *Ctx) Page() int {
	v := c.QueryParam("page")
	if v == "" {
		return 1
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return 1
	}
	return n
}

// RequestPath is request.path: the path without the query string, which #{pagination} links against.
// A context built outside an Echo handler falls back to the request's own path.
func (c *Ctx) RequestPath() string {
	if c.Echo != nil {
		return c.Echo.Request().URL.Path
	}
	if c.Request != nil {
		return c.Request.URL.Path
	}
	return "/"
}

// Param is request.routeArgs[name]: a route argument Echo captured.
func (c *Ctx) Param(name string) string {
	if c.Echo == nil {
		return ""
	}
	return c.Echo.Param(name)
}

// RouteArg reads one action parameter. Play merges request.routeArgs into Scope.Params before binding
// (ActionInvoker.java:117), so a parameter the route does not supply is still bound from the query
// string — which is how the legacy catch-all reaches /forum.forums/show?forumId=1.
func (c *Ctx) RouteArg(name string) string {
	if v := c.Param(name); v != "" {
		return v
	}
	return c.QueryParam(name)
}

// QueryParam reads a query parameter. A context built outside an Echo handler has none.
func (c *Ctx) QueryParam(name string) string {
	if c.Echo == nil {
		return ""
	}
	return c.Echo.QueryParam(name)
}

// FlashGet returns a flash value, "" when there is none. Templates echo submitted form fields from it.
// Play's Scope.Flash.put() writes the map the template reads as well as the map the next request gets,
// so a value put in this request is visible to the page this request renders (the login form shows the
// email Users.sendPassword() put, and the signup form shows the params params.flash() copied in).
func (c *Ctx) FlashGet(key string) string {
	if v, ok := c.FlashNow[key]; ok {
		return v
	}
	return c.Flash[key]
}

// Success writes flash.success(text). Callers pass text already formatted: Play's flash.success does
// String.format on the literal, and D-3 keeps every message key resolved through internal/i18n first.
func (c *Ctx) Success(text string) { c.FlashNow[i18n.FlashSuccess] = text }

// Error writes flash.error(text).
func (c *Ctx) Error(text string) { c.FlashNow[i18n.FlashError] = text }

// Put writes an arbitrary flash key (flash.put("username", ...), flash.put("errorDetail", ...)).
func (c *Ctx) Put(key, value string) { c.FlashNow[key] = value }

// Keep carries a value from the previous request's flash into this request's, as Play's
// Flash.keep(key) does. Secure.login() and Secure.authenticate() use it for "url", so the page the
// visitor was sent to survives the trip through the login form.
func (c *Ctx) Keep(key string) {
	if v, ok := c.Flash[key]; ok {
		c.FlashNow[key] = v
	}
}

// KeepAll is flash.keep(): every value carried from the previous request is re-emitted for the next
// one (Scope.Flash.keep() is out.putAll(data)). forum.Users.login() calls it before handing the
// request to Secure.login(), so the email and the confirmation uuid the handler put stay visible on
// the login form.
func (c *Ctx) KeepAll() {
	for k, v := range c.Flash {
		c.FlashNow[k] = v
	}
}

// ParamsFlash is params.flash(): every request parameter becomes a flash value, multi-valued keys
// joined by commas. Play calls it in the `if (validation.hasErrors())` branch of every form action so
// the page the redirect lands on re-prints what was typed.
//
// The CSRF input is part of the body, so it travels into the flash too. Nothing reads it, and the
// flash cookie is signed, so the extra key is harmless; it is kept because Play copies every parameter.
func (c *Ctx) ParamsFlash() {
	for key, value := range c.Form() {
		c.Put(key, value)
	}
}

// HasError is #{ifError 'name' /}: validation.hasError(name), which covers the carried rejections too.
func (c *Ctx) HasError(name string) bool { return c.errors.HasError(name) }

// HasErrors is validation.hasErrors(): any rejection, carried or added by this request. The handlers
// read it after Apply, exactly where Play's `if (validation.hasErrors())` sits.
func (c *Ctx) HasErrors() bool { return c.errors.HasErrors() }

// ErrorText is #{error 'name' /}: the first rejection's message, printed raw (the message is already
// translated by Error.message(), and #{error} writes it without escaping).
func (c *Ctx) ErrorText(name string) string { return c.errors.ErrorText(name) }

// Reject is validation.addError(field, message, variables...): append a rejection. Play appends, so a
// field rejected twice keeps both errors and prints the first, and a repeat of the same message key on
// the same field is dropped (Validation.insertError).
func (c *Ctx) Reject(name, message string, variables ...string) {
	c.errors.Add(name, message, variables...)
}

// ApplyRules runs the action's parameter annotations. Play's ValidationPlugin validated the method's
// parameters before the action body ran, in declaration order; handlers call this first.
func (c *Ctx) ApplyRules(rules []validation.Rule) {
	validation.Apply(&c.errors, c.Form(), rules)
}

// Check is validation.required(key, value) and its siblings: one check appended to this request's
// errors, returning the ValidationResult so a handler can override its message or field name the way
// Play's validation.equals(code, Cache.get(uuid)).message("Invalid code. Please type it again") does.
func (c *Ctx) Check(check validation.Result) validation.Result { return check }

// Required is validation.required(key, value).
func (c *Ctx) Required(field, value string) validation.Result {
	return validation.Required(&c.errors, field, value)
}

// Email is validation.email(key, value).
func (c *Ctx) Email(field, value string) validation.Result {
	return validation.Email(&c.errors, field, value)
}

// MinSize is validation.minSize(key, value, min).
func (c *Ctx) MinSize(field, value string, min int) validation.Result {
	return validation.MinSize(&c.errors, field, value, min)
}

// MaxSize is validation.maxSize(key, value, max).
func (c *Ctx) MaxSize(field, value string, max int) validation.Result {
	return validation.MaxSize(&c.errors, field, value, max)
}

// Equals is validation.equals(key, value, otherName, to).
func (c *Ctx) Equals(field, value, otherName, otherValue string) validation.Result {
	return validation.Equals(&c.errors, field, value, otherName, otherValue)
}

// Rejections is Validation.errors(): every rejection of this request, in the order they were added.
func (c *Ctx) Rejections() []Rejection { return c.errors.All() }

// HasProfile is the #{secure.check 'profile'} tag: controllers.Secure.Security.check(profile) again for
// this request. It never raises: Play's check() wraps the lookup in a try, and the forum row was already
// resolved by the guard, so a template check only answers true or false.
func (c *Ctx) HasProfile(profile string) bool {
	return c.appCheck(profile) == nil
}

// NotProfile is the #{secure.checkNot 'profile'} tag.
func (c *Ctx) NotProfile(profile string) bool { return !c.HasProfile(profile) }

// IsConnected is the #{secure.isConnected} tag: Profile.Security.isConnected().
func (c *Ctx) IsConnected() bool { return c.Connected != nil }

// appCheck is Profile.Security.Security.check(profile). It answers nil when the profile is granted, and
// the outcome Play raises when it is not: forbidden() for a missing grant, notFound() when the forumId
// route argument names no forum — Play calls notFoundIfNull(forum) inside the check, and ActionInvoker
// applies the Result thrown by a @Before interceptor, so /forums/999 is the 404 page, not the 403 one.
//
// A template that reads this through HasProfile sees false for the missing forum: the action of a page
// with a forumId looks the row up itself and answers 404 before anything renders.
func (c *Ctx) appCheck(profile string) *Result {
	if c.User == nil {
		// LOGGED asks only whether the address resolves; nothing resolves when nobody is logged.
		return Forbidden("Forbidden")
	}
	if profile == auth.ProfileLogged {
		return nil
	}
	if c.User.GroupID != 0 {
		if group := c.group(); group != nil && group.Admin {
			c.accessLevel = models.AccessAdministrate
			return nil
		}
	}
	if profile == auth.ProfileAdministrator {
		return Forbidden("Forbidden")
	}
	level, outcome := c.permissionLevel()
	if outcome != nil {
		return outcome
	}
	if level < requiredLevel(profile) {
		return Forbidden("Forbidden")
	}
	return nil
}

// permissionLevel is the accessLevel of the Permission row for this request's category: forumId's
// forum category, or Play's hardcoded Category id 2 fallback.
func (c *Ctx) permissionLevel() (int, *Result) {
	if c.User == nil {
		return 0, Forbidden("Forbidden")
	}
	categoryID := int64(2)
	if c.ForumID > 0 {
		forum, err := c.Store.ForumByID(c.ForumID)
		if errors.Is(err, queries.ErrNotFound) || forum == nil {
			return 0, NotFound("controllers: no forum " + strconv.FormatInt(c.ForumID, 10))
		}
		if err != nil {
			return 0, Forbidden("Forbidden")
		}
		categoryID = forum.CategoryID
	}
	permission, err := c.Store.PermissionFor(c.User.GroupID, categoryID)
	if err != nil || permission == nil {
		return 0, nil
	}
	c.accessLevel = permission.AccessLevel
	return permission.AccessLevel, nil
}

func (c *Ctx) group() *models.UserGroup {
	if c.User == nil || c.User.GroupID == 0 {
		return nil
	}
	group, err := c.Store.UserGroupByID(c.User.GroupID)
	if err != nil {
		return nil
	}
	return group
}

// requiredLevel is the Permission constant Profile.Security.check() compares against.
func requiredLevel(profile string) int {
	switch profile {
	case auth.ProfileViewer:
		return models.AccessView
	case auth.ProfileReplyer:
		return models.AccessReply
	case auth.ProfilePoster:
		return models.AccessPost
	case auth.ProfileModerator:
		return models.AccessModerate
	default:
		return models.AccessAdministrate
	}
}

// Action is one route: the profiles its @Check annotation asked for, whether the access interceptor is
// skipped (@Before unless={login, signup, authenticate, logout}), and the handler.
type Action struct {
	// Profiles are the @Check values, in Play's order. The empty list is @Check(LOGGED): "is somebody
	// logged in", which the anonymous row passes.
	Profiles []string
	// Exempt skips Secure.checkAccess entirely, as the unless list does.
	Exempt bool
	// Controller is the navbar highlight key.
	Controller string
	// Handle is the action body.
	Handle func(*Ctx) error
}

// Register mounts an action on Echo with the access interceptor wrapped around it.
func (a *App) Register(e *echo.Echo, method, path string, act Action) {
	e.Add(method, path, a.HandlerFunc(act))
}

// HandlerFunc wraps an action in the interceptor chain: Profile.checkAccess (the anonymous bootstrap),
// Secure.checkAccess (login page when no session, then the @Check profiles), globals, the action itself,
// and the session save that carries this request's flash to the next one.
func (a *App) HandlerFunc(act Action) echo.HandlerFunc {
	return func(e echo.Context) error {
		ctx := a.newCtx(e, act.Controller)

		if !act.Exempt {
			// Profile.checkAccess(): a GET whose @Check asks only VIEWER gets the anonymous address,
			// which is what turns /forums into 200 and /forums/1 into 403 instead of a login page.
			if !auth.HasUsername(ctx.Session) && e.Request().Method == http.MethodGet && asksViewer(act.Profiles) {
				auth.SetUsername(ctx.Session, a.Config.AnonymousEmail)
				// The lookup runs after the address is in the session, which is how Profile.Security.check()
				// resolves it: with the production anonymous.email (empty) it finds the Anonymous row by its
				// empty email column, and with %test.anonymous.email it finds the fixture's anonymous row.
				ctx.User = a.userByEmail(auth.Username(ctx.Session))
			}
			if !auth.HasUsername(ctx.Session) {
				// Secure.checkAccess(): no session at all. login() is a public static void action of
				// controllers.Secure, and ControllersEnhancer inserts the auto-redirect in front of it while
				// ActionInvoker has already called stopActionCall() (line 136, before handleBefores()), so the
				// interceptor's call never renders: it answers 302 to /login. The login form itself is reached
				// by GET /login, which keeps flash.url for authenticate() to send the visitor back afterwards.
				ctx.Put("url", requestURL(e.Request()))
				ctx.Flush()
				return a.apply(e, ctx, Redirect("/login"))
			}
			if outcome := a.checkProfiles(ctx, act.Profiles); outcome != nil {
				ctx.Flush()
				return a.apply(e, ctx, outcome)
			}
		}

		// globals(): connectedUser and pageSize, read by every template.
		ctx.Connected = a.connectedUser(ctx)

		result := act.Handle(ctx)
		ctx.Flush()

		res, ok := result.(*Result)
		if result != nil && !ok {
			res = &Result{Kind: ResultHTML, Status: 500, Err: result}
		} else if res == nil {
			// An action that returns nothing has rendered nothing; Play has no such action.
			res = &Result{Kind: ResultHTML, Status: 500, Err: errors.New("web: action returned no result")}
		}
		return a.apply(e, ctx, res)
	}
}

// newCtx builds the request context before the access checks run.
func (a *App) newCtx(e echo.Context, controller string) *Ctx {
	ctx := a.NewCtxFor(e.Request(), controller)
	ctx.Echo = e
	ctx.ForumID = forumIDFrom(e)
	ctx.CSRFToken = a.Auth.Token(e.Request())
	return ctx
}

// NewCtxFor builds a context from a bare *http.Request. Ctx.Echo stays nil: the pages built from it
// (the CSRF rejection, the 403 and 404 pages Play renders outside a controller) read the session, the
// flash, and the navbar highlight, never Echo.
func (a *App) NewCtxFor(r *http.Request, controller string) *Ctx {
	session, err := a.Auth.Session(r)
	if err != nil {
		// A cookie that does not decode is treated as no cookie: Play would have shown the login page.
		session = &gsessions.Session{Options: &gsessions.Options{}, Values: map[any]any{}}
	}
	ctx := &Ctx{
		App:         a,
		Store:       a.Store,
		Request:     r,
		Session:     session,
		Flash:       flashFrom(session),
		FlashNow:    map[string]string{},
		PageSize:    a.Config.PageSize,
		CSRFToken:   a.Auth.Token(r),
		ForumID:     -1,
		Controller:  controller,
		errors:      validation.Restored(errorsFrom(session)),
		accessLevel: 0,
	}
	ctx.User = a.userByEmail(auth.Username(session))
	ctx.Connected = a.connectedUser(ctx)
	return ctx
}

// checkProfiles runs Secure.checkAccess's per-profile loop. Profile.Security.check() resolves the
// address with User.findByEmail and fails closed when the lookup itself fails; a forumId route argument
// naming no forum raises notFoundIfNull from inside the check, which Play applies as the 404 page.
func (a *App) checkProfiles(ctx *Ctx, profiles []string) *Result {
	if len(profiles) == 0 {
		// @Check(LOGGED)
		if ctx.User == nil {
			return Forbidden("Authentication required")
		}
		return nil
	}
	for _, profile := range profiles {
		if outcome := ctx.appCheck(profile); outcome != nil {
			return outcome
		}
	}
	return nil
}

// userByEmail is User.findByEmail, wrapped the way Profile.Security.check() wraps it: a failed lookup
// answers nobody, never an error page. A missing row is the ordinary case.
func (a *App) userByEmail(email string) *models.User {
	user, err := a.Store.UserByEmail(email)
	if err != nil || user == nil {
		return nil
	}
	return user
}

// connectedUser is Application.connectedUser(): Security.connected() filters the anonymous address out.
func (a *App) connectedUser(ctx *Ctx) *models.User {
	username, ok := auth.Connected(ctx.Session, a.Config.AnonymousEmail)
	if !ok {
		return nil
	}
	return a.userByEmail(username)
}

// asksViewer is Profile.isAnonymous(): the action's @Check or the controller's inherited @Check
// containing Profile.VIEWER.
func asksViewer(profiles []string) bool {
	for _, profile := range profiles {
		if profile == auth.ProfileViewer {
			return true
		}
	}
	return false
}

// flashFrom reads the previous request's flash out of the session and clears it, as Play's Flash
// constructor does.
func flashFrom(session *gsessions.Session) map[string]string {
	out := map[string]string{}
	switch stored := session.Values[auth.SessionFlash].(type) {
	case map[string]any:
		for k, v := range stored {
			out[k] = stringify(v)
		}
	case map[any]any:
		for k, v := range stored {
			if key, ok := k.(string); ok {
				out[key] = stringify(v)
			}
		}
	}
	session.Values[auth.SessionFlash] = map[string]any{}
	return out
}

func stringify(v any) string {
	switch value := v.(type) {
	case string:
		return value
	default:
		return ""
	}
}

// Flush stores this request's flash in the session. Play writes the flash cookie at the end of the
// request, which is what makes the next page render it.
//
// Validation errors travel the same way. ValidationPlugin.save() writes PLAY_ERRORS only when
// validation.keep() was called, and otherwise sends a delete header for the cookie, so the carried
// rejections are exactly the kept ones. The message key and the check's variables travel, not the
// resolved text: "Minimum size is 5" must still format on the page the redirect lands on.
//
// Every error is stored, not one per field: a field rejected twice keeps both entries, because #{error}
// prints the first while play.test.FunctionalTest's assertions read the last (decodeCookie() fills a
// HashMap, so the entry written later wins). forum.Users.update() is the case - @MinSize(5) fires
// before the controller adds "Wrong password", and the suite checks both sides of that field.
func (c *Ctx) Flush() {
	values := map[string]any{}
	for k, v := range c.FlashNow {
		values[k] = v
	}
	c.Session.Values[auth.SessionFlash] = values

	stored := [][]string{}
	if c.errors.Kept() {
		for _, e := range c.errors.All() {
			entry := make([]string, 0, 2+len(e.Variables))
			entry = append(entry, e.Field, e.Message)
			entry = append(entry, e.Variables...)
			stored = append(stored, entry)
		}
	}
	c.Session.Values[auth.SessionErrors] = stored
}

// errorsFrom is ValidationPlugin.restore(): the rejections the previous request kept, in order.
func errorsFrom(session *gsessions.Session) []Rejection {
	out := []Rejection{}
	switch stored := session.Values[auth.SessionErrors].(type) {
	case [][]string:
		for _, entry := range stored {
			if len(entry) < 2 {
				continue
			}
			variables := append([]string{}, entry[2:]...)
			out = append(out, Rejection{Field: entry[0], Message: entry[1], Variables: variables})
		}
	case []any:
		// securecookie hands a decoded slice back as []any of []string.
		for _, item := range stored {
			entry, ok := item.([]string)
			if !ok || len(entry) < 2 {
				continue
			}
			variables := append([]string{}, entry[2:]...)
			out = append(out, Rejection{Field: entry[0], Message: entry[1], Variables: variables})
		}
	}
	return out
}

// forumIDFrom reads the route's forumId argument. Play reads request.routeArgs.get("forumId"), which is
// absent on routes without one; the legacy catch-all supplies it from the query string instead, because
// routeArgs are merged into params before binding.
func forumIDFrom(c echo.Context) int64 {
	v := c.Param("forumId")
	if v == "" {
		v = c.QueryParam("forumId")
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < 1 {
		return -1
	}
	return n
}

// apply writes the outcome. It is PlayHandler's job: status, headers, body.
func (a *App) apply(c echo.Context, ctx *Ctx, res *Result) error {
	switch res.Kind {
	case ResultRedirect:
		location := absoluteURL(c.Request(), res.Location)
		a.saveSession(c, ctx)
		c.Response().Header().Set("Location", location)
		c.Response().Header().Set("Content-Type", "text/plain; charset=utf-8")
		c.Response().WriteHeader(302)
		return nil

	case ResultForbidden:
		a.saveSession(c, ctx)
		return render(c, 403, a.Pages.Forbidden(ctx))

	case ResultNotFound:
		a.saveSession(c, ctx)
		return render(c, 404, a.Pages.NotFound(ctx))

	case ResultBinary:
		a.saveSession(c, ctx)
		c.Response().Header().Set("Content-Type", res.ContentType)
		// Play's renderBinary() always sent Content-Disposition: inline; an attachment download
		// overwrites it with its own filename.
		if res.Filename != "" {
			c.Response().Header().Set("Content-Disposition", "attachment;filename="+res.Filename)
		} else {
			c.Response().Header().Set("Content-Disposition", "inline")
		}
		c.Response().WriteHeader(res.Status)
		_, err := c.Response().Write(res.Body)
		return err

	case ResultHTML:
		// Play wrote its session, flash and validation cookies on every response, including the pages
		// that read nothing from them: the anonymous bootstrap of Profile.checkAccess() only takes
		// effect because the cookie comes back on the next request.
		a.saveSession(c, ctx)
		if res.Component == nil {
			return render(c, 500, a.Pages.InternalError(ctx, res.Err))
		}
		return render(c, res.Status, res.Component)
	}
	return errors.New("web: unknown result kind")
}

// render writes a templ component as UTF-8 HTML, the charset Play sent on every page.
func render(c echo.Context, status int, component templ.Component) error {
	c.Response().Header().Set("Content-Type", "text/html; charset=utf-8")
	c.Response().WriteHeader(status)
	return component.Render(c.Request().Context(), c.Response())
}

// RenderDirect writes a component to a bare ResponseWriter. The CSRF rejection happens inside
// gorilla's middleware, before Echo's handler exists, so it has no echo.Context.
func RenderDirect(w http.ResponseWriter, r *http.Request, status int, component templ.Component) error {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	return component.Render(r.Context(), w)
}

// saveSession writes the cookie. Play adds Cache-Control: no-cache whenever it (re)writes the session,
// flash, or validation cookies, so the same rule is kept here.
func (a *App) saveSession(c echo.Context, ctx *Ctx) {
	if err := a.Auth.Save(c.Response(), c.Request(), ctx.Session); err != nil {
		log.Printf("strategyboard: session save: %v", err)
		return
	}
	c.Response().Header().Set("Cache-Control", "no-cache")
}

// absoluteURL is Redirect.apply()'s url rule: a url with a scheme passes through, a leading "/" is
// prefixed with the host, anything else is appended to the path.
func absoluteURL(r *http.Request, url string) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	host := r.Host
	if url == "" {
		return scheme + "://" + host + "/"
	}
	if strings.HasPrefix(url, "/") {
		return scheme + "://" + host + url
	}
	if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
		return url
	}
	if strings.HasSuffix(r.URL.Path, "/") {
		return scheme + "://" + host + r.URL.Path + url
	}
	return scheme + "://" + host + r.URL.Path + "/" + url
}

// requestURL is Secure.checkAccess()'s flash.url: request.url, which ServletWrapper builds as the path
// plus the query string (no scheme, no host), or "/" of anything else.
func requestURL(r *http.Request) string {
	if r.Method != http.MethodGet {
		return "/"
	}
	url := r.URL.Path
	if r.URL.RawQuery != "" {
		url += "?" + r.URL.RawQuery
	}
	return url
}

// AbsoluteURL is Redirect.apply()'s rule applied to a bare path: scheme://host + path. The notifier
// needs it for the confirmation link Play built with @{forum.Users.confirmRegistration(uuid)}.
func AbsoluteURL(r *http.Request, path string) string {
	return absoluteURL(r, path)
}

// Form reads the posted values. Play binds the action's parameters from Scope.Params, which holds the
// POST body merged with the query string, so both are reported here.
func (c *Ctx) Form() map[string]string {
	out := map[string]string{}
	if c.Echo == nil {
		return out
	}
	r := c.Echo.Request()
	if err := r.ParseForm(); err != nil {
		return out
	}
	for key, values := range r.PostForm {
		out[key] = joinValues(values)
	}
	for key, values := range r.URL.Query() {
		out[key] = joinValues(values)
	}
	return out
}

func (c *Ctx) FormValue(name string) string {
	return c.Form()[name]
}

// joinValues is Scope.Params.flash()'s rule for a key posted more than once: the values joined by
// commas. A single value is the value itself.
func joinValues(values []string) string {
	if len(values) == 0 {
		return ""
	}
	out := ""
	for i, v := range values {
		if i > 0 {
			out += ","
		}
		out += v
	}
	return out
}

// KeepErrors is validation.keep(): the rejections are written to the session, which is what lets the
// page the redirect lands on print them (Play stores them in PLAY_ERRORS).
func (c *Ctx) KeepErrors() { c.errors.Keep() }

// HasKeptErrors reports whether this request asked for its errors to be carried.
func (c *Ctx) HasKeptErrors() bool { return c.errors.Kept() }

// Transaction is db.Transaction with the app's database, so an action reads it through the Ctx.
func (c *Ctx) Transaction(fn func(tx *gorm.DB) error) error {
	return db.Transaction(c.App.DB, fn)
}

// ErrNotFound is queries.ErrNotFound, surfaced when an action wants a plain 404 message.
var ErrNotFound = queries.ErrNotFound

// ParseID reads a route id. Play binds Long and answers 404 when the string is not a number.
func ParseID(value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, errors.New("web: id is not a number: " + value)
	}
	return n, nil
}
