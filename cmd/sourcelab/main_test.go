package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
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

func officialLore(t *testing.T) lore.CLI {
	t.Helper()
	binary := os.Getenv("SOURCELAB_TEST_LORE")
	if binary == "" {
		t.Skip("set SOURCELAB_TEST_LORE to the official Lore executable")
	}
	cli, err := lore.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	return cli
}

func TestLoadConfigAliases(t *testing.T) {
	for _, name := range []string{
		"SOURCELAB_GO_ADDR", "SOURCELAB_API_BIND",
		"SOURCELAB_DATABASE_URL",
		"SOURCELAB_WEB_DIR", "SOURCELAB_STATIC_ASSETS_PATH",
		"SOURCELAB_LORE_REPO_ROOT", "SOURCELAB_REPOSITORY_ROOT", "SOURCELAB_LORE_DATA_ROOT",
		"SOURCELAB_LORE_BIN", "SOURCELAB_LORE_CLI_BINARY",
	} {
		t.Setenv(name, "")
	}

	// Baseline names are accepted when the Go-specific names are absent.
	t.Setenv("SOURCELAB_API_BIND", "0.0.0.0:9090")
	t.Setenv("SOURCELAB_STATIC_ASSETS_PATH", "/srv/web")
	t.Setenv("SOURCELAB_REPOSITORY_ROOT", "/srv/repos")
	t.Setenv("SOURCELAB_LORE_CLI_BINARY", "/usr/local/bin/lore")

	cfg := loadConfig()
	if cfg.bindAddress != "0.0.0.0:9090" {
		t.Errorf("bindAddress = %q", cfg.bindAddress)
	}
	if cfg.databaseURL != defaultDatabaseURL {
		t.Errorf("databaseURL = %q, want default %q", cfg.databaseURL, defaultDatabaseURL)
	}
	if cfg.webDir != "/srv/web" {
		t.Errorf("webDir = %q", cfg.webDir)
	}
	if cfg.repoRoot != "/srv/repos" {
		t.Errorf("repoRoot = %q", cfg.repoRoot)
	}
	if cfg.loreBinary != "/usr/local/bin/lore" {
		t.Errorf("loreBinary = %q", cfg.loreBinary)
	}

	// Go-specific names take precedence when both are present.
	t.Setenv("SOURCELAB_GO_ADDR", "127.0.0.1:7070")
	t.Setenv("SOURCELAB_WEB_DIR", "/go/web")
	t.Setenv("SOURCELAB_LORE_REPO_ROOT", "/go/repos")
	t.Setenv("SOURCELAB_LORE_BIN", "/go/lore")

	cfg = loadConfig()
	if cfg.bindAddress != "127.0.0.1:7070" {
		t.Errorf("bindAddress = %q, want Go alias", cfg.bindAddress)
	}
	if cfg.webDir != "/go/web" {
		t.Errorf("webDir = %q, want Go alias", cfg.webDir)
	}
	if cfg.repoRoot != "/go/repos" {
		t.Errorf("repoRoot = %q, want Go alias", cfg.repoRoot)
	}
	if cfg.loreBinary != "/go/lore" {
		t.Errorf("loreBinary = %q, want Go alias", cfg.loreBinary)
	}
}

func TestRunUnknownCommand(t *testing.T) {
	var stdout, stderr bytes.Buffer
	err := run(context.Background(), []string{"unknown"}, &stdout, &stderr)
	if !errors.Is(err, errUsage) {
		t.Fatalf("run error = %v, want errUsage", err)
	}
}

