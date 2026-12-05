// Package store owns the SQLite persistence boundary for the Go rewrite.
//
// This package currently supports SQLite only, matching the first porting
// slice. PostgreSQL and MySQL URLs are rejected explicitly instead of being
// silently interpreted as something else.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

const sqliteDriverName = "sqlite"

// Open opens a SQLite database using the subset of the SeaORM/sqlx URL forms
// that SourceLab uses:
//
//	sqlite::memory:
//	sqlite://./relative/path.db?mode=rwc
//	sqlite:///absolute/path.db
//	sqlite:/absolute/path.db
//	sqlite:relative/path.db
//
// The returned *sql.DB is limited to a single connection, mirroring the
// existing SourceLab SQLite configuration. SQLite pragmas (foreign keys, WAL,
// busy timeout) are applied to that connection before Open returns.
//
// Non-SQLite schemes are not ported yet and produce a descriptive error.
func Open(ctx context.Context, databaseURL string) (*sql.DB, error) {
	dsn, filePath, err := normalizeSQLiteURL(databaseURL)
	if err != nil {
		return nil, err
	}

	if filePath != "" {
		if dir := filepath.Dir(filePath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("store: create database directory %q: %w", dir, err)
			}
		}
	}

	db, err := sql.Open(sqliteDriverName, dsn)
	if err != nil {
		return nil, fmt.Errorf("store: open sqlite: %w", err)
	}

	// SourceLab's SQLite configuration is single-writer/single-node. Keeping
	// one pooled connection also makes the PRAGMA setup below stable.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: ping sqlite: %w", err)
	}
	if err := applySQLitePragmas(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}

	return db, nil
}

// normalizeSQLiteURL translates the SeaORM/sqlx URL spelling into a DSN that
// modernc.org/sqlite understands. It returns the path only for file-backed
// databases so Open can create missing parent directories.
func normalizeSQLiteURL(databaseURL string) (dsn, filePath string, err error) {
	if databaseURL == "" {
		return "", "", errors.New("store: empty database URL")
	}
	if !strings.HasPrefix(databaseURL, "sqlite:") {
		scheme := databaseURL
		if i := strings.IndexByte(scheme, ':'); i > 0 {
			scheme = scheme[:i]
		}
		return "", "", fmt.Errorf(
			"store: unsupported database backend %q: this port currently supports SQLite only",
			scheme,
		)
	}

	rest := strings.TrimPrefix(databaseURL, "sqlite:")
	query := ""
	if i := strings.IndexByte(rest, '?'); i >= 0 {
		query = rest[i+1:]
		rest = rest[:i]
	}

	switch {
	case rest == "":
		return "", "", errors.New("store: sqlite URL has no database path")
	case rest == ":memory:" || strings.HasPrefix(rest, ":memory:"):
		if query == "" {
			return ":memory:", "", nil
		}
		return "file::memory:?" + query, "", nil
	case strings.HasPrefix(rest, "//"):
		// sqlite:///abs -> /abs, sqlite://./rel -> ./rel,
		// sqlite://host/path -> host/path (same shape as the Rust helper).
		filePath = strings.TrimPrefix(rest, "//")
	case strings.HasPrefix(rest, "/"):
		filePath = rest
	default:
		filePath = rest
	}

	if filePath == "" {
		return "", "", errors.New("store: sqlite URL has no database path")
	}

	dsn = "file:" + filePath
	if query != "" {
		dsn += "?" + query
	}
	return dsn, filePath, nil
}

func applySQLitePragmas(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		return fmt.Errorf("store: enable sqlite foreign keys: %w", err)
	}
	var journalMode string
	if err := db.QueryRowContext(ctx, "PRAGMA journal_mode = WAL").Scan(&journalMode); err != nil {
		return fmt.Errorf("store: enable sqlite WAL mode: %w", err)
	}
	if _, err := db.ExecContext(ctx, "PRAGMA busy_timeout = 5000"); err != nil {
		return fmt.Errorf("store: set sqlite busy timeout: %w", err)
	}
	return nil
}
