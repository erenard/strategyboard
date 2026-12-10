// Package webserver wires the application: the route table of website/conf/routes, the CRUD module mounted at
// /admin, the Secure module's three actions, the embedded static files, the catch-all, and Play's error
// pages for the framework-level failures. website/cmd/strategyboard owns the process (configuration, signals);
// this package owns the request pipeline, so a test can build the same server around an httptest
// transport (the ported suites of Phase 7).
//
// Route order is website/conf/routes' order, because Play resolved a request against the first matching route:
// the Secure module at /, the CRUD module at /admin, then the app's own routes, then the static files,
// then the catch-all. Two consequences of that order are load-bearing:
//
//   - GET /scores/{period} precedes GET /scores/exportCSV, so /scores/exportCSV renders the last-month
//     leaderboard (golden scores-export-anon) and Scores.exportAsCSV is unreachable (D-4).
//   - the CRUD module expands `GET /?` once per type before its plain `GET /`, so /admin and /admin/
//     render the chooser instead of the module's forbidden() (golden admin-chooser).
//
// The catch-all still resolves dotted controller names, which Play looked up case-insensitively:
// /forum.users/index is controllers.forum.Users.index.
package webserver

import (
	"bytes"
	"fmt"
	"log"
	"mime"
	"net/http"
	"path"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"gorm.io/gorm"

	"website/assets"
	"website/auth"
	"website/config"
	"website/controllers"
	"website/crud"
	"website/views"
	"website/web"
)

// legacyMethods is the set Play's `*` routes accepted: the catch-all matched every method, so a legacy
// url must not answer 405 on a method Go happens not to have registered.
var legacyMethods = []string{
	http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
	http.MethodDelete, http.MethodOptions, http.MethodHead,
}

// buildLock guards Echo's package-level NotFoundHandler and MethodNotAllowedHandler: they are read when
// a route is added, so New() holds it from the assignment through routes().
var buildLock sync.Mutex

// Server is the wired application: the pipeline, the CRUD module handler, and the router. The caller
// puts Echo behind an http.Server (website/cmd/strategyboard) or an httptest.Server (the ported suites).
type Server struct {
	App    *web.App
	CRUD   *crud.Handler
	Echo   *echo.Echo
	legacy map[string]legacyEntry
}

// New builds the pipeline around an opened database. services carries the robot supervisor, so the
// caller owns its lifecycle (Stop() on SIGTERM).
func New(cfg config.Config, g *gorm.DB, services web.Services) *Server {
	var app *web.App
	manager := auth.New(cfg, func(w http.ResponseWriter, r *http.Request, message string) {
		log.Printf("strategyboard: csrf: %s %s: %s", r.Method, r.URL.Path, message)
		// The csrf failure is logged above; the page is the answer, and a render
		// that cannot be written has no one left to read it.
		_ = web.RenderDirect(w, r, http.StatusForbidden, app.Pages.Forbidden(app.NewCtxFor(r, "")))
	})
	app = web.New(cfg, g, manager, views.Pages{}, services)

	s := &Server{
		App:  app,
		CRUD: &crud.Handler{DB: g, PageSize: cfg.CrudPageSize},
		Echo: echo.New(),
	}
	s.Echo.HideBanner = true
	// Echo's not-found and method-not-found handlers are package vars the router captures when a route
	// is added. Replaced here so an unmatched url renders errors/404.html, like Play's ActionNotFoundException
	// (golden not-found: no cookies, no Date-free body), and a legacy GET on a route D-2 made POST-only
	// is refused instead of mutating state. The closure captures this server's pages, so building two
	// servers at once would interleave the assignments: buildLock serialises construction, and the
	// captured closure is the one the routes of the server being built use.
	buildLock.Lock()
	echo.NotFoundHandler = func(c echo.Context) error {
		if err := web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
			s.App.Pages.NotFound(s.App.NewCtxFor(c.Request(), ""))); err != nil {
			log.Printf("strategyboard: 404: %v", err)
		}
		return nil
	}
	echo.MethodNotAllowedHandler = methodNotAllowed("")
	// Any error a handler returns is Play's exception: the 500 page, which is what the framework's
	// error page was for.
	s.Echo.HTTPErrorHandler = func(err error, c echo.Context) {
		if err == nil {
			return
		}
		log.Printf("strategyboard: %s %s: %v", c.Request().Method, c.Request().URL.Path, err)
		if c.Response().Committed {
			return
		}
		if err := web.RenderDirect(c.Response(), c.Request(), http.StatusInternalServerError,
			s.App.Pages.InternalError(s.App.NewCtxFor(c.Request(), ""), err)); err != nil {
			log.Printf("strategyboard: 500: %v", err)
		}
	}
	s.legacy = legacyEntries(s.CRUD)
	s.routes()
	buildLock.Unlock()
	return s
}

