package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/store"
)

// newGateTestApp wires the HTTP application against a migrated in-memory
// database and a minimal static shell so browser routes have something to
// serve. It returns the handler and the database for settings changes.
func newGateTestApp(t *testing.T) (http.Handler, *sql.DB) {
	t.Helper()
	t.Setenv("SOURCELAB_PUBLIC_URL", "http://localhost:8080")
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	webDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(webDir, "index.html"), []byte("<html>SourceLab shell</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	return application(lore.CLI{}, db, webDir, t.TempDir()), db
}

func setRequireAuthentication(t *testing.T, db *sql.DB, required bool) {
	t.Helper()
	ctx := context.Background()
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := instance.LoadSettings(ctx, orm)
	if err != nil {
		t.Fatal(err)
	}
	settings.RequireAuthentication = required
	if err := instance.SaveSettings(ctx, orm, settings); err != nil {
		t.Fatal(err)
	}
}

func request(t *testing.T, h http.Handler, method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var reader *strings.Reader
	if body == "" {
		reader = strings.NewReader("")
	} else {
		reader = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, reader)
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	if method != http.MethodGet && method != http.MethodHead {
		r.Header.Set("Origin", "http://localhost:8080")
	}
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func cookieNamed(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func registerUser(t *testing.T, h http.Handler, email, username string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/auth/register",
		strings.NewReader(`{"email":"`+email+`","username":"`+username+`","password":"strong-test-password"}`),
	)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://localhost:8080")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("register status = %d: %s", w.Code, w.Body.String())
	}
	return w
}

func TestAuthenticationGateDisabledAllowsAnonymousBrowsing(t *testing.T) {
	h, _ := newGateTestApp(t)

	if rec := request(t, h, http.MethodGet, "/api/v1/diagnostics", ""); rec.Code != http.StatusOK {
		t.Fatalf("diagnostics status = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, h, http.MethodGet, "/api/v1/repos/by-path/missing/missing", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("anonymous repository lookup = %d, want 404 (handled, not gated): %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, h, http.MethodGet, "/explore", ""); rec.Code != http.StatusOK {
		t.Fatalf("anonymous web route = %d, want 200", rec.Code)
	}
}

func TestAuthenticationGateBlocksAnonymousBrowsing(t *testing.T) {
	h, db := newGateTestApp(t)
	setRequireAuthentication(t, db, true)

	rec := request(t, h, http.MethodGet, "/api/v1/diagnostics", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous diagnostics = %d, want 401: %s", rec.Code, rec.Body.String())
	}
	var body map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["error"] != "authentication required" {
		t.Fatalf("anonymous diagnostics body = %s", rec.Body.String())
	}

	for _, path := range []string{
		"/api/v1/repos/by-path/missing/missing",
		"/api/v1/public/repositories/demo/pulls/example",
		"/api/v1/public/repositories/demo/pulls/example/discussion",
		"/api/v1/public/repositories/demo/pulls/example/compare",
		"/api/v1/public/repositories/demo/pulls/example/review-threads",
		"/api/v1/public/repositories/demo/pulls/example/review-threads/thread/replies",
		"/api/v1/teams",
		"/api/v1/admin/settings",
	} {
		rec := request(t, h, http.MethodGet, path, "")
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s = %d, want 401: %s", path, rec.Code, rec.Body.String())
		}
	}

	rec = request(t, h, http.MethodPost, "/api/v1/teams", `{"name":"x"}`)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous API write = %d, want 401 JSON", rec.Code)
	}

	for _, path := range []string{"/", "/dashboard", "/explore"} {
		rec := request(t, h, http.MethodGet, path, "")
		if rec.Code != http.StatusFound {
			t.Errorf("%s = %d, want 302 redirect", path, rec.Code)
		}
		if location := rec.Header().Get("Location"); location != "/sign-in" {
			t.Errorf("%s Location = %q, want /sign-in", path, location)
		}
	}
}

