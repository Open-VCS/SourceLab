package instance

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
	_ "github.com/glebarez/go-sqlite"
	"gorm.io/gorm"
)

func openTestDB(t *testing.T) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, "sqlite://"+filepath.Join(t.TempDir(), "instance.db")+"?mode=rwc")
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func insertUser(t *testing.T, db *sql.DB, id, username, createdAt string, isAdmin bool) {
	t.Helper()
	if _, err := db.Exec(
		`INSERT INTO users (id, username, email, password_hash, is_admin, suspended, created_at)
		 VALUES (?, ?, ?, '', ?, FALSE, ?)`,
		id, username, username+"@example.com", isAdmin, createdAt,
	); err != nil {
		t.Fatalf("insert user %s: %v", username, err)
	}
}

func mustORM(t *testing.T, db *sql.DB) *gorm.DB {
	t.Helper()
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatalf("open gorm handle: %v", err)
	}
	return orm
}

func countAdmins(t *testing.T, db *sql.DB) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT COUNT(*) FROM users WHERE is_admin = ?`, true).Scan(&n); err != nil {
		t.Fatalf("count admins: %v", err)
	}
	return n
}

func bootstrapMarker(t *testing.T, db *sql.DB) (string, bool) {
	t.Helper()
	var value string
	err := db.QueryRow(`SELECT value FROM app_metadata WHERE key = ?`, bootstrapAdminKey).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false
	}
	if err != nil {
		t.Fatalf("read bootstrap marker: %v", err)
	}
	return value, true
}

func TestBootstrapPromotesEarliestUserExactlyOnce(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	promoted, err := EnsureBootstrapAdmin(ctx, db)
	if err != nil {
		t.Fatalf("bootstrap on empty database: %v", err)
	}
	if promoted {
		t.Fatal("empty database promoted a user")
	}
	if _, ok := bootstrapMarker(t, db); ok {
		t.Fatal("empty database wrote the bootstrap marker")
	}

	insertUser(t, db, "11111111-1111-1111-1111-111111111111", "later", "2026-01-02T00:00:00Z", false)
	insertUser(t, db, "22222222-2222-2222-2222-222222222222", "earlier", "2026-01-01T00:00:00Z", false)

	promoted, err = EnsureBootstrapAdmin(ctx, db)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if !promoted {
		t.Fatal("bootstrap did not promote the earliest user")
	}
	if got := countAdmins(t, db); got != 1 {
		t.Fatalf("admins = %d, want 1", got)
	}
	marker, ok := bootstrapMarker(t, db)
	if !ok || marker != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("marker = %q (ok=%t), want earliest user", marker, ok)
	}

	promoted, err = EnsureBootstrapAdmin(ctx, db)
	if err != nil {
		t.Fatalf("second bootstrap: %v", err)
	}
	if promoted {
		t.Fatal("second bootstrap promoted another user")
	}
	if got := countAdmins(t, db); got != 1 {
		t.Fatalf("admins after second bootstrap = %d, want 1", got)
	}
}

func TestBootstrapKeepsExistingAdmin(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	insertUser(t, db, "11111111-1111-1111-1111-111111111111", "first", "2026-01-01T00:00:00Z", false)
	insertUser(t, db, "22222222-2222-2222-2222-222222222222", "operator", "2026-01-02T00:00:00Z", true)

	promoted, err := EnsureBootstrapAdmin(ctx, db)
	if err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	if promoted {
		t.Fatal("bootstrap promoted a user even though an administrator already existed")
	}
	if got := countAdmins(t, db); got != 1 {
		t.Fatalf("admins = %d, want 1", got)
	}
	marker, ok := bootstrapMarker(t, db)
	if !ok || marker != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("marker = %q (ok=%t), want existing administrator", marker, ok)
	}
}

func TestBootstrapConcurrentCallsClaimOneAdmin(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	const users = 8
	for i := 0; i < users; i++ {
		insertUser(t, db,
			fmt.Sprintf("%08d-0000-0000-0000-000000000000", i),
			fmt.Sprintf("user%02d", i),
			fmt.Sprintf("2026-01-%02dT00:00:00Z", i+1),
			false,
		)
	}

	const workers = 16
	var wg sync.WaitGroup
	results := make(chan bool, workers)
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			promoted, err := EnsureBootstrapAdmin(ctx, db)
			if err != nil {
				errs <- err
				return
			}
			results <- promoted
		}()
	}
	wg.Wait()
	close(results)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent bootstrap: %v", err)
	}
	promotions := 0
	for promoted := range results {
		if promoted {
			promotions++
		}
	}
	if promotions != 1 {
		t.Fatalf("promotions = %d, want exactly 1", promotions)
	}
	if got := countAdmins(t, db); got != 1 {
		t.Fatalf("admins = %d, want exactly 1", got)
	}
	if _, ok := bootstrapMarker(t, db); !ok {
		t.Fatal("bootstrap marker was not written")
	}
}

func TestMigrateLegacyUsersPromotesEarliest(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite", "file:"+path+"?mode=rwc")
	if err != nil {
		t.Fatalf("open legacy database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// The pre-administration users table: no is_admin or suspended columns.
	if _, err := db.Exec(`CREATE TABLE users (
		id TEXT PRIMARY KEY,
		username TEXT NOT NULL,
		email TEXT NOT NULL,
		password_hash TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL
	)`); err != nil {
		t.Fatalf("create legacy users table: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, ?, ?, '', ?)`,
		"11111111-1111-1111-1111-111111111111", "later", "later@example.com", "2026-01-02T00:00:00Z",
	); err != nil {
		t.Fatalf("insert legacy user: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO users (id, username, email, password_hash, created_at) VALUES (?, ?, ?, '', ?)`,
		"22222222-2222-2222-2222-222222222222", "earlier", "earlier@example.com", "2026-01-01T00:00:00Z",
	); err != nil {
		t.Fatalf("insert legacy user: %v", err)
	}

	if err := store.Migrate(ctx, db); err != nil {
		t.Fatalf("migrate legacy database: %v", err)
	}
	promoted, err := EnsureBootstrapAdmin(ctx, db)
	if err != nil {
		t.Fatalf("bootstrap legacy database: %v", err)
	}
	if !promoted {
		t.Fatal("legacy bootstrap did not promote a user")
	}
	if got := countAdmins(t, db); got != 1 {
		t.Fatalf("admins = %d, want 1", got)
	}
	var username string
	if err := db.QueryRow(
		`SELECT username FROM users WHERE is_admin = ?`, true,
	).Scan(&username); err != nil {
		t.Fatalf("read promoted user: %v", err)
	}
	if username != "earlier" {
		t.Fatalf("promoted user = %q, want earliest account", username)
	}
}

