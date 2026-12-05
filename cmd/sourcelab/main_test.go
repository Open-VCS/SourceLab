package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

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

func TestOfficialServeLifecycleAndAuthenticatedReadiness(t *testing.T) {
	loreServer := os.Getenv("SOURCELAB_TEST_LORESERVER")
	loreCLI := os.Getenv("SOURCELAB_TEST_LORE")
	if loreServer == "" || loreCLI == "" {
		t.Skip("set SOURCELAB_TEST_LORESERVER and SOURCELAB_TEST_LORE to official v0.15.0 binaries")
	}

	root := t.TempDir()
	publicPort := freePort(t)
	healthPort := freePort(t)
	t.Setenv("SOURCELAB_LORE_SERVER_BINARY", loreServer)
	t.Setenv("SOURCELAB_LORE_DATA_ROOT", filepath.Join(root, "lore"))
	t.Setenv("SOURCELAB_LORE_BIND_HOST", "127.0.0.1")
	t.Setenv("SOURCELAB_LORE_PORT", fmt.Sprint(publicPort))
	t.Setenv("SOURCELAB_LORE_HEALTH_PORT", fmt.Sprint(healthPort))
	t.Setenv("SOURCELAB_LORE_EXPECTED_VERSION", "0.15.0")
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
		!strings.Contains(readiness.Components[1].Message, "version=0.15.0") {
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

	if err := waitServe(); err != nil {
		t.Fatalf("serve: %v", err)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	return listener.Addr().(*net.TCPAddr).Port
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
	t.Setenv("SOURCELAB_LORE_EXPECTED_VERSION", "0.15.0")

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
	// Start returns just after its own readiness loop agrees with /ready.
	time.Sleep(200 * time.Millisecond)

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
	t.Setenv("SOURCELAB_LORE_EXPECTED_VERSION", "0.15.0")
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
	loginNative(t, loreCLI, root, ownerHome, authURL, remote,
		managedLegacyToken(legacySecret, ownerID, "owner", "jti-owner"))
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o755); err != nil {
		t.Fatal(err)
	}
	mustRunLore(t, loreCLI, work, ownerHome, "repository", "create", "--id", loreID, remote)
	if err := os.WriteFile(filepath.Join(work, "README.md"), []byte("managed token push\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mustRunLore(t, loreCLI, work, ownerHome, "--repository", work, "stage", "--scan", ".")
	mustRunLore(t, loreCLI, work, ownerHome, "--repository", work, "commit", "initial")
	mustRunLore(t, loreCLI, work, ownerHome, "--repository", work, "push")

	clone := filepath.Join(root, "clone")
	mustRunLore(t, loreCLI, root, ownerHome, "clone", remote, clone)
	content, err := os.ReadFile(filepath.Join(clone, "README.md"))
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != "managed token push\n" {
		t.Fatalf("cloned content = %q", content)
	}

	outsiderHome := filepath.Join(root, "outsider-home")
	loginNative(t, loreCLI, root, outsiderHome, authURL, remote,
		managedLegacyToken(legacySecret, outsiderID, "outsider", "jti-outsider"))
	output, err := runLoreCommand(loreCLI, root, outsiderHome, "clone", remote, filepath.Join(root, "denied"))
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
	exec(`INSERT INTO organisations (id, slug, name, created_at) VALUES (?, ?, ?, ?)`,
		"33333333-3333-3333-3333-333333333333", "org", "Org", stamp)
	exec(`INSERT INTO projects (id, organisation_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`,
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

func loginNative(t *testing.T, binary, dir, home, authURL, remote, token string) {
	t.Helper()
	mustRunLore(t, binary, dir, home, "auth", "login", remote,
		"--token", token, "--token-type", "api-key",
		"--auth-url", authURL, "--no-browser", "--non-interactive")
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
	command.Env = append(os.Environ(),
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
