// Package store owns the database persistence boundary for the Go rewrite.
//
// SQLite, PostgreSQL, MySQL, and MariaDB are reached through GORM dialects.
// SQLite is the default and keeps single-writer pragmas. PostgreSQL and the
// MySQL/MariaDB family accept URL-style DSNs and build their schema from the
// same GORM models as SQLite.
//
// Other packages are still being moved to GORM incrementally, so Open keeps
// returning the underlying *sql.DB of the GORM connection. Queries written by
// those packages use portable `?` placeholders; the PostgreSQL driver wrapper
// in this package rewrites them to the native `$1, $2, ...` form at the driver
// boundary. New persistence code should use OpenGORM and GORM models.
package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	glebarezsqlite "github.com/glebarez/sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	gormmysql "gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DefaultDatabaseURL is the SQLite location used when no database URL is
// configured. Server startup and operator tools share it so both target the
// same database by default.
const DefaultDatabaseURL = "sqlite://./.data/versionlab.db?mode=rwc"

// Open opens a database using the URL forms that VersionLab accepts
// and returns its underlying *sql.DB. It is the transitional entry point for
// packages that have not moved to GORM yet; new code should prefer OpenGORM.
//
//	sqlite::memory:
//	sqlite://./relative/path.db?mode=rwc
//	sqlite:///absolute/path.db
//	sqlite:/absolute/path.db
//	sqlite:relative/path.db
//	PostgreSQL URL: host:5432/database?sslmode=require
//	MySQL URL:      host:3306/database?parseTime=true
//	MariaDB URL:    host:3306/database
//
// SQLite pragmas (foreign keys, WAL, busy timeout) are applied to its pooled
// connection before Open returns. PostgreSQL and MySQL/MariaDB use their driver
// defaults and the standard database/sql pool.
func Open(ctx context.Context, databaseURL string) (*sql.DB, error) {
	gormDB, err := OpenGORM(ctx, databaseURL)
	if err != nil {
		return nil, err
	}
	db, err := gormDB.DB()
	if err != nil {
		return nil, fmt.Errorf("store: obtain database handle: %w", err)
	}
	return db, nil
}

// OpenGORM opens a database through a GORM dialect and returns the GORM handle.
// The underlying *sql.DB is available through gorm.DB.DB() for transitional
// callers. GORM itself is configured with the portable `?` placeholder style
// and, for PostgreSQL, goes through the rebinding connector so any remaining
// database/sql callers keep working.
func OpenGORM(ctx context.Context, databaseURL string) (*gorm.DB, error) {
	dialect, dsn, filePath, err := normalizeDatabaseURL(databaseURL)
	if err != nil {
		return nil, err
	}

	if dialect == DialectSQLite && filePath != "" {
		if dir := filepath.Dir(filePath); dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("store: create database directory %q: %w", dir, err)
			}
		}
	}

	gormConfig := &gorm.Config{
		// GORM has no schema to manage at open time; migrations are explicit.
		DisableForeignKeyConstraintWhenMigrating: true,
		Logger:                                   logger.Default.LogMode(logger.Warn),
	}

	var gormDB *gorm.DB
	if dialect == DialectSQLite {
		// The pure-Go GORM SQLite dialect owns the pool. It registers the
		// `sqlite` driver from github.com/glebarez/go-sqlite, which is why this
		// package must not also import modernc.org/sqlite.
		gormDB, err = gorm.Open(&glebarezsqlite.Dialector{DSN: dsn}, gormConfig)
		if err != nil {
			return nil, fmt.Errorf("store: initialize gorm sqlite: %w", err)
		}
		db, dbErr := gormDB.DB()
		if dbErr != nil {
			return nil, fmt.Errorf("store: obtain sqlite handle: %w", dbErr)
		}
		// VersionLab's SQLite configuration is single-writer/single-node. Keeping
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
		return gormDB, nil
	}

	connector, err := openConnector(dialect, dsn)
	if err != nil {
		return nil, err
	}

	db := sql.OpenDB(&backendConnector{dialect: dialect, inner: connector})
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: ping %s: %w", dialect, err)
	}

	gormDB, err = gorm.Open(dialectorFor(dialect, db), gormConfig)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: initialize gorm %s: %w", dialect, err)
	}
	return gormDB, nil
}

// DatabaseLocation reports the dialect for a VersionLab database URL and, for
// file-backed SQLite, the database file path. It is the operator-facing
// counterpart to normalizeDatabaseURL used by backup and restore tooling.
func DatabaseLocation(databaseURL string) (Dialect, string, error) {
	dialect, _, filePath, err := normalizeDatabaseURL(databaseURL)
	if err != nil {
		return "", "", err
	}
	return dialect, filePath, nil
}