// ~~~~~~~~~~~~ routes

// mount registers one action with the CSRF guard wrapped around it. Play's GET pages carry no token, so
// the guard only ever rejects a mutating request; it still runs on GETs because gorilla issues the
// cookie a form needs while rendering them.
func (s *Server) mount(method, path string, act web.Action) {
	s.Echo.Add(method, path, s.App.Auth.Middleware(s.App.HandlerFunc(act)))
}

// get, post and open are the three shapes website/conf/routes has: a checked GET, a checked POST, and a route
// whose controller carries no @With(Secure) interceptor (Application, Html5, and the four Secure actions).
func (s *Server) get(path, controller, profile string, handle func(*web.Ctx) error) {
	s.mount(http.MethodGet, path, web.Action{Controller: controller, Profiles: []string{profile}, Handle: handle})
}

func (s *Server) post(path, controller, profile string, handle func(*web.Ctx) error) {
	s.mount(http.MethodPost, path, web.Action{Controller: controller, Profiles: []string{profile}, Handle: handle})
}

// open skips Secure.checkAccess: either the controller carries no @With(Secure) at all, or the action's
// name is one of the four controllers.Profile's @Before unless list exempts.
func (s *Server) open(path, controller string, handle func(*web.Ctx) error) {
	s.mount(http.MethodGet, path, web.Action{Controller: controller, Exempt: true, Handle: handle})
}

// openPost is open() for a mutating route: Secure.authenticate() is exempt by name, and the CSRF guard
// still wraps it.
func (s *Server) openPost(path, controller string, handle func(*web.Ctx) error) {
	s.mount(http.MethodPost, path, web.Action{Controller: controller, Exempt: true, Handle: handle})
}

// adminRoute mounts one CRUD action: every module route is @Check(ADMINISTRATOR).
func (s *Server) adminRoute(method, path, controller string, handle func(*web.Ctx) error) {
	s.mount(method, path, web.Action{Controller: controller, Profiles: []string{auth.ProfileAdministrator}, Handle: handle})
}

