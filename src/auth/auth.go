// Package auth is the replacement for Play's secure module plus controllers.Profile.
//
// A session is a signed cookie (gorilla/securecookie through gorilla/sessions) holding the connected
// address under "username" and the flash map carried from the previous request: the Java app stored the
// same two things in PLAY_SESSION. Play's cookie format is not accepted here, and every Play session is
// dropped at the cutover (plan decision D-15), so an old PLAY_SESSION cookie simply does not parse.
//
// The anonymous bootstrap is kept because it is load-bearing: Profile.checkAccess() puts the
// anonymous.email address into the session for a GET whose @Check asks only Profile.VIEWER, and
// Profile.Security.check("") then resolves it with User.findByEmail(""). With the production value of
// anonymous.email (empty) that resolves to User id 1, the Anonymous row, which is why /users and /scores
// answer 200 instead of showing the login page.
package auth

import (
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha1"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gorilla/csrf"
	gsessions "github.com/gorilla/sessions"
	"github.com/labstack/echo/v4"

	"strategyboard/src/config"
)

// Session keys. "username" mirrors Play's session.username, which every secure check reads; "flash"
// carries the values written by the previous request; "errors" carries the validation rejections, which
// is what PLAY_ERRORS does.
const (
	SessionUsername = "username"
	SessionFlash    = "flash"
	SessionErrors   = "errors"
)

// The cookie is gob-encoded by securecookie, and gob refuses an interface value whose concrete type is
// not registered: the flash map and the validation rejections are exactly that. Without these,
// CookieStore.Save fails and every session cookie is silently dropped.
func init() {
	gob.Register(map[string]any{})
	gob.Register([][]string{})
}

// Profiles, from controllers.Profile. LOGGED is the empty string, so a check with no profile asks only
// whether somebody is logged in. replyer and poster went with the forum feature: they graded a Permission
// row on a category, and no surviving route asks for them.
const (
	ProfileViewer        = "anonymous"
	ProfileLogged        = ""
	ProfileModerator     = "moderator"
	ProfileAdministrator = "administrator"
)

// Hash is Play's Codec.hexMD5: lowercase hex over the UTF-8 bytes of the password.
func Hash(password string) string {
	sum := md5.Sum([]byte(password))
	return hex.EncodeToString(sum[:])
}

// Verify compares a password against the stored hash. A row written by the Java app carries either
// Codec.hexMD5(password) or controllers.legacy.MD5.crypt(password). Both are lowercase hex MD5 over the
// password bytes, and they differ only in charset (hexMD5 uses UTF-8, MD5.crypt uses the JVM default,
// UTF-8 on JDK 17), so the two checks agree for every password the app ever accepted.
func Verify(password, stored string) bool {
	return hmac.Equal([]byte(Hash(password)), []byte(stored))
}

