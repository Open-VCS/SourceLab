package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

func TestNormalizeSQLiteURL(t *testing.T) {
	tests := []struct {
		name       string
		url        string
		wantDSN    string
		wantPath   string
		wantErrSub string
	}{
		{
			name:     "memory",
			url:      "sqlite::memory:",
			wantDSN:  ":memory:",
			wantPath: "",
		},
		{
			name:     "memory with query",
			url:      "sqlite::memory:?cache=shared",
			wantDSN:  "file::memory:?cache=shared",
			wantPath: "",
		},
		{
			name:     "relative with query",
			url:      "sqlite://./.data/sourcelab.db?mode=rwc",
			wantDSN:  "file:./.data/sourcelab.db?mode=rwc",
			wantPath: "./.data/sourcelab.db",
		},
		{
			name:     "absolute triple slash",
			url:      "sqlite:///tmp/x.db",
			wantDSN:  "file:/tmp/x.db",
			wantPath: "/tmp/x.db",
		},
		{
			name:     "absolute single slash",
			url:      "sqlite:/tmp/x.db",
			wantDSN:  "file:/tmp/x.db",
			wantPath: "/tmp/x.db",
		},
		{
			name:     "relative bare",
			url:      "sqlite:rel/x.db",
			wantDSN:  "file:rel/x.db",
			wantPath: "rel/x.db",
		},
		{
			name:       "not sqlite",
			url:        "postgres://localhost/db",
			wantErrSub: "not a sqlite URL",
		},
		{
			name:       "empty",
			url:        "",
			wantErrSub: "empty database URL",
		},
		{
			name:       "no path",
			url:        "sqlite:",
			wantErrSub: "no database path",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dsn, path, err := normalizeSQLiteURL(tt.url)
			if tt.wantErrSub != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErrSub) {
					t.Fatalf("normalizeSQLiteURL(%q) error = %v, want substring %q", tt.url, err, tt.wantErrSub)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeSQLiteURL(%q) unexpected error: %v", tt.url, err)
			}
			if dsn != tt.wantDSN {
				t.Errorf("dsn = %q, want %q", dsn, tt.wantDSN)
			}
			if path != tt.wantPath {
				t.Errorf("path = %q, want %q", path, tt.wantPath)
			}
		})
	}
}

func TestOpenMemoryAppliesPragmas(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	var foreignKeys int
	if err := db.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys); err != nil {
		t.Fatalf("read foreign_keys pragma: %v", err)
	}
	if foreignKeys != 1 {
		t.Errorf("foreign_keys = %d, want 1", foreignKeys)
	}

	var busyTimeout int
	if err := db.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&busyTimeout); err != nil {
		t.Fatalf("read busy_timeout pragma: %v", err)
	}
	if busyTimeout != 5000 {
		t.Errorf("busy_timeout = %d, want 5000", busyTimeout)
	}
}

