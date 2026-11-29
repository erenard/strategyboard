// cmd/strategyboard is the whole application: one binary that reads the configuration, opens MariaDB,
// serves the routes of conf/routes, and holds the OpenTTD robot supervisor in process (plan decision
// D-12, so no Java sidecar).
//
// Route order is conf/routes' order, because Play resolved a request against the first matching route:
// the Secure module at /, the CRUD module at /admin, then the app's own routes, then the static files,
// then the catch-all. Two consequences of that order are load-bearing:
//
//   - GET /scores/{period} precedes GET /scores/exportCSV, so /scores/exportCSV renders the last-month
//     leaderboard (golden scores-export-anon) and Scores.exportAsCSV is unreachable (D-4).
//   - the CRUD module expands `GET /?` once per type before its plain `GET /`, so /admin and /admin/
//     render the chooser instead of the module's forbidden() (golden admin-chooser).
//
// The catch-all still resolves dotted controller names, which Play looked up case-insensitively:
// /forum.messages/inbox is controllers.forum.Messages.inbox.
package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"mime"
	"net/http"
	"os"
	"os/signal"
	"path"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/labstack/echo/v4"

	embedded "strategyboard"
	"strategyboard/internal/assets"
	"strategyboard/internal/auth"
	"strategyboard/internal/cache"
	"strategyboard/internal/captcha"
	"strategyboard/internal/config"
	"strategyboard/internal/controllers"
	"strategyboard/internal/crud"
	"strategyboard/internal/db"
	"strategyboard/internal/mail"
	"strategyboard/internal/queries"
	"strategyboard/internal/robot"
	"strategyboard/internal/views"
	"strategyboard/internal/web"
)

// legacyMethods is the set Play's `*` routes accepted: the catch-all matched every method, so a legacy
// url must not answer 405 on a method Go happens not to have registered.
var legacyMethods = []string{
	http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch,
	http.MethodDelete, http.MethodOptions, http.MethodHead,
}

// server is the wired application: the pipeline, the CRUD module handler, and the HTTP server.
type server struct {
	app    *web.App
	crud   *crud.Handler
	echo   *echo.Echo
	legacy map[string]legacyEntry
}

