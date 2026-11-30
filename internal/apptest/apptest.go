// Package apptest drives the pipeline the way Play's FunctionalTest did: a real request through the
// route table of internal/webserver, an httptest transport, and a cookie jar that carries the session
// from one request to the next.
//
// It replaces test/BaseFunctionalTest.java and test/BaseForumViewTest.java. The shape differs where the
// framework differs:
//
//   - Play kept the flash and the validation rejections in PLAY_FLASH and PLAY_ERRORS cookies; Go keeps
//     both inside the signed session cookie, so flashOf() and errorsOf() decode the session.
//   - Play's cookies are "<signature>-<urlencoded pairs>"; Go's are gob-encoded by securecookie, which is
//     decoded through the app's own auth.Manager.
//   - Play had no CSRF, so its tests POST bare forms. Every mutating request here must carry the token
//     the last rendered page put in its hidden input (decision D-2), which Post() scrapes and adds.
//   - Play's FunctionalTest does not follow redirects, because every assertion is on the 302 itself; the
//     client here is configured the same way.
//   - The assertions are made against whitespace-collapsed markup, exactly as the Java suites do, so the
//     needles below are copied verbatim from them.
package apptest

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"
	gsessions "github.com/gorilla/sessions"
	"gorm.io/gorm"

	"strategyboard/internal/auth"
	"strategyboard/internal/cache"
	"strategyboard/internal/captcha"
	"strategyboard/internal/config"
	"strategyboard/internal/dbtest"
	"strategyboard/internal/mail"
	"strategyboard/internal/queries"
	"strategyboard/internal/robot"
	"strategyboard/internal/validation"
	"strategyboard/internal/web"
	"strategyboard/internal/webserver"
)

// Harness is one suite: the scratch database seeded with data.yml, the wired server, and the cookie jar.
// New is the counterpart of BaseFunctionalTest.loadFixtures(), and the LoadX methods are the extra data
// files a suite reads on top of it.
type Harness struct {
	t      *testing.T
	Server *webserver.Server
	DB     *gorm.DB
	Store  *queries.Store
	Seed   *dbtest.Seed
	Cfg    config.Config

	// Attachments is the directory the configuration points at, the counterpart of
	// %test.forum.attachments.path. The attachment suites write their probe files here.
	Attachments string

	// Mail keeps the two notifications the app sends, since the transport is the mock.
	Mail *mail.Mock

	// Supervisor is the in-process robot. Page suites never connect it: an unconnected scenario renders
	// the "Server is down :(" panel, which is what OpenttdPageTest asserts.
	Supervisor *robot.Supervisor

	client  *http.Client
	token   string
	baseURL string
}

// New seeds data.yml and builds the server around it.
func New(t *testing.T) *Harness {
	t.Helper()
	dir := t.TempDir()
	cfg := dbtest.Config(t, dir)
	g := dbtest.Open(t, cfg)
	dbtest.Reset(t, g)

	store := queries.New(g)
	sender := mail.NewMock()
	supervisor := robot.NewSupervisor(cfg.OpenttdPassword, store)
	services := web.Services{
		Cache:   cache.New(),
		Captcha: captcha.New(),
		Mail:    mail.New(sender, cfg.MailFrom, cfg.MailFromName, cfg.MailFrom, cfg.ReplyToName),
		Robot:   supervisor,
	}
	server := webserver.New(cfg, g, services)

	httpServer := httptest.NewServer(server.Echo)
	t.Cleanup(func() {
		supervisor.Stop()
		httpServer.Close()
	})

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatalf("apptest: cookie jar: %v", err)
	}
	client := &http.Client{Jar: jar}
	// Play's FunctionalTest returns the 302 rather than following it, so the Location header is assertable.
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return &Harness{
		t: t, Server: server, DB: g, Store: store, Seed: dbtest.Load(t, g), Cfg: cfg,
		Attachments: dir, Mail: sender, Supervisor: supervisor, client: client, baseURL: httpServer.URL,
	}
}

