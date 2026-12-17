package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/internaltls"
	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/loreserver"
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

func TestAdminRoutesWiredAndFirstUserIsAdmin(t *testing.T) {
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
	h := application(lore.CLI{}, db, "", t.TempDir())

	register := httptest.NewRequest(
		http.MethodPost,
		"/api/v1/auth/register",
		strings.NewReader(`{"email":"admin@example.com","username":"admin","password":"strong-test-password"}`),
	)
	register.Header.Set("Content-Type", "application/json")
	register.Header.Set("Origin", "http://localhost:8080")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, register)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register status = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		User struct {
			IsAdmin bool `json:"is_admin"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode register response: %v", err)
	}
	if !created.User.IsAdmin {
		t.Fatal("first registered user was not promoted to administrator")
	}

	cookies := rec.Result().Cookies()
	settingsRequest := httptest.NewRequest(http.MethodGet, "/api/v1/admin/settings", nil)
	for _, cookie := range cookies {
		settingsRequest.AddCookie(cookie)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, settingsRequest)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin settings status = %d: %s", rec.Code, rec.Body.String())
	}

	statsRequest := httptest.NewRequest(http.MethodGet, "/api/v1/admin/stats", nil)
	for _, cookie := range cookies {
		statsRequest.AddCookie(cookie)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, statsRequest)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin stats status = %d: %s", rec.Code, rec.Body.String())
	}
	var stats struct {
		Users    int64 `json:"users"`
		Database struct {
			Backend string `json:"backend"`
		} `json:"database"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.Users != 1 || stats.Database.Backend != "sqlite" {
		t.Fatalf("stats = %+v", stats)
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
	for path, want := range map[string]int{"/health": 200, "/ready": 503, "/dashboard": 200, "/testing": 200, "/testing/.sourcelab": 200, "/testing/.sourcelab-private": 200, "/testing/missing.js": 404, "/api/v1/missing": 404, "/_app/missing.js": 404} {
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

func TestByPathRouteGatePreservesAuthorization(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}

	const (
		ownerID = "00000000-0000-4000-8000-00000000a001"
		orgID   = "00000000-0000-4000-8000-00000000a002"
		project = "00000000-0000-4000-8000-00000000a003"
		public  = "00000000-0000-4000-8000-00000000a004"
		private = "00000000-0000-4000-8000-00000000a005"
	)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, ?, ?, '', ?)`,
			[]any{ownerID, "owner", "owner@example.com", now}},
		{`INSERT INTO teams (id, slug, name, created_at) VALUES (?, ?, ?, ?)`,
			[]any{orgID, "gate-org", "Gate Org", now}},
		{`INSERT INTO projects (id, team_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`,
			[]any{project, orgID, "gate-project", "Gate Project", now}},
		{`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, lore_remote_name, provisioning_state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, 'active', ?)`,
			[]any{public, project, "00000000-0000-4000-8000-00000000a006", ownerID, "public-repo", "public", "owner/public-repo", now}},
		{`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, lore_remote_name, provisioning_state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, 'active', ?)`,
			[]any{private, project, "00000000-0000-4000-8000-00000000a007", ownerID, "private-repo", "private", "owner/private-repo", now}},
	} {
		if _, err := db.Exec(statement.query, statement.args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	h := application(lore.CLI{}, db, "", t.TempDir())
	requests := []struct {
		path string
		want int
	}{
		// The literal by-path route is public for public repositories.
		{"/api/v1/repos/by-path/owner/public-repo", http.StatusOK},
		// Private repositories stay concealed from anonymous callers.
		{"/api/v1/repos/by-path/owner/private-repo", http.StatusNotFound},
		// Extra segments must not fall through to an issue or repository route.
		{"/api/v1/repos/by-path/owner/public-repo/issues", http.StatusNotFound},
		// The issue mux still handles normal repository IDs, including
		// anonymous reads of public repositories.
		{"/api/v1/repos/" + public + "/issues", http.StatusOK},
		{"/api/v1/repos/" + private + "/issues", http.StatusNotFound},
	}
	for _, request := range requests {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, request.path, nil))
		if rec.Code != request.want {
			t.Fatalf("%s status = %d, want %d: %s", request.path, rec.Code, request.want, rec.Body.String())
		}
	}
}

func TestDiagnosticsRequiresAuthentication(t *testing.T) {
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
	setRequireAuthentication(t, db, true)
	h := application(lore.CLI{}, db, "", t.TempDir())

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/diagnostics", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous diagnostics = %d, want 401: %s", rec.Code, rec.Body.String())
	}

	register := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register",
		strings.NewReader(`{"email":"diagnostics@example.com","username":"diagnostics","password":"strong-test-password"}`))
	register.Header.Set("Content-Type", "application/json")
	register.Header.Set("Origin", "http://localhost:8080")
	registerRec := httptest.NewRecorder()
	h.ServeHTTP(registerRec, register)
	if registerRec.Code != http.StatusCreated {
		t.Fatalf("register = %d: %s", registerRec.Code, registerRec.Body.String())
	}

	rec = httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/v1/diagnostics", nil)
	for _, cookie := range registerRec.Result().Cookies() {
		request.AddCookie(cookie)
	}
	h.ServeHTTP(rec, request)
	if rec.Code != http.StatusOK {
		t.Fatalf("authenticated diagnostics = %d: %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Database struct {
			Backend string `json:"backend"`
		} `json:"database"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Database.Backend != "sqlite" {
		t.Fatalf("backend = %q, want sqlite", body.Database.Backend)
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

	present, total, err := store.SchemaStatus(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	if total == 0 || present != total {
		t.Fatalf("schema tables = %d/%d after migrate", present, total)
	}
}

func TestHealthcheckCommand(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpjson.WriteJSON(w, http.StatusOK, map[string]string{"status": "healthy", "version": version})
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
	t.Setenv("SOURCELAB_PUBLIC_URL", "http://localhost:8080")
	cli := officialLore(t)
	db, err := store.Open(context.Background(), "sqlite::memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	setRequireAuthentication(t, db, true)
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
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous diagnostics status = %d, want 401", rr.Code)
	}

	register := httptest.NewRequest(http.MethodPost, "/api/v1/auth/register",
		strings.NewReader(`{"email":"diagnostics@example.com","username":"diagnostics","password":"strong-test-password"}`))
	register.Header.Set("Content-Type", "application/json")
	register.Header.Set("Origin", "http://localhost:8080")
	registerRec := httptest.NewRecorder()
	h.ServeHTTP(registerRec, register)
	if registerRec.Code != http.StatusCreated {
		t.Fatalf("register status = %d: %s", registerRec.Code, registerRec.Body.String())
	}

	rr = httptest.NewRecorder()
	diagnosticsRequest := httptest.NewRequest(http.MethodGet, "/api/v1/diagnostics", nil)
	for _, cookie := range registerRec.Result().Cookies() {
		diagnosticsRequest.AddCookie(cookie)
	}
	h.ServeHTTP(rr, diagnosticsRequest)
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
	if !strings.HasSuffix(diagnostics.Database.MigrationState, " tables") {
		t.Errorf("migration_state = %q, want \"<n>/<total> tables\"", diagnostics.Database.MigrationState)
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

func TestOfficialServeLifecycleAndAuthenticatedReadiness(t *testing.T) {
	loreServer := os.Getenv("SOURCELAB_TEST_LORESERVER")
	loreCLI := os.Getenv("SOURCELAB_TEST_LORE")
	if loreServer == "" || loreCLI == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER and SOURCELAB_TEST_LORE to official v0.15.0 binaries")
	}

	root := t.TempDir()
	const metricsToken = "e2e_scrape_secret_only_123456789012"
	metricsAddr := fmt.Sprintf("127.0.0.1:%d", freePort(t))
	t.Setenv("SOURCELAB_METRICS_BIND_ADDRESS", metricsAddr)
	t.Setenv("SOURCELAB_METRICS_TOKEN", metricsToken)
	publicPort := freePort(t)
	healthPort := freePort(t)
	t.Setenv("SOURCELAB_LORE_SERVER_BINARY", loreServer)
	t.Setenv("SOURCELAB_LORE_DATA_ROOT", filepath.Join(root, "lore"))
	t.Setenv("SOURCELAB_LORE_BIND_HOST", "127.0.0.1")
	t.Setenv("SOURCELAB_LORE_PORT", fmt.Sprint(publicPort))
	t.Setenv("SOURCELAB_LORE_HEALTH_PORT", fmt.Sprint(healthPort))
	t.Setenv("SOURCELAB_LORE_EXPECTED_VERSION", loreserver.DefaultExpectedVersion)
	t.Setenv("SOURCELAB_LORE_AUTH_ISSUER", "")
	t.Setenv("SOURCELAB_LORE_AUTH_URL", "")
	t.Setenv("SOURCELAB_LORE_AUTH_JWKS_URL", "")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := loadConfig()
	cfg.loreBinary = loreCLI
	cfg.databaseURL = "sqlite://" + filepath.Join(root, "sourcelab.db")
	cfg.bindAddress = listener.Addr().String()
	// Advertised auth endpoints default to the public URL. Use the real test
	// listener instead of a documentation hostname so the child can fetch
	// JWKS and call UrcAuthApi.
	cfg.publicURL = "http://" + listener.Addr().String()
	cfg.loreAudience = []string{"lore"}

	ctx, cancel := context.WithCancel(context.Background())
	var waitOnce sync.Once
	var serveErr error
	var serveLog lockedBuffer
	result := make(chan error, 1)
	go func() {
		result <- serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: &serveLog, listener: listener})
	}()
	waitServe := func() error {
		cancel()
		waitOnce.Do(func() {
			select {
			case serveErr = <-result:
			case <-time.After(60 * time.Second):
				serveErr = errors.New("serve did not stop within 60s")
			}
		})
		return serveErr
	}
	t.Cleanup(func() {
		if err := waitServe(); err != nil {
			t.Errorf("serve cleanup: %v", err)
		}
	})

	baseURL := "http://" + listener.Addr().String()
	deadline := time.Now().Add(60 * time.Second)
	var body string
	for {
		response, err := http.Get(baseURL + "/ready")
		if err == nil {
			data, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			body = string(data)
			if response.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("readiness never became healthy: %s\nloreserver output:\n%s", body, serveLog.String())
		}
		time.Sleep(100 * time.Millisecond)
	}
	var readiness struct {
		Status     string `json:"status"`
		Components []struct {
			Name    string `json:"name"`
			Status  string `json:"status"`
			Message string `json:"message"`
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(body), &readiness); err != nil {
		t.Fatal(err)
	}
	if readiness.Status != "healthy" || len(readiness.Components) != 2 {
		t.Fatalf("readiness = %s", body)
	}
	if readiness.Components[1].Name != "lore" || readiness.Components[1].Status != "ready" ||
		!strings.Contains(readiness.Components[1].Message, "version="+loreserver.DefaultExpectedVersion) {
		t.Fatalf("lore component = %+v", readiness.Components[1])
	}

	jwks, err := http.Get(baseURL + "/.well-known/jwks.json")
	if err != nil {
		t.Fatal(err)
	}
	jwksBody, _ := io.ReadAll(jwks.Body)
	_ = jwks.Body.Close()
	if jwks.StatusCode != http.StatusOK || !strings.Contains(string(jwksBody), `"kty":"RSA"`) {
		t.Fatalf("JWKS status=%d body=%s", jwks.StatusCode, jwksBody)
	}

	// No unauthenticated fallback: a tokenless RPC to a partition-scoped
	// service must be refused. Without [server.auth] Lore would reach the
	// handler and answer InvalidArgument instead.
	status, message, err := callLoreRPC(context.Background(), fmt.Sprintf("127.0.0.1:%d", publicPort), "/urc.rpc.StorageService/Ping", "")
	if err != nil {
		t.Fatal(err)
	}
	if status == 3 {
		t.Fatalf("Lore accepted a tokenless RPC (status %d %s); auth is not enforced", status, message)
	}
	if status != 7 && status != 16 {
		t.Fatalf("tokenless RPC status = %d %s, want PermissionDenied/Unauthenticated", status, message)
	}

	scrape := func(target, token string, want int) string {
		t.Helper()
		r, err := http.NewRequest(http.MethodGet, target, nil)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		client := &http.Client{Timeout: 5 * time.Second}
		reply, err := client.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer reply.Body.Close()
		content, err := io.ReadAll(reply.Body)
		if err != nil || reply.StatusCode != want {
			t.Fatalf("HTTP status = %d, want %d, read error = %v", reply.StatusCode, want, err)
		}
		return string(content)
	}
	scrape(baseURL+"/metrics", metricsToken, http.StatusNotFound)
	scrape(baseURL+"/api/v1/admin/settings", metricsToken, http.StatusUnauthorized)
	scrape("http://"+metricsAddr+"/metrics", "", http.StatusUnauthorized)
	sample := scrape("http://"+metricsAddr+"/metrics", metricsToken, http.StatusOK)
	for _, metric := range []string{
		`sourcelab_http_requests_total{status_class="4xx"} 2`,
		`sourcelab_readiness_checks_total{dependency="database",result="ready"}`,
		`sourcelab_readiness_checks_total{dependency="lore",result="ready"}`,
	} {
		if !strings.Contains(sample, metric) {
			t.Errorf("scrape missing %q", metric)
		}
	}
	if strings.Contains(sample, metricsToken) || strings.Contains(sample, baseURL) ||
		strings.Contains(sample, metricsAddr) || strings.Contains(serveLog.String(), metricsToken) {
		t.Fatal("credential or deployment detail exposed")
	}

	if err := waitServe(); err != nil {
		t.Fatalf("serve: %v", err)
	}
}

// Keep previously issued ports distinct within this test process, even after
// closing the probes so that the real subprocesses can bind them.
var integrationPorts = struct {
	sync.Mutex
	used map[int]struct{}
}{used: make(map[int]struct{})}

// Stock Lore opens its own sockets, so the probe must release them before
// the subprocess can bind. On Linux keep those candidates out of the kernel's
// automatic source-port range so concurrent loopback clients don't take them
// during the handoff. Other platforms retain the kernel-assigned probe.
var integrationLinuxEphemeralPorts = sync.OnceValue(func() [2]int {
	if runtime.GOOS != "linux" {
		return [2]int{}
	}
	var first, last int
	raw, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range")
	if err != nil {
		return [2]int{}
	}
	if _, err := fmt.Sscan(string(raw), &first, &last); err != nil || first < 1 || first > last || last > 65535 {
		return [2]int{}
	}
	return [2]int{first, last}
})

func integrationProbePort(ephemeral [2]int) int {
	if ephemeral[0] == 0 {
		return 0
	}
	const firstUnprivileged, pastLastPort = 1024, 65536
	below := max(0, ephemeral[0]-firstUnprivileged)
	startAbove := max(firstUnprivileged, ephemeral[1]+1)
	count := below + pastLastPort - startAbove
	if count == 0 {
		return 0
	}
	if offset := rand.IntN(count); offset < below {
		return firstUnprivileged + offset
	} else {
		return startAbove + offset - below
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	integrationPorts.Lock()
	defer integrationPorts.Unlock()
	ephemeral := integrationLinuxEphemeralPorts()
	for attempt := 0; attempt < 64; attempt++ {
		port := integrationProbePort(ephemeral)
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port})
		if err != nil {
			if port != 0 && errors.Is(err, syscall.EADDRINUSE) {
				continue
			}
			t.Fatal(err)
		}
		addr := listener.Addr().(*net.TCPAddr)
		if _, used := integrationPorts.used[addr.Port]; !used {
			// Official Lore binds both gRPC (TCP) and QUIC (UDP) on the
			// public port. Probe UDP while the TCP port is still held.
			packet, err := net.ListenUDP("udp4", &net.UDPAddr{IP: addr.IP, Port: addr.Port})
			if err == nil {
				integrationPorts.used[addr.Port] = struct{}{}
				_ = packet.Close()
				_ = listener.Close()
				return addr.Port
			}
		}
		_ = listener.Close()
	}
	t.Fatal("could not find a unique loopback port available for TCP and UDP")
	return 0
}

func TestIntegrationPortsAreDistinctAndReleased(t *testing.T) {
	const assigned = 32
	seen := make(map[int]bool, assigned)
	for range assigned {
		port := freePort(t)
		if seen[port] {
			t.Fatalf("port %d was returned twice", port)
		}
		seen[port] = true
		loopback := net.IPv4(127, 0, 0, 1)
		listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: loopback, Port: port})
		if err != nil {
			t.Fatalf("TCP port %d not released: %v", port, err)
		}
		packet, err := net.ListenUDP("udp4", &net.UDPAddr{IP: loopback, Port: port})
		_ = listener.Close()
		if err != nil {
			t.Fatalf("UDP port %d not released: %v", port, err)
		}
		_ = packet.Close()
	}
}