func main() {
	confPath := flag.String("conf", defaultConfPath(), "key=value configuration file (Play's key names)")
	frameworkID := flag.String("framework-id", os.Getenv("STRATEGYBOARD_FRAMEWORK_ID"),
		"framework id: selects the %test.* keys, like Play's application.mode")
	port := flag.Int("port", 0, "override http.port")
	flag.Parse()

	cfg, err := config.Load(*confPath, *frameworkID)
	if err != nil {
		log.Fatalf("strategyboard: %v", err)
	}
	if *port > 0 {
		cfg.Port = *port
	}

	g, err := db.Open(cfg)
	if err != nil {
		log.Fatalf("strategyboard: %v", err)
	}
	if fingerprint, err := db.SchemaFingerprint(context.Background(), g); err != nil {
		log.Printf("strategyboard: schema check: %v", err)
	} else {
		log.Printf("strategyboard: schema %s", fingerprint)
	}

	// The admin ports come from the configuration: production 3977..4377, staging 4977..5377 so the Go
	// robot never opens a port Play's robot still holds (Phase 5 step 5).
	robot.SetAdminPortBase(cfg.AdminPortBase)
	supervisor := robot.NewSupervisor(cfg.OpenttdPassword, queries.New(g))

	// The CSRF rejection reads the app's pages, so the closure is built before the app exists and reads
	// it through the pointer assigned on the next line.
	var app *web.App
	manager := auth.New(cfg, func(w http.ResponseWriter, r *http.Request, message string) {
		log.Printf("strategyboard: csrf: %s %s: %s", r.Method, r.URL.Path, message)
		web.RenderDirect(w, r, http.StatusForbidden, app.Pages.Forbidden(app.NewCtxFor(r, "")))
	})
	app = web.New(cfg, g, manager, views.Pages{}, web.Services{
		Cache:   cache.New(),
		Captcha: captcha.New(),
		Mail:    mail.New(mailSender(cfg), cfg.MailFrom, cfg.MailFromName, cfg.MailFrom, cfg.ReplyToName),
		Robot:   supervisor,
	})

	s := &server{
		app:  app,
		crud: &crud.Handler{DB: g, PageSize: cfg.CrudPageSize},
	}
	s.echo = echo.New()
	s.echo.HideBanner = true
	// Echo's not-found and method-not-found handlers are package vars the router installs per request.
	// Replaced here so an unmatched url renders errors/404.html, like Play's ActionNotFoundException
	// (golden not-found: no cookies, no Date-free body), and a legacy GET on a route D-2 made POST-only
	// is refused instead of mutating state.
	echo.NotFoundHandler = func(c echo.Context) error {
		if err := web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
			s.app.Pages.NotFound(s.app.NewCtxFor(c.Request(), ""))); err != nil {
			log.Printf("strategyboard: 404: %v", err)
		}
		return nil
	}
	echo.MethodNotAllowedHandler = methodNotAllowed("")
	// Any error a handler returns is Play's exception: the 500 page, which is what the framework's
	// error page was for.
	s.echo.HTTPErrorHandler = func(err error, c echo.Context) {
		if err == nil {
			return
		}
		log.Printf("strategyboard: %s %s: %v", c.Request().Method, c.Request().URL.Path, err)
		if c.Response().Committed {
			return
		}
		if err := web.RenderDirect(c.Response(), c.Request(), http.StatusInternalServerError,
			s.app.Pages.InternalError(s.app.NewCtxFor(c.Request(), ""), err)); err != nil {
			log.Printf("strategyboard: 500: %v", err)
		}
	}
	s.legacy = legacyEntries(s.crud)
	s.routes()

	httpServer := &http.Server{
		Addr:              fmt.Sprintf(":%d", cfg.Port),
		Handler:           s.echo,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		log.Printf("strategyboard: listening on %s (%s, framework id %s)", httpServer.Addr, cfg.ApplicationName, cfg.FrameworkID)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("strategyboard: serve: %v", err)
		}
	}()
	<-stop

	log.Printf("strategyboard: shutting down")
	// The robots hold TCP connections to the dedicated servers: closing them first keeps the process
	// from waiting on a listener the gameserver never disconnects from.
	supervisor.Stop()
	// An ended game's saveGame() runs on the robot's own goroutine and may still be between the PlayedGame
	// row and its score rows; Play's JVM exit rolled that transaction back, Go must finish it.
	if !supervisor.AwaitPendingWrites(5 * time.Second) {
		log.Printf("strategyboard: an in-flight saveGame did not finish within 5s")
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("strategyboard: shutdown: %v", err)
	}
}

// defaultConfPath is /etc/strategyboard.conf in deployment, conf/strategyboard.conf locally. SB_CONFIG
// names the file explicitly.
func defaultConfPath() string {
	if value := os.Getenv("SB_CONFIG"); value != "" {
		return value
	}
	if _, err := os.Stat("/etc/strategyboard.conf"); err == nil {
		return "/etc/strategyboard.conf"
	}
	return "conf/strategyboard.conf"
}

// mailSender picks the transport mail.smtp names: mock keeps the two notifications in memory.
func mailSender(cfg config.Config) mail.Sender {
	if cfg.MailSMTP == "" || cfg.MailSMTP == "mock" {
		return mail.NewMock()
	}
	host, port := cfg.MailSMTP, 25
	if before, after, ok := strings.Cut(cfg.MailSMTP, ":"); ok {
		host, port = before, atoi(after, 25)
	}
	return mail.SMTP{Host: host, Port: port, User: os.Getenv("SB_MAIL_USER"), Password: os.Getenv("SB_MAIL_PASSWORD")}
}

func atoi(value string, fallback int) int {
	n := 0
	for _, c := range value {
		if c < '0' || c > '9' {
			return fallback
		}
		n = n*10 + int(c-'0')
	}
	if n == 0 {
		return fallback
	}
	return n
}

// ~~~~~~~~~~~~ routes

// mount registers one action with the CSRF guard wrapped around it. Play's GET pages carry no token, so
// the guard only ever rejects a mutating request; it still runs on GETs because gorilla issues the
// cookie a form needs while rendering them.
func (s *server) mount(method, path string, act web.Action) {
	s.echo.Add(method, path, s.app.Auth.Middleware(s.app.HandlerFunc(act)))
}

// get, post and open are the three shapes conf/routes has: a checked GET, a checked POST, and a route
// whose controller carries no @With interceptor (Application, Html5, and the four Secure actions).
func (s *server) get(path, controller, profile string, handle func(*web.Ctx) error) {
	s.mount(http.MethodGet, path, web.Action{Controller: controller, Profiles: []string{profile}, Handle: handle})
}

