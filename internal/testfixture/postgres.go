package testfixture

import (
	"net"
	"net/url"
	"regexp"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
)

var fixturePostgresDB = regexp.MustCompile(`^/sourcelab_fixture_[a-z0-9_]+$`)

// PostgresFixtureURL requires a closed set of URI components so neither pgx nor libpq can be
// redirected with host, hostaddr, service or search_path query parameters.
func PostgresFixtureURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "postgres" || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" ||
		u.User == nil || u.User.Username() != "sourcelab_fixture" || !fixturePostgresDB.MatchString(u.Path) ||
		u.RawPath != "" || u.Fragment != "" || u.RawQuery != "sslmode=disable" {
		return nil, false
	}
	return u, true
}

// RequireEmptyPostgres refuses to run against a populated user schema.
func RequireEmptyPostgres(t testing.TB, dsn string) {
	t.Helper()
	db, err := store.Open(t.Context(), dsn)
	if err != nil {
		t.Fatal("could not open the disposable PostgreSQL database")
	}
	defer db.Close()
	var n int
	err = db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM information_schema.tables
		WHERE table_schema NOT IN ('pg_catalog', 'information_schema')`).Scan(&n)
	if err != nil || n != 0 {
		t.Fatalf("disposable PostgreSQL database must have an empty user schema, got %d tables", n)
	}
}
