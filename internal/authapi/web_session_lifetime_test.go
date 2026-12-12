package authapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"gorm.io/gorm"
)

func validateWebSessionCookies(t *testing.T, rec *httptest.ResponseRecorder, deadline time.Time) {
	t.Helper()
	found := make(map[string]bool)
	for _, c := range rec.Result().Cookies() {
		if c.Name != sessionCookieName && c.Name != csrfCookieName {
			continue
		}
		found[c.Name] = true
		if c.Value == "" || !c.Expires.Equal(deadline.UTC().Truncate(time.Second)) ||
			c.MaxAge <= 0 || time.Duration(c.MaxAge)*time.Second > time.Until(deadline)+2*time.Second {
			t.Fatalf("cookie %s does not match session deadline: expiry=%s max_age=%d", c.Name, c.Expires, c.MaxAge)
		}
	}
	if !found[sessionCookieName] || !found[csrfCookieName] {
		t.Fatal("session and CSRF cookies were not both returned")
	}
}

func TestAbsoluteWebSessionLifetimeAppliesOnNextSignIn(t *testing.T) {
	s := newTestServer(t)
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	s.instanceManager = manager
	mux := newTestMux(s)
	credentials := map[string]string{"username": "lifetime", "email": "lifetime@example.test", "password": "disposable-password"}
	assertStatus := func(rec *httptest.ResponseRecorder, expected int) {
		t.Helper()
		if rec.Code != expected {
			t.Fatalf("status = %d, want %d: %s", rec.Code, expected, rec.Body.String())
		}
	}
	register := postJSON(t, mux, "/api/v1/auth/register", credentials)
	assertStatus(register, http.StatusCreated)
	originalToken := cookieValue(t, register, sessionCookieName)
	original, err := s.findSessionByToken(t.Context(), originalToken)
	if err != nil {
		t.Fatal(err)
	}
	if duration := original.expiresAt.Sub(original.createdAt); duration != 30*24*time.Hour {
		t.Fatalf("default lifetime %s", duration)
	}
	validateWebSessionCookies(t, register, original.expiresAt)

	lore := doLoreRequest(t, mux, http.MethodPost, "/api/v1/auth/lore-tokens", map[string]any{
		"name": "native automation", "scopes": "lore:read", "expires_in_days": 30,
	}, originalToken, cookieValue(t, register, csrfCookieName))
	assertStatus(lore, http.StatusCreated)
	var native createLoreTokenResponse
	if err := json.NewDecoder(lore.Body).Decode(&native); err != nil {
		t.Fatal(err)
	}
	verifyNative := func() {
		t.Helper()
		verifier := LoreTokenVerifier{DB: s.db, Secret: s.cfg.loreJWTSecret}
		if user, err := verifier.Verify(t.Context(), native.Token, "lore:read"); err != nil || user != original.userID {
			t.Fatalf("browser policy invalidated native credential: %v", err)
		}
	}
	verifyNative()
	_, err = manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
		instanceconfig.WebSessionLifetimeKey: json.RawMessage("5"),
	})
	if err != nil {
		t.Fatal(err)
	}
	// Trigger normal rotation of a session established before the policy update.
	if _, err := s.db.Exec("UPDATE sessions SET last_rotated_at = ? WHERE id = ?", formatDBTime(time.Now().Add(-8*24*time.Hour)), original.id); err != nil {
		t.Fatal(err)
	}
	rotated := doLoreRequest(t, mux, http.MethodGet, "/api/v1/auth/me", nil, originalToken, "")
	assertStatus(rotated, http.StatusOK)
	rotatedToken := cookieValue(t, rotated, sessionCookieName)
	if rotatedToken == originalToken {
		t.Fatal("old credentials did not rotate")
	}
	after, err := s.findSessionByToken(t.Context(), rotatedToken)
	if err != nil || !after.expiresAt.Equal(original.expiresAt) {
		t.Fatalf("rotation changed the old session deadline: %v", err)
	}
	validateWebSessionCookies(t, rotated, original.expiresAt)
	assertStatus(doLoreRequest(t, mux, http.MethodGet, "/api/v1/auth/me", nil, originalToken, ""), http.StatusUnauthorized)

	login := postJSON(t, mux, "/api/v1/auth/login", credentials)
	assertStatus(login, http.StatusOK)
	token := cookieValue(t, login, sessionCookieName)
	short, err := s.findSessionByToken(t.Context(), token)
	if err != nil || short.expiresAt.Sub(short.createdAt) != 5*time.Minute {
		t.Fatalf("new login did not adopt the live five-minute lifetime: %v", err)
	}
	validateWebSessionCookies(t, login, short.expiresAt)

	if _, err := s.db.Exec("UPDATE sessions SET expires_at = ? WHERE id = ?", formatDBTime(time.Now().Add(-time.Second)), short.id); err != nil {
		t.Fatal(err)
	}
	assertStatus(doLoreRequest(t, mux, http.MethodGet, "/api/v1/auth/me", nil, token, ""), http.StatusUnauthorized)
	logout := doLoreRequest(t, mux, http.MethodPost, "/api/v1/auth/logout", nil, rotatedToken, cookieValue(t, rotated, csrfCookieName))
	assertStatus(logout, http.StatusNoContent)
	for _, c := range logout.Result().Cookies() {
		if c.Value != "" || c.MaxAge >= 0 {
			t.Fatalf("logout did not clear %s", c.Name)
		}
	}
	assertStatus(doLoreRequest(t, mux, http.MethodGet, "/api/v1/auth/me", nil, rotatedToken, ""), http.StatusUnauthorized)
	verifyNative()
}