func TestMigrateCommand(t *testing.T) {
	databasePath := filepath.Join(t.TempDir(), "sourcelab.db")
	t.Setenv("SOURCELAB_DATABASE_URL", "sqlite://"+databasePath)
	cfg := loadConfig()

	if err := cmdMigrate(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	if err := cmdMigrate(context.Background(), cfg); err != nil {
		t.Fatalf("migrate is not idempotent: %v", err)
	}

	db, err := store.Open(context.Background(), cfg.databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	var applied int
	if err := db.QueryRow(`SELECT COUNT(*) FROM "seaql_migrations"`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied == 0 {
		t.Fatal("expected migration ledger rows after migrate")
	}
}

func TestHealthcheckCommand(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "healthy", "version": version})
	}))
	t.Cleanup(healthy.Close)

	var stdout, stderr bytes.Buffer
	cfg := config{bindAddress: strings.TrimPrefix(healthy.URL, "http://")}
	if err := cmdHealthcheck(context.Background(), cfg, &stdout, &stderr); err != nil {
		t.Fatalf("healthcheck error = %v", err)
	}
	if got := stdout.String(); got != "healthy\n" {
		t.Errorf("stdout = %q", got)
	}
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q", stderr.String())
	}

	unhealthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(unhealthy.Close)

	stdout.Reset()
	stderr.Reset()
	cfg = config{bindAddress: strings.TrimPrefix(unhealthy.URL, "http://")}
	err := cmdHealthcheck(context.Background(), cfg, &stdout, &stderr)
	if !errors.Is(err, errUnhealthy) {
		t.Fatalf("healthcheck error = %v, want errUnhealthy", err)
	}
	if !strings.Contains(stderr.String(), "unhealthy: status 503") {
		t.Errorf("stderr = %q", stderr.String())
	}
}

func TestReadyAndDiagnosticsShapeWithOfficialLore(t *testing.T) {
	cli := officialLore(t)
	db, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	h := application(cli, db, "", t.TempDir())

	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("ready status = %d: %s", rr.Code, rr.Body.String())
	}
	var readiness struct {
		Status     string `json:"status"`
		Version    string `json:"version"`
		Components []struct {
			Name    string `json:"name"`
			Status  string `json:"status"`
			Message string `json:"message"`
		} `json:"components"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &readiness); err != nil {
		t.Fatal(err)
	}
	if readiness.Status != "healthy" || readiness.Version != version {
		t.Errorf("unexpected readiness envelope: %s", rr.Body.String())
	}
	if len(readiness.Components) != 1 {
		t.Fatalf("components = %d, want 1: %s", len(readiness.Components), rr.Body.String())
	}
	if got := readiness.Components[0]; got.Name != "database" || got.Status != "ready" || got.Message != "backend=sqlite" {
		t.Errorf("unexpected database component: %+v", got)
	}

	rr = httptest.NewRecorder()
	h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/api/v1/diagnostics", nil))
	if rr.Code != http.StatusOK {
		t.Fatalf("diagnostics status = %d: %s", rr.Code, rr.Body.String())
	}
	var diagnostics struct {
		Version  string `json:"version"`
		Database struct {
			Backend        string `json:"backend"`
			MigrationState string `json:"migration_state"`
			PoolSize       int    `json:"pool_size"`
		} `json:"database"`
		LoreIntegration struct {
			Status  string `json:"status"`
			Message string `json:"message"`
		} `json:"lore_integration"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &diagnostics); err != nil {
		t.Fatal(err)
	}
	if diagnostics.Version != version {
		t.Errorf("version = %q", diagnostics.Version)
	}
	if diagnostics.Database.Backend != "sqlite" {
		t.Errorf("backend = %q", diagnostics.Database.Backend)
	}
	if !strings.HasSuffix(diagnostics.Database.MigrationState, " applied") {
		t.Errorf("migration_state = %q, want \"<n> applied\"", diagnostics.Database.MigrationState)
	}
	if diagnostics.Database.PoolSize != 1 {
		t.Errorf("pool_size = %d, want 1", diagnostics.Database.PoolSize)
	}
	if diagnostics.LoreIntegration.Status != "available" {
		t.Errorf("lore status = %q", diagnostics.LoreIntegration.Status)
	}
	if !strings.Contains(diagnostics.LoreIntegration.Message, "Lore CLI available") {
		t.Errorf("lore message = %q", diagnostics.LoreIntegration.Message)
	}
}
