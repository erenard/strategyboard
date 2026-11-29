package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"strategyboard/internal/config"
)

// A session must survive a round trip: username, flash and the carried rejections are what the
// pipeline reads on the next request, and securecookie's gob encoding refuses an unregistered type.
func TestSessionRoundTrip(t *testing.T) {
	cfg := config.Config{Secret: "0123456789abcdef0123456789abcdef0123456789abcdef", SessionName: "sb_session"}
	m := New(cfg, nil)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	s, err := m.Session(req)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	SetUsername(s, "someone@example.com")
	s.Values[SessionFlash] = map[string]any{"success": "Welcome back GoldenAdmin !"}
	s.Values[SessionErrors] = [][]string{{"email", "validation.email"}, {"name", "validation.minSize", "4"}}
	if err := m.Save(rec, req, s); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if len(rec.Header().Values("Set-Cookie")) == 0 {
		t.Fatal("Save wrote no cookie")
	}

	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, cookie := range rec.Header().Values("Set-Cookie") {
		req2.AddCookie(mustCookie(t, cookie))
	}
	s2, err := m.Session(req2)
	if err != nil {
		t.Fatalf("Session after Save: %v", err)
	}
	if got := Username(s2); got != "someone@example.com" {
		t.Errorf("Username = %q", got)
	}
	if !HasUsername(s2) {
		t.Error("HasUsername = false")
	}
	flash, ok := s2.Values[SessionFlash].(map[string]any)
	if !ok || flash["success"] != "Welcome back GoldenAdmin !" {
		t.Errorf("flash = %v", s2.Values[SessionFlash])
	}
	stored, ok := s2.Values[SessionErrors].([][]string)
	if !ok || len(stored) != 2 || stored[1][1] != "validation.minSize" {
		t.Errorf("errors = %v", s2.Values[SessionErrors])
	}
}

// A tampered cookie must not authenticate: Session reports the decode failure, and the pipeline treats
// it as no session at all.
func TestTamperedCookie(t *testing.T) {
	cfg := config.Config{Secret: "0123456789abcdef0123456789abcdef0123456789abcdef", SessionName: "sb_session"}
	m := New(cfg, nil)
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.AddCookie(&http.Cookie{Name: cfg.SessionName, Value: "deadbeef-username=admin@example.com"})
	if _, err := m.Session(req); err == nil {
		t.Fatal("Session accepted a cookie that is not a securecookie value")
	}
}

// A cookie signed with this secret verifies, and the anonymous address is not "connected".
func TestConnected(t *testing.T) {
	cfg := config.Config{Secret: "0123456789abcdef0123456789abcdef0123456789abcdef", SessionName: "sb_session"}
	m := New(cfg, nil)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	s, err := m.Session(req)
	if err != nil {
		t.Fatalf("Session: %v", err)
	}
	SetUsername(s, "")
	if err := m.Save(rec, req, s); err != nil {
		t.Fatalf("Save: %v", err)
	}
	req2 := httptest.NewRequest(http.MethodGet, "/", nil)
	for _, cookie := range rec.Header().Values("Set-Cookie") {
		req2.AddCookie(mustCookie(t, cookie))
	}
	s2, err := m.Session(req2)
	if err != nil {
		t.Fatalf("Session after Save: %v", err)
	}
	if _, ok := Connected(s2, ""); ok {
		t.Error("an empty username must not count as connected")
	}
	SetUsername(s2, "anonymous@domain.com")
	if _, ok := Connected(s2, "anonymous@domain.com"); ok {
		t.Error("the anonymous address must not count as connected")
	}
}

func mustCookie(t *testing.T, header string) *http.Cookie {
	t.Helper()
	for _, c := range (&http.Response{Header: http.Header{"Set-Cookie": {header}}}).Cookies() {
		return c
	}
	t.Fatalf("cannot parse Set-Cookie %q", header)
	return nil
}