func TestAuthenticationGateKeepsPublicEndpointsReachable(t *testing.T) {
	h, db := newGateTestApp(t)
	setRequireAuthentication(t, db, true)

	for path, want := range map[string]int{
		"/health":                http.StatusOK,
		"/ready":                 http.StatusOK,
		"/sign-in":               http.StatusOK,
		"/sign-in/":              http.StatusOK,
		"/register":              http.StatusOK,
		"/api/v1/auth/oidc":      http.StatusOK,
		"/_app/missing.js":       http.StatusNotFound,
		"/favicon.ico":           http.StatusNotFound,
		"/.well-known/jwks.json": http.StatusNotFound,
		// This test app does not mount the Lore auth service, so the SPA
		// fallback serves the shell instead of 404. The important assertion is
		// that the request is not gated (no 401 or sign-in redirect).
		"/ucs.auth.RebacApi/Auth": http.StatusOK,
	} {
		rec := request(t, h, http.MethodGet, path, "")
		if rec.Code != want {
			t.Errorf("%s = %d, want %d (must bypass the gate): %s", path, rec.Code, want, rec.Body.String())
		}
	}

	oidcStart := request(t, h, http.MethodPost, "/api/v1/auth/oidc/start", `{"action":"sign_in"}`)
	if oidcStart.Code != http.StatusNotFound {
		t.Fatalf("disabled OIDC start bypass = %d: %s", oidcStart.Code, oidcStart.Body.String())
	}
	oidcUnlink := request(t, h, http.MethodPost, "/api/v1/auth/oidc/unlink", `{}`)
	if oidcUnlink.Code != http.StatusUnauthorized {
		t.Fatalf("unlink escaped the auth gate = %d: %s", oidcUnlink.Code, oidcUnlink.Body.String())
	}

	// Login and registration must reach their handlers rather than the gate.
	login := request(t, h, http.MethodPost, "/api/v1/auth/login", `{"email":"nobody@example.com","password":"wrong-password"}`)
	if login.Code != http.StatusUnauthorized || !strings.Contains(login.Body.String(), "invalid credentials") {
		t.Fatalf("login = %d: %s", login.Code, login.Body.String())
	}
	register := request(t, h, http.MethodPost, "/api/v1/auth/register", `{"email":"new@example.com","username":"newuser","password":"strong-test-password"}`)
	if register.Code != http.StatusCreated {
		t.Fatalf("register = %d: %s", register.Code, register.Body.String())
	}
}

func TestAuthenticationGateAllowsSignedInBrowsing(t *testing.T) {
	h, db := newGateTestApp(t)
	registered := registerUser(t, h, "reader@example.com", "reader")
	session := cookieNamed(registered, "sourcelab_session")
	if session == nil {
		t.Fatal("registration did not issue a session cookie")
	}

	setRequireAuthentication(t, db, true)

	rec := request(t, h, http.MethodGet, "/api/v1/diagnostics", "")
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous diagnostics = %d, want 401", rec.Code)
	}

	rec = request(t, h, http.MethodGet, "/api/v1/diagnostics", "", session)
	if rec.Code != http.StatusOK {
		t.Fatalf("signed-in diagnostics = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, h, http.MethodGet, "/dashboard", "", session); rec.Code != http.StatusOK {
		t.Fatalf("signed-in web route = %d, want 200", rec.Code)
	}
	me := request(t, h, http.MethodGet, "/api/v1/auth/me", "", session)
	if me.Code != http.StatusOK || !strings.Contains(me.Body.String(), "reader") {
		t.Fatalf("signed-in /me = %d: %s", me.Code, me.Body.String())
	}
}

func TestAuthenticationGateAdminCanToggleSetting(t *testing.T) {
	h, _ := newGateTestApp(t)
	registered := registerUser(t, h, "admin@example.com", "admin")
	session := cookieNamed(registered, "sourcelab_session")
	csrf := cookieNamed(registered, "sourcelab_csrf")
	if session == nil || csrf == nil {
		t.Fatal("registration did not issue session and CSRF cookies")
	}

	patch := func(enabled bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(
			http.MethodPatch,
			"/api/v1/admin/settings",
			strings.NewReader(`{"require_authentication":`+strconv.FormatBool(enabled)+`}`),
		)
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://localhost:8080")
		r.Header.Set("X-CSRF-Token", csrf.Value)
		r.AddCookie(session)
		r.AddCookie(csrf)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	rec := patch(true)
	if rec.Code != http.StatusOK {
		t.Fatalf("enable gate = %d: %s", rec.Code, rec.Body.String())
	}
	var settings struct {
		RequireAuthentication bool `json:"require_authentication"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &settings); err != nil || !settings.RequireAuthentication {
		t.Fatalf("enable gate response = %s", rec.Body.String())
	}
	if rec := request(t, h, http.MethodGet, "/api/v1/diagnostics", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("diagnostics after enable = %d, want 401", rec.Code)
	}

	rec = patch(false)
	if rec.Code != http.StatusOK {
		t.Fatalf("disable gate = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := request(t, h, http.MethodGet, "/api/v1/diagnostics", ""); rec.Code != http.StatusOK {
		t.Fatalf("diagnostics after disable = %d, want 200: %s", rec.Code, rec.Body.String())
	}
}