// routes installs website/conf/routes: module routes first, then the app's, then the static files, then the
// catch-all.
func (s *Server) routes() {
	// Import Secure routes (* / module:secure). login, authenticate and logout are the action names
	// controllers.Profile's @Before unless list exempts (signup is the app's own, below).
	s.open("/login", "Secure", controllers.SecureLogin)
	s.openPost("/login", "Secure", controllers.SecureAuthenticate)
	s.open("/logout", "Secure", controllers.SecureLogout)

	// Import CRUD routes (* /admin module:crud). The module expands `GET /?` per type before its
	// `GET /`, so /admin answers CRUD.index() on the first admin controller: the chooser. That type was
	// AdminAttachments; the forum entities are gone, so the chooser is admin.AdminUsers now.
	s.adminRoute(http.MethodGet, "/admin", "admin.AdminUsers", func(ctx *web.Ctx) error { return s.CRUD.Index(ctx) })
	s.adminRoute(http.MethodGet, "/admin/", "admin.AdminUsers", func(ctx *web.Ctx) error { return s.CRUD.Index(ctx) })
	for i := range crud.Entities {
		entity := &crud.Entities[i]
		name := entity.ControllerName
		controller := "admin." + entity.Name
		idArg := func(handle func(*web.Ctx, int64) error) func(*web.Ctx) error {
			return func(ctx *web.Ctx) error {
				id, err := web.ParseID(ctx.RouteArg("id"))
				if err != nil {
					return err
				}
				return handle(ctx, id)
			}
		}
		s.adminRoute(http.MethodGet, "/admin/"+name, controller, func(ctx *web.Ctx) error { return s.CRUD.List(ctx, entity) })
		s.adminRoute(http.MethodGet, "/admin/"+name+"/new", controller, func(ctx *web.Ctx) error { return s.CRUD.BlankRoute(ctx, name) })
		s.adminRoute(http.MethodGet, "/admin/"+name+"/:id", controller, idArg(func(ctx *web.Ctx, id int64) error {
			return s.CRUD.Show(ctx, entity, id)
		}))
		// No /edit route: `{id}/{field}` is the earlier route in the module's file, which is what Play
		// matched for /admin/adminusers/2/edit (golden admin-users-edit, a 500 from NoSuchFieldException).
		s.adminRoute(http.MethodGet, "/admin/"+name+"/:id/:field", controller, func(ctx *web.Ctx) error {
			id, err := web.ParseID(ctx.RouteArg("id"))
			if err != nil {
				return err
			}
			return s.CRUD.Attachment(ctx, entity, id, ctx.RouteArg("field"))
		})
		s.adminRoute(http.MethodPost, "/admin/"+name, controller, func(ctx *web.Ctx) error { return s.CRUD.Dispatch(ctx, name, 0) })
		s.adminRoute(http.MethodPost, "/admin/"+name+"/:id", controller, idArg(func(ctx *web.Ctx, id int64) error {
			return s.CRUD.Dispatch(ctx, name, id)
		}))
		s.adminRoute(http.MethodDelete, "/admin/"+name+"/:id", controller, idArg(func(ctx *web.Ctx, id int64) error {
			return s.CRUD.Delete(ctx, entity, id)
		}))
	}

	// Home is the OpenTTD page. It stays open(): controllers.openttd.Openttd.index() is
	// @Check(VIEWER), which the anonymous bootstrap satisfies anyway, and an open route keeps GET /
	// answering with an empty session - what the access suite pins (golden root).
	s.open("/", "openttd.Openttd", controllers.OpenttdIndex)

	// The leaderboard page that used to be the home page. controllers.Application carries neither
	// @With(Profile) nor @With(Secure), so it keeps the interceptor-free semantics it had at /: an
	// anonymous GET /news renders with an empty session (golden news). Play had no /news url, and the
	// catch-all could not resolve a news controller, so /news answered the 404 page there.
	s.open("/news", "Application", controllers.Index)

	// Registration/Authentication. Neither /signup request is exempt: Profile's @Before unless list names
	// the bare actions ("signup", "login", ...), while the action of GET /signup is forum.Users.signup,
	// so the interceptor runs and Profile.checkAccess() puts anonymous@domain.com in the session - curl
	// against a live server shows GET /signup answering 200 with username=anonymous@domain.com in
	// PLAY_SESSION. controllers.Profile's login/logout/authenticate exemptions come from the secure
	// module's own @Before, which does match those actions.
	s.open("/captcha", "Application", controllers.Captcha)
	s.get("/signup", "forum.Users", auth.ProfileViewer, controllers.Signup)
	s.post("/signup", "forum.Users", auth.ProfileViewer, controllers.Register)
	s.get("/signup/:uuid", "forum.Users", auth.ProfileViewer, controllers.ConfirmRegistration)
	s.get("/confirmation/:uuid", "forum.Users", auth.ProfileViewer, controllers.ResendConfirmation)

	// Users
	s.get("/users", "forum.Users", auth.ProfileViewer, controllers.UsersIndex)
	s.get("/profile", "forum.Users", auth.ProfileLogged, controllers.Profile)
	s.post("/profile", "forum.Users", auth.ProfileLogged, controllers.Update)
	s.get("/forgottenPassword", "forum.Users", auth.ProfileViewer, controllers.ForgottenPassword)
	s.post("/forgottenPassword", "forum.Users", auth.ProfileViewer, controllers.SendPassword)
	s.get("/forgottenEmail", "forum.Users", auth.ProfileViewer, controllers.ForgottenEmail)
	s.post("/forgottenEmail", "forum.Users", auth.ProfileViewer, controllers.ShowEmail)
	s.get("/users/:id", "forum.Users", auth.ProfileViewer, controllers.UsersShow)

	// Leaderboard. /scores/{period} is registered before /scores/exportCSV, exactly as website/conf/routes
	// orders them, so exportCSV stays a leaderboard page and controllers.ExportScoresCSV is unreachable
	// in Go, as it is in Play (D-4).
	s.get("/scores", "openttd.Scores", auth.ProfileViewer, controllers.ScoresIndex)
	s.get("/scores/:period", "openttd.Scores", auth.ProfileViewer, controllers.ScoresShow)

	// OpenTTD
	s.get("/openttd", "openttd.Openttd", auth.ProfileViewer, controllers.OpenttdIndex)
	s.post("/openttd/start/:scenarioId", "openttd.Openttd", auth.ProfileModerator, controllers.OpenttdStart)
	s.post("/openttd/stop/:scenarioId", "openttd.Openttd", auth.ProfileModerator, controllers.OpenttdStop)

	// The two state-changing GETs website/conf/routes still declares. D-2 made them POST forms, so the legacy
	// GET is refused with 405 rather than mutating state: registering them explicitly is what answers
	// 405 instead of the catch-all's 404.
	s.Echo.GET("/openttd/start/:scenarioId", methodNotAllowed("POST"))
	s.Echo.GET("/openttd/stop/:scenarioId", methodNotAllowed("POST"))

	// static files
	s.mountStaticExact("/favicon.ico", "public/images/favicon.ico")
	s.mountStaticExact("/robots.txt", "public/robots.txt")
	s.mountStaticDir("/public", "public")
	s.mountStaticDir("/images", "public/images")
	// crud.css came from the CRUD module's own public dir, which is a symlink under modules/ and cannot
	// be embedded; it is copied into website/assets and served at the url the CRUD pages link.
	s.Echo.GET("/public/stylesheets/crud.css", func(c echo.Context) error {
		return serveFile(c, "crud.css", assets.CrudCSS)
	})

	// Go-only: systemd and nginx probe it. Play had nothing equivalent.
	// Health probe for nginx and systemd. The build label right after ok names the commit the process is
	// running, so an operator can read which build a deployed binary carries off the same url nginx fronts,
	// without a login or a database; it comes from the buildinfo Go embeds at build time (buildLabel), so
	// the Makefile's -ldflags need no -X knob. The goroutine count is there for the staging gate: the robot
	// opens one connection and a few listener goroutines per scenario, so a start/stop cycle must bring
	// the number back to where it was (migration plan, Phase 5 step 3). robots=<live>/<configured> is what
	// the automatic connection reports: <live> gameservers answered and published a state, so the boxes are
	// not "Server is down :(". retrying=<n> counts the scenarios whose loop is running with nothing
	// published - refused ports, retried every 5 s. All three sit before goroutines=, which stays the last
	// field so boot-test.sh's ${...##*goroutines=} extraction still reads the count.
	s.Echo.GET("/healthz", func(c echo.Context) error {
		connections := s.App.Services.Robot.Connections()
		live, retrying := 0, 0
		for _, connection := range connections {
			if connection.Live {
				live++
			} else if connection.Running {
				retrying++
			}
		}
		return c.String(http.StatusOK,
			fmt.Sprintf("ok %s robots=%d/%d retrying=%d goroutines=%d\n", buildLabel(), live, len(connections),
				retrying, runtime.NumGoroutine()))
	})

	// Catch all: * /{controller} and * /{controller}/{action}.
	for _, method := range legacyMethods {
		s.Echo.Add(method, "/:controller", s.legacyHandler(false))
		s.Echo.Add(method, "/:controller/:action", s.legacyHandler(true))
	}
}

