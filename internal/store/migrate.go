package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Migrate creates or updates the application schema with GORM's portable
// AutoMigrate after migrating existing Team and access-group identifiers.
// Fresh installations are built from the current GORM models, so the same code path
// runs on SQLite, PostgreSQL, MySQL, and MariaDB.
//
// AutoMigrate is additive. It adds missing tables, columns, and indexes while
// leaving existing rows untouched, which also makes repeated calls safe.
func Migrate(ctx context.Context, db *sql.DB) error {
	if db == nil {
		return errors.New("store: nil database handle")
	}

	dialect, _ := DialectOf(db)
	if err := migrateTeamSchema(ctx, db, dialect); err != nil {
		return fmt.Errorf("store: migrate Team schema: %w", err)
	}
	gormDB, err := gorm.Open(dialectorFor(dialect, db), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
		Logger:                                   logger.Default.LogMode(logger.Warn),
	})
	if err != nil {
		return fmt.Errorf("store: initialize gorm %s for migration: %w", dialect, err)
	}

	if err := gormDB.WithContext(ctx).AutoMigrate(schemaModels()...); err != nil {
		return fmt.Errorf("store: auto-migrate %s schema: %w", dialect, err)
	}
	if err := backfillRepositoryWorkNumbers(gormDB.WithContext(ctx)); err != nil {
		return fmt.Errorf("store: assign repository work numbers: %w", err)
	}
	if err := migrateSessionDigests(ctx, db, dialect); err != nil {
		return err
	}
	if err := backfillPullComparisonVersions(gormDB.WithContext(ctx)); err != nil {
		return fmt.Errorf("store: record existing pull request comparison pins: %w", err)
	}
	return nil
}

// SchemaStatus reports how many application tables exist out of the total that
// a fresh installation should have. It backs operator diagnostics and is
// intentionally scoped to the current schema; restore preflight uses the
// database-wide inventory in RestoreTableNames.
func SchemaStatus(ctx context.Context, db *sql.DB) (present, total int, err error) {
	if db == nil {
		return 0, 0, errors.New("store: nil database handle")
	}
	dialect, _ := DialectOf(db)
	tables := applicationTables()
	for _, name := range tables {
		exists, err := tableExistsDB(ctx, db, dialect, name)
		if err != nil {
			return present, len(tables), err
		}
		if exists {
			present++
		}
	}
	return present, len(tables), nil
}

// tableExistsDB reports whether a table exists on the given backend. It keeps
// engine-specific catalog queries behind one helper for tests and health checks.
func tableExistsDB(ctx context.Context, db *sql.DB, dialect Dialect, name string) (bool, error) {
	var query string
	switch dialect {
	case DialectPostgres:
		query = `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = current_schema() AND table_name = ?`
	case DialectMySQL:
		query = `SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE() AND table_name = ?`
	default:
		query = `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = ?`
	}

	var count int
	if err := db.QueryRowContext(ctx, query, name).Scan(&count); err != nil {
		return false, fmt.Errorf("store: inspect %s schema for %q: %w", dialect, name, err)
	}
	return count > 0, nil
}