func TestOfficialServeUnexpectedChildExit(t *testing.T) {
	loreServer := os.Getenv("SOURCELAB_TEST_LORESERVER")
	loreCLI := os.Getenv("SOURCELAB_TEST_LORE")
	if loreServer == "" || loreCLI == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER and SOURCELAB_TEST_LORE to official v0.15.0 binaries")
	}
	root := t.TempDir()
	t.Setenv("SOURCELAB_LORE_SERVER_BINARY", loreServer)
	t.Setenv("SOURCELAB_LORE_DATA_ROOT", filepath.Join(root, "lore"))
	t.Setenv("SOURCELAB_LORE_BIND_HOST", "127.0.0.1")
	t.Setenv("SOURCELAB_LORE_PORT", fmt.Sprint(freePort(t)))
	t.Setenv("SOURCELAB_LORE_HEALTH_PORT", fmt.Sprint(freePort(t)))
	t.Setenv("SOURCELAB_LORE_EXPECTED_VERSION", loreserver.DefaultExpectedVersion)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg := loadConfig()
	cfg.loreBinary = loreCLI
	cfg.databaseURL = "sqlite://" + filepath.Join(root, "sourcelab.db")
	cfg.bindAddress = listener.Addr().String()
	cfg.publicURL = "http://" + listener.Addr().String()
	cfg.loreAudience = []string{"lore"}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: io.Discard, listener: listener})
	}()
	baseURL := "http://" + listener.Addr().String()
	deadline := time.Now().Add(30 * time.Second)
	for {
		response, err := http.Get(baseURL + "/ready")
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("readiness never became healthy")
		}
		time.Sleep(50 * time.Millisecond)
	}
	pid := findLorePID(t, root)
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-result:
		if err == nil || !strings.Contains(err.Error(), "Lore child exited unexpectedly") {
			t.Fatalf("serve error = %v, want unexpected child exit", err)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("serve did not notice the child exit")
	}
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func findLorePID(t *testing.T, marker string) int {
	t.Helper()
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil {
			continue
		}
		args := strings.Split(string(data), "\x00")
		if len(args) == 0 || !strings.Contains(args[0], "loreserver") {
			continue
		}
		for _, arg := range args {
			if strings.Contains(arg, marker) {
				var pid int
				if _, err := fmt.Sscan(entry.Name(), &pid); err == nil {
					return pid
				}
			}
		}
	}
	t.Fatalf("could not find loreserver child for %s", marker)
	return 0
}