// ~~~~~~~~~~~~ build information
//
// buildLabel is the fragment /healthz carries after ok: the commit the running binary was built from, as
// the Go linker records it in the buildinfo section it embeds - vcs.revision is the full hash of HEAD at
// build time, vcs.modified whether the tree carried uncommitted changes, vcs.time when that commit was
// made. The section survives the Makefile's -s -w. A binary built outside a repository carries no vcs
// settings, and neither does a test binary, so the label reads revision=unknown rather than a blank hash.
func buildLabel() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "revision=unknown"
	}
	var revision string
	var modified bool
	var commitTime string
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			revision = setting.Value
		case "vcs.modified":
			modified = setting.Value == "true"
		case "vcs.time":
			commitTime = setting.Value
		}
	}
	if revision == "" {
		return "revision=unknown"
	}
	return fmt.Sprintf("revision=%s modified=%t built=%s", revision, modified, commitTime)
}

// ~~~~~~~~~~~~ static files
//
// Play served static files before the interceptors and before the session cookie was written, so a
// stylesheet or image never carries Set-Cookie (golden app-css, logo, robots).

// mountStaticDir serves the embedded tree under a url prefix, like Play's staticDir routes.
func (s *Server) mountStaticDir(prefix, dir string) {
	s.Echo.GET(prefix+"/*", func(c echo.Context) error {
		name := strings.TrimPrefix(c.Request().URL.Path, prefix+"/")
		data, ok := embeddedFile(dir, name)
		if !ok {
			// Play fell through to the catch-all, whose controller lookup fails: 404, no cookies.
			// The write failing is the client hanging up, which nothing here can act on.
			_ = web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
				s.App.Pages.NotFound(s.App.NewCtxFor(c.Request(), "")))
			return nil
		}
		return serveFile(c, path.Base(name), data)
	})
}