func TestSettingsDefaultsRoundTripAndValidation(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)

	settings, err := LoadSettingsFromDB(ctx, db)
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	want := DefaultSettings()
	if settings != want {
		t.Fatalf("defaults = %+v, want %+v", settings, want)
	}

	custom := Settings{
		InstanceName:                "Acme VersionLab",
		AllowPublicRegistration:     false,
		RequireAuthentication:       true,
		DefaultRepositoryVisibility: "public",
	}
	if err := SaveSettings(ctx, mustORM(t, db), custom); err != nil {
		t.Fatalf("save settings: %v", err)
	}

	// A second read through a fresh GORM handle proves settings do not depend
	// on process memory or a restart.
	settings, err = LoadSettingsFromDB(ctx, db)
	if err != nil {
		t.Fatalf("reload settings: %v", err)
	}
	if settings != custom {
		t.Fatalf("reloaded = %+v, want %+v", settings, custom)
	}

	invalidVisibility := custom
	invalidVisibility.DefaultRepositoryVisibility = "internal"
	if err := SaveSettings(ctx, mustORM(t, db), invalidVisibility); err == nil {
		t.Fatal("invalid visibility was accepted")
	}
	emptyName := custom
	emptyName.InstanceName = "   "
	if err := SaveSettings(ctx, mustORM(t, db), emptyName); err == nil {
		t.Fatal("empty instance name was accepted")
	}
}

func TestDefaultRepositoryVisibilityFallsBack(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	orm := mustORM(t, db)
	if got := DefaultRepositoryVisibility(ctx, orm); got != "private" {
		t.Fatalf("default visibility = %q, want private", got)
	}
	if err := SaveSettings(ctx, orm, Settings{
		InstanceName:                "VersionLab",
		AllowPublicRegistration:     true,
		RequireAuthentication:       false,
		DefaultRepositoryVisibility: "public",
	}); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	if got := DefaultRepositoryVisibility(ctx, orm); got != "public" {
		t.Fatalf("default visibility = %q, want public", got)
	}
}

func TestTimestampsAreUTC(t *testing.T) {
	if got := formatTime(time.Date(2026, 1, 2, 3, 4, 5, 0, time.FixedZone("x", 3600))); got != "2026-01-02T02:04:05Z" {
		t.Fatalf("formatTime = %q", got)
	}
}

func TestBootstrapWaitsForAnEligibleAccount(t *testing.T) {
	db := openTestDB(t)
	const suspendedAdmin = "11111111-1111-1111-1111-111111111111"
	const eligible = "22222222-2222-2222-2222-222222222222"
	insertUser(t, db, suspendedAdmin, "suspended-operator", "2026-01-01T00:00:00Z", true)
	if _, err := db.Exec("UPDATE users SET suspended=? WHERE id=?", true, suspendedAdmin); err != nil {
		t.Fatal(err)
	}
	if promoted, err := EnsureBootstrapAdmin(t.Context(), db); err != nil || promoted {
		t.Fatalf("bootstrap with no active account: promoted=%v err=%v", promoted, err)
	}
	if marker, ok := bootstrapMarker(t, db); ok {
		t.Fatalf("bootstrap picked a suspended administrator: %s", marker)
	}
	insertUser(t, db, eligible, "eligible", "2026-01-02T00:00:00Z", false)
	if promoted, err := EnsureBootstrapAdmin(t.Context(), db); err != nil || !promoted {
		t.Fatalf("bootstrap with eligible account: promoted=%v err=%v", promoted, err)
	}
	if marker, _ := bootstrapMarker(t, db); marker != eligible {
		t.Fatalf("bootstrap marker=%q, want eligible account", marker)
	}
}