// UUID is Play's Codec.UUID(): a version-4 UUID in the canonical 36-character lowercase form.
func UUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("auth: uuid: %v", err))
	}
	b[6] = (b[6] & 0x0f) | 0x40 // version 4
	b[8] = (b[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// RandomAlnum is org.apache.commons.lang.RandomStringUtils.random(n, true, true): n characters drawn
// from letters and digits. It is used for the short uuid of a signed-in account, the new password
// sendPassword() mails, and nothing else.
const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

func RandomAlnum(n int) string {
	if n <= 0 {
		return ""
	}
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		panic(fmt.Sprintf("auth: random: %v", err))
	}
	out := make([]byte, n)
	for i, b := range buf {
		out[i] = alphabet[int(b)%len(alphabet)]
	}
	return string(out)
}

// Manager owns the session cookie, the remember-me cookie, and the CSRF protection.
type Manager struct {
	store     *gsessions.CookieStore
	name      string
	anonymous string
	secret    string
	guard     func(http.Handler) http.Handler
}

// CSRFFailed is how a rejected mutating request is answered. The app installs its own page; the
// default keeps gorilla's plain-text 403.
type CSRFFailed func(w http.ResponseWriter, r *http.Request, message string)

func New(cfg config.Config, failed CSRFFailed) *Manager {
	store := gsessions.NewCookieStore([]byte(cfg.Secret))
	store.Options = &gsessions.Options{
		Path:   "/",
		MaxAge: 86400 * 30,
		// SameSite=Lax is what Play sent, and it keeps the cookie on the navigations this app is built
		// around: links, redirects, GET pages.
		SameSite: http.SameSiteLaxMode,
	}
	options := []csrf.Option{
		csrf.CookieName(cfg.SessionName + "_csrf"),
		csrf.FieldName(CSRFField),
		csrf.MaxAge(86400 * 30),
		csrf.SameSite(csrf.SameSiteLaxMode),
	}
	if failed != nil {
		options = append(options, csrf.ErrorHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// gorilla answers every rejection through the same handler, and the reason is only readable
			// from the request context: "referer not supplied" is a different problem from "CSRF token
			// invalid", and the log line is the way an operator tells them apart.
			message := csrf.FailureReason(r)
			if message == nil {
				message = errors.New("CSRF token not valid")
			}
			failed(w, r, message.Error())
		})))
	}
	return &Manager{
		store:     store,
		name:      cfg.SessionName,
		anonymous: cfg.AnonymousEmail,
		secret:    cfg.Secret,
		guard:     csrf.Protect([]byte(cfg.Secret), options...),
	}
}

// Session loads the request's session. A cookie that does not verify yields an empty session, which is
// what a tampered value or a legacy PLAY_SESSION cookie becomes.
func (m *Manager) Session(r *http.Request) (*gsessions.Session, error) {
	return m.store.Get(r, m.name)
}

// SecureRequest reports whether the request arrived over TLS. Behind nginx the connection to the binary
// is cleartext, so the scheme is carried by X-Forwarded-Proto - deploy/nginx.conf sets it from $scheme.
// The binary cannot guess it from r.TLS, and a wrong answer either drops the Secure flag on a TLS session
// or sets it on a plain-http one, which the browser then refuses to send back.
func SecureRequest(r *http.Request) bool {
	return r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https"
}

// Save writes the session back. securecookie sets HttpOnly itself. Secure follows the scheme the request
// arrived on; Play never set the flag, but Play's cookie is dropped at the cutover (D-15) and a session
// established over TLS should not be replayed over plain http.
func (m *Manager) Save(w http.ResponseWriter, r *http.Request, s *gsessions.Session) error {
	// gorilla hands every session the store's Options pointer, so writing through it would race with
	// another request's save and leak the TLS flag into a plain-http one. Copy before setting.
	options := *s.Options
	options.Secure = SecureRequest(r)
	s.Options = &options
	return m.store.Save(r, w, s)
}

// HasUsername reports whether the cookie carries a username key at all. Play separates "no session"
// (Secure.checkAccess answers the login page) from "session holding the anonymous address" (a failed
// check answers 403, because Secure.checkAccess never reaches login()).
func HasUsername(s *gsessions.Session) bool {
	_, ok := s.Values[SessionUsername]
	return ok
}

// Username is session.username, the anonymous address included.
func Username(s *gsessions.Session) string {
	v, _ := s.Values[SessionUsername].(string)
	return v
}

// SetUsername writes session.username.
func SetUsername(s *gsessions.Session, email string) {
	s.Values[SessionUsername] = email
}

// Connected is Profile.Security.connected(): the address, or false for the anonymous one. Filtering the
// anonymous address out is what leaves connectedUser() null on an anonymous page.
func Connected(s *gsessions.Session, anonymous string) (string, bool) {
	username := Username(s)
	if username == "" || username == anonymous {
		return "", false
	}
	return username, true
}

// AnonymousEmail is the configured anonymous address, which Profile.ANONYMOUS_EMAIL reads once at
// start-up.
func (m *Manager) AnonymousEmail() string { return m.anonymous }