func TestMain(m *testing.M) {
	// Keep generated signing keys out of the source tree; tests that start the
	// real server derive their default key path from SOURCELAB_DATA_DIR.
	if os.Getenv("SOURCELAB_DATA_DIR") == "" {
		dir, err := os.MkdirTemp("", "sourcelab-test-data-")
		if err != nil {
			panic(err)
		}
		if err := os.Setenv("SOURCELAB_DATA_DIR", dir); err != nil {
			panic(err)
		}
		code := m.Run()
		_ = os.RemoveAll(dir)
		os.Exit(code)
	}
	os.Exit(m.Run())
}

func TestLoadSigningKeyPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keys", "signing-key.pem")
	cfg := config{loreSigningKeyFile: path}

	first, err := loadSigningKey(cfg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := loadSigningKey(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) == 0 || !bytes.Equal(first, second) {
		t.Fatal("signing key changed between calls")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %o, want 600", info.Mode().Perm())
	}
	block, _ := pem.Decode(first)
	if block == nil {
		t.Fatal("key is not PEM encoded")
	}
	if _, err := x509.ParsePKCS8PrivateKey(block.Bytes); err != nil {
		t.Fatalf("key is not PKCS#8: %v", err)
	}
}

func TestOfficialNativeManagedTokenClonePushAndDeniedAccess(t *testing.T) {
	loreServer := os.Getenv("SOURCELAB_TEST_LORESERVER")
	loreCLI := os.Getenv("SOURCELAB_TEST_LORE")
	if loreServer == "" || loreCLI == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER and SOURCELAB_TEST_LORE to official v0.15.0 binaries")
	}

	const (
		ownerID      = "11111111-1111-1111-1111-111111111111"
		outsiderID   = "22222222-2222-2222-2222-222222222222"
		loreID       = "0123456789abcdef0123456789abcdef"
		legacySecret = "native-integration-secret"
	)
	root := t.TempDir()
	dbPath := filepath.Join(root, "sourcelab.db")
	seedNativeFixtures(t, dbPath, ownerID, outsiderID, loreID)

	lorePort := freePort(t)
	healthPort := freePort(t)
	t.Setenv("SOURCELAB_LORE_SERVER_BINARY", loreServer)
	t.Setenv("SOURCELAB_LORE_DATA_ROOT", filepath.Join(root, "lore"))
	t.Setenv("SOURCELAB_LORE_BIND_HOST", "127.0.0.1")
	t.Setenv("SOURCELAB_LORE_PORT", fmt.Sprint(lorePort))
	t.Setenv("SOURCELAB_LORE_HEALTH_PORT", fmt.Sprint(healthPort))
	t.Setenv("SOURCELAB_LORE_EXPECTED_VERSION", loreserver.DefaultExpectedVersion)
	t.Setenv("SOURCELAB_LORE_JWT_SECRET", legacySecret)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	authURL := "http://" + listener.Addr().String()
	cfg := loadConfig()
	cfg.loreBinary = loreCLI
	cfg.databaseURL = "sqlite://" + dbPath
	cfg.bindAddress = listener.Addr().String()
	cfg.publicURL = authURL
	cfg.loreAudience = []string{"lore"}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: io.Discard, listener: listener})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-result:
		case <-time.After(60 * time.Second):
			t.Error("serve did not stop")
		}
	})
	waitHTTPReady(t, authURL+"/ready")

	remote := fmt.Sprintf("lore://127.0.0.1:%d/%s", lorePort, "native-e2e")
	ownerHome := filepath.Join(root, "owner-home")
	loginNativeGrpc(t, loreCLI, root, ownerHome, authURL, remote,
		managedLegacyToken(legacySecret, ownerID, "owner", "jti-owner"))
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustRunLore(t, loreCLI, work, ownerHome, "--auth-mode", "grpc", "repository", "create", "--id", loreID, remote)
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("managed token push\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunLore(t, loreCLI, work, ownerHome, "--repository", work, "stage", "--scan", ".")
	mustRunLore(t, loreCLI, work, ownerHome, "--repository", work, "commit", "initial")
	mustRunLore(t, loreCLI, work, ownerHome, "--auth-mode", "grpc", "--repository", work, "push")

	clone := filepath.Join(root, "clone")
	mustRunLore(t, loreCLI, root, ownerHome, "--auth-mode", "grpc", "clone", remote, clone)
	content, err := os.ReadFile(filepath.Join(clone, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "managed token push\n" {
		t.Fatalf("cloned content = %q", content)
	}

	outsiderHome := filepath.Join(root, "outsider-home")
	loginNativeGrpc(t, loreCLI, root, outsiderHome, authURL, remote,
		managedLegacyToken(legacySecret, outsiderID, "outsider", "jti-outsider"))
	output, err := runLoreCommand(loreCLI, root, outsiderHome, "--auth-mode", "grpc", "clone", remote, filepath.Join(root, "denied"))
	if err == nil {
		t.Fatal("outsider clone unexpectedly succeeded")
	}
	lower := strings.ToLower(output)
	if !strings.Contains(lower, "permission") && !strings.Contains(lower, "denied") &&
		!strings.Contains(lower, "not allowed") && !strings.Contains(lower, "authorization") &&
		!strings.Contains(lower, "not found") {
		t.Fatalf("outsider clone failed without an authorization denial:\n%s", output)
	}
}

func seedNativeFixtures(t *testing.T, databasePath, ownerID, outsiderID, loreID string) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	stamp := now.Format(time.RFC3339Nano)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(ctx, query, args...); err != nil {
			t.Fatalf("seed fixture: %v\n%s", err, query)
		}
	}
	exec(`INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, ?, ?, '', ?)`,
		ownerID, "owner", "owner@example.com", stamp)
	exec(`INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, ?, ?, '', ?)`,
		outsiderID, "outsider", "outsider@example.com", stamp)
	exec(`INSERT INTO teams (id, slug, name, created_at) VALUES (?, ?, ?, ?)`,
		"33333333-3333-3333-3333-333333333333", "org", "Org", stamp)
	exec(`INSERT INTO projects (id, team_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`,
		"44444444-4444-4444-4444-444444444444", "33333333-3333-3333-3333-333333333333", "project", "Project", stamp)
	exec(`INSERT INTO repositories
		(id, project_id, storage_id, owner_id, slug, visibility, lore_repository_id, lore_remote_name, provisioning_state, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'active', ?)`,
		"55555555-5555-5555-5555-555555555555", "44444444-4444-4444-4444-444444444444",
		"66666666-6666-6666-6666-666666666666", ownerID, "native-e2e", "private",
		loreID, "owner/native-e2e", stamp)
	for _, token := range []struct {
		id, user, jti string
	}{{ownerID, ownerID, "jti-owner"}, {outsiderID, outsiderID, "jti-outsider"}} {
		exec(`INSERT INTO lore_tokens (id, user_id, name, jti, scopes, created_at, expires_at, revoked_at, last_used_at)
			VALUES (?, ?, ?, ?, 'lore:read lore:write', ?, ?, NULL, NULL)`,
			token.id, token.user, token.jti+"-row", token.jti, stamp, now.Add(time.Hour).Format(time.RFC3339Nano))
	}
}