// mountStaticExact serves one embedded file at one url, like Play's staticFile routes.
func (s *Server) mountStaticExact(url, name string) {
	s.Echo.GET(url, func(c echo.Context) error {
		data, ok := embeddedFile("", name)
		if !ok {
			// Same fall-through as mountStaticDir: the 404 page, no cookies, and a
			// write the client may already have abandoned.
			_ = web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
				s.App.Pages.NotFound(s.App.NewCtxFor(c.Request(), "")))
			return nil
		}
		return serveFile(c, path.Base(name), data)
	})
}

// embeddedFile reads public/ from the binary. dir is the tree a url prefix maps to. A path that walks
// out of that tree, a directory, or a missing file is not served.
func embeddedFile(dir, name string) ([]byte, bool) {
	if strings.Contains(name, "..") {
		return nil, false
	}
	name = path.Clean(name)
	if name == "." || name == "" {
		return nil, false
	}
	full := name
	if dir != "" {
		full = dir + "/" + name
	}
	info, err := assets.Public.Open(full)
	if err != nil {
		return nil, false
	}
	if stat, err := info.Stat(); err == nil && stat.IsDir() {
		return nil, false
	}
	data, err := assets.Public.ReadFile(full)
	if err != nil {
		return nil, false
	}
	return data, true
}

// staticTypes mirrors the content types Play's mimetypes table gave the assets this app ships. Go's
// mime.TypeByExtension answers image/vnd.microsoft.icon for .ico on Fedora, so the icon is set here.
var staticTypes = map[string]string{
	".css": "text/css; charset=utf-8",
	".js":  "application/javascript",
	".png": "image/png",
	".gif": "image/gif",
	".ico": "image/x-icon",
	".txt": "text/plain; charset=utf-8",
}