// Clear is Secure.logout()'s session.clear() plus response.removeCookie("rememberme").
//
// The connected address is dropped; the flash and the carried rejections are not, because Play kept
// them in their own cookies (PLAY_FLASH, PLAY_ERRORS) and logout()'s "You've been logged out" still
// reaches the page the redirect lands on. In Go they live inside the session cookie, so the caller's
// Flush writes them back after the clear, and the cookie is sent once by the pipeline.
func (m *Manager) Clear(s *gsessions.Session) {
	flash, kept := s.Values[SessionFlash], s.Values[SessionErrors]
	s.Values = map[any]any{}
	if flash != nil {
		s.Values[SessionFlash] = flash
	}
	if kept != nil {
		s.Values[SessionErrors] = kept
	}
}

// DropRememberMe removes the remember-me cookie from the browser. MaxAge -1 is the only way net/http writes
// an expiring attribute: Play's response.removeCookie sent Max-Age=0, which means the same thing, and
// Go's cookie reader reports both as -1.
func (m *Manager) DropRememberMe(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: "rememberme", Value: "", Path: "/", MaxAge: -1})
}

// RememberMe is Secure.authenticate()'s remember branch: sign-payload where payload is
// username-expiry, signed with HMAC-SHA1 over the application secret. The shape is Play's so the login
// form's checkbox keeps working, but the key is Go's own secret encoding, so a cookie written by Play
// is not accepted (D-15).
//
// duration is the configured secure.rememberme.duration: Play passed the same string to setCookie, which
// derived maxAge from it, so maxAge is exactly that duration rather than what is left of it on the clock.
// The expiry written into the payload is Unix seconds; Play's is System.currentTimeMillis() (deviation,
// see the note in LogoutFlowTest's Go counterpart).
func (m *Manager) RememberMe(w http.ResponseWriter, r *http.Request, username string, expiry time.Time, duration time.Duration) {
	payload := fmt.Sprintf("%s-%d", username, expiry.Unix())
	http.SetCookie(w, &http.Cookie{
		Name:     "rememberme",
		Value:    hmacSHA1(m.secret, payload) + "-" + payload,
		Path:     "/",
		Expires:  expiry,
		MaxAge:   int(duration.Seconds()),
		HttpOnly: true,
		Secure:   SecureRequest(r),
	})
}

// Sign is play.libs.Crypto.sign for the remember-me cookie: HMAC-SHA1 over the application secret,
// lowercase hex. Secure.login() signs the payload "username-expiry" and compares it with the first
// segment of the cookie, so the parsing stays in the controller and this is the only place the secret
// is read for it.
func (m *Manager) Sign(payload string) string { return hmacSHA1(m.secret, payload) }

func hmacSHA1(key, payload string) string {
	mac := hmac.New(sha1.New, []byte(key))
	mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

// CSRFField is the name of the hidden input every POST form carries. csrf.FieldName is set to the same
// value, so the form and the guard agree.
const CSRFField = "authenticity_token"

// Middleware wraps an Echo handler with gorilla/csrf. Play had no CSRF at all, so every mutating
// request now needs the token from Token(); plan decision D-2 makes them POST forms.
//
// The guard runs before the handler: it issues its own cookie on the wrapped ResponseWriter, then the
// handler writes the body, so the cookie is never added after the headers are sent. The request the
// handler sees is the one the guard produced, because the guard parses the POST body to read the token
// and hands down a copy of the request: Echo's original would then have a drained body.
func (m *Manager) Middleware(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		var err error
		guard := m.guard(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			c.SetRequest(r)
			err = next(c)
		}))
		r := c.Request()
		// gorilla refuses a mutating request with no Origin header unless it knows the transport is
		// cleartext: without this marker a dev or staging POST answers 403 (ErrNoReferer / ErrBadReferer).
		// Behind nginx the scheme is X-Forwarded-Proto, so the marker applies only to real plain http.
		if !SecureRequest(r) {
			r = csrf.PlaintextHTTPRequest(r)
		}
		guard.ServeHTTP(c.Response(), r)
		return err
	}
}

// Token is the value a form's hidden input carries. gorilla keeps it in the request context, so it is
// only readable inside Middleware.
func (m *Manager) Token(r *http.Request) string {
	return csrf.Token(r)
}