func managedLegacyToken(secret, userID, username, jti string) string {
	now := time.Now().UTC()
	header := `{"alg":"HS256","typ":"JWT","kid":"sourcelab"}`
	payload, _ := json.Marshal(map[string]any{
		"sub": userID, "aud": []string{"lore"}, "iss": "sourcelab",
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "jti": jti,
		"scope": "lore:read lore:write", "name": username,
		"username": username, "preferred_username": username,
	})
	encode := base64.RawURLEncoding.EncodeToString
	signingInput := encode([]byte(header)) + "." + encode(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(signingInput))
	return signingInput + "." + encode(mac.Sum(nil))
}

// loginNativeGrpc logs in through the loopback gRPC auth service. It is used by
// the managed-token test that deliberately exercises the online auth path.
func loginNativeGrpc(t *testing.T, binary, dir, home, authURL, remote, token string) {
	t.Helper()
	mustRunLore(t, binary, dir, home, "auth", "login", remote,
		"--token", token, "--token-type", "api-key",
		"--auth-url", authURL, "--no-browser", "--non-interactive")
}

// loginNativeToken stores a SourceLab-issued JWT as a Lore token without
// contacting an exchange endpoint. This is the normal native login path.
func loginNativeToken(t *testing.T, binary, dir, home, remote, token string) {
	t.Helper()
	mustRunLore(t, binary, dir, home, "auth", "login", remote,
		"--token", token, "--token-type", "lore", "--no-browser", "--non-interactive")
}

func mustRunLore(t *testing.T, binary, dir, home string, args ...string) {
	t.Helper()
	if output, err := runLoreCommand(binary, dir, home, args...); err != nil {
		t.Fatalf("lore %s: %v\n%s", strings.Join(args, " "), err, output)
	}
}

func runLoreCommand(binary, dir, home string, args ...string) (string, error) {
	command := exec.Command(binary, args...)
	command.Dir = dir
	// Start from the test process environment but clear ambient Lore
	// credentials so a developer shell can never satisfy a login the test is
	// meant to prove.
	command.Env = append(os.Environ(),
		"LORE_ACCESS_TOKEN=",
		"LORE_TOKEN=",
		"HOME="+home,
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_DATA_HOME="+filepath.Join(home, ".local", "share"),
	)
	output, err := command.CombinedOutput()
	return string(output), err
}