// serveFile writes an embedded asset. http.ServeContent supplies Accept-Ranges and handles If-None-Match
// and Range. It also builds an ETag from the modification time, which an embedded file does not have:
// Play's was "<mtime>-<hash>", so the etag differs (recorded deviation).
func serveFile(c echo.Context, name string, data []byte) error {
	contentType := staticTypes[path.Ext(name)]
	if contentType == "" {
		contentType = mime.TypeByExtension(path.Ext(name))
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	c.Response().Header().Set("Content-Type", contentType)
	http.ServeContent(c.Response(), c.Request(), name, time.Time{}, bytes.NewReader(data))
	return nil
}

// methodNotAllowed answers a request whose method the route does not accept. Play had no 405: it either
// matched a route or answered 404. D-2 moved the state-changing GETs of website/conf/routes to POST forms, so the
// legacy GET lands here. Echo records the accepted methods of the path under ContextKeyHeaderAllow when
// the caller has none of its own.
func methodNotAllowed(allow string) echo.HandlerFunc {
	return func(c echo.Context) error {
		if allow == "" {
			if v, ok := c.Get(echo.ContextKeyHeaderAllow).(string); ok {
				allow = v
			}
		}
		if allow != "" {
			c.Response().Header().Set("Allow", allow)
		}
		c.Response().Header().Set("Content-Type", "text/plain; charset=utf-8")
		c.Response().WriteHeader(http.StatusMethodNotAllowed)
		// The body is the reason, and a response the client already left cannot be
		// repaired.
		_, _ = fmt.Fprintf(c.Response(), "405 Method Not Allowed: %s does not mutate %s\n", c.Request().Method, c.Request().URL.Path)
		return nil
	}
}

// ~~~~~~~~~~~~ catch-all

// legacyEntry is one `{controller}.{action}` Play could resolve.
type legacyEntry struct {
	controller string
	profiles   []string
	exempt     bool
	handle     func(*web.Ctx) error
}

// legacyHandler resolves `{controller}[.{action}]`. Play looked the class up case-insensitively and
// threw NotFound when neither the class nor the action method existed. A bare /{controller} calls the
// inherited Application.index(), whose template resolution (<controller>/index.html) finds nothing for
// every controller but Application and Html5: that is a 500, not a 200.
func (s *Server) legacyHandler(withAction bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		controller := strings.ToLower(c.Param("controller"))
		if !withAction {
			if _, ok := s.legacy[controller+".index"]; ok {
				return s.mountLegacy(c, s.legacy[controller+".index"])
			}
			if knownLegacyController(controller) {
				log.Printf("strategyboard: legacy %s: template not found", controller)
				// The status is on the wire already; a render the client cannot
				// read has no one left to tell.
				_ = web.RenderDirect(c.Response(), c.Request(), http.StatusInternalServerError,
					s.App.Pages.InternalError(s.App.NewCtxFor(c.Request(), ""),
						fmt.Errorf("TemplateNotFoundException: Template not found : %s/index.html", controller)))
				return nil
			}
			// A controller the table has no index action for is Play's NotFound,
			// and a write the client abandoned is not a failure.
			_ = web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
				s.App.Pages.NotFound(s.App.NewCtxFor(c.Request(), "")))
			return nil
		}
		entry, ok := s.legacy[controller+"."+c.Param("action")]
		if !ok {
			// Play's NotFound, and a write the client abandoned is not a failure.
			_ = web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
				s.App.Pages.NotFound(s.App.NewCtxFor(c.Request(), "")))
			return nil
		}
		return s.mountLegacy(c, entry)
	}
}

// mountLegacy runs a resolved catch-all action through the same interceptor chain as a real route.
func (s *Server) mountLegacy(c echo.Context, entry legacyEntry) error {
	act := web.Action{Controller: entry.controller, Profiles: entry.profiles, Exempt: entry.exempt, Handle: entry.handle}
	return s.App.Auth.Middleware(s.App.HandlerFunc(act))(c)
}

// knownLegacyController is every controller class Play had, so /forum.users answers 500 (no
// forum/Users/index.html) while /adminx answers 404. The forum, topic, message and attachment
// controllers are gone with the feature, so their names answer 404 now.
func knownLegacyController(controller string) bool {
	switch controller {
	case "application", "html5", "secure", "profile", "crud",
		"forum.users", "openttd.openttd", "openttd.scores":
		return true
	default:
		return strings.HasPrefix(controller, "admin.") || controller == "admin"
	}
}