// LoadIndex, LoadOpenttd, LoadScores and LoadAttachments add the extra fixture files. Nothing deletes
// rows between the loads, so the per-table counters continue: index-data.yml's users are 5 and 6, and
// attachments-data.yml's topic is 6 and its post 7.
func (h *Harness) LoadIndex()   { h.t.Helper(); dbtest.LoadIndex(h.t, h.DB, h.Seed) }
func (h *Harness) LoadOpenttd() { h.t.Helper(); dbtest.LoadOpenttd(h.t, h.DB, h.Seed) }
func (h *Harness) LoadScores()  { h.t.Helper(); dbtest.LoadScores(h.t, h.DB, h.Seed) }

// LoadAttachments adds attachments-data.yml and writes the files it points at. probe-absent.txt is
// deliberately never written: attachment 3 must fail to open.
func (h *Harness) LoadAttachments() {
	h.t.Helper()
	dbtest.LoadAttachments(h.t, h.DB, h.Seed)
	writeFile(h.t, h.Attachments, "probe-report.txt", []byte("1234567890ab"))
	writeFile(h.t, h.Attachments, "probe-large.bin", make([]byte, 70000))
}

func writeFile(t *testing.T, dir, name string, body []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
		t.Fatalf("apptest: write %s: %v", name, err)
	}
}

// SetClock pins the clock the views read for Date.since(), so the relative dates on the home page and the
// leaderboard are assertable.
func (h *Harness) SetClock(now time.Time) {
	h.Server.App.Now = func() time.Time { return now }
}

// PageSize is forum.pageSize. The Java suites reached it by reflection; the Go app reads it from the
// configuration, so a suite overrides the value it has been given.
func (h *Harness) PageSize(size int) { h.Server.App.Config.PageSize = size }

// ClearCookies drops the jar, which is FunctionalTest.clearCookies(): BaseForumViewTest calls it at the
// start of every case, because a rejection kept by an earlier request changes what a later form renders.
func (h *Harness) ClearCookies() {
	h.t.Helper()
	jar, err := cookiejar.New(nil)
	if err != nil {
		h.t.Fatalf("apptest: cookie jar: %v", err)
	}
	h.client.Jar = jar
	h.token = ""
}

// ~~~~~~~~~~~~ requests

// Response is one answered request: status, headers, body and the cookies this response set.
type Response struct {
	Status  int
	Header  http.Header
	Body    []byte
	Cookies []*http.Cookie
	URL     string
}

// Get performs a GET with the jar's cookies.
func (h *Harness) Get(path string) *Response { return h.GetFrom(path, "") }

// GetFrom performs a GET with a referer header. Play's newRequest() carries none, and
// Application.backToPreviousPage() reads the referer, so a case that wants that branch sets one here.
func (h *Harness) GetFrom(path, referer string) *Response {
	h.t.Helper()
	req, err := http.NewRequest(http.MethodGet, h.URL(path), nil)
	if err != nil {
		h.t.Fatalf("apptest: %s: %v", path, err)
	}
	if referer != "" {
		req.Header.Set("referer", referer)
	}
	return h.round(req, path)
}

// GetWithCookie performs a GET carrying exactly one cookie, the counterpart of LogoutFlowTest's
// requestWithCookie(). ClearCookies() must have run first: the client's jar adds the cookies it holds to
// the header too, and Play's request carried only the one it built.
func (h *Harness) GetWithCookie(path, name, value string) *Response {
	h.t.Helper()
	req, err := http.NewRequest(http.MethodGet, h.URL(path), nil)
	if err != nil {
		h.t.Fatalf("apptest: %s: %v", path, err)
	}
	req.Header.Set("Cookie", name+"="+value)
	return h.round(req, path)
}

// RememberCookie builds a rememberme value the way auth.Manager.RememberMe writes it: HMAC-SHA1 over the
// payload "username-expiry", then "-" and the payload. Java's expiry is System.currentTimeMillis(), so its
// payload is 13 digits; Go writes Unix seconds, so its payload is 10 (deviation, see logoutflow_test.go).
func (h *Harness) RememberCookie(username string, expiry time.Time) string {
	h.t.Helper()
	payload := fmt.Sprintf("%s-%d", username, expiry.Unix())
	return h.Server.App.Auth.Sign(payload) + "-" + payload
}

