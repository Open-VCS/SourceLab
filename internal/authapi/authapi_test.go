package authapi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
	_ "github.com/glebarez/go-sqlite"
)

const testPublicURL = "http://localhost:8080"

func testConfig() config {
	return config{
		publicURL:      testPublicURL,
		allowedOrigins: []string{testPublicURL},
		secureCookies:  false,
		loreJWTSecret:  "test-lore-jwt-secret",
		lorePort:       41337,
		loreAuthURL:    testPublicURL,
	}
}

func newTestServer(t *testing.T) *server {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	t.Cleanup(func() { _ = db.Close() })

	schema := []string{
		`CREATE TABLE username_aliases (name_key TEXT PRIMARY KEY, user_id TEXT NOT NULL)`,
		`CREATE TABLE users (
			id TEXT PRIMARY KEY,
			username TEXT NOT NULL,
			email TEXT NOT NULL,
			appearance TEXT NOT NULL DEFAULT '',
			password_hash TEXT NOT NULL DEFAULT '',
			is_admin BOOLEAN NOT NULL DEFAULT FALSE,
			suspended BOOLEAN NOT NULL DEFAULT FALSE,
			created_at TIMESTAMP NOT NULL
		)`,
		`CREATE UNIQUE INDEX idx_users_username ON users (username)`,
		`CREATE UNIQUE INDEX idx_users_email ON users (email)`,
		`CREATE TABLE app_metadata (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL,
			updated_at TEXT NOT NULL
		)`,
		`CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			session_token TEXT NOT NULL DEFAULT '',
			csrf_token TEXT NOT NULL DEFAULT '',
			created_at TIMESTAMP NOT NULL,
			expires_at TIMESTAMP NOT NULL,
			last_rotated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
			external_identity_id TEXT NOT NULL DEFAULT ''
		)`,
		`CREATE UNIQUE INDEX idx_sessions_session_token ON sessions (session_token)`,
		`CREATE TABLE web_totp (user_id TEXT PRIMARY KEY, active BOOLEAN NOT NULL DEFAULT FALSE,
			encrypted_secret TEXT NOT NULL, setup_session_id TEXT NOT NULL DEFAULT '',
			setup_expires_at INTEGER NOT NULL DEFAULT 0, last_step INTEGER NOT NULL DEFAULT 0, recovery_digests TEXT NOT NULL)`,
		`CREATE TABLE lore_tokens (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
			name TEXT NOT NULL,
			jti TEXT NOT NULL,
			scopes TEXT NOT NULL,
			created_at TIMESTAMP NOT NULL,
			expires_at TIMESTAMP NOT NULL,
			revoked_at TIMESTAMP NULL,
			last_used_at TIMESTAMP NULL
		)`,
		`CREATE UNIQUE INDEX idx_lore_tokens_jti ON lore_tokens (jti)`,
		`CREATE INDEX idx_lore_tokens_user_created ON lore_tokens (user_id, created_at)`,
	}
	for _, statement := range schema {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("create schema: %v", err)
		}
	}
	server := newServer(db, testConfig())
	if err := server.orm.AutoMigrate(&store.AccountEmailVerification{}); err != nil {
		t.Fatalf("create verification schema: %v", err)
	}
	return server
}

func newTestMux(s *server) *http.ServeMux {
	mux := http.NewServeMux()
	s.routes(mux)
	return mux
}

func postJSON(t *testing.T, mux *http.ServeMux, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(encoded))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", testPublicURL)
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

func cookieValue(t *testing.T, rec *httptest.ResponseRecorder, name string) string {
	t.Helper()
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	t.Fatalf("cookie %q not set", name)
	return ""
}

func decodeAuthUser(t *testing.T, rec *httptest.ResponseRecorder) authResponse {
	t.Helper()
	var body authResponse
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return body
}