// legacyEntries maps each `{controller}.{action}` Play could invoke to the ported handler. The CRUD
// actions read their id from request.params, so a legacy url carries it as a query parameter
// (/admin.adminforums/show?id=2).
func legacyEntries(handler *crud.Handler) map[string]legacyEntry {
	out := map[string]legacyEntry{}

	exempt := func(controller string, handle func(*web.Ctx) error) legacyEntry {
		return legacyEntry{controller: controller, exempt: true, handle: handle}
	}
	checked := func(controller string, profile string, handle func(*web.Ctx) error) legacyEntry {
		return legacyEntry{controller: controller, profiles: []string{profile}, handle: handle}
	}

	out["application.index"] = exempt("Application", controllers.Index)
	out["application.captcha"] = exempt("Application", controllers.Captcha)
	out["html5.index"] = exempt("Html5", controllers.Html5Index)
	out["html5.life"] = exempt("Html5", controllers.Html5Life)
	out["html5.mandelbrot"] = exempt("Html5", controllers.Html5Mandelbrot)
	out["secure.login"] = exempt("Secure", controllers.SecureLogin)
	out["secure.authenticate"] = exempt("Secure", controllers.SecureAuthenticate)
	out["secure.logout"] = exempt("Secure", controllers.SecureLogout)

	out["forum.users.index"] = checked("forum.Users", auth.ProfileViewer, controllers.UsersIndex)
	out["forum.users.show"] = checked("forum.Users", auth.ProfileViewer, controllers.UsersShow)
	out["forum.users.resendConfirmation"] = checked("forum.Users", auth.ProfileViewer, controllers.ResendConfirmation)
	out["forum.users.signup"] = checked("forum.Users", auth.ProfileViewer, controllers.Signup)
	out["forum.users.register"] = checked("forum.Users", auth.ProfileViewer, controllers.Register)
	out["forum.users.confirmRegistration"] = checked("forum.Users", auth.ProfileViewer, controllers.ConfirmRegistration)
	out["forum.users.forgottenPassword"] = checked("forum.Users", auth.ProfileViewer, controllers.ForgottenPassword)
	out["forum.users.sendPassword"] = checked("forum.Users", auth.ProfileViewer, controllers.SendPassword)
	out["forum.users.forgottenEmail"] = checked("forum.Users", auth.ProfileViewer, controllers.ForgottenEmail)
	out["forum.users.showEmail"] = checked("forum.Users", auth.ProfileViewer, controllers.ShowEmail)
	out["forum.users.profile"] = checked("forum.Users", auth.ProfileLogged, controllers.Profile)
	out["forum.users.update"] = checked("forum.Users", auth.ProfileLogged, controllers.Update)
	out["openttd.openttd.index"] = checked("openttd.Openttd", auth.ProfileViewer, controllers.OpenttdIndex)
	out["openttd.openttd.start"] = checked("openttd.Openttd", auth.ProfileModerator, controllers.OpenttdStart)
	out["openttd.openttd.stop"] = checked("openttd.Openttd", auth.ProfileModerator, controllers.OpenttdStop)
	out["openttd.scores.index"] = checked("openttd.Scores", auth.ProfileViewer, controllers.ScoresIndex)
	out["openttd.scores.show"] = checked("openttd.Scores", auth.ProfileViewer, controllers.ScoresShow)
	// Reachable only through the catch-all, because website/conf/routes puts /scores/{period} first.
	out["openttd.scores.exportAsCSV"] = checked("openttd.Scores", auth.ProfileModerator, controllers.ExportScoresCSV)

	// controllers.CRUD.index() forbids: its getControllerClass() is controllers.CRUD itself. Its other
	// actions resolve ObjectType.get(CRUD.class) to null and answer 404. controllers.CRUD carries no
	// @With(Secure.class) and no @Check, and Profile is not inherited, so nothing runs before the guard:
	// an anonymous visitor is not sent to /login and gets 403 like everybody, with no url flash.
	out["crud.index"] = exempt("CRUD", func(ctx *web.Ctx) error { return web.Forbidden("crud.index") })

	for i := range crud.Entities {
		entity := &crud.Entities[i]
		controller := "admin." + entity.Name
		crudEntry := func(handle func(*web.Ctx, int64) error) legacyEntry {
			return legacyEntry{controller: controller, profiles: []string{auth.ProfileAdministrator},
				handle: func(ctx *web.Ctx) error {
					id, err := web.ParseID(ctx.RouteArg("id"))
					if err != nil {
						return err
					}
					return handle(ctx, id)
				}}
		}
		plain := func(handle func(*web.Ctx) error) legacyEntry {
			return legacyEntry{controller: controller, profiles: []string{auth.ProfileAdministrator}, handle: handle}
		}
		out[controller+".index"] = plain(func(ctx *web.Ctx) error { return handler.Index(ctx) })
		out[controller+".list"] = plain(func(ctx *web.Ctx) error { return handler.List(ctx, entity) })
		out[controller+".blank"] = plain(func(ctx *web.Ctx) error { return handler.BlankRoute(ctx, entity.ControllerName) })
		out[controller+".show"] = crudEntry(func(ctx *web.Ctx, id int64) error { return handler.Show(ctx, entity, id) })
		out[controller+".save"] = crudEntry(func(ctx *web.Ctx, id int64) error { return handler.Save(ctx, entity, id) })
		out[controller+".delete"] = crudEntry(func(ctx *web.Ctx, id int64) error { return handler.Delete(ctx, entity, id) })
		out[controller+".create"] = plain(func(ctx *web.Ctx) error { return handler.Create(ctx, entity) })
		out[controller+".attachment"] = crudEntry(func(ctx *web.Ctx, id int64) error {
			return handler.Attachment(ctx, entity, id, ctx.RouteArg("field"))
		})
	}
	return out
}
