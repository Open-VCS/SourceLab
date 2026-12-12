package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"gorm.io/gorm/schema"
)

// applicationTables derives the table names GORM creates for schemaModels.
// Deriving them from the models keeps diagnostics, restore preflight, and the
// migration tests from drifting apart when a model is added or renamed.
var applicationTables = sync.OnceValue(func() []string {
	cache := &sync.Map{}
	seen := make(map[string]struct{}, len(schemaModels()))
	for _, model := range schemaModels() {
		parsed, err := schema.Parse(model, cache, &schema.NamingStrategy{})
		if err != nil {
			panic(fmt.Sprintf("store: parse schema model %T: %v", model, err))
		}
		if parsed.Table != "" {
			seen[parsed.Table] = struct{}{}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
})

// restoreInventoryNames bounds each catalog lookup so an oversized inventory
// cannot exceed a backend's placeholder limit.
const restoreInventoryBatch = 400

// RestoreTableNames reports every table name that identifies an existing
// SourceLab or Lore database. Alongside the current models it includes the
// source names from the Team schema rename and Lore's own migration ledger, so
// a pre-rename database or a Lore-only database is not mistaken for an empty
// restore target.
func RestoreTableNames() []string {
	names := append([]string(nil), applicationTables()...)
	for _, item := range teamTableRenames {
		names = append(names, item.old)
	}
	names = append(names, "seaql_migrations")
	slices.Sort(names)
	return slices.Compact(names)
}

// ExistingRestoreTables returns the restore inventory tables that already
// exist in the target database. PostgreSQL is inspected across every user
// schema because a logical archive is database-wide; MySQL is scoped to
// DATABASE() because its dumps are single-database. Names are bound as query
// parameters and catalog failures are returned to the caller.
func ExistingRestoreTables(ctx context.Context, db *sql.DB, dialect Dialect) ([]string, error) {
	if db == nil {
		return nil, errors.New("store: nil database handle")
	}
	nameList := RestoreTableNames()
	found := make([]string, 0, len(nameList))
	for start := 0; start < len(nameList); start += restoreInventoryBatch {
		end := min(start+restoreInventoryBatch, len(nameList))
		query, args := restoreInventoryQuery(dialect, nameList[start:end])
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, fmt.Errorf("store: inspect %s restore inventory: %w", dialect, err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("store: read %s restore inventory: %w", dialect, err)
			}
			found = append(found, name)
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return nil, fmt.Errorf("store: read %s restore inventory: %w", dialect, err)
		}
	}
	slices.Sort(found)
	return slices.Compact(found), nil
}

func restoreInventoryQuery(dialect Dialect, names []string) (string, []any) {
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(names)), ",")
	args := make([]any, len(names))
	for i, name := range names {
		args[i] = name
	}
	var query string
	switch dialect {
	case DialectPostgres:
		// No table_type filter: PostgreSQL catalogs can report non-ordinary
		// relkinds, and the previous inventory treated any visible relation as
		// existing data.
		query = `SELECT DISTINCT table_name FROM information_schema.tables
			WHERE table_schema NOT IN ('pg_catalog', 'information_schema')
				AND left(table_schema, 3) <> 'pg_'
				AND table_name IN (` + placeholders + `)`
	case DialectMySQL:
		// No table_type filter: MySQL/MariaDB report system-versioned tables
		// with a non-'BASE TABLE' type, but they are still existing data.
		query = `SELECT table_name FROM information_schema.tables
			WHERE table_schema = DATABASE()
				AND table_name IN (` + placeholders + `)`
	default:
		query = `SELECT name FROM sqlite_master WHERE type = 'table' AND name IN (` + placeholders + `)`
	}
	return query, args
}
