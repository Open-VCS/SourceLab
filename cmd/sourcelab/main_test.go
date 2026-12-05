package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestRegisterAgainstMigratedSchema(t *testing.T) {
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
	h := application(lore.CLI{}, db, t.TempDir(), t.TempDir())
	r := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register", strings.NewReader(`{"email":"test@example.com","username":"testuser","password":"strong-test-password"}`))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", "http://localhost:8080")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusCreated {
		t.Fatalf("register status = %d: %s", w.Code, w.Body.String())
	}
	me := httptest.NewRequest(http.MethodGet, "/api/v1/auth/me", nil)
	for _, cookie := range w.Result().Cookies() {
		me.AddCookie(cookie)
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, me)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "testuser") {
		t.Fatalf("me status = %d: %s", w.Code, w.Body.String())
	}
}

func TestReadyWithSQLiteAndLore(t *testing.T) {
	binary := os.Getenv("SOURCELAB_TEST_LORE")
	if binary == "" {
		t.Skip("set SOURCELAB_TEST_LORE to the upstream Lore executable")
	}
	cli, err := lore.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRecorder()
	routes(cli, db, "").ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if r.Code != http.StatusOK {
		t.Fatalf("readiness status = %d: %s", r.Code, r.Body.String())
	}
}

func TestWebAndHealth(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>SourceLab</html>"), 0600); err != nil {
		t.Fatal(err)
	}
	h := routes(lore.CLI{}, nil, dir)
	for path, want := range map[string]int{"/health": 200, "/ready": 503, "/dashboard": 200, "/api/v1/missing": 404, "/_app/missing.js": 404} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, path, nil))
		if r.Code != want {
			t.Errorf("%s status = %d, want %d", path, r.Code, want)
		}
		if path == "/health" {
			var body map[string]string
			if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil || body["status"] != "healthy" || body["version"] == "" {
				t.Errorf("unexpected health response: %s", r.Body.String())
			}
		}
	}
}