func TestOpenCreatesParentDirectoryAndPersists(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "nested", "deeper", "sourcelab.db")
	url := "sqlite://" + dbPath + "?mode=rwc"

	db, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, err := os.Stat(dbPath); err != nil {
		t.Fatalf("database file was not created: %v", err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if _, err := db.ExecContext(
		ctx,
		`INSERT INTO "users" ("id", "username", "email", "created_at") VALUES (?, ?, ?, ?)`,
		"u1", "alice", "alice@example.com", "2026-01-01T00:00:00Z",
	); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()

	var username string
	if err := reopened.QueryRowContext(ctx, `SELECT "username" FROM "users" WHERE "id" = ?`, "u1").Scan(&username); err != nil {
		t.Fatalf("select user after reopen: %v", err)
	}
	if username != "alice" {
		t.Errorf("username = %q, want alice", username)
	}
}

func TestNormalizeDatabaseURLRecognizesSupportedDialects(t *testing.T) {
	tests := []struct {
		url         string
		wantDialect Dialect
		wantDSN     string
	}{
		{url: "sqlite::memory:", wantDialect: DialectSQLite, wantDSN: ":memory:"},
		{url: "sqlite:///tmp/x.db", wantDialect: DialectSQLite, wantDSN: "file:/tmp/x.db"},
		{
			url:         "postgres" + "://localhost:5432/sourcelab?sslmode=disable",
			wantDialect: DialectPostgres,
			wantDSN:     "postgres" + "://localhost:5432/sourcelab?sslmode=disable",
		},
		{url: "postgresql" + "://localhost/db", wantDialect: DialectPostgres, wantDSN: "postgresql" + "://localhost/db"},
		{
			url:         "mysql" + "://" + "root:pass" + "@localhost:3306/sourcelab",
			wantDialect: DialectMySQL,
			wantDSN:     "root:pass" + "@tcp(localhost:3306)/sourcelab?loc=UTC&parseTime=true",
		},
		{
			url:         "mariadb" + "://" + "root:pass" + "@localhost/sourcelab",
			wantDialect: DialectMySQL,
			wantDSN:     "root:pass" + "@tcp(localhost:3306)/sourcelab?loc=UTC&parseTime=true",
		},
	}

	for _, tt := range tests {
		t.Run(tt.url, func(t *testing.T) {
			dialect, dsn, _, err := normalizeDatabaseURL(tt.url)
			if err != nil {
				t.Fatalf("normalizeDatabaseURL(%q): %v", tt.url, err)
			}
			if dialect != tt.wantDialect {
				t.Errorf("dialect = %q, want %q", dialect, tt.wantDialect)
			}
			if dsn != tt.wantDSN {
				t.Errorf("dsn = %q, want %q", dsn, tt.wantDSN)
			}
		})
	}
}

func TestNormalizeDatabaseURLRejectsUnsupportedBackend(t *testing.T) {
	for _, url := range []string{
		"",
		"clickhouse://localhost/db",
		"sqlite:",
	} {
		if _, _, _, err := normalizeDatabaseURL(url); err == nil {
			t.Errorf("normalizeDatabaseURL(%q) succeeded, want error", url)
		}
	}
}

func TestOpenGORMExposesGormAndSql(t *testing.T) {
	ctx := context.Background()
	gormDB, err := OpenGORM(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("OpenGORM: %v", err)
	}
	sqlDB, err := gormDB.DB()
	if err != nil {
		t.Fatalf("gorm.DB.DB: %v", err)
	}
	defer sqlDB.Close()

	if dialect, ok := DialectOf(sqlDB); !ok || dialect != DialectSQLite {
		t.Fatalf("DialectOf = (%q, %v), want (sqlite, true)", dialect, ok)
	}

	if err := gormDB.Exec(
		`CREATE TABLE gorm_probe (id TEXT PRIMARY KEY, value TEXT NOT NULL)`,
	).Error; err != nil {
		t.Fatalf("gorm exec: %v", err)
	}
	if err := gormDB.Exec(`INSERT INTO gorm_probe (id, value) VALUES (?, ?)`, "1", "ok").Error; err != nil {
		t.Fatalf("gorm insert: %v", err)
	}

	var value string
	if err := sqlDB.QueryRowContext(ctx, `SELECT value FROM gorm_probe WHERE id = ?`, "1").Scan(&value); err != nil {
		t.Fatalf("raw select after gorm write: %v", err)
	}
	if value != "ok" {
		t.Errorf("value = %q, want ok", value)
	}
}

func TestMigrateFreshAndIdempotent(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("first Migrate: %v", err)
	}
	first := readLedger(t, db)
	if len(first) != len(migrations) {
		t.Fatalf("ledger has %d rows, want %d", len(first), len(migrations))
	}
	for _, m := range migrations {
		if _, ok := first[m.version]; !ok {
			t.Errorf("ledger missing migration %s", m.version)
		}
	}

	for _, table := range applicationTables {
		if !tableExistsForTest(t, db, table) {
			t.Errorf("expected table %s to exist", table)
		}
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	second := readLedger(t, db)
	if len(second) != len(first) {
		t.Fatalf("second Migrate changed ledger size: %d -> %d", len(first), len(second))
	}
	for version, appliedAt := range first {
		if second[version] != appliedAt {
			t.Errorf("second Migrate rewrote applied_at for %s: %v -> %v", version, appliedAt, second[version])
		}
	}
}

func TestMigrateRepositoriesFinalSchema(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	columns := tableInfo(t, db, "repositories")
	wantColumns := []string{
		"id", "project_id", "storage_id", "owner_id", "slug", "visibility",
		"lore_repository_id", "lore_remote_name", "provisioning_state", "created_at",
	}
	for _, name := range wantColumns {
		if _, ok := columns[name]; !ok {
			t.Errorf("repositories missing column %s", name)
		}
	}
	owner := columns["owner_id"]
	if !owner.notNull {
		t.Errorf("repositories.owner_id must be NOT NULL")
	}
	if owner.typ != "varchar(36)" {
		t.Errorf("repositories.owner_id type = %q, want varchar(36)", owner.typ)
	}

	indexes := tableIndexes(t, db, "repositories")
	for _, name := range []string{
		"idx_repositories_project_slug",
		"idx_repositories_storage_id",
		"idx_repositories_lore_remote_name",
	} {
		if !indexes[name] {
			t.Errorf("repositories missing index %s", name)
		}
	}
}

func TestMigrateRefusesExistingSchemaWithoutLedger(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	if _, err := db.ExecContext(ctx, `
		CREATE TABLE "users" (
			"id" varchar(36) NOT NULL PRIMARY KEY,
			"username" varchar(255) NOT NULL,
			"email" varchar(255) NOT NULL,
			"created_at" timestamp_text NOT NULL
		)`); err != nil {
		t.Fatalf("create pre-existing schema: %v", err)
	}

	err = Migrate(ctx, db)
	if err == nil || !strings.Contains(err.Error(), "refusing to migrate") {
		t.Fatalf("Migrate error = %v, want refusal for existing schema without ledger", err)
	}
	if tableExistsForTest(t, db, "seaql_migrations") {
		t.Errorf("Migrate created a ledger despite refusing to migrate")
	}
}

func TestMigratePreservesExistingData(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	url := "sqlite://" + filepath.Join(dir, "sourcelab.db") + "?mode=rwc"

	db, err := Open(ctx, url)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	mustExec(t, db,
		`INSERT INTO "users" ("id", "username", "email", "created_at") VALUES (?, ?, ?, ?)`,
		"u1", "alice", "alice@example.com", "2026-01-01T00:00:00Z",
	)
	mustExec(t, db,
		`INSERT INTO "organisations" ("id", "slug", "name", "created_at") VALUES (?, ?, ?, ?)`,
		"o1", "acme", "Acme", "2026-01-01T00:00:00Z",
	)
	mustExec(t, db,
		`INSERT INTO "projects" ("id", "organisation_id", "slug", "name", "created_at") VALUES (?, ?, ?, ?, ?)`,
		"p1", "o1", "widgets", "Widgets", "2026-01-01T00:00:00Z",
	)
	mustExec(t, db,
		`INSERT INTO "repositories" (
			"id", "project_id", "storage_id", "owner_id", "slug", "visibility",
			"lore_repository_id", "lore_remote_name", "provisioning_state", "created_at"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"r1", "p1", "s1", "u1", "widgets", "private",
		"lore-1", "alice/widgets", "active", "2026-01-01T00:00:00Z",
	)

	before := readLedger(t, db)
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
	after := readLedger(t, db)
	if len(before) != len(after) {
		t.Fatalf("ledger size changed: %d -> %d", len(before), len(after))
	}

	var (
		username    string
		remoteName  string
		ownerID     string
		provisioned string
	)
	if err := db.QueryRowContext(ctx, `
		SELECT u."username", r."lore_remote_name", r."owner_id", r."provisioning_state"
		FROM "repositories" r
		JOIN "users" u ON u."id" = r."owner_id"
		WHERE r."id" = ?
	`, "r1").Scan(&username, &remoteName, &ownerID, &provisioned); err != nil {
		t.Fatalf("select preserved repository: %v", err)
	}
	if username != "alice" || ownerID != "u1" || remoteName != "alice/widgets" || provisioned != "active" {
		t.Errorf(
			"preserved row = (username=%q, owner_id=%q, remote_name=%q, provisioning_state=%q)",
			username, ownerID, remoteName, provisioned,
		)
	}
}

func TestMigrateAppliesOwnerBackfillToPartialLedger(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	// Simulate a database that stopped just before the owner_id migration, with
	// a real SeaORM ledger recording the migrations that did run.
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatalf("conn: %v", err)
	}
	if err := ensureLedger(ctx, conn); err != nil {
		conn.Close()
		t.Fatalf("ensureLedger: %v", err)
	}
	for _, m := range migrations[:14] {
		if err := applyMigration(ctx, conn, m); err != nil {
			conn.Close()
			t.Fatalf("apply %s: %v", m.version, err)
		}
	}
	conn.Close()

	mustExec(t, db,
		`INSERT INTO "users" ("id", "username", "email", "created_at", "password_hash") VALUES (?, ?, ?, ?, ?)`,
		"u1", "alice", "alice@example.com", "2026-01-01T00:00:00Z", "",
	)
	mustExec(t, db,
		`INSERT INTO "organisations" ("id", "slug", "name", "created_at") VALUES (?, ?, ?, ?)`,
		"o1", "acme", "Acme", "2026-01-01T00:00:00Z",
	)
	mustExec(t, db,
		`INSERT INTO "projects" ("id", "organisation_id", "slug", "name", "created_at") VALUES (?, ?, ?, ?, ?)`,
		"p1", "o1", "widgets", "Widgets", "2026-01-01T00:00:00Z",
	)
	mustExec(t, db,
		`INSERT INTO "repositories" (
			"id", "project_id", "storage_id", "slug", "visibility", "created_at",
			"lore_repository_id", "provisioning_state", "lore_remote_name"
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"r1", "p1", "s1", "widgets", "private", "2026-01-01T00:00:00Z",
		"lore-1", "active", "alice/widgets",
	)

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate from partial ledger: %v", err)
	}

	var ownerID, remoteName string
	if err := db.QueryRowContext(ctx, `
		SELECT "owner_id", "lore_remote_name" FROM "repositories" WHERE "id" = ?
	`, "r1").Scan(&ownerID, &remoteName); err != nil {
		t.Fatalf("select backfilled repository: %v", err)
	}
	if ownerID != "u1" {
		t.Errorf("owner_id = %q, want u1", ownerID)
	}
	if remoteName != "alice/widgets" {
		t.Errorf("lore_remote_name = %q, want alice/widgets", remoteName)
	}

	ledger := readLedger(t, db)
	if len(ledger) != len(migrations) {
		t.Fatalf("ledger has %d rows after Migrate, want %d", len(ledger), len(migrations))
	}

	owner := tableInfo(t, db, "repositories")["owner_id"]
	if !owner.notNull {
		t.Errorf("repositories.owner_id must be NOT NULL after rebuild")
	}
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.ExecContext(context.Background(), query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// readLedger reads the shared seaql_migrations ledger in a dialect-neutral
// way. SQLite stores applied_at as an integer epoch while PostgreSQL and
// MySQL/MariaDB store it as a timestamp, and MySQL quotes identifiers with
// backticks, so both the statement and the scan target adapt to the engine.
func readLedger(t *testing.T, db *sql.DB) map[string]any {
	t.Helper()
	dialect, _ := DialectOf(db)
	query := fmt.Sprintf(
		`SELECT %s, %s FROM %s`,
		quoteIdent(dialect, "version"),
		quoteIdent(dialect, "applied_at"),
		quoteIdent(dialect, "seaql_migrations"),
	)
	rows, err := db.Query(query)
	if err != nil {
		t.Fatalf("read ledger: %v", err)
	}
	defer rows.Close()

	ledger := make(map[string]any)
	for rows.Next() {
		var (
			version   string
			appliedAt any
		)
		if err := rows.Scan(&version, &appliedAt); err != nil {
			t.Fatalf("scan ledger: %v", err)
		}
		ledger[version] = appliedAt
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate ledger: %v", err)
	}
	return ledger
}

// columnIsNotNull reports whether a column rejects NULL on any supported
// engine. SQLite needs PRAGMA while the server engines read information_schema.
func columnIsNotNull(t *testing.T, db *sql.DB, dialect Dialect, table, column string) bool {
	t.Helper()
	if dialect == DialectSQLite {
		return tableInfo(t, db, table)[column].notNull
	}

	var query string
	switch dialect {
	case DialectPostgres:
		query = `SELECT is_nullable FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?`
	case DialectMySQL:
		query = `SELECT is_nullable FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`
	default:
		t.Fatalf("columnIsNotNull: unsupported dialect %q", dialect)
	}

	var nullable string
	if err := db.QueryRow(query, table, column).Scan(&nullable); err != nil {
		t.Fatalf("inspect %s.%s nullability on %s: %v", table, column, dialect, err)
	}
	return strings.EqualFold(nullable, "NO")
}

func tableExistsForTest(t *testing.T, db *sql.DB, name string) bool {
	t.Helper()
	var count int
	if err := db.QueryRow(
		`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`,
		name,
	).Scan(&count); err != nil {
		t.Fatalf("inspect table %s: %v", name, err)
	}
	return count > 0
}

type columnInfo struct {
	typ     string
	notNull bool
}

func tableInfo(t *testing.T, db *sql.DB, table string) map[string]columnInfo {
	t.Helper()
	rows, err := db.Query(`PRAGMA table_info(` + quoteIdentifier(table) + `)`)
	if err != nil {
		t.Fatalf("table_info %s: %v", table, err)
	}
	defer rows.Close()

	columns := make(map[string]columnInfo)
	for rows.Next() {
		var (
			cid        int
			name       string
			typ        string
			notNull    int
			defaultV   any
			primaryKey int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultV, &primaryKey); err != nil {
			t.Fatalf("scan table_info %s: %v", table, err)
		}
		columns[name] = columnInfo{typ: typ, notNull: notNull != 0}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate table_info %s: %v", table, err)
	}
	return columns
}

func tableIndexes(t *testing.T, db *sql.DB, table string) map[string]bool {
	t.Helper()
	rows, err := db.Query(`PRAGMA index_list(` + quoteIdentifier(table) + `)`)
	if err != nil {
		t.Fatalf("index_list %s: %v", table, err)
	}
	defer rows.Close()

	indexes := make(map[string]bool)
	for rows.Next() {
		var (
			seq     int
			name    string
			unique  int
			origin  string
			partial int
		)
		if err := rows.Scan(&seq, &name, &unique, &origin, &partial); err != nil {
			t.Fatalf("scan index_list %s: %v", table, err)
		}
		indexes[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate index_list %s: %v", table, err)
	}
	return indexes
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// TestLiveEngineMatrix runs the migration and persistence contract against
// whatever live engines the operator supplies. It is skipped when
// SOURCELAB_TEST_DATABASE_URLS is unset, so regular unit test runs never need a
// database server. URLs are comma-separated SourceLab DSNs, for example:
//
//	SOURCELAB_TEST_DATABASE_URLS='sqlite:///tmp/sl.db,[REDACTED:connection_string]localhost:5432/sl?sslmode=disable,[REDACTED:connection_string]localhost:3306/sl'
//
// SQLite, PostgreSQL, MySQL, and MariaDB are expected to pass the same checks.
func TestLiveEngineMatrix(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("SOURCELAB_TEST_DATABASE_URLS"))
	if raw == "" {
		t.Skip("SOURCELAB_TEST_DATABASE_URLS not set; skipping live database engine matrix")
	}

	ctx := context.Background()
	for _, rawURL := range strings.Split(raw, ",") {
		url := strings.TrimSpace(rawURL)
		if url == "" {
			continue
		}
		t.Run(url, func(t *testing.T) {
			db, err := Open(ctx, url)
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
			defer db.Close()

			dialect, ok := DialectOf(db)
			if !ok {
				t.Fatalf("DialectOf could not identify engine for %q", url)
			}

			if err := Migrate(ctx, db); err != nil {
				t.Fatalf("first Migrate: %v", err)
			}

			ledger := readLedger(t, db)
			if len(ledger) != len(migrations) {
				t.Fatalf("ledger has %d rows, want %d", len(ledger), len(migrations))
			}
			for _, m := range migrations {
				if _, ok := ledger[m.version]; !ok {
					t.Errorf("ledger missing migration %s on %s", m.version, dialect)
				}
			}

			for _, table := range applicationTables {
				exists, err := tableExistsDB(ctx, db, dialect, table)
				if err != nil {
					t.Fatalf("tableExistsDB(%s): %v", table, err)
				}
				if !exists {
					t.Errorf("expected table %s to exist on %s", table, dialect)
				}
			}

			// The portable path must produce the final repositories shape, not
			// only the tables: owner_id is NOT NULL in the completed schema.
			if !columnIsNotNull(t, db, dialect, "repositories", "owner_id") {
				t.Errorf("repositories.owner_id must be NOT NULL on %s", dialect)
			}

			username := "live-" + time.Now().UTC().Format("20060102150405.000000000")
			insert := fmt.Sprintf(
				`INSERT INTO %s (%s, %s, %s, %s, %s) VALUES (?, ?, ?, ?, ?)`,
				quoteIdent(dialect, "users"),
				quoteIdent(dialect, "id"),
				quoteIdent(dialect, "username"),
				quoteIdent(dialect, "email"),
				quoteIdent(dialect, "password_hash"),
				quoteIdent(dialect, "created_at"),
			)
			mustExec(t, db, insert, username, username, username+"@example.com", "", formatLiveTime(time.Now()))

			// A second Migrate must not rewrite the ledger or lose the row.
			if err := Migrate(ctx, db); err != nil {
				t.Fatalf("second Migrate: %v", err)
			}
			again := readLedger(t, db)
			if len(again) != len(ledger) {
				t.Fatalf("second Migrate changed ledger size: %d -> %d", len(ledger), len(again))
			}
			for version, appliedAt := range ledger {
				if again[version] != appliedAt {
					t.Errorf("second Migrate rewrote applied_at for %s on %s", version, dialect)
				}
			}

			selectUser := fmt.Sprintf(
				`SELECT %s FROM %s WHERE %s = ?`,
				quoteIdent(dialect, "username"),
				quoteIdent(dialect, "users"),
				quoteIdent(dialect, "id"),
			)
			var got string
			if err := db.QueryRowContext(ctx, selectUser, username).Scan(&got); err != nil {
				t.Fatalf("read back inserted user after re-migrate: %v", err)
			}
			if got != username {
				t.Errorf("username = %q, want %q", got, username)
			}

			remove := fmt.Sprintf(`DELETE FROM %s WHERE %s = ?`, quoteIdent(dialect, "users"), quoteIdent(dialect, "id"))
			if _, err := db.ExecContext(ctx, remove, username); err != nil {
				t.Fatalf("cleanup inserted user: %v", err)
			}
		})
	}
}

func formatLiveTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

// TestPortableModelsAutoMigrate validates the schema models used for
// PostgreSQL/MySQL/MariaDB on the one engine available in unit tests. It does
// not replace the live-engine matrix, but it catches broken tags, table names,
// and index definitions before an operator supplies a server.
func TestPortableModelsAutoMigrate(t *testing.T) {
	ctx := context.Background()
	db, err := OpenGORM(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("OpenGORM: %v", err)
	}
	if err := db.AutoMigrate(portableModels()...); err != nil {
		t.Fatalf("AutoMigrate portable models: %v", err)
	}

	dialect, _ := DialectOf(mustSQLDB(t, db))
	for _, table := range applicationTables {
		exists, err := tableExistsDB(ctx, mustSQLDB(t, db), dialect, table)
		if err != nil {
			t.Fatalf("tableExistsDB(%s): %v", table, err)
		}
		if !exists {
			t.Errorf("portable models did not create table %s", table)
		}
	}
}

func mustSQLDB(t *testing.T, gormDB *gorm.DB) *sql.DB {
	t.Helper()
	db, err := gormDB.DB()
	if err != nil {
		t.Fatalf("gorm.DB.DB: %v", err)
	}
	return db
}
