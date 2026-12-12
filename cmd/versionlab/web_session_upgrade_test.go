package main

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/lore"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/Open-VCS/VersionLab/internal/websession"
)

func TestWebSessionUpgrade(t *testing.T) {
	ctx := context.Background()
	dbURL := sessionUpgradeDatabase(t)
	t.Setenv("VERSIONLAB_DATABASE_URL", dbURL)
	t.Setenv("VERSIONLAB_PUBLIC_URL", "http://localhost:8080")
	cfg := loadConfig()
	if cfg.databaseURL != dbURL {
		t.Fatal("did not select disposable test database")
	}
	db, err := store.Open(ctx, cfg.databaseURL)
	if err != nil {
		t.Fatal(store.RedactDatabaseError(dbURL, err))
	}
	t.Cleanup(func() { _ = db.Close() })
	if present, _, err := store.SchemaStatus(ctx, db); err != nil || present != 0 {
		t.Fatalf("expected completely fresh fixture (application tables = %d, schema error = %v)", present, err)
	}
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	const userID = "00000000-0000-4000-8000-00000000c001"
	now := time.Now().UTC()
	ts := func(t time.Time) string { return t.Format(time.RFC3339Nano) }
	if _, err := db.Exec(`INSERT INTO users (id, username, email, created_at) VALUES (?, ?, ?, ?)`,
		userID, "session-upgrade", "session-upgrade@example.test", ts(now)); err != nil {
		t.Fatal("insert test account failed")
	}
	token := func(label string) string {
		s := sha256.Sum256([]byte("disposable test fixture:" + label))
		return base64.RawURLEncoding.EncodeToString(s[:])
	}
	seed := func(id int, session, csrf string, expires time.Time) {
		t.Helper()
		if _, err := db.Exec(`INSERT INTO sessions (id,user_id,session_token,csrf_token,created_at,expires_at,last_rotated_at) VALUES (?,?,?,?,?,?,?)`,
			fmt.Sprintf("00000000-0000-4000-8000-%012d", id), userID, session, csrf, ts(now), ts(expires), ts(now)); err != nil {
			t.Fatal("insert test session failed")
		}
	}
	legacy, legacyCSRF := token("legacy"), token("csrf")
	expired := token("expired")
	seed(1, legacy, legacyCSRF, now.Add(time.Hour))
	seed(2, expired, token("expired-csrf"), now.Add(-time.Hour))
	seed(3, token("malformed"), "", now.Add(time.Hour))
	for i := 100; i < 235; i++ {
		seed(i, token(strconv.Itoa(i)), token("csrf"+strconv.Itoa(i)), now.Add(time.Hour))
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := cmdMigrate(ctx, cfg); err != nil {
		t.Fatalf("migration failed: %v", err)
	}
	// This opens and applies the same migration again, like server startup.
	db, err = openMigratedDatabase(ctx, cfg.databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions WHERE session_token LIKE ? AND csrf_token LIKE ?`,
		websession.Prefix+"%", websession.Prefix+"%").Scan(&count); err != nil || count != 137 {
		t.Fatalf("expected 137 digest pairs after rerun; got %d (error = %v)", count, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&count); err != nil || count != 137 {
		t.Fatal("malformed or plaintext session survived")
	}
	var stored, storedCSRF, expiry, rotation string
	if err := db.QueryRow(`SELECT session_token, csrf_token, expires_at, last_rotated_at FROM sessions WHERE id = ?`,
		"00000000-0000-4000-8000-000000000001").Scan(&stored, &storedCSRF, &expiry, &rotation); err != nil ||
		stored != websession.IDDigest(legacy) || storedCSRF != websession.CSRFDigest(legacyCSRF) ||
		expiry != ts(now.Add(time.Hour)) || rotation != ts(now) {
		t.Fatal("migration did not preserve the original token mapping and timestamps")
	}

	server := httptest.NewServer(application(lore.CLI{}, db, "", t.TempDir()))
	defer server.Close()
	client := &http.Client{Timeout: 5 * time.Second}
	hit := func(method, path, raw, csrf string, want int) []*http.Cookie {
		t.Helper()
		r, err := http.NewRequest(method, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.AddCookie(&http.Cookie{Name: "versionlab_session", Value: raw})
		r.Header.Set("Origin", "http://localhost:8080")
		r.Header.Set("X-CSRF-Token", csrf)
		response, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		if response.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, response.StatusCode, want)
		}
		return response.Cookies()
	}
	me, logout := "/api/v1/auth/me", "/api/v1/auth/logout"
	hit(http.MethodGet, me, legacy, "", http.StatusOK)
	hit(http.MethodGet, me, stored, "", http.StatusUnauthorized)
	hit(http.MethodGet, me, expired, "", http.StatusUnauthorized)
	hit(http.MethodPost, logout, legacy, storedCSRF, http.StatusForbidden)
	if _, err := db.Exec(`UPDATE sessions SET last_rotated_at = ? WHERE session_token = ?`, ts(now.Add(-14*24*time.Hour)), stored); err != nil {
		t.Fatal("could not age session for rotation check")
	}
	rotated := map[string]string{}
	for _, cookie := range hit(http.MethodGet, me, legacy, "", http.StatusOK) {
		rotated[cookie.Name] = cookie.Value
	}
	newSession, newCSRF := rotated["versionlab_session"], rotated["versionlab_csrf"]
	if !websession.ValidRaw(newSession) || !websession.ValidRaw(newCSRF) || newSession == legacy || newCSRF == legacyCSRF {
		t.Fatal("rotation did not issue fresh raw browser cookies")
	}
	if err := db.QueryRow(`SELECT session_token, csrf_token FROM sessions WHERE id = ?`, "00000000-0000-4000-8000-000000000001").
		Scan(&stored, &storedCSRF); err != nil || stored != websession.IDDigest(newSession) || storedCSRF != websession.CSRFDigest(newCSRF) {
		t.Fatal("rotation did not persist only fresh digest values")
	}
	hit(http.MethodGet, me, legacy, "", http.StatusUnauthorized)
	hit(http.MethodPost, logout, newSession, legacyCSRF, http.StatusForbidden)
	hit(http.MethodPost, logout, newSession, newCSRF, http.StatusNoContent)
	hit(http.MethodGet, me, newSession, "", http.StatusUnauthorized)
}

func sessionUpgradeDatabase(t *testing.T) string {
	t.Helper()
	engine := os.Getenv("VERSIONLAB_TEST_SESSION_DATABASE_ENGINE")
	if engine == "" || engine == "sqlite" {
		return "sqlite://" + filepath.Join(t.TempDir(), "versionlab.db")
	}
	// Optional real-engine regression. No arbitrary host or credential input.
	if engine != "postgres" && engine != "mysql" && engine != "mariadb" {
		t.Fatal("expected a supported disposable database engine")
	}
	port, err := strconv.ParseUint(os.Getenv("VERSIONLAB_TEST_SESSION_DATABASE_PORT"), 10, 16)
	if err != nil || port < 1024 {
		t.Fatal("expected a disposable loopback service port")
	}
	u := url.URL{Scheme: engine, User: url.UserPassword("versionlab_test", "versionlab_test"), Host: fmt.Sprintf("127.0.0.1:%d", port), Path: "/versionlab_session_ci"}
	if engine == "postgres" {
		u.RawQuery = "sslmode=disable"
	} else {
		u.RawQuery = "charset=utf8mb4&timeout=5s"
	}
	return u.String()
}