// OpenGORMFromDB binds GORM to an existing *sql.DB without reopening the pool.
// It is the transitional helper for packages that still receive a *sql.DB from
// Open: the dialect is recovered from pools opened by this package, and drivers
// this package does not own (such as test handles) fall back to SQLite. Callers
// can migrate incrementally without threading a second database handle through
// their public API.
func OpenGORMFromDB(db *sql.DB) (*gorm.DB, error) {
	if db == nil {
		return nil, errors.New("store: nil database handle")
	}
	dialect, ok := DialectOf(db)
	if !ok {
		dialect = DialectSQLite
	}
	gormDB, err := gorm.Open(dialectorFor(dialect, db), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
		TranslateError:                           true,
		Logger: logger.New(
			log.New(os.Stdout, "\r\n", log.LstdFlags),
			logger.Config{
				SlowThreshold:             200 * time.Millisecond,
				LogLevel:                  logger.Warn,
				IgnoreRecordNotFoundError: true,
				Colorful:                  false,
			},
		),
	})
	if err != nil {
		return nil, fmt.Errorf("store: initialize gorm %s from existing handle: %w", dialect, err)
	}
	return gormDB, nil
}

// dialectorFor binds a GORM dialect to an already configured *sql.DB. Reusing
// the existing pool keeps the pure-Go SQLite driver, URL normalization, and the
// PostgreSQL placeholder rebinding intact while making GORM the dialector.
func dialectorFor(dialect Dialect, db *sql.DB) gorm.Dialector {
	switch dialect {
	case DialectPostgres:
		return postgres.New(postgres.Config{Conn: db})
	case DialectMySQL:
		return gormmysql.New(gormmysql.Config{Conn: db})
	default:
		return &glebarezsqlite.Dialector{Conn: db}
	}
}

func openConnector(dialect Dialect, dsn string) (driver.Connector, error) {
	switch dialect {
	case DialectPostgres:
		config, err := pgx.ParseConfig(dsn)
		if err != nil {
			return nil, fmt.Errorf("store: configure postgres: %w", err)
		}
		return stdlib.GetConnector(*config), nil
	case DialectMySQL:
		config, err := mysql.ParseDSN(dsn)
		if err != nil {
			return nil, fmt.Errorf("store: configure mysql: %w", err)
		}
		connector, err := mysql.NewConnector(config)
		if err != nil {
			return nil, fmt.Errorf("store: configure mysql: %w", err)
		}
		return connector, nil
	default:
		return nil, fmt.Errorf("store: unsupported database backend %q", dialect)
	}
}

func normalizeDatabaseURL(databaseURL string) (Dialect, string, string, error) {
	if databaseURL == "" {
		return "", "", "", errors.New("store: empty database URL")
	}

	scheme := databaseURL
	if i := strings.IndexByte(scheme, ':'); i > 0 {
		scheme = scheme[:i]
	}

	switch strings.ToLower(scheme) {
	case "sqlite":
		dsn, filePath, err := normalizeSQLiteURL(databaseURL)
		return DialectSQLite, dsn, filePath, err
	case "postgres", "postgresql":
		if _, err := pgx.ParseConfig(databaseURL); err != nil {
			return "", "", "", fmt.Errorf("store: parse postgres URL: %w", err)
		}
		return DialectPostgres, databaseURL, "", nil
	case "mysql", "mariadb":
		dsn, err := normalizeMySQLURL(databaseURL)
		return DialectMySQL, dsn, "", err
	default:
		return "", "", "", fmt.Errorf(
			"store: unsupported database backend %q: expected sqlite, postgres, mysql, or mariadb",
			scheme,
		)
	}
}

// normalizeSQLiteURL translates the common SQLite URL spelling into a DSN that
// the pure-Go SQLite driver understands. It returns the path only for file-backed
// databases so Open can create missing parent directories.
func normalizeSQLiteURL(databaseURL string) (dsn, filePath string, err error) {
	if databaseURL == "" {
		return "", "", errors.New("store: empty database URL")
	}
	if !strings.HasPrefix(databaseURL, "sqlite:") {
		return "", "", fmt.Errorf("store: not a sqlite URL: %q", databaseURL)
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

// normalizeMySQLURL converts a URL-style MySQL/MariaDB DSN into the
// go-sql-driver/mysql DSN form (`user:pass@tcp(host:port)/db?params`).
func normalizeMySQLURL(databaseURL string) (string, error) {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return "", fmt.Errorf("store: parse mysql URL: %w", err)
	}

	host := parsed.Host
	switch {
	case host == "":
		host = "127.0.0.1:3306"
	default:
		if _, _, splitErr := net.SplitHostPort(host); splitErr != nil {
			host = net.JoinHostPort(strings.Trim(host, "[]"), "3306")
		}
	}

	var credentials string
	if parsed.User != nil {
		credentials = parsed.User.String() + "@"
	}

	query := parsed.Query()
	if query.Get("parseTime") == "" {
		query.Set("parseTime", "true")
	}
	if query.Get("loc") == "" {
		query.Set("loc", "UTC")
	}

	dsn := fmt.Sprintf(
		"%stcp(%s)/%s?%s",
		credentials,
		host,
		strings.TrimPrefix(parsed.EscapedPath(), "/"),
		query.Encode(),
	)
	if _, err := mysql.ParseDSN(dsn); err != nil {
		return "", fmt.Errorf("store: parse mysql URL: %w", err)
	}
	return dsn, nil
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
