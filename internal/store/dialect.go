package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"strings"

	glebarezsqlite "github.com/glebarez/go-sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/stdlib"
)

// Dialect identifies a supported SQL backend. The values mirror the SeaORM
// DatabaseBackend names used by the Rust implementation so the migration
// ledger and behaviour stay aligned.
type Dialect string

const (
	DialectSQLite   Dialect = "sqlite"
	DialectPostgres Dialect = "postgres"
	DialectMySQL    Dialect = "mysql"
)

func (d Dialect) String() string { return string(d) }

type dialectProvider interface {
	Dialect() Dialect
}

// backendConnector wraps a backend driver.Connector so the resulting *sql.DB
// can report its Dialect and, for PostgreSQL, transparently rebind `?`
// placeholders to the native `$1, $2, ...` form. Keeping the rebinding in the
// driver boundary means existing packages that write portable `?` queries keep
// working unchanged on every backend.
type backendConnector struct {
	dialect Dialect
	inner   driver.Connector
}

func (c *backendConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	if c.dialect == DialectPostgres {
		return &rebindConn{Conn: conn}, nil
	}
	return conn, nil
}

func (c *backendConnector) Driver() driver.Driver {
	return &backendDriver{dialect: c.dialect, inner: c.inner.Driver()}
}

type backendDriver struct {
	dialect Dialect
	inner   driver.Driver
}

func (d *backendDriver) Open(name string) (driver.Conn, error) { return d.inner.Open(name) }

func (d *backendDriver) Dialect() Dialect { return d.dialect }

// DialectOf reports the database dialect for a *sql.DB. It returns false for
// connections that were not opened by this package and are not one of the
// supported drivers.
func DialectOf(db *sql.DB) (Dialect, bool) {
	if db == nil {
		return "", false
	}
	if provider, ok := db.Driver().(dialectProvider); ok {
		return provider.Dialect(), true
	}
	switch db.Driver().(type) {
	case *glebarezsqlite.Driver:
		return DialectSQLite, true
	case *mysql.MySQLDriver:
		return DialectMySQL, true
	case *stdlib.Driver:
		return DialectPostgres, true
	}
	return "", false
}