func (s *server) post(path, controller, profile string, handle func(*web.Ctx) error) {
	s.mount(http.MethodPost, path, web.Action{Controller: controller, Profiles: []string{profile}, Handle: handle})
}

// open skips Secure.checkAccess: either the controller carries no @With(Secure) at all, or the action's
// name is one of the four controllers.Profile's @Before unless list exempts.
func (s *server) open(path, controller string, handle func(*web.Ctx) error) {
	s.mount(http.MethodGet, path, web.Action{Controller: controller, Exempt: true, Handle: handle})
}

// openPost is open() for a mutating route: Secure.authenticate() is exempt by name, and the CSRF guard
// still wraps it.
func (s *server) openPost(path, controller string, handle func(*web.Ctx) error) {
	s.mount(http.MethodPost, path, web.Action{Controller: controller, Exempt: true, Handle: handle})
}

// adminRoute mounts one CRUD action: every module route is @Check(ADMINISTRATOR).
func (s *server) adminRoute(method, path, controller string, handle func(*web.Ctx) error) {
	s.mount(method, path, web.Action{Controller: controller, Profiles: []string{auth.ProfileAdministrator}, Handle: handle})
}

// routes installs conf/routes: module routes first, then the app's, then the static files, then the
// catch-all.
func (s *server) routes() {
	// Import Secure routes (* / module:secure). login, authenticate and logout are the action names
	// controllers.Profile's @Before unless list exempts (signup is the app's own, below).
	s.open("/login", "Secure", controllers.SecureLogin)
	s.openPost("/login", "Secure", controllers.SecureAuthenticate)
	s.open("/logout", "Secure", controllers.SecureLogout)

	// Import CRUD routes (* /admin module:crud). The module expands `GET /?` per type before its
	// `GET /`, so /admin answers CRUD.index() on the first admin controller: the chooser.
	s.adminRoute(http.MethodGet, "/admin", "admin.AdminAttachments", func(ctx *web.Ctx) error { return s.crud.Index(ctx) })
	s.adminRoute(http.MethodGet, "/admin/", "admin.AdminAttachments", func(ctx *web.Ctx) error { return s.crud.Index(ctx) })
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
		s.adminRoute(http.MethodGet, "/admin/"+name, controller, func(ctx *web.Ctx) error { return s.crud.List(ctx, entity) })
		s.adminRoute(http.MethodGet, "/admin/"+name+"/new", controller, func(ctx *web.Ctx) error { return s.crud.BlankRoute(ctx, name) })
		s.adminRoute(http.MethodGet, "/admin/"+name+"/:id", controller, idArg(func(ctx *web.Ctx, id int64) error {
			return s.crud.Show(ctx, entity, id)
		}))
		// No /edit route: `{id}/{field}` is the earlier route in the module's file, which is what Play
		// matched for /admin/adminusers/2/edit (golden admin-users-edit, a 500 from NoSuchFieldException).
		s.adminRoute(http.MethodGet, "/admin/"+name+"/:id/:field", controller, func(ctx *web.Ctx) error {
			id, err := web.ParseID(ctx.RouteArg("id"))
			if err != nil {
				return err
			}
			return s.crud.Attachment(ctx, entity, id, ctx.RouteArg("field"))
		})
		s.adminRoute(http.MethodPost, "/admin/"+name, controller, func(ctx *web.Ctx) error { return s.crud.Dispatch(ctx, name, 0) })
		s.adminRoute(http.MethodPost, "/admin/"+name+"/:id", controller, idArg(func(ctx *web.Ctx, id int64) error {
			return s.crud.Dispatch(ctx, name, id)
		}))
		s.adminRoute(http.MethodDelete, "/admin/"+name+"/:id", controller, idArg(func(ctx *web.Ctx, id int64) error {
			return s.crud.Delete(ctx, entity, id)
		}))
	}

	// Home. controllers.Application carries neither @With(Profile) nor @With(Secure), so the access
	// interceptor never runs for it: an anonymous GET / renders (golden root).
	s.open("/", "Application", controllers.Index)

	// Forums
	s.get("/forums", "forum.Forums", auth.ProfileViewer, controllers.ForumsIndex)
	s.get("/forums/:forumId", "forum.Forums", auth.ProfileViewer, controllers.ForumsShow)
	// D-2: the (Un)lock button is a POST form; the legacy GET answers 405.
	s.post("/forums/:forumId/lock", "forum.Forums", auth.ProfileModerator, controllers.ForumsLock)

	// Topics
	s.get("/forums/:forumId/newTopic", "forum.Topics", auth.ProfilePoster, controllers.TopicsPost)
	s.post("/forums/:forumId/topics", "forum.Topics", auth.ProfilePoster, controllers.TopicsCreate)
	s.get("/forums/:forumId/topics/:topicId", "forum.Topics", auth.ProfileViewer, controllers.TopicsShow)
	s.post("/forums/:forumId/topics/:topicId", "forum.Topics", auth.ProfileReplyer, controllers.TopicsCreateReply)
	s.get("/forums/:forumId/topics/:topicId/reply", "forum.Topics", auth.ProfileReplyer, controllers.TopicsReply)
	s.post("/forums/:forumId/topics/:topicId/delete", "forum.Topics", auth.ProfileAdministrator, controllers.TopicsDelete)
	s.post("/forums/:forumId/topics/:topicId/lock", "forum.Topics", auth.ProfileModerator, controllers.TopicsLock)
	s.post("/forums/:forumId/topics/:topicId/hide", "forum.Topics", auth.ProfileModerator, controllers.TopicsHide)
	s.post("/forums/:forumId/topics/:topicId/move/:toForumId", "forum.Topics", auth.ProfileModerator, controllers.TopicsMove)

	// Registration/Authentication. GET /signup is exempt (the unless list names the action "signup"),
	// POST /signup is not: Play ran Secure.checkAccess for register.
	s.open("/captcha", "Application", controllers.Captcha)
	s.open("/signup", "forum.Users", controllers.Signup)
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

	// Messages. inbox and outbox were reachable only as /forum.messages/inbox until the app's routes
	// gave the navbar a real url.
	s.get("/messages/inbox", "forum.Messages", auth.ProfileLogged, controllers.MessagesInbox)
	s.get("/messages/outbox", "forum.Messages", auth.ProfileLogged, controllers.MessagesOutbox)

	// Attachments
	s.get("/attachments/:id", "forum.Attachments", auth.ProfileReplyer, controllers.AttachmentsDownload)

	// Leaderboard. /scores/{period} is registered before /scores/exportCSV, exactly as conf/routes
	// orders them, so exportCSV stays a leaderboard page and controllers.ExportScoresCSV is unreachable
	// in Go, as it is in Play (D-4).
	s.get("/scores", "openttd.Scores", auth.ProfileViewer, controllers.ScoresIndex)
	s.get("/scores/:period", "openttd.Scores", auth.ProfileViewer, controllers.ScoresShow)

	// OpenTTD
	s.get("/openttd", "openttd.Openttd", auth.ProfileViewer, controllers.OpenttdIndex)
	s.post("/openttd/start/:scenarioId", "openttd.Openttd", auth.ProfileModerator, controllers.OpenttdStart)
	s.post("/openttd/stop/:scenarioId", "openttd.Openttd", auth.ProfileModerator, controllers.OpenttdStop)

	// The four state-changing GETs conf/routes still declares. D-2 made them POST forms, so the legacy
	// GET is refused with 405 rather than mutating state: registering them explicitly is what answers
	// 405 instead of the catch-all's 404.
	s.echo.GET("/forums/:forumId/lock", methodNotAllowed("POST"))
	s.echo.GET("/forums/:forumId/topics/:topicId/lock", methodNotAllowed("POST"))
	s.echo.GET("/openttd/start/:scenarioId", methodNotAllowed("POST"))
	s.echo.GET("/openttd/stop/:scenarioId", methodNotAllowed("POST"))

	// static files
	s.mountStaticExact("/favicon.ico", "public/images/favicon.ico")
	s.mountStaticExact("/robots.txt", "public/robots.txt")
	s.mountStaticDir("/public", "public")
	s.mountStaticDir("/images", "public/images")
	// crud.css came from the CRUD module's own public dir, which is a symlink under modules/ and cannot
	// be embedded; it is copied into internal/assets and served at the url the CRUD pages link.
	s.echo.GET("/public/stylesheets/crud.css", func(c echo.Context) error {
		return serveFile(c, "crud.css", assets.CrudCSS)
	})

	// Go-only: systemd and nginx probe it. Play had nothing equivalent.
	// Health probe for nginx and systemd. The goroutine count is there for the staging gate: the robot
	// opens one connection and a few listener goroutines per scenario, so a start/stop cycle must bring
	// the number back to where it was (migration plan, Phase 5 step 3).
	s.echo.GET("/healthz", func(c echo.Context) error {
		return c.String(http.StatusOK, fmt.Sprintf("ok goroutines=%d\n", runtime.NumGoroutine()))
	})

	// Catch all: * /{controller} and * /{controller}/{action}.
	for _, method := range legacyMethods {
		s.echo.Add(method, "/:controller", s.legacyHandler(false))
		s.echo.Add(method, "/:controller/:action", s.legacyHandler(true))
	}
}