func waitHTTPReady(t *testing.T, endpoint string) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		response, err := http.Get(endpoint)
		if err == nil {
			_ = response.Body.Close()
			if response.StatusCode == http.StatusOK {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("service never became ready")
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func TestOfficialHTTPCreateNativeClonePushWebReadAndDeniedOutsider(t *testing.T) {
	t.Run("loopback HTTP", func(t *testing.T) { testOfficialRepositoryOperations(t, "") })
	t.Run("internal HTTPS auto", func(t *testing.T) { testOfficialRepositoryOperations(t, "auto") })
	t.Run("internal HTTPS manual", func(t *testing.T) { testOfficialRepositoryOperations(t, "manual") })
}

func testOfficialRepositoryOperations(t *testing.T, internalMode string) {
	loreServer := os.Getenv("SOURCELAB_TEST_LORESERVER")
	loreCLI := os.Getenv("SOURCELAB_TEST_LORE")
	if loreServer == "" || loreCLI == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER and SOURCELAB_TEST_LORE to official v0.15.0 binaries")
	}

	const (
		orgID        = "33333333-3333-3333-3333-333333333333"
		projectID    = "44444444-4444-4444-4444-444444444444"
		legacySecret = "http-native-integration-secret"
	)
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg-config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "xdg-data"))
	dbPath := filepath.Join(root, "sourcelab.db")
	seedOrgProject(t, dbPath, orgID, projectID)

	lorePort := freePort(t)
	healthPort := freePort(t)
	t.Setenv("SOURCELAB_LORE_SERVER_BINARY", loreServer)
	t.Setenv("SOURCELAB_LORE_DATA_ROOT", filepath.Join(root, "lore"))
	t.Setenv("SOURCELAB_LORE_BIND_HOST", "127.0.0.1")
	t.Setenv("SOURCELAB_LORE_PORT", fmt.Sprint(lorePort))
	t.Setenv("SOURCELAB_LORE_HEALTH_PORT", fmt.Sprint(healthPort))
	t.Setenv("SOURCELAB_LORE_EXPECTED_VERSION", loreserver.DefaultExpectedVersion)
	t.Setenv("SOURCELAB_LORE_JWT_SECRET", legacySecret)
	t.Setenv("SOURCELAB_LORE_AUTH_URL", "")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	baseURL := fmt.Sprintf("http://localhost:%d", listener.Addr().(*net.TCPAddr).Port)
	t.Setenv("SOURCELAB_PUBLIC_URL", baseURL)
	cfg := loadConfig()
	cfg.loreBinary = loreCLI
	cfg.databaseURL = "sqlite://" + dbPath
	cfg.bindAddress = listener.Addr().String()
	cfg.publicURL = baseURL
	cfg.repoRoot = filepath.Join(root, "workspaces")
	cfg.loreAudience = []string{"lore"}
	var cliAuthCA string
	if internalMode != "" {
		// A proxy with an untrusted TLS certificate must not receive callbacks.
		// Count TCP accepts, since a request could fail before TLS or HTTP.
		proxy := httptest.NewUnstartedServer(http.NotFoundHandler())
		var hits atomic.Int32
		proxy.Config.ConnState = func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				hits.Add(1)
			}
		}
		proxy.StartTLS()
		defer proxy.Close()
		for _, name := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
			t.Setenv(name, proxy.URL)
		}
		t.Setenv("NO_PROXY", "")
		t.Setenv("no_proxy", "")
		t.Setenv("SOURCELAB_INTERNAL_TLS_MODE", "")
		cfg.publicURL = fmt.Sprintf("https://localhost:%d", freePort(t))
		cliAuthCA = filepath.Join(cfg.loreDataRoot, "internal-tls", "ca.crt")
		if internalMode == "manual" {
			certDir := filepath.Join(root, "operator-certs")
			if _, _, err := internaltls.Prepare(certDir, []string{"localhost"}); err != nil {
				t.Fatal(err)
			}
			cliAuthCA = filepath.Join(certDir, "ca.crt")
			t.Setenv("SOURCELAB_INTERNAL_TLS_MODE", "manual")
			t.Setenv("SOURCELAB_INTERNAL_TLS_CERT_FILE", filepath.Join(certDir, "server.crt"))
			t.Setenv("SOURCELAB_INTERNAL_TLS_KEY_FILE", filepath.Join(certDir, "server.key"))
			t.Setenv("SOURCELAB_INTERNAL_TLS_CA_FILE", cliAuthCA)
		}
		t.Cleanup(func() {
			if got := hits.Load(); got != 0 {
				t.Errorf("external proxy accepted %d connections", got)
			}
		})
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: io.Discard, listener: listener})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-result:
		case <-time.After(60 * time.Second):
			t.Error("serve did not stop")
		}
	})
	waitHTTPReady(t, baseURL+"/ready")

	owner := newSessionClient(t, baseURL)
	ownerID := owner.register(t, "owner", "owner@example.com", "strong-test-password")
	outsider := newSessionClient(t, baseURL)
	outsider.register(t, "outsider", "outsider@example.com", "strong-test-password")
	insertMembership(t, dbPath, orgID, ownerID, "owner")

	ownerToken := owner.createManagedToken(t, "native-owner")
	outsiderToken := outsider.createManagedToken(t, "native-outsider")
	tokensBefore := countLoreTokens(t, dbPath)

	code, body := owner.request(t, http.MethodPost, "/api/v1/projects/"+projectID+"/repos",
		map[string]string{"slug": "http-native", "visibility": "private"})
	if code != http.StatusCreated {
		t.Fatalf("HTTP create = %d: %s", code, body)
	}
	var created struct {
		ID                string `json:"id"`
		LoreRemoteName    string `json:"lore_remote_name"`
		ProvisioningState string `json:"provisioning_state"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.ProvisioningState != "active" || created.LoreRemoteName == "" {
		t.Fatalf("created = %+v", created)
	}

	// HTTP create and commit may mint process-local credentials, but must not
	// add permanent managed-token rows.
	if got := countLoreTokens(t, dbPath); got != tokensBefore {
		t.Fatalf("lore_tokens grew from %d to %d during managed HTTP operations", tokensBefore, got)
	}

	workspace := workspaceFor(t, dbPath, cfg.repoRoot, created.ID)
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("from web\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body = owner.request(t, http.MethodPost, "/api/v1/repos/"+created.ID+"/commit",
		map[string]any{"message": "web change", "files": []string{"README.md"}})
	if code != http.StatusOK {
		t.Fatalf("HTTP commit = %d: %s", code, body)
	}
	if got := countLoreTokens(t, dbPath); got != tokensBefore {
		t.Fatalf("lore_tokens grew during web commit: %d -> %d", tokensBefore, got)
	}
	fileURL := "/api/v1/repos/" + created.ID + "/file?path=README.md"
	code, body = owner.request(t, http.MethodGet, fileURL, nil)
	var original struct {
		Content  string `json:"content"`
		Revision string `json:"revision"`
	}
	if code != http.StatusOK || json.Unmarshal(body, &original) != nil || original.Revision == "" || original.Content != "from web\n" {
		t.Fatalf("original file preview = %d: %s", code, body)
	}

	remote := fmt.Sprintf("lore://localhost:%d/%s", lorePort, created.LoreRemoteName)
	if cliAuthCA != "" {
		// This test runs the native CLI in the same network namespace as
		// SourceLab. It sees the internal certificate, unlike a real external
		// CLI which sees the reverse proxy's certificate.
		t.Setenv("SSL_CERT_FILE", cliAuthCA)
	}
	ownerHome := filepath.Join(root, "owner-home")
	loginNativeToken(t, loreCLI, root, ownerHome, remote, ownerToken)
	clone := filepath.Join(root, "native-clone")
	mustRunLore(t, loreCLI, root, ownerHome, "clone", remote, clone)
	cloned, err := os.ReadFile(filepath.Join(clone, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(cloned) != "from web\n" {
		t.Fatalf("native clone content = %q", cloned)
	}
	pullClone := filepath.Join(root, "pull-clone")
	mustRunLore(t, loreCLI, root, ownerHome, "clone", remote, pullClone)

	if err := os.WriteFile(filepath.Join(clone, "README.md"), []byte("from native\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunLore(t, loreCLI, clone, ownerHome, "--repository", clone, "stage", "README.md")
	mustRunLore(t, loreCLI, clone, ownerHome, "--repository", clone, "commit", "native change")
	mustRunLore(t, loreCLI, clone, ownerHome, "--repository", clone, "push")
	mustRunLore(t, loreCLI, pullClone, ownerHome, "--repository", pullClone, "sync", "@LATEST")
	pulled, err := os.ReadFile(filepath.Join(pullClone, "README.md"))
	if err != nil || string(pulled) != "from native\n" {
		t.Fatalf("native pull content = %q, err = %v", pulled, err)
	}

	code, body = owner.request(t, http.MethodGet, "/api/v1/repos/"+created.ID+"/readme", nil)
	if code != http.StatusOK {
		t.Fatalf("web read after native push = %d: %s", code, body)
	}
	var readme struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(body, &readme); err != nil {
		t.Fatal(err)
	}
	if readme.Content != "from native\n" {
		t.Fatalf("web read after native push = %q", readme.Content)
	}
	code, body = owner.request(t, http.MethodGet, fileURL, nil)
	var latest = original
	if code != http.StatusOK || json.Unmarshal(body, &latest) != nil || latest.Revision == original.Revision || latest.Content != "from native\n" {
		t.Fatalf("latest file preview = %d: %s", code, body)
	}
	rawURL := "/api/v1/repos/" + created.ID + "/raw?path=README.md&revision=" + url.QueryEscape(original.Revision)
	code, body = owner.request(t, http.MethodGet, rawURL+"&download=1", nil)
	if code != http.StatusOK || string(body) != original.Content {
		t.Fatalf("historical raw download = %d: %q", code, body)
	}
	for _, endpoint := range []string{fileURL + "&revision=" + url.QueryEscape(original.Revision), rawURL, rawURL + "&download=1"} {
		if code, _ := outsider.request(t, http.MethodGet, endpoint, nil); code != http.StatusNotFound {
			t.Fatalf("outsider file request %s = %d, want 404", endpoint, code)
		}
	}

	outsiderHome := filepath.Join(root, "outsider-home")
	loginNativeToken(t, loreCLI, root, outsiderHome, remote, outsiderToken)
	if output, err := runLoreCommand(loreCLI, root, outsiderHome, "clone", remote, filepath.Join(root, "denied")); err == nil {
		t.Fatalf("outsider native clone unexpectedly succeeded:\n%s", output)
	}
	code, body = outsider.request(t, http.MethodPost, "/api/v1/repos/"+created.ID+"/commit",
		map[string]any{"message": "outsider", "files": []string{"README.md"}})
	if code == http.StatusOK {
		t.Fatalf("outsider HTTP commit unexpectedly succeeded: %s", body)
	}
	if internalMode == "" {
		t.Run("repository-read-token", func(t *testing.T) {
			testNativeRepositoryReadToken(t, loreCLI, root, dbPath, baseURL, lorePort, projectID, created.ID, remote, ownerToken, owner, outsider)
		})
	}
	t.Run("interactive-browser-login", func(t *testing.T) {
		webOrigin := cfg.publicURL
		e2eProveInteractiveLogin(t, loreCLI, root, cliAuthCA, webOrigin, remote, created.LoreRemoteName, owner)
	})

}

// TestOfficialRevocationDeniedOnNextSession is the release-gate coverage for
// token revocation and collaborator removal against the unmodified official
// loreserver v0.15.0 and Lore CLI.
//
// Stock Lore authenticates a QUIC session when it is established and exposes no
// API to terminate an already-open session (internal/loreserver/REVOCATION.md).
// This test asserts only the supported contract: SourceLab's online
// authorization denies a revoked token and a removed collaborator on the next
// new gRPC call and the next new QUIC session. It deliberately makes no
// assertion about a session that was already open when access changed; that
// window is recorded in internal/loreserver/REVOCATION.md, not asserted here.
func TestOfficialRevocationDeniedOnNextSession(t *testing.T) {
	t.Setenv("SOURCELAB_LORE_AUTH_URL", "")
	loreServer := os.Getenv("SOURCELAB_TEST_LORESERVER")
	loreCLI := os.Getenv("SOURCELAB_TEST_LORE")
	if loreServer == "" || loreCLI == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER and SOURCELAB_TEST_LORE to official v0.15.0 binaries")
	}

	const (
		orgID        = "33333333-3333-3333-3333-333333333333"
		projectID    = "44444444-4444-4444-4444-444444444444"
		legacySecret = "revocation-integration-secret"
	)
	root := t.TempDir()
	dbPath := filepath.Join(root, "sourcelab.db")
	seedOrgProject(t, dbPath, orgID, projectID)

	lorePort := freePort(t)
	healthPort := freePort(t)
	t.Setenv("SOURCELAB_LORE_SERVER_BINARY", loreServer)
	t.Setenv("SOURCELAB_LORE_DATA_ROOT", filepath.Join(root, "lore"))
	t.Setenv("SOURCELAB_LORE_BIND_HOST", "127.0.0.1")
	t.Setenv("SOURCELAB_LORE_PORT", fmt.Sprint(lorePort))
	t.Setenv("SOURCELAB_LORE_HEALTH_PORT", fmt.Sprint(healthPort))
	t.Setenv("SOURCELAB_LORE_EXPECTED_VERSION", loreserver.DefaultExpectedVersion)
	t.Setenv("SOURCELAB_LORE_JWT_SECRET", legacySecret)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	baseURL := "http://" + listener.Addr().String()
	t.Setenv("SOURCELAB_PUBLIC_URL", baseURL)
	cfg := loadConfig()
	cfg.loreBinary = loreCLI
	cfg.databaseURL = "sqlite://" + dbPath
	cfg.bindAddress = listener.Addr().String()
	cfg.publicURL = baseURL
	cfg.repoRoot = filepath.Join(root, "workspaces")
	cfg.loreAudience = []string{"lore"}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: io.Discard, listener: listener})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-result:
		case <-time.After(60 * time.Second):
			t.Error("serve did not stop")
		}
	})
	waitHTTPReady(t, baseURL+"/ready")

	owner := newSessionClient(t, baseURL)
	ownerID := owner.register(t, "owner", "owner@example.com", "strong-test-password")
	insertMembership(t, dbPath, orgID, ownerID, "owner")

	collaborator := newSessionClient(t, baseURL)
	collaboratorID := collaborator.register(t, "collaborator", "collaborator@example.com", "strong-test-password")

	code, body := owner.request(t, http.MethodPost, "/api/v1/projects/"+projectID+"/repos",
		map[string]string{"slug": "revocation", "visibility": "private"})
	if code != http.StatusCreated {
		t.Fatalf("HTTP create = %d: %s", code, body)
	}
	var created struct {
		ID                string `json:"id"`
		LoreRemoteName    string `json:"lore_remote_name"`
		ProvisioningState string `json:"provisioning_state"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.ProvisioningState != "active" || created.LoreRemoteName == "" {
		t.Fatalf("created = %+v", created)
	}

	// Seed content through the HTTP path so native clients have something to
	// clone before access changes.
	workspace := workspaceFor(t, dbPath, cfg.repoRoot, created.ID)
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("revocation baseline\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body = owner.request(t, http.MethodPost, "/api/v1/repos/"+created.ID+"/commit",
		map[string]any{"message": "baseline", "files": []string{"README.md"}})
	if code != http.StatusOK {
		t.Fatalf("HTTP commit = %d: %s", code, body)
	}

	remote := fmt.Sprintf("lore://127.0.0.1:%d/%s", lorePort, created.LoreRemoteName)

	// Scenario 1: a collaborator loses repository access mid-flow. Their token
	// stays valid, so any denial proves the grant is re-checked with SourceLab
	// rather than cached in the JWT.
	_, collaboratorToken := collaborator.createManagedTokenWithID(t, "collaborator-native")
	insertRepositoryCollaborator(t, dbPath, created.ID, collaboratorID, "write")
	collaboratorHome := filepath.Join(root, "collaborator-home")
	loginNativeToken(t, loreCLI, root, collaboratorHome, remote, collaboratorToken)
	mustRunLore(t, loreCLI, root, collaboratorHome, "clone", remote, filepath.Join(root, "collaborator-baseline"))

	deleteRepositoryCollaborator(t, dbPath, created.ID, collaboratorID)
	collaboratorOutput, collaboratorErr := runLoreCommand(loreCLI, root, collaboratorHome,
		"clone", remote, filepath.Join(root, "collaborator-revoked"))
	if collaboratorErr == nil {
		t.Fatalf("clone after collaborator removal unexpectedly succeeded:\n%s", collaboratorOutput)
	}
	t.Logf("removed collaborator denied on next QUIC session:\n%s", collaboratorOutput)

	// Scenario 2: an owner revokes their managed token mid-flow.
	ownerTokenID, ownerToken := owner.createManagedTokenWithID(t, "owner-native")
	ownerHome := filepath.Join(root, "owner-home")
	loginNativeToken(t, loreCLI, root, ownerHome, remote, ownerToken)
	mustRunLore(t, loreCLI, root, ownerHome, "clone", remote, filepath.Join(root, "owner-baseline"))

	code, body = owner.request(t, http.MethodDelete, "/api/v1/auth/lore-tokens/"+ownerTokenID, nil)
	if code != http.StatusNoContent {
		t.Fatalf("revoke token = %d: %s", code, body)
	}

	// Next new gRPC call: a fresh login exchanges the token with SourceLab and
	// must be refused by the revocation-aware authenticator.
	revokedHome := filepath.Join(root, "revoked-home")
	loginOutput, loginErr := runLoreCommand(loreCLI, root, revokedHome,
		"auth", "login", remote,
		"--token", ownerToken, "--token-type", "api-key",
		"--auth-url", baseURL, "--no-browser", "--non-interactive")
	if loginErr == nil {
		t.Fatalf("auth login with revoked token unexpectedly succeeded:\n%s", loginOutput)
	}
	t.Logf("revoked token denied on next gRPC auth call:\n%s", loginOutput)

	// Next new QUIC session: the stored login token is still
	// signature-valid, but SourceLab's online grant check refuses the revoked
	// JTI on the new session.
	revokedCloneOutput, revokedCloneErr := runLoreCommand(loreCLI, root, ownerHome,
		"clone", remote, filepath.Join(root, "owner-revoked"))
	if revokedCloneErr == nil {
		t.Fatalf("clone with revoked token unexpectedly succeeded:\n%s", revokedCloneOutput)
	}
	t.Logf("revoked token denied on next QUIC session:\n%s", revokedCloneOutput)

	t.Log("already-open QUIC sessions are intentionally not asserted: stock Lore v0.15.0 " +
		"authenticates at session establishment and exposes no session-revocation API " +
		"(internal/loreserver/REVOCATION.md)")
}