// quoteIdent quotes an identifier for the given dialect. SQLite and PostgreSQL
// use ANSI double quotes; MySQL uses backticks.
func quoteIdent(dialect Dialect, name string) string {
	if dialect == DialectMySQL {
		return "`" + strings.ReplaceAll(name, "`", "``") + "`"
	}
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// rebindConn rewrites portable `?` placeholders for drivers that require the
// PostgreSQL `$n` form.
type rebindConn struct {
	driver.Conn
}

func (c *rebindConn) Prepare(query string) (driver.Stmt, error) {
	return c.Conn.Prepare(rebindPostgres(query))
}

func (c *rebindConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if preparer, ok := c.Conn.(driver.ConnPrepareContext); ok {
		return preparer.PrepareContext(ctx, rebindPostgres(query))
	}
	return c.Conn.Prepare(rebindPostgres(query))
}

func (c *rebindConn) Begin() (driver.Tx, error) { return c.Conn.Begin() }

func (c *rebindConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	if beginner, ok := c.Conn.(driver.ConnBeginTx); ok {
		return beginner.BeginTx(ctx, opts)
	}
	return c.Conn.Begin()
}

func (c *rebindConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	if execer, ok := c.Conn.(driver.ExecerContext); ok {
		return execer.ExecContext(ctx, rebindPostgres(query), args)
	}
	return execWithPrepare(ctx, c.Conn, rebindPostgres(query), args)
}

func (c *rebindConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if queryer, ok := c.Conn.(driver.QueryerContext); ok {
		return queryer.QueryContext(ctx, rebindPostgres(query), args)
	}
	return queryWithPrepare(ctx, c.Conn, rebindPostgres(query), args)
}

// CheckNamedValue forwards the underlying driver's argument conversion. This
// matters for pgx, whose NamedValueChecker preserves typed query options such
// as pgx.QueryExecMode that the default database/sql converter would silently
// turn into plain integers.
func (c *rebindConn) CheckNamedValue(nv *driver.NamedValue) error {
	if checker, ok := c.Conn.(driver.NamedValueChecker); ok {
		return checker.CheckNamedValue(nv)
	}
	return driver.ErrSkip
}

func (c *rebindConn) Ping(ctx context.Context) error {
	if pinger, ok := c.Conn.(driver.Pinger); ok {
		return pinger.Ping(ctx)
	}
	return nil
}

func (c *rebindConn) ResetSession(ctx context.Context) error {
	if resetter, ok := c.Conn.(driver.SessionResetter); ok {
		return resetter.ResetSession(ctx)
	}
	return nil
}

func (c *rebindConn) IsValid() bool {
	if validator, ok := c.Conn.(driver.Validator); ok {
		return validator.IsValid()
	}
	return true
}

func execWithPrepare(ctx context.Context, conn driver.Conn, query string, args []driver.NamedValue) (driver.Result, error) {
	stmt, err := prepareDriverStmt(ctx, conn, query)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	return execStmt(ctx, stmt, args)
}

func queryWithPrepare(ctx context.Context, conn driver.Conn, query string, args []driver.NamedValue) (driver.Rows, error) {
	stmt, err := prepareDriverStmt(ctx, conn, query)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	return queryStmt(ctx, stmt, args)
}

func prepareDriverStmt(ctx context.Context, conn driver.Conn, query string) (driver.Stmt, error) {
	if preparer, ok := conn.(driver.ConnPrepareContext); ok {
		return preparer.PrepareContext(ctx, query)
	}
	return conn.Prepare(query)
}

func execStmt(ctx context.Context, stmt driver.Stmt, args []driver.NamedValue) (driver.Result, error) {
	if execer, ok := stmt.(driver.StmtExecContext); ok {
		return execer.ExecContext(ctx, args)
	}
	values := make([]driver.Value, len(args))
	for i, arg := range args {
		values[i] = arg.Value
	}
	return stmt.Exec(values)
}

func queryStmt(ctx context.Context, stmt driver.Stmt, args []driver.NamedValue) (driver.Rows, error) {
	if queryer, ok := stmt.(driver.StmtQueryContext); ok {
		return queryer.QueryContext(ctx, args)
	}
	values := make([]driver.Value, len(args))
	for i, arg := range args {
		values[i] = arg.Value
	}
	return stmt.Query(values)
}

// rebindPostgres converts `?` placeholders to PostgreSQL's `$1, $2, ...`
// form. Placeholders inside single-quoted strings, quoted identifiers, line
// or block comments, and dollar-quoted strings are left untouched.
func rebindPostgres(query string) string {
	if !strings.ContainsRune(query, '?') {
		return query
	}

	var b strings.Builder
	b.Grow(len(query) + 8)

	var (
		single       bool
		double       bool
		lineComment  bool
		blockComment int
		dollarTag    string
		index        int
	)

	for i := 0; i < len(query); i++ {
		ch := query[i]

		if lineComment {
			b.WriteByte(ch)
			if ch == '\n' {
				lineComment = false
			}
			continue
		}
		if blockComment > 0 {
			b.WriteByte(ch)
			if ch == '*' && i+1 < len(query) && query[i+1] == '/' {
				b.WriteByte('/')
				i++
				blockComment--
			} else if ch == '/' && i+1 < len(query) && query[i+1] == '*' {
				b.WriteByte('*')
				i++
				blockComment++
			}
			continue
		}
		if dollarTag != "" {
			if strings.HasPrefix(query[i:], dollarTag) {
				b.WriteString(dollarTag)
				i += len(dollarTag) - 1
				dollarTag = ""
				continue
			}
			b.WriteByte(ch)
			continue
		}
		if single {
			b.WriteByte(ch)
			if ch == '\'' {
				if i+1 < len(query) && query[i+1] == '\'' {
					b.WriteByte('\'')
					i++
					continue
				}
				single = false
			}
			continue
		}
		if double {
			b.WriteByte(ch)
			if ch == '"' {
				if i+1 < len(query) && query[i+1] == '"' {
					b.WriteByte('"')
					i++
					continue
				}
				double = false
			}
			continue
		}

		switch {
		case ch == '\'':
			single = true
			b.WriteByte(ch)
		case ch == '"':
			double = true
			b.WriteByte(ch)
		case ch == '-' && i+1 < len(query) && query[i+1] == '-':
			lineComment = true
			b.WriteString("--")
			i++
		case ch == '/' && i+1 < len(query) && query[i+1] == '*':
			blockComment = 1
			b.WriteString("/*")
			i++
		case ch == '$':
			if tag, ok := dollarQuoteTag(query[i:]); ok {
				dollarTag = tag
				b.WriteString(tag)
				i += len(tag) - 1
			} else {
				b.WriteByte(ch)
			}
		case ch == '?':
			index++
			fmt.Fprintf(&b, "$%d", index)
		default:
			b.WriteByte(ch)
		}
	}

	return b.String()
}

func dollarQuoteTag(s string) (string, bool) {
	if len(s) < 2 || s[0] != '$' {
		return "", false
	}
	for i := 1; i < len(s); i++ {
		switch {
		case s[i] == '$':
			return s[:i+1], true
		case (s[i] >= 'a' && s[i] <= 'z') || (s[i] >= 'A' && s[i] <= 'Z') ||
			(s[i] >= '0' && s[i] <= '9') || s[i] == '_':
			continue
		default:
			return "", false
		}
	}
	return "", false
}
