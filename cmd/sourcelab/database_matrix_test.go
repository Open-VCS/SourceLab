package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/lore"
	"github.com/Open-VCS/SourceLab/internal/store"
)

// TestDatabaseMatrix exercises the same database opening/migration code as
// serve and the same HTTP handlers. It does not start the native Lore server.
// It can only connect to a file in t.TempDir() or a disposable service on
// 127.0.0.1 with the fixed test-only database name and credentials below.
func TestDatabaseMatrix(t *testing.T) {
	engine := os.Getenv("SOURCELAB_TEST_DATABASE_ENGINE")
	if engine == "" {
		t.Skip("run the database integration matrix or set SOURCELAB_TEST_DATABASE_ENGINE")
	}

	ctx := context.Background()
	dbURL, dialect, major := databaseMatrixTarget(t, engine)
	t.Setenv("SOURCELAB_PUBLIC_URL", "http://localhost:8080")
	t.Setenv("SOURCELAB_DATA_DIR", t.TempDir())
	t.Setenv("SOURCELAB_DATABASE_URL", dbURL)
	cfg := loadConfig()
	if cfg.databaseURL != dbURL {
		t.Fatal("configuration did not select the disposable database")
	}
	// Fail before modifying the schema if the supplied service is not fresh.
	databaseMatrixRequireFresh(t, ctx, dbURL)
	if err := cmdMigrate(ctx, cfg); err != nil {
		t.Fatalf("first startup migration: %v", err)
	}

	repoRoot := t.TempDir()
	start := func() (*sql.DB, http.Handler) {
		t.Helper()
		db, err := openMigratedDatabase(ctx, cfg.databaseURL)
		if err != nil {
			t.Fatalf("open migrated database: %v", err)
		}
		t.Cleanup(func() { _ = db.Close() })
		return db, application(lore.CLI{}, db, "", repoRoot)
	}

	db, handler := start()
	databaseMatrixAssertEngine(t, db, engine, dialect, major)
	present, total, err := store.SchemaStatus(ctx, db)
	if err != nil || total == 0 || present != total {
		t.Fatalf("schema tables = %d/%d, error = %v", present, total, err)
	}
	var users int
	if err := db.QueryRow("SELECT COUNT(*) FROM users").Scan(&users); err != nil || users != 0 {
		t.Fatalf("expected an empty disposable database before registering users, count = %d, error = %v", users, err)
	}

	request := func(method, path, body string, cookies []*http.Cookie, status int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if body != "" {
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("Origin", "http://localhost:8080")
		}
		for _, cookie := range cookies {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body.String())
		}
		return w
	}

	const password = "database-matrix-test-password"
	register := func(username string, wantAdmin bool) []*http.Cookie {
		t.Helper()
		payload := fmt.Sprintf(`{"username":%q,"email":%q,"password":%q}`, username, username+"@example.test", password)
		body := request(http.MethodPost, "/api/v1/auth/register", payload, nil, http.StatusCreated)
		var response struct {
			User struct {
				Username string `json:"username"`
				IsAdmin  bool   `json:"is_admin"`
			} `json:"user"`
		}
		if err := json.Unmarshal(body.Body.Bytes(), &response); err != nil || response.User.Username != username || response.User.IsAdmin != wantAdmin {
			t.Fatalf("registration for %s: got %+v, want administrator = %t, error = %v", username, response, wantAdmin, err)
		}
		return body.Result().Cookies()
	}

	admin := register("matrix-admin", true)
	member := register("matrix-member", false)
	databaseMatrixCreatePrivateRepository(t, db)
	if err := db.Close(); err != nil {
		t.Fatalf("close original pool: %v", err)
	}
	_, handler = start() // Migrate again over live rows and create fresh handlers.
	request(http.MethodGet, "/api/v1/auth/me", "", member, http.StatusOK)
	request(http.MethodGet, "/api/v1/admin/settings", "", member, http.StatusForbidden)
	request(http.MethodGet, "/api/v1/admin/settings", "", nil, http.StatusUnauthorized)
	request(http.MethodGet, "/api/v1/admin/settings", "", admin, http.StatusOK)
	privatePath := "/api/v1/repos/by-path/matrix-admin/private-repo"
	request(http.MethodGet, privatePath, "", admin, http.StatusOK)
	request(http.MethodGet, privatePath, "", member, http.StatusNotFound)
	request(http.MethodGet, privatePath, "", nil, http.StatusNotFound)

	// A fresh login after the restart must still find and validate the stored
	// password. The old session checks above cover stored sessions separately.
	signIn := request(http.MethodPost, "/api/v1/auth/login",
		fmt.Sprintf(`{"email":"matrix-admin@example.test","password":%q}`, password), nil, http.StatusOK)
	stats := request(http.MethodGet, "/api/v1/admin/stats", "", signIn.Result().Cookies(), http.StatusOK)
	var result struct {
		Users    int `json:"users"`
		Database struct {
			Backend string `json:"backend"`
		} `json:"database"`
	}
	if err := json.Unmarshal(stats.Body.Bytes(), &result); err != nil || result.Users != 2 || result.Database.Backend != string(dialect) {
		t.Fatalf("post-restart stats: got %+v, want 2 users and %s backend, error = %v", result, dialect, err)
	}
}