func TestPastDeadlineNeverGeneratesNewAuthenticationCookies(t *testing.T) {
	for _, duration := range []time.Duration{-time.Second, 100 * time.Millisecond} {
		rec := httptest.NewRecorder()
		setAuthCookies(rec, config{}, "session", "csrf", time.Now().Add(duration))
		both := rec.Result().Cookies()
		if len(both) != 4 {
			t.Fatalf("want four cookie deletions including legacy, got %d", len(both))
		}
		for _, cookie := range both {
			if cookie.Value != "" || cookie.MaxAge >= 0 {
				t.Fatalf("expired or sub-second deadline renewed %s", cookie.Name)
			}
		}
	}
}

// Lock ordering regression: a login must be able to write its session while
// an administrator's configuration update holds the config lock (its journal
// can in production be waiting for that same database transaction to finish).
func TestPasswordLoginCapturesLifetimeBeforeDatabaseWrites(t *testing.T) {
	s := newTestServer(t)
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	s.instanceManager = manager
	mux := newTestMux(s)
	credentials := map[string]string{"email": "lock-test@example.test", "password": "disposable-password"}
	registered := postJSON(t, mux, "/api/v1/auth/register", map[string]string{
		"username": "lock-test", "email": credentials["email"], "password": credentials["password"],
	})
	if registered.Code != http.StatusCreated {
		t.Fatalf("register fixture: %d", registered.Code)
	}
	beforeWrite, configHeld, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	err = s.orm.Callback().Raw().Before("gorm:raw").Register("test:pause_before_account_lock", func(tx *gorm.DB) {
		if strings.HasPrefix(tx.Statement.SQL.String(), "UPDATE users SET id = id WHERE id =") {
			close(beforeWrite)
			<-configHeld
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	loginDone := make(chan *httptest.ResponseRecorder, 1)
	go func() { loginDone <- postJSON(t, mux, "/api/v1/auth/login", credentials) }()
	select {
	case <-beforeWrite:
	case <-time.After(2 * time.Second):
		close(configHeld)
		t.Fatal("login did not reach its account write")
	}
	revision := manager.Snapshot().Revision
	updateDone := make(chan error, 1)
	go func() {
		_, err := manager.UpdateWithJournal(revision, map[string]json.RawMessage{
			instanceconfig.WebSessionLifetimeKey: json.RawMessage("5"),
		}, func([]string) (func(error), error) {
			close(configHeld)
			<-release
			return nil, nil
		})
		updateDone <- err
	}()
	select {
	case rec := <-loginDone:
		if rec.Code != http.StatusOK {
			t.Errorf("login while the journal held the config lock: %d: %s", rec.Code, rec.Body.String())
		}
	case <-time.After(2 * time.Second):
		t.Error("login waited for the configuration lock while holding the database write transaction")
	}
	unblock()
	if err := <-updateDone; err != nil {
		t.Fatal(err)
	}
}
