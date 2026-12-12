package store

import (
	"context"
	"slices"
	"strings"
	"testing"
)

// The migrated SQLite catalog is the ground truth for what a fresh install
// creates. Comparing in both directions catches models that have no table name
// as well as hand-maintained lists that have gone stale.
func TestApplicationTablesMatchMigratedSQLiteCatalog(t *testing.T) {
	ctx := context.Background()
	db, err := OpenGORM(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("OpenGORM: %v", err)
	}
	if err := db.AutoMigrate(schemaModels()...); err != nil {
		t.Fatalf("AutoMigrate schema models: %v", err)
	}
	sqlDB := mustSQLDB(t, db)
	defer sqlDB.Close()

	rows, err := sqlDB.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatalf("read migrated catalog: %v", err)
	}
	defer rows.Close()
	var migrated []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatalf("scan migrated table: %v", err)
		}
		migrated = append(migrated, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("read migrated catalog: %v", err)
	}

	derived := applicationTables()
	if slices.Equal(migrated, derived) {
		return
	}
	for _, name := range derived {
		if !slices.Contains(migrated, name) {
			t.Errorf("schema models declare %q but the migrated catalog does not create it", name)
		}
	}
	for _, name := range migrated {
		if !slices.Contains(derived, name) {
			t.Errorf("migrated catalog creates %q but no schema model declares it", name)
		}
	}
}

func TestRestoreTableNamesIncludeLegacyAndLore(t *testing.T) {
	names := RestoreTableNames()
	if !slices.IsSorted(names) {
		t.Errorf("RestoreTableNames is not sorted: %v", names)
	}
	for _, current := range applicationTables() {
		if !slices.Contains(names, current) {
			t.Errorf("restore inventory is missing current table %q", current)
		}
	}
	for _, rename := range teamTableRenames {
		if !slices.Contains(names, rename.old) {
			t.Errorf("restore inventory is missing legacy table %q", rename.old)
		}
	}
	if !slices.Contains(names, "seaql_migrations") {
		t.Error("restore inventory is missing Lore's seaql_migrations ledger")
	}
}

func TestExistingRestoreTablesScopesRecognizedTables(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	for _, statement := range []string{
		`CREATE TABLE users (id TEXT PRIMARY KEY)`,
		`CREATE TABLE organisations (id TEXT PRIMARY KEY)`,
		`CREATE TABLE seaql_migrations (version TEXT PRIMARY KEY)`,
		`CREATE TABLE unrelated_widgets (id TEXT PRIMARY KEY)`,
	} {
		if _, err := db.ExecContext(ctx, statement); err != nil {
			t.Fatalf("create fixture table: %v", err)
		}
	}

	got, err := ExistingRestoreTables(ctx, db, DialectSQLite)
	if err != nil {
		t.Fatalf("ExistingRestoreTables: %v", err)
	}
	want := []string{"organisations", "seaql_migrations", "users"}
	if !slices.Equal(got, want) {
		t.Fatalf("ExistingRestoreTables = %v, want %v (unrelated tables must not count)", got, want)
	}
}

func TestRestoreInventoryQueryScopesEngines(t *testing.T) {
	names := []string{"users", "organisations"}
	pg, pgArgs := restoreInventoryQuery(DialectPostgres, names)
	if !strings.Contains(pg, "information_schema.tables") || strings.Contains(pg, "current_schema") ||
		!strings.Contains(pg, "table_name IN (?,?)") || !strings.Contains(pg, "left(table_schema, 3) <> 'pg_'") {
		t.Fatalf("PostgreSQL inventory query is not database-wide: %s", pg)
	}
	if strings.Contains(pg, "table_type") {
		t.Fatalf("PostgreSQL inventory query regained a table_type filter: %s", pg)
	}
	my, myArgs := restoreInventoryQuery(DialectMySQL, names)
	if !strings.Contains(my, "table_schema = DATABASE()") || !strings.Contains(my, "table_name IN (?,?)") {
		t.Fatalf("MySQL inventory query is not scoped to DATABASE(): %s", my)
	}
	if strings.Contains(my, "table_type") {
		t.Fatalf("MySQL inventory query regained a table_type filter and would miss system-versioned tables: %s", my)
	}
	sl, slArgs := restoreInventoryQuery(DialectSQLite, names)
	if !strings.Contains(sl, "sqlite_master") || !strings.Contains(sl, "name IN (?,?)") {
		t.Fatalf("SQLite inventory query does not use sqlite_master: %s", sl)
	}
	for _, args := range [][]any{pgArgs, myArgs, slArgs} {
		if !slices.Equal(args, []any{"users", "organisations"}) {
			t.Fatalf("inventory names were not bound as parameters: %v", args)
		}
	}
}

func TestExistingRestoreTablesSurfacesCatalogErrors(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, "sqlite::memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := ExistingRestoreTables(ctx, db, DialectSQLite); err == nil {
		t.Fatal("closed catalog did not surface an error")
	}
}