// Post performs a form POST with the CSRF token of the last page that carried one.
func (h *Harness) Post(path string, fields ...string) *Response {
	return h.PostFrom(path, "", fields)
}

// PostFrom is Post with a referer header.
func (h *Harness) PostFrom(path, referer string, fields []string) *Response {
	h.t.Helper()
	body := form(fields)
	body.Set(auth.CSRFField, h.Token())
	return h.sendBody(http.MethodPost, path, referer, body)
}

// Delete performs a DELETE. The CRUD module's delete form posts with x-http-method-override, which
// Play's framework turned into DELETE; Go's route table declares DELETE directly.
// Delete is BaseCrudTest's DELETE(url). Java sent a real DELETE request, which Play routed because the
// framework had no CSRF token to check. Go does, and the token is read from a form body, which Go's
// http.Request parses only for POST, PUT and PATCH, so the harness sends what the module's own delete
// form sends: a POST carrying the token and ?x-http-method-override=DELETE, which Router honours and
// crud.Dispatch turns into the delete action.
func (h *Harness) Delete(path string) *Response {
	h.t.Helper()
	body := url.Values{auth.CSRFField: {h.Token()}}
	return h.sendBody(http.MethodPost, path+"?x-http-method-override=DELETE", "", body)
}

func (h *Harness) sendBody(method, path, referer string, body url.Values) *Response {
	h.t.Helper()
	req, err := http.NewRequest(method, h.URL(path), strings.NewReader(body.Encode()))
	if err != nil {
		h.t.Fatalf("apptest: %s: %v", path, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if referer != "" {
		req.Header.Set("referer", referer)
	}
	return h.round(req, path)
}

func (h *Harness) URL(path string) string { return h.baseURL + path }

func (h *Harness) round(req *http.Request, path string) *Response {
	h.t.Helper()
	resp, err := h.client.Do(req)
	if err != nil {
		h.t.Fatalf("apptest: %s: %v", path, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("apptest: %s: read body: %v", path, err)
	}
	out := &Response{Status: resp.StatusCode, Header: resp.Header, Body: body, Cookies: resp.Cookies(), URL: path}
	if token := scrapeToken(body); token != "" {
		h.token = token
	}
	return out
}

// form builds a POST body from key, value, key, value..., the counterpart of BaseForumViewTest.form().
func form(fields []string) url.Values {
	body := url.Values{}
	for i := 0; i+1 < len(fields); i += 2 {
		body.Add(fields[i], fields[i+1])
	}
	return body
}

// Token is the CSRF value a mutating request must carry. gorilla derives it from the request's cookie, so
// the only way to obtain one is from a rendered form: the login page always carries one, which is what a
// suite that never GETs a page fetches first.
func (h *Harness) Token() string {
	h.t.Helper()
	if h.token == "" {
		resp := h.Get("/login")
		if h.token == "" {
			h.t.Fatalf("apptest: no %s input on /login: %q", auth.CSRFField, string(resp.Body[:min(len(resp.Body), 200)]))
		}
	}
	return h.token
}

var tokenPattern = regexp.MustCompile(`name="authenticity_token" value="([^"]*)"`)

func scrapeToken(body []byte) string {
	match := tokenPattern.FindSubmatch(body)
	if match == nil {
		return ""
	}
	return string(match[1])
}

// ~~~~~~~~~~~~ login and logout

// Login is BaseFunctionalTest.login(): POST /login, which stores the session in a cookie.
func (h *Harness) Login(email, password string) {
	h.t.Helper()
	resp := h.Post("/login", "username", email, "password", password, "remember", "false")
	if resp.Status != 302 {
		h.t.Fatalf("login as %s: status %d, want 302 (%s)", email, resp.Status, h.Markup(resp))
	}
}

// LoginAdmin is BaseCrudTest.loginAdmin(): clear the jar first, so the flash of a previous suite cannot
// leak into the CRUD pages' flash box.
func (h *Harness) LoginAdmin() {
	h.t.Helper()
	h.ClearCookies()
	h.Login("admin@domain.com", dbtest.Password)
}

// Logout is GET /logout, which clears the session and drops the remember-me cookie.
func (h *Harness) Logout() *Response {
	h.t.Helper()
	return h.Get("/logout")
}

// ~~~~~~~~~~~~ response inspection

// Markup is the body with every run of whitespace collapsed, the counterpart of markup(response).
func (h *Harness) Markup(resp *Response) string {
	h.t.Helper()
	return string(whitespace.ReplaceAll(resp.Body, []byte(" ")))
}

// RawBody is the bytes the app wrote, un-decoded: forum.Attachments.download() pads its 64 KB buffer
// with NULs, which no markup assertion can pin.
func (h *Harness) RawBody(resp *Response) []byte { return resp.Body }

// Header is a response header, or "" when absent.
func (h *Harness) Header(resp *Response, name string) string { return resp.Header.Get(name) }

// Location is the Location header, "" when absent.
func (h *Harness) Location(resp *Response) string { return resp.Header.Get("Location") }

// Cookies is every cookie this response set, in order.
func (h *Harness) Cookies(resp *Response) []*http.Cookie { return resp.Cookies }

// Cookie is a cookie this response set, or nil.
func (h *Harness) Cookie(resp *Response, name string) *http.Cookie {
	for _, cookie := range resp.Cookies {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

// mustSession decodes the session cookie this response set. An absent or tampered cookie yields an empty
// session, which is what securecookie produces for either.
func (h *Harness) mustSession(resp *Response) *gsessions.Session {
	h.t.Helper()
	req := httptest.NewRequest(http.MethodGet, h.baseURL+"/", nil)
	for _, cookie := range resp.Cookies {
		req.AddCookie(cookie)
	}
	session, err := h.Server.App.Auth.Session(req)
	if err != nil {
		h.t.Fatalf("apptest: session cookie of %s does not decode: %v", resp.URL, err)
	}
	return session
}

// sessionValues is the map inside that cookie. gorilla's Session holds map[any]any, because the keys are
// decoded from securecookie, which does not type them as strings.
func (h *Harness) sessionValues(resp *Response) map[any]any {
	h.t.Helper()
	return h.mustSession(resp).Values
}

// Flash is the flash the next request will read, the counterpart of flashOf(response).
func (h *Harness) Flash(resp *Response) map[string]string {
	h.t.Helper()
	out := map[string]string{}
	switch values := h.sessionValues(resp)[auth.SessionFlash].(type) {
	case map[string]string:
		for k, v := range values {
			out[k] = v
		}
	case map[string]any:
		for k, v := range values {
			if s, ok := v.(string); ok {
				out[k] = s
			}
		}
	}
	return out
}

// Errors is the validation rejections the next request will render, in the order save() wrote them.
func (h *Harness) Errors(resp *Response) []validation.Error {
	h.t.Helper()
	out := []validation.Error{}
	switch stored := h.sessionValues(resp)[auth.SessionErrors].(type) {
	case [][]string:
		for _, entry := range stored {
			if len(entry) < 2 {
				continue
			}
			out = append(out, validation.Error{Field: entry[0], Message: entry[1], Variables: append([]string{}, entry[2:]...)})
		}
	case []any:
		for _, item := range stored {
			entry, ok := item.([]string)
			if !ok || len(entry) < 2 {
				continue
			}
			out = append(out, validation.Error{Field: entry[0], Message: entry[1], Variables: append([]string{}, entry[2:]...)})
		}
	}
	return out
}

// ErrorText is errorsOf(response).toString(): one entry per field, the entry written last winning,
// because decodeCookie() fills a HashMap. #{error} shows the first rejection of a field, so a suite
// that has to prove a second one exists (forum.Users.update()'s "Wrong password" behind
// "Minimum size is 5") asserts through this instead.
//
// The value is the raw stored string - the message key for a framework check, the literal for
// validation.addError() - with the check's variables appended after \u0001, exactly as Play writes them.
// Java iterates a HashMap, so the order of the pairs is not reproducible; Go prints the fields in the
// order save() first wrote them. Java's assertion is assertContains(..., toString()), so the order
// never matters.
func (h *Harness) ErrorText(resp *Response) string {
	h.t.Helper()
	order := []string{}
	value := map[string]string{}
	for _, err := range h.Errors(resp) {
		if _, ok := value[err.Field]; !ok {
			order = append(order, err.Field)
		}
		value[err.Field] = storedMessage(err)
	}
	parts := []string{}
	for _, field := range order {
		parts = append(parts, field+"="+value[field])
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// storedMessage is one PLAY_ERRORS entry's value: the message key or literal, then the check's
// variables after \u0001 (ValidationPlugin.save() builds "key:message\u0001variable...").
func storedMessage(err validation.Error) string {
	out := err.Message
	for _, variable := range err.Variables {
		out += "\x01" + variable
	}
	return out
}

// CacheGet is play.cache.Cache.get(): the value a previous request stored, nil when nothing is under the
// key. Users.signup() keeps the captcha code there, and Users.register() reads it back.
func (h *Harness) CacheGet(key string) any { return h.Server.App.Services.Cache.Get(key) }

// ClearCache is play.cache.Cache.clear(). openttd.Scores.show() caches playerScores_<period>_<page> for
// 5s, so the leaderboard suites clear it before every request: otherwise a list cached by an earlier
// request is served to the next one and the rows the test just seeded are invisible.
func (h *Harness) ClearCache() { h.Server.App.Services.Cache.Clear() }

// ErrorMessage is errorMessage(response, key): the raw message decodeCookie() kept for that field - the
// annotation's key (validation.required), or the literal validation.addError() passed - with the
// variables cut off at the first \u0001, as Java's value.split("\u0001", -1)[0] does. The last rejection
// of the field wins, unlike #{error}, which prints the first. "" when the field carries none.
func (h *Harness) ErrorMessage(resp *Response, field string) string {
	h.t.Helper()
	got := ""
	for _, err := range h.Errors(resp) {
		if err.Field == field {
			got = err.Message
		}
	}
	return got
}

// SessionUsername is session.username, the anonymous address included, or "" for no session at all.
func (h *Harness) SessionUsername(resp *Response) string {
	h.t.Helper()
	return auth.Username(h.mustSession(resp))
}

// ~~~~~~~~~~~~ markup assertions

func (h *Harness) AssertStatus(resp *Response, status int) {
	h.t.Helper()
	if resp.Status != status {
		h.t.Fatalf("%s: status %d, want %d\n%s", resp.URL, resp.Status, status, firstLines(resp.Body, 6))
	}
}

// AssertLocation is assertLocation(response, expected). Play wrote a bare path in auto-test and an
// absolute URL on the real server, which is what the parity goldens pin, so an expectation written as a
// path is resolved against the harness base URL before the comparison.
func (h *Harness) AssertLocation(resp *Response, want string) {
	h.t.Helper()
	got := h.Location(resp)
	expect := want
	if strings.HasPrefix(want, "/") {
		expect = h.baseURL + want
	}
	if got != expect {
		h.t.Fatalf("%s: expected Location %s, got %s", resp.URL, want, got)
	}
}

func (h *Harness) AssertHeader(resp *Response, name, want string) {
	h.t.Helper()
	got := h.Header(resp, name)
	if got != want {
		h.t.Fatalf("%s: expected header %s=%s, got %s", resp.URL, name, want, got)
	}
}

// AssertContains checks a needle against markup, ignoring whitespace entirely: both sides are compacted
// before the comparison. The Java suites copied needles from Play's indented templates, and templ writes
// nested elements with no whitespace and drops the space before an inline expression ("3 posts in2
// topics"), so the copied needles stay valid only if the whitespace is not significant. A void element's
// trailing slash is dropped too: Play writes <input ... />, templ writes <input ...>. parity/golden-diff
// strips whitespace the same way, so this matches the gate's notion of equality.
func (h *Harness) AssertContains(needle, body string) {
	h.t.Helper()
	if !strings.Contains(compact(body), compact(needle)) {
		h.t.Fatalf("expected to find %q\n%s", needle, excerpt(body))
	}
}

func (h *Harness) AssertNotContains(needle, body string) {
	h.t.Helper()
	if strings.Contains(compact(body), compact(needle)) {
		h.t.Fatalf("expected not to find %q\n%s", needle, excerpt(body))
	}
}

// AssertMatches applies a regular expression to the compacted markup, so a regex copied from a Java
// suite must not rely on whitespace being present.
func (h *Harness) AssertMatches(regex, body string) {
	h.t.Helper()
	if !regexp.MustCompile(regex).MatchString(compact(body)) {
		h.t.Fatalf("expected to match %q\n%s", regex, excerpt(body))
	}
}

// AssertMatchesRaw applies a regular expression to a string that is not markup. Java's assertMatches()
// runs Pattern over the text as it is, so a regex pinned on a summary built by a helper keeps the
// spaces between its parts - "uuid=... confirmed=false group=General" is not page output.
func (h *Harness) AssertMatchesRaw(regex, text string) {
	h.t.Helper()
	if !regexp.MustCompile(regex).MatchString(text) {
		h.t.Fatalf("expected to match %q, got %s", regex, text)
	}
}

func (h *Harness) AssertNotMatches(regex, body string) {
	h.t.Helper()
	if regexp.MustCompile(regex).MatchString(compact(body)) {
		h.t.Fatalf("expected not to match %q\n%s", regex, excerpt(body))
	}
}

// Count is strings.Count over the compacted markup.
func (h *Harness) Count(needle, body string) int {
	h.t.Helper()
	return strings.Count(compact(body), compact(needle))
}

// AssertFlashValue is assertFlashValue(response, key, value).
func (h *Harness) AssertFlashValue(resp *Response, key, want string) {
	h.t.Helper()
	flash := h.Flash(resp)
	if flash[key] != want {
		h.t.Fatalf("expected flash %s=%s, got %v", key, want, flash)
	}
}

// AssertEmptyFlash is assertEmptyMap(flashOf(response)).
func (h *Harness) AssertEmptyFlash(resp *Response) {
	h.t.Helper()
	flash := h.Flash(resp)
	if len(flash) != 0 {
		h.t.Fatalf("expected an empty flash map, got %v", flash)
	}
}

// AssertEmptyErrors is assertEmptyMap(errorsOf(response)).
func (h *Harness) AssertEmptyErrors(resp *Response) {
	h.t.Helper()
	errors := h.Errors(resp)
	if len(errors) != 0 {
		h.t.Fatalf("expected no kept validation errors, got %v", errors)
	}
}

// ~~~~~~~~~~~~ page markup

// AssertPageHeader is assertHeader(body, title, subtitle): the #{set} tags rendered by views.Layout.
//
// The needles here carry no space between tags. Play's templates were indented, so its markup() collapsed
// output has a space where the source had a newline, and the Java needles include it; templ writes the
// markup of nested elements with no whitespace at all, so the same page renders without one. Text inside
// an element keeps its spaces, which is why Markup() still collapses runs.
func (h *Harness) AssertPageHeader(body, title, subtitle string) {
	h.t.Helper()
	h.AssertContains("<div class=\"block\"><h1 class=\"title is-3\">"+title+"</h1>"+
		"<p class=\"subtitle is-6\">"+subtitle+"</p></div>", body)
}

func (h *Harness) AssertSuccessAlert(text, body string) {
	h.t.Helper()
	h.AssertContains("<div class=\"notification is-success\">"+text+"</div>", body)
}

func (h *Harness) AssertErrorAlert(text, body string) {
	h.t.Helper()
	h.AssertContains("<div class=\"notification is-danger\">"+text+"</div>", body)
}

// AssertField is assertField: the label, then the help paragraph #{error} renders after the control. An
// empty error asserts the false branch, where no help paragraph is written.
func (h *Harness) AssertField(body, field, labelInner, message string) {
	h.t.Helper()
	label := "<label class=\"label\" for=\"" + field + "\">" + labelInner + "</label>"
	h.AssertContains("<div class=\"field\"> "+label, body)
	h.assertFieldHelp(body, label, message)
}

// AssertLabellessField is assertLabellessField, for the labels written without a for attribute.
func (h *Harness) AssertLabellessField(body, labelInner, message string) {
	h.t.Helper()
	label := "<label class=\"label\">" + labelInner + "</label>"
	h.AssertContains("<div class=\"field\"> "+label, body)
	h.assertFieldHelp(body, label, message)
}

func (h *Harness) assertFieldHelp(body, label, message string) {
	h.t.Helper()
	start := strings.Index(body, label)
	if start < 0 {
		h.t.Fatalf("expected to find %q", label)
	}
	block := body[start:]
	if next := strings.Index(body[start+len(label):], "<div class=\"field\">"); next >= 0 {
		block = body[start : start+len(label)+next]
	}
	if message == "" {
		if strings.Contains(compact(block), "helpis-danger") {
			h.t.Fatalf("expected no help paragraph after %q\n%s", label, excerpt(block))
		}
		return
	}
	h.AssertContains("<p class=\"help is-danger\">"+message+"</p>", block)
}

// AssertForbiddenBody is errors/403.html, which a failed @Check renders.
func (h *Harness) AssertForbiddenBody(body string) {
	h.t.Helper()
	h.AssertContains("<div class=\"block\"> <h1 class=\"title is-3\">Forbidden</h1> "+
		"<p class=\"subtitle is-6\">You don't have the permission to access this page.</p> </div>", body)
}

// AssertNotFoundBody is errors/404.html, which every notFoundIfNull() of the app reaches.
func (h *Harness) AssertNotFoundBody(body string) {
	h.t.Helper()
	h.AssertContains("<div class=\"block\"> <h1 class=\"title is-3\">Forbidden</h1> "+
		"<p class=\"subtitle is-6\">The forum, topic, or post you search does not exist !</p> </div>", body)
}

// TableRows is tableRows(body): the data rows in document order. Rows inside a tbody are taken as they
// are; users/index.html and forum/Forums/show.html have no tbody, so their rows are read from the whole
// document and the thead rows, which hold th cells, are skipped.
func (h *Harness) TableRows(body string) []string {
	h.t.Helper()
	var scanned []string
	for _, match := range tbodyPattern.FindAllStringSubmatch(body, -1) {
		scanned = append(scanned, match[1])
	}
	if len(scanned) == 0 {
		scanned = []string{body}
	}
	rows := []string{}
	for _, section := range scanned {
		for _, match := range rowPattern.FindAllStringSubmatch(section, -1) {
			single := strings.TrimSpace(match[1])
			if !strings.Contains(single, "<th") {
				rows = append(rows, single)
			}
		}
	}
	return rows
}

// AssertRowEquals compares one row of TableRows against an expectation, ignoring whitespace.
func (h *Harness) AssertRowEquals(rows []string, index int, want string) {
	h.t.Helper()
	if index >= len(rows) {
		h.t.Fatalf("expected row %d of %d rows: %v", index, len(rows), rows)
	}
	if compact(rows[index]) != compact(want) {
		h.t.Fatalf("row %d: expected %q, got %q", index, want, rows[index])
	}
}

// PaginationBlock is paginationBlock(body): the pagination nav, "" when #{pagination} rendered nothing.
func (h *Harness) PaginationBlock(body string) string {
	h.t.Helper()
	start := strings.Index(body, "<nav class=\"pagination\">")
	if start < 0 {
		return ""
	}
	end := strings.Index(body[start:], "</nav>")
	if end < 0 {
		return ""
	}
	return body[start : start+end+len("</nav>")]
}

// ActionButtons is actionButtons(body): every moderation/posting button as label then target. A plain
// link is a GET; a button inside a POST form is prefixed with "POST ". Entries come out in document order.
func (h *Harness) ActionButtons(body string) []string {
	h.t.Helper()
	buttons := []string{}
	for _, match := range buttonPattern.FindAllStringSubmatch(body, -1) {
		if match[2] != "" {
			buttons = append(buttons, match[2]+" -> "+match[1])
			continue
		}
		buttons = append(buttons, match[4]+" -> POST "+match[3])
	}
	return buttons
}

// ~~~~~~~~~~~~ direct rendering
//
// PageCtx is BaseForumViewTest.viewArgs(): the renderArgs a template gets when it is rendered outside
// the route table. Java built a bare Http.Request and a Scope.Session holding username, then set
// connectedUser from User.findByEmail; Security.connected() filters the anonymous address, so that
// address leaves Connected nil exactly as a request would. Echo stays nil, which makes RequestPath()
// read the bare request - the path #{pagination} links against - and Param() answer "".
func (h *Harness) PageCtx(username, path, controller string) *web.Ctx {
	h.t.Helper()
	user, err := h.Store.UserByEmail(username)
	if err != nil {
		h.t.Fatalf("user %s: %v", username, err)
	}
	connected := user
	if user != nil && user.Email == h.Cfg.AnonymousEmail {
		connected = nil
	}
	return &web.Ctx{
		App:        h.Server.App,
		Store:      h.Store,
		Request:    httptest.NewRequest("GET", path, nil),
		User:       user,
		Connected:  connected,
		PageSize:   h.Server.App.Config.PageSize,
		Controller: controller,
		Flash:      map[string]string{},
		FlashNow:   map[string]string{},
	}
}

// NobodyCtx is viewArgs() with an empty session.username: the context of a request nobody logged in to.
// PageCtx cannot express it, because it resolves the address to a row and fails on an unknown one - the
// anonymous address is a real row, so clearing it is what leaves User and Connected nil.
func (h *Harness) NobodyCtx(path, controller string) *web.Ctx {
	h.t.Helper()
	ctx := h.PageCtx(h.Cfg.AnonymousEmail, path, controller)
	ctx.User = nil
	ctx.Connected = nil
	return ctx
}

// Render is BaseForumViewTest.renderView(): render a component with no HTTP pipeline and collapse every
// run of whitespace, which is what markup() did to a response body. Java's args map becomes the typed
// data struct of the component, so a branch no request can reach is exercised by building that struct:
// a nil LastPost is topic.lastPost == null.
func (h *Harness) Render(component templ.Component) string {
	h.t.Helper()
	var buffer strings.Builder
	if err := component.Render(context.Background(), &buffer); err != nil {
		h.t.Fatalf("render: %v", err)
	}
	return string(whitespace.ReplaceAllString(buffer.String(), " "))
}

// ~~~~~~~~~~~~ patterns

var (
	whitespace   = regexp.MustCompile(`\s+`)
	tbodyPattern = regexp.MustCompile(`<tbody>(.*?)</tbody>`)
	rowPattern   = regexp.MustCompile(`<tr>(.*?)</tr>`)
	// Java's actionButtons reads <form action="..." method="POST"> <button ...>. The Go forms carry the
	// CSRF hidden input first (D-2), which is not part of what the assertions pin, so it is skipped. The
	// input is written self-closed, as csrfField emits it.
	buttonPattern = regexp.MustCompile(`<a class="button is-(?:info|danger)" href="([^"]*)">([^<]*)</a>` +
		`|<form action="([^"]*)" method="POST"[^>]*>\s*(?:<input type="hidden" name="[^"]*" value="[^"]*"\/?>\s*)?` +
		`<button class="button is-(?:info|danger)" type="submit">([^<]*)</button>`)
)

// compact removes every whitespace character, the comparison AssertContains performs.
func compact(body string) string {
	// Play's templates write void elements self-closed (<input ... />); templ writes them HTML5 style
	// (<input ...>). The slash is not part of what the assertions pin, so it disappears with the space
	// that precedes it.
	return strings.ReplaceAll(whitespace.ReplaceAllString(body, ""), "/>", ">")
}

func excerpt(body string) string {
	if len(body) > 2000 {
		return body[:2000] + "…"
	}
	return body
}

func firstLines(body []byte, count int) string {
	lines := strings.Split(string(body), "\n")
	if len(lines) > count {
		lines = lines[:count]
	}
	return strings.Join(lines, "\n")
}

// Describe is BaseCrudTest.describe(): status, Location and flash in one line, for the failure message of
// a redirect the suite expected to be something else.
func (h *Harness) Describe(resp *Response) string {
	h.t.Helper()
	return fmt.Sprintf("%d %s %v", resp.Status, h.Location(resp), h.Flash(resp))
}