// ~~~~~~~~~~~~ static files
//
// Play served static files before the interceptors and before the session cookie was written, so a
// stylesheet or image never carries Set-Cookie (golden app-css, logo, robots).

// mountStaticDir serves the embedded tree under a url prefix, like Play's staticDir routes.
func (s *server) mountStaticDir(prefix, dir string) {
	s.echo.GET(prefix+"/*", func(c echo.Context) error {
		name := strings.TrimPrefix(c.Request().URL.Path, prefix+"/")
		data, ok := embeddedFile(dir, name)
		if !ok {
			// Play fell through to the catch-all, whose controller lookup fails: 404, no cookies.
			web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
				s.app.Pages.NotFound(s.app.NewCtxFor(c.Request(), "")))
			return nil
		}
		return serveFile(c, path.Base(name), data)
	})
}

// mountStaticExact serves one embedded file at one url, like Play's staticFile routes.
func (s *server) mountStaticExact(url, name string) {
	s.echo.GET(url, func(c echo.Context) error {
		data, ok := embeddedFile("", name)
		if !ok {
			web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
				s.app.Pages.NotFound(s.app.NewCtxFor(c.Request(), "")))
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
	info, err := embedded.Public.Open(full)
	if err != nil {
		return nil, false
	}
	if stat, err := info.Stat(); err == nil && stat.IsDir() {
		return nil, false
	}
	data, err := embedded.Public.ReadFile(full)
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
// matched a route or answered 404. D-2 moved the state-changing GETs of conf/routes to POST forms, so the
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
		fmt.Fprintf(c.Response(), "405 Method Not Allowed: %s does not mutate %s\n", c.Request().Method, c.Request().URL.Path)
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
func (s *server) legacyHandler(withAction bool) echo.HandlerFunc {
	return func(c echo.Context) error {
		controller := strings.ToLower(c.Param("controller"))
		if !withAction {
			if _, ok := s.legacy[controller+".index"]; ok {
				return s.mountLegacy(c, s.legacy[controller+".index"])
			}
			if knownLegacyController(controller) {
				log.Printf("strategyboard: legacy %s: template not found", controller)
				web.RenderDirect(c.Response(), c.Request(), http.StatusInternalServerError,
					s.app.Pages.InternalError(s.app.NewCtxFor(c.Request(), ""),
						fmt.Errorf("TemplateNotFoundException: Template not found : %s/index.html", controller)))
				return nil
			}
			web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
				s.app.Pages.NotFound(s.app.NewCtxFor(c.Request(), "")))
			return nil
		}
		entry, ok := s.legacy[controller+"."+c.Param("action")]
		if !ok {
			web.RenderDirect(c.Response(), c.Request(), http.StatusNotFound,
				s.app.Pages.NotFound(s.app.NewCtxFor(c.Request(), "")))
			return nil
		}
		return s.mountLegacy(c, entry)
	}
}

// mountLegacy runs a resolved catch-all action through the same interceptor chain as a real route.
func (s *server) mountLegacy(c echo.Context, entry legacyEntry) error {
	act := web.Action{Controller: entry.controller, Profiles: entry.profiles, Exempt: entry.exempt, Handle: entry.handle}
	return s.app.Auth.Middleware(s.app.HandlerFunc(act))(c)
}

// knownLegacyController is every controller class Play had, so /forum.messages answers 500 (no
// forum/Messages/index.html) while /adminx answers 404.
func knownLegacyController(controller string) bool {
	switch controller {
	case "application", "html5", "secure", "profile", "crud",
		"forum.forums", "forum.topics", "forum.users", "forum.messages", "forum.attachments",
		"openttd.openttd", "openttd.scores":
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

	out["forum.forums.index"] = checked("forum.Forums", auth.ProfileViewer, controllers.ForumsIndex)
	out["forum.forums.show"] = checked("forum.Forums", auth.ProfileViewer, controllers.ForumsShow)
	out["forum.forums.lock"] = checked("forum.Forums", auth.ProfileModerator, controllers.ForumsLock)
	out["forum.topics.show"] = checked("forum.Topics", auth.ProfileViewer, controllers.TopicsShow)
	out["forum.topics.post"] = checked("forum.Topics", auth.ProfilePoster, controllers.TopicsPost)
	out["forum.topics.create"] = checked("forum.Topics", auth.ProfilePoster, controllers.TopicsCreate)
	out["forum.topics.reply"] = checked("forum.Topics", auth.ProfileReplyer, controllers.TopicsReply)
	out["forum.topics.createReply"] = checked("forum.Topics", auth.ProfileReplyer, controllers.TopicsCreateReply)
	out["forum.topics.hide"] = checked("forum.Topics", auth.ProfileModerator, controllers.TopicsHide)
	out["forum.topics.lock"] = checked("forum.Topics", auth.ProfileModerator, controllers.TopicsLock)
	out["forum.topics.move"] = checked("forum.Topics", auth.ProfileModerator, controllers.TopicsMove)
	out["forum.topics.delete"] = checked("forum.Topics", auth.ProfileAdministrator, controllers.TopicsDelete)
	out["forum.users.index"] = checked("forum.Users", auth.ProfileViewer, controllers.UsersIndex)
	out["forum.users.show"] = checked("forum.Users", auth.ProfileViewer, controllers.UsersShow)
	out["forum.users.resendConfirmation"] = checked("forum.Users", auth.ProfileViewer, controllers.ResendConfirmation)
	out["forum.users.signup"] = exempt("forum.Users", controllers.Signup)
	out["forum.users.register"] = checked("forum.Users", auth.ProfileViewer, controllers.Register)
	out["forum.users.confirmRegistration"] = checked("forum.Users", auth.ProfileViewer, controllers.ConfirmRegistration)
	out["forum.users.forgottenPassword"] = checked("forum.Users", auth.ProfileViewer, controllers.ForgottenPassword)
	out["forum.users.sendPassword"] = checked("forum.Users", auth.ProfileViewer, controllers.SendPassword)
	out["forum.users.forgottenEmail"] = checked("forum.Users", auth.ProfileViewer, controllers.ForgottenEmail)
	out["forum.users.showEmail"] = checked("forum.Users", auth.ProfileViewer, controllers.ShowEmail)
	out["forum.users.profile"] = checked("forum.Users", auth.ProfileLogged, controllers.Profile)
	out["forum.users.update"] = checked("forum.Users", auth.ProfileLogged, controllers.Update)
	out["forum.messages.inbox"] = checked("forum.Messages", auth.ProfileLogged, controllers.MessagesInbox)
	out["forum.messages.outbox"] = checked("forum.Messages", auth.ProfileLogged, controllers.MessagesOutbox)
	out["forum.attachments.download"] = checked("forum.Attachments", auth.ProfileReplyer, controllers.AttachmentsDownload)
	out["openttd.openttd.index"] = checked("openttd.Openttd", auth.ProfileViewer, controllers.OpenttdIndex)
	out["openttd.openttd.start"] = checked("openttd.Openttd", auth.ProfileModerator, controllers.OpenttdStart)
	out["openttd.openttd.stop"] = checked("openttd.Openttd", auth.ProfileModerator, controllers.OpenttdStop)
	out["openttd.scores.index"] = checked("openttd.Scores", auth.ProfileViewer, controllers.ScoresIndex)
	out["openttd.scores.show"] = checked("openttd.Scores", auth.ProfileViewer, controllers.ScoresShow)
	// Reachable only through the catch-all, because conf/routes puts /scores/{period} first.
	out["openttd.scores.exportAsCSV"] = checked("openttd.Scores", auth.ProfileModerator, controllers.ExportScoresCSV)

	// controllers.CRUD.index() forbids: its getControllerClass() is controllers.CRUD itself. Its other
	// actions resolve ObjectType.get(CRUD.class) to null and answer 404.
	out["crud.index"] = legacyEntry{controller: "CRUD", profiles: []string{auth.ProfileAdministrator},
		handle: func(ctx *web.Ctx) error { return web.Forbidden("crud.index") }}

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