func databaseMatrixTarget(t *testing.T, engine string) (string, store.Dialect, string) {
	t.Helper()
	if engine == "sqlite" {
		return "sqlite://" + filepath.Join(t.TempDir(), "sourcelab.db") + "?mode=rwc", store.DialectSQLite, ""
	}
	var dialect store.Dialect
	switch engine {
	case "postgres":
		dialect = store.DialectPostgres
	case "mysql", "mariadb":
		dialect = store.DialectMySQL
	default:
		t.Fatalf("unknown database matrix engine: %q", engine)
	}
	port, err := strconv.ParseUint(os.Getenv("SOURCELAB_TEST_DATABASE_PORT"), 10, 16)
	if err != nil || port < 1024 {
		t.Fatal("set SOURCELAB_TEST_DATABASE_PORT to the disposable database service's unprivileged host port")
	}
	major := os.Getenv("SOURCELAB_TEST_DATABASE_VERSION_PREFIX")
	if major == "" {
		t.Fatal("set SOURCELAB_TEST_DATABASE_VERSION_PREFIX to the expected server release series")
	}
	target := url.URL{
		Scheme: engine,
		User:   url.UserPassword("sourcelab_test", "sourcelab_test"),
		Host:   fmt.Sprintf("127.0.0.1:%d", port),
		Path:   "/sourcelab_ci",
	}
	if engine == "postgres" {
		target.RawQuery = "sslmode=disable"
	} else {
		target.RawQuery = "charset=utf8mb4&timeout=5s"
	}
	return target.String(), dialect, major
}

func databaseMatrixAssertEngine(t *testing.T, db *sql.DB, engine string, dialect store.Dialect, major string) {
	t.Helper()
	if actual, ok := store.DialectOf(db); !ok || actual != dialect {
		t.Fatalf("got database dialect %q, want %s", actual, dialect)
	}
	statement := "SELECT VERSION()"
	switch dialect {
	case store.DialectSQLite:
		statement = "SELECT sqlite_version()"
	case store.DialectPostgres:
		statement = "SHOW server_version"
	}
	var version string
	if err := db.QueryRow(statement).Scan(&version); err != nil {
		t.Fatalf("read database server version: %v", err)
	}
	t.Logf("connected to %s: %s", engine, version)
	if major != "" && !strings.HasPrefix(version, major+".") {
		t.Fatalf("database version %q is outside expected release series %s", version, major)
	}
	isMariaDB := strings.Contains(strings.ToLower(version), "mariadb")
	if isMariaDB != (engine == "mariadb") {
		t.Fatalf("database version %q does not match the selected engine %s", version, engine)
	}
}

func databaseMatrixRequireFresh(t *testing.T, ctx context.Context, dbURL string) {
	t.Helper()
	db, err := store.Open(ctx, dbURL)
	if err != nil {
		t.Fatal(store.RedactDatabaseError(dbURL, err))
	}
	defer db.Close()
	if tables, _, err := store.SchemaStatus(ctx, db); err != nil || tables != 0 {
		t.Fatalf("expected a fresh disposable database before migration, existing application tables = %d, error = %v", tables, err)
	}
}

// Seed metadata only: provisioning actual repository contents is covered by
// official Lore integration. The web ACL checks below use the production SQL.
func databaseMatrixCreatePrivateRepository(t *testing.T, db *sql.DB) {
	t.Helper()
	const (
		orgID     = "00000000-0000-4000-8000-00000000b001"
		projectID = "00000000-0000-4000-8000-00000000b002"
		repoID    = "00000000-0000-4000-8000-00000000b003"
		storageID = "00000000-0000-4000-8000-00000000b004"
		now       = "2026-01-01T00:00:00Z"
	)
	var ownerID string
	if err := db.QueryRow("SELECT id FROM users WHERE username = ?", "matrix-admin").Scan(&ownerID); err != nil {
		t.Fatalf("read seeded repository owner: %v", err)
	}
	for _, statement := range []struct {
		query string
		args  []any
	}{
		{`INSERT INTO organisations (id, slug, name, created_at) VALUES (?, ?, ?, ?)`,
			[]any{orgID, "matrix-org", "Database Matrix", now}},
		{`INSERT INTO projects (id, organisation_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`,
			[]any{projectID, orgID, "matrix-project", "Database Matrix Project", now}},
		{`INSERT INTO repositories (id, project_id, storage_id, owner_id, slug, visibility, lore_remote_name, provisioning_state, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			[]any{repoID, projectID, storageID, ownerID, "private-repo", "private", "matrix-admin/private-repo", "active", now}},
	} {
		if _, err := db.Exec(statement.query, statement.args...); err != nil {
			t.Fatalf("seed private repository metadata: %v", err)
		}
	}
}