func TestAuthFlow(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)

	registerBody := map[string]string{
		"username": "alice",
		"email":    "alice@example.com",
		"password": "securepassword123-long",
	}
	rec := postJSON(t, mux, "/api/v1/auth/register", registerBody)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want 201: %s", rec.Code, rec.Body.String())
	}
	user := decodeAuthUser(t, rec)
	if user.User.Username != "alice" || user.User.Email != "alice@example.com" || user.User.ID == "" {
		t.Fatalf("unexpected register body: %+v", user.User)
	}
	session := cookieValue(t, rec, sessionCookieName)
	csrf := cookieValue(t, rec, csrfCookieName)

	// Duplicate email and username are conflicts.
	if rec := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "alice2", "email": "alice@example.com", "password": "anotherpassword",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate email status = %d, want 409", rec.Code)
	}
	if rec := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "alice", "email": "other@example.com", "password": "anotherpassword",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate username status = %d, want 409", rec.Code)
	}
	if rec := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "alice3", "email": "ALICE@example.com", "password": "anotherpassword",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("case-variant duplicate email status = %d, want 409", rec.Code)
	}
	if rec := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "ALICE", "email": "other2@example.com", "password": "anotherpassword",
	}); rec.Code != http.StatusConflict {
		t.Fatalf("case-variant duplicate username status = %d, want 409", rec.Code)
	}

	// Empty fields match the old InvalidCredentials -> 401 behavior.
	if rec := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "", "email": "x@example.com", "password": "password",
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("empty username status = %d, want 401", rec.Code)
	}

	// Login failures must not distinguish unknown email from bad password.
	if rec := postJSON(t, mux, "/api/v1/auth/login", map[string]string{
		"email": "alice@example.com", "password": "wrongpassword",
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want 401", rec.Code)
	}
	if rec := postJSON(t, mux, "/api/v1/auth/login", map[string]string{
		"email": "nobody@example.com", "password": "securepassword123-long",
	}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unknown email status = %d, want 401", rec.Code)
	}

	login := postJSON(t, mux, "/api/v1/auth/login", map[string]string{
		"email": "alice@example.com", "password": "securepassword123-long",
	})
	if login.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200: %s", login.Code, login.Body.String())
	}
	if got := decodeAuthUser(t, login).User; got.ID != user.User.ID {
		t.Fatalf("login user id = %q, want %q", got.ID, user.User.ID)
	}

	// Browsers and password managers can alter the case or surrounding
	// whitespace of the address; those variants must still sign in.
	for _, variant := range []string{
		"Alice@Example.com",
		"  alice@example.com  ",
	} {
		rec := postJSON(t, mux, "/api/v1/auth/login", map[string]string{
			"email": variant, "password": "securepassword123-long",
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("login with %q status = %d, want 200: %s", variant, rec.Code, rec.Body.String())
		}
	}

	// Password managers often replay the username saved at registration; the
	// sign-in identifier therefore accepts either value, case-insensitively.
	for _, variant := range []string{"alice", "Alice", "  ALICE  "} {
		rec := postJSON(t, mux, "/api/v1/auth/login", map[string]string{
			"email": variant, "password": "securepassword123-long",
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("username login with %q status = %d, want 200: %s", variant, rec.Code, rec.Body.String())
		}
	}

	// GET /me is a safe method: session cookie alone is enough.
	meReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	meRec := httptest.NewRecorder()
	mux.ServeHTTP(meRec, meReq)
	if meRec.Code != http.StatusOK {
		t.Fatalf("me status = %d, want 200: %s", meRec.Code, meRec.Body.String())
	}
	if got := decodeAuthUser(t, meRec).User.Email; got != "alice@example.com" {
		t.Fatalf("me email = %q", got)
	}

	// Logout requires the synchronizer CSRF token.
	if rec := postJSON(t, mux, "/api/v1/auth/logout", nil,
		&http.Cookie{Name: sessionCookieName, Value: session}); rec.Code != http.StatusForbidden {
		t.Fatalf("logout without csrf status = %d, want 403", rec.Code)
	}
	wrongCSRF := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	wrongCSRF.Header.Set("Origin", testPublicURL)
	wrongCSRF.Header.Set("X-CSRF-Token", "wrong")
	wrongCSRF.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	wrongRec := httptest.NewRecorder()
	mux.ServeHTTP(wrongRec, wrongCSRF)
	if wrongRec.Code != http.StatusForbidden {
		t.Fatalf("logout wrong csrf status = %d, want 403", wrongRec.Code)
	}

	logout := httptest.NewRequest(http.MethodPost, "/api/v1/auth/logout", nil)
	logout.Header.Set("Origin", testPublicURL)
	logout.Header.Set("X-CSRF-Token", csrf)
	logout.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	logoutRec := httptest.NewRecorder()
	mux.ServeHTTP(logoutRec, logout)
	if logoutRec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204: %s", logoutRec.Code, logoutRec.Body.String())
	}
	if cleared := logoutRec.Result().Cookies(); len(cleared) != 2 {
		t.Fatalf("logout cookies = %d, want 2", len(cleared))
	}

	// The deleted session is no longer usable.
	meAfter := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	meAfter.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	meAfterRec := httptest.NewRecorder()
	mux.ServeHTTP(meAfterRec, meAfter)
	if meAfterRec.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout status = %d, want 401", meAfterRec.Code)
	}
}