// TestOfficialReadOnlyTokenCannotMutateRepository is the release gate for token
// scope enforcement: native Lore permissions must be the intersection of the
// user's repository permissions and the authenticated token's scopes. The user
// below owns the repository, so every denial proves the token scope, not the
// repository grant, is doing the work.
//
// A read-only token may clone and read. It must still be refused a native push,
// any supported remote modification (lock, branch protection, scopes), and
// repository deletion.
func TestOfficialReadOnlyTokenCannotMutateRepository(t *testing.T) {
	loreServer := os.Getenv("SOURCELAB_TEST_LORESERVER")
	loreCLI := os.Getenv("SOURCELAB_TEST_LORE")
	if loreServer == "" || loreCLI == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER and SOURCELAB_TEST_LORE to official v0.15.0 binaries")
	}

	const (
		orgID        = "33333333-3333-3333-3333-333333333333"
		projectID    = "44444444-4444-4444-4444-444444444444"
		legacySecret = "scope-integration-secret"
	)
	root := t.TempDir()
	dbPath := filepath.Join(root, "sourcelab.db")
	seedOrgProject(t, dbPath, orgID, projectID)

	lorePort := freePort(t)
	healthPort := freePort(t)
	t.Setenv("SOURCELAB_LORE_SERVER_BINARY", loreServer)
	t.Setenv("SOURCELAB_LORE_DATA_ROOT", filepath.Join(root, "lore"))
	t.Setenv("SOURCELAB_LORE_BIND_HOST", "127.0.0.1")
	t.Setenv("SOURCELAB_LORE_PORT", fmt.Sprint(lorePort))
	t.Setenv("SOURCELAB_LORE_HEALTH_PORT", fmt.Sprint(healthPort))
	t.Setenv("SOURCELAB_LORE_EXPECTED_VERSION", loreserver.DefaultExpectedVersion)
	t.Setenv("SOURCELAB_LORE_JWT_SECRET", legacySecret)
	t.Setenv("SOURCELAB_LORE_AUTH_URL", "")

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	baseURL := "http://" + listener.Addr().String()
	t.Setenv("SOURCELAB_PUBLIC_URL", baseURL)
	cfg := loadConfig()
	cfg.loreBinary = loreCLI
	cfg.databaseURL = "sqlite://" + dbPath
	cfg.bindAddress = listener.Addr().String()
	cfg.publicURL = baseURL
	cfg.repoRoot = filepath.Join(root, "workspaces")
	cfg.loreAudience = []string{"lore"}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- serve(ctx, cfg, serveOptions{stdout: io.Discard, stderr: io.Discard, listener: listener})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-result:
		case <-time.After(60 * time.Second):
			t.Error("serve did not stop")
		}
	})
	waitHTTPReady(t, baseURL+"/ready")

	owner := newSessionClient(t, baseURL)
	ownerID := owner.register(t, "owner", "owner@example.com", "strong-test-password")
	insertMembership(t, dbPath, orgID, ownerID, "owner")

	code, body := owner.request(t, http.MethodPost, "/api/v1/projects/"+projectID+"/repos",
		map[string]string{"slug": "read-only-scope", "visibility": "private"})
	if code != http.StatusCreated {
		t.Fatalf("HTTP create = %d: %s", code, body)
	}
	var created struct {
		ID                string `json:"id"`
		LoreRemoteName    string `json:"lore_remote_name"`
		ProvisioningState string `json:"provisioning_state"`
	}
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatal(err)
	}
	if created.ProvisioningState != "active" || created.LoreRemoteName == "" {
		t.Fatalf("created = %+v", created)
	}

	workspace := workspaceFor(t, dbPath, cfg.repoRoot, created.ID)
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("scope baseline\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, body = owner.request(t, http.MethodPost, "/api/v1/repos/"+created.ID+"/commit",
		map[string]any{"message": "baseline", "files": []string{"README.md"}})
	if code != http.StatusOK {
		t.Fatalf("HTTP commit = %d: %s", code, body)
	}

	remote := fmt.Sprintf("lore://127.0.0.1:%d/%s", lorePort, created.LoreRemoteName)

	// Positive control: a write-scoped token owned by the same user can push,
	// so any later denial is attributable to the read-only scope.
	writeHome := filepath.Join(root, "write-home")
	writeToken := owner.createManagedToken(t, "scope-write")
	loginNativeToken(t, loreCLI, root, writeHome, remote, writeToken)
	writeClone := filepath.Join(root, "write-clone")
	mustRunLore(t, loreCLI, root, writeHome, "clone", remote, writeClone)
	if err := os.WriteFile(filepath.Join(writeClone, "README.md"), []byte("write confirmed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunLore(t, loreCLI, writeClone, writeHome, "--repository", writeClone, "stage", "README.md")
	mustRunLore(t, loreCLI, writeClone, writeHome, "--repository", writeClone, "commit", "write confirmed")
	mustRunLore(t, loreCLI, writeClone, writeHome, "--repository", writeClone, "push")

	// Leave an unpushed local revision so the read-only push below is a real
	// remote write attempt rather than a no-op.
	if err := os.WriteFile(filepath.Join(writeClone, "README.md"), []byte("pending write\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunLore(t, loreCLI, writeClone, writeHome, "--repository", writeClone, "stage", "README.md")
	mustRunLore(t, loreCLI, writeClone, writeHome, "--repository", writeClone, "commit", "pending write")

	branch := "main"
	if output, listErr := runLoreCommand(loreCLI, writeClone, writeHome,
		"--repository", writeClone, "branch", "list"); listErr == nil {
		t.Logf("branch list:\n%s", output)
	}

	// Probe which remote mutations stock Lore v0.15.0 exposes with the full
	// write scope. Unsupported probes are skipped rather than asserted.
	probe := func(name string, args ...string) bool {
		output, probeErr := runLoreCommand(loreCLI, writeClone, writeHome, args...)
		if probeErr != nil {
			t.Logf("write-token %s probe failed; read-only denial not asserted: %v\n%s", name, probeErr, output)
			return false
		}
		t.Logf("write-token %s probe succeeded; read-only denial will be asserted", name)
		return true
	}

	lockSupported := probe("lock", "--repository", writeClone, "lock", "acquire", "README.md", "--remote")
	if lockSupported {
		if _, releaseErr := runLoreCommand(loreCLI, writeClone, writeHome,
			"--repository", writeClone, "lock", "release", "README.md", "--remote"); releaseErr != nil {
			t.Logf("lock release probe failed; read-only denial not asserted")
			lockSupported = false
		}
	}
	branchSupported := probe("branch protect", "--repository", writeClone, "branch", "protect", branch)
	if branchSupported {
		if _, unprotectErr := runLoreCommand(loreCLI, writeClone, writeHome,
			"--repository", writeClone, "branch", "unprotect", branch); unprotectErr != nil {
			t.Logf("branch unprotect probe failed; read-only denial not asserted")
			branchSupported = false
		}
	}
	scopeSupported := probe("scope create", "--repository", writeClone, "scope", "create", "scope-write-probe")

	// Read-only token: same owner, read scope only. Clone must still work.
	readHome := filepath.Join(root, "read-home")
	_, readToken := owner.createManagedTokenWithScopes(t, "scope-read", "lore:read")
	loginNativeToken(t, loreCLI, root, readHome, remote, readToken)
	readClone := filepath.Join(root, "read-clone")
	mustRunLore(t, loreCLI, root, readHome, "clone", remote, readClone)
	content, err := os.ReadFile(filepath.Join(readClone, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "write confirmed\n" {
		t.Fatalf("read-only clone content = %q, want the pushed revision", content)
	}

	denied := func(name, output string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("read-only token unexpectedly completed %s:\n%s", name, output)
		}
		t.Logf("read-only token denied %s:\n%s", name, output)
	}

	// Push: the local revision is ready and the remote is reachable.
	output, pushErr := runLoreCommand(loreCLI, writeClone, readHome, "--repository", writeClone, "push")
	denied("push", output, pushErr)

	if lockSupported {
		output, lockErr := runLoreCommand(loreCLI, readClone, readHome,
			"--repository", readClone, "lock", "acquire", "README.md", "--remote")
		denied("lock acquire", output, lockErr)
	}
	if branchSupported {
		output, protectErr := runLoreCommand(loreCLI, readClone, readHome,
			"--repository", readClone, "branch", "protect", branch)
		denied("branch protect", output, protectErr)
	}
	if scopeSupported {
		output, scopeErr := runLoreCommand(loreCLI, readClone, readHome,
			"--repository", readClone, "scope", "create", "scope-read-probe")
		denied("scope create", output, scopeErr)
	}

	// Delete: a read-only token must not remove the repository even though its
	// owner holds obliterate.
	output, deleteErr := runLoreCommand(loreCLI, readClone, readHome,
		"--non-interactive", "repository", "delete", remote)
	denied("repository delete", output, deleteErr)

	// The repository must still exist after every denied mutation.
	code, body = owner.request(t, http.MethodGet, "/api/v1/repos/"+created.ID+"/readme", nil)
	if code != http.StatusOK {
		t.Fatalf("repository disappeared after read-only mutations: %d: %s", code, body)
	}
}

type sessionClient struct {
	t    *testing.T
	base string
	url  *url.URL
	jar  http.CookieJar
	http *http.Client
	csrf string
}

func newSessionClient(t *testing.T, base string) *sessionClient {
	t.Helper()
	parsed, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return &sessionClient{t: t, base: base, url: parsed, jar: jar, http: &http.Client{Jar: jar}}
}

func (c *sessionClient) register(t *testing.T, username, email, password string) string {
	t.Helper()
	code, body := c.request(t, http.MethodPost, "/api/v1/auth/register",
		map[string]string{"username": username, "email": email, "password": password})
	if code != http.StatusCreated {
		t.Fatalf("register %s = %d: %s", username, code, body)
	}
	var response struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}
	c.csrf = c.cookie("sourcelab_csrf")
	if response.User.ID == "" || c.csrf == "" {
		t.Fatalf("register %s missing user or CSRF: %s", username, body)
	}
	return response.User.ID
}

func (c *sessionClient) createManagedToken(t *testing.T, name string) string {
	t.Helper()
	_, token := c.createManagedTokenWithID(t, name)
	return token
}

// createManagedTokenWithID returns the persisted row ID alongside the bearer
// value so tests can revoke the exact token through the public API.
func (c *sessionClient) createManagedTokenWithID(t *testing.T, name string) (string, string) {
	t.Helper()
	return c.createManagedTokenWithScopes(t, name, "lore:read lore:write")
}

// createManagedTokenWithScopes returns the persisted row ID and bearer value
// for a managed token with an explicit scope set, so tests can exercise
// read-only enforcement.
func (c *sessionClient) createManagedTokenWithScopes(t *testing.T, name, scopes string) (string, string) {
	t.Helper()
	code, body := c.request(t, http.MethodPost, "/api/v1/auth/lore-tokens",
		map[string]any{"name": name, "scopes": scopes, "expires_in_days": 30})
	if code != http.StatusCreated {
		t.Fatalf("create managed token %q = %d: %s", name, code, body)
	}
	var response struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}
	if response.ID == "" || response.Token == "" {
		t.Fatalf("create managed token %q returned no id or token: %s", name, body)
	}
	return response.ID, response.Token
}

func (c *sessionClient) request(t *testing.T, method, path string, body any) (int, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	request, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Origin", c.base)
	if c.csrf != "" && method != http.MethodGet {
		request.Header.Set("X-CSRF-Token", c.csrf)
	}
	response, err := c.http.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, data
}

func (c *sessionClient) cookie(name string) string {
	for _, cookie := range c.jar.Cookies(c.url) {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}

func seedOrgProject(t *testing.T, databasePath, orgID, projectID string) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.ExecContext(ctx,
		`INSERT INTO teams (id, slug, name, created_at) VALUES (?, 'org', 'Org', ?)`, orgID, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO projects (id, team_id, slug, name, created_at) VALUES (?, ?, 'project', 'Project', ?)`,
		projectID, orgID, stamp); err != nil {
		t.Fatal(err)
	}
}

func insertMembership(t *testing.T, databasePath, orgID, userID, role string) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO memberships (id, team_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		"77777777-7777-7777-7777-777777777777", orgID, userID, role,
		time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
}

func insertRepositoryCollaborator(t *testing.T, databasePath, repositoryID, userID, role string) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		"88888888-8888-8888-8888-888888888888", repositoryID, userID, role,
		time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
}

func deleteRepositoryCollaborator(t *testing.T, databasePath, repositoryID, userID string) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.ExecContext(ctx,
		`DELETE FROM repository_collaborators WHERE repository_id = ? AND user_id = ?`,
		repositoryID, userID); err != nil {
		t.Fatal(err)
	}
}

func countLoreTokens(t *testing.T, databasePath string) int {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var count int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM lore_tokens`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func workspaceFor(t *testing.T, databasePath, root, repositoryID string) string {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	var storageID string
	if err := db.QueryRowContext(ctx, `SELECT storage_id FROM repositories WHERE id = ?`, repositoryID).Scan(&storageID); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(root, storageID)
}

func TestIntegrationPortsAvoidHostEphemeralRange(t *testing.T) {
	raw, err := os.ReadFile("/proc/sys/net/ipv4/ip_local_port_range")
	if err != nil {
		t.Skipf("Linux ephemeral range unavailable: %v", err)
	}
	var first, last int
	if _, err := fmt.Sscan(string(raw), &first, &last); err != nil {
		t.Fatalf("read kernel ephemeral range: %v", err)
	}
	if first <= 1024 && last >= 65535 {
		t.Skip("no unprivileged ports outside the kernel ephemeral range")
	}
	for range 32 {
		port := freePort(t)
		if port >= first && port <= last {
			t.Fatalf("fixture selected port %d inside kernel ephemeral range [%d, %d]", port, first, last)
		}
	}
}

func TestIntegrationProbePortPortableAndCustomRanges(t *testing.T) {
	for _, test := range []struct {
		name      string
		ephemeral [2]int
		want      int
	}{
		{"platform fallback", [2]int{}, 0},
		{"whole usable range", [2]int{1024, 65535}, 0},
		{"only lower port", [2]int{1025, 65535}, 1024},
		{"only upper port", [2]int{1, 65534}, 65535},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := integrationProbePort(test.ephemeral); got != test.want {
				t.Fatalf("probe port = %d, want %d", got, test.want)
			}
		})
	}
}