func TestAuthFlowPreservesPasswordBytes(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)

	// Generated passwords can contain mixed case, symbols, and surrounding
	// spaces. Registration and sign-in must both use the exact submitted bytes
	// so the hash matches the value saved by the password manager.
	password := "  MiXeD-CaSe!$%^&*()_+ 42  "
	register := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "exactbytes",
		"email":    "exactbytes@example.com",
		"password": password,
	})
	if register.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want 201: %s", register.Code, register.Body.String())
	}

	login := postJSON(t, mux, "/api/v1/auth/login", map[string]string{
		"email": "exactbytes@example.com", "password": password,
	})
	if login.Code != http.StatusOK {
		t.Fatalf("login with exact password status = %d, want 200: %s", login.Code, login.Body.String())
	}

	for _, variant := range []string{
		strings.TrimSpace(password),
		strings.ToLower(password),
		strings.ToUpper(password),
	} {
		rec := postJSON(t, mux, "/api/v1/auth/login", map[string]string{
			"email": "exactbytes@example.com", "password": variant,
		})
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("login with altered password %q status = %d, want 401", variant, rec.Code)
		}
	}
}

func TestMeRotatesStaleSession(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)

	rec := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "rotator", "email": "rotator@example.com", "password": "password123-long",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d", rec.Code)
	}
	oldSession := cookieValue(t, rec, sessionCookieName)

	if _, err := s.db.Exec(
		`UPDATE sessions SET last_rotated_at = ?`,
		formatDBTime(time.Now().UTC().Add(-8*24*time.Hour)),
	); err != nil {
		t.Fatalf("age session: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: sessionCookieName, Value: oldSession})
	meRec := httptest.NewRecorder()
	mux.ServeHTTP(meRec, req)
	if meRec.Code != http.StatusOK {
		t.Fatalf("me status = %d, want 200", meRec.Code)
	}
	newSession := cookieValue(t, meRec, sessionCookieName)
	if newSession == oldSession {
		t.Fatal("stale session was not rotated")
	}

	// The old token must no longer resolve.
	oldReq := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	oldReq.AddCookie(&http.Cookie{Name: sessionCookieName, Value: oldSession})
	oldRec := httptest.NewRecorder()
	mux.ServeHTTP(oldRec, oldReq)
	if oldRec.Code != http.StatusUnauthorized {
		t.Fatalf("old session status = %d, want 401", oldRec.Code)
	}
}

func TestOriginValidation(t *testing.T) {
	s := newTestServer(t)
	mux := newTestMux(s)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register",
		strings.NewReader(`{"username":"a","email":"a@example.com","password":"password"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("mismatched origin status = %d, want 403", rec.Code)
	}

	missing := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register",
		strings.NewReader(`{"username":"a","email":"a@example.com","password":"password"}`))
	missing.Header.Set("Content-Type", "application/json")
	missingRec := httptest.NewRecorder()
	mux.ServeHTTP(missingRec, missing)
	if missingRec.Code != http.StatusForbidden {
		t.Fatalf("missing origin status = %d, want 403", missingRec.Code)
	}
}

func TestUserID(t *testing.T) {
	t.Setenv("SOURCELAB_PUBLIC_URL", testPublicURL)
	t.Setenv("SOURCELAB_ALLOWED_ORIGINS", testPublicURL)

	s := newTestServer(t)
	mux := newTestMux(s)
	rec := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "principal", "email": "principal@example.com", "password": "password123-long",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d", rec.Code)
	}
	user := decodeAuthUser(t, rec)
	session := cookieValue(t, rec, sessionCookieName)
	csrf := cookieValue(t, rec, csrfCookieName)

	get := httptest.NewRequest(http.MethodGet, "/", nil)
	get.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	id, err := UserID(get, s.db)
	if err != nil {
		t.Fatalf("UserID GET: %v", err)
	}
	if id != user.User.ID {
		t.Fatalf("UserID = %q, want %q", id, user.User.ID)
	}

	// Unsafe requests require CSRF and Origin, like authorize_request did.
	post := httptest.NewRequest(http.MethodPost, "/", nil)
	post.AddCookie(&http.Cookie{Name: sessionCookieName, Value: session})
	if _, err := UserID(post, s.db); err == nil {
		t.Fatal("UserID POST without CSRF should fail")
	}

	post.Header.Set("Origin", testPublicURL)
	post.Header.Set("X-CSRF-Token", csrf)
	if id, err := UserID(post, s.db); err != nil || id != user.User.ID {
		t.Fatalf("UserID POST with CSRF = %q, %v", id, err)
	}
}
