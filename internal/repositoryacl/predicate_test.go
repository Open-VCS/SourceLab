package repositoryacl

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPolicyReadAndFinalWriteAgreeOnSQLite(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "policy.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if err := db.Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, statement := range []string{
		"CREATE TABLE repositories (id TEXT PRIMARY KEY, project_id TEXT, owner_id TEXT, archived BOOL DEFAULT FALSE, provisioning_state TEXT DEFAULT 'active', team_grant_generation INTEGER DEFAULT 0)",
		"CREATE TABLE projects (id TEXT PRIMARY KEY, organisation_id TEXT)",
		"CREATE TABLE repository_collaborators (repository_id TEXT, user_id TEXT, role TEXT)",
		"CREATE TABLE memberships (id INTEGER PRIMARY KEY, organisation_id TEXT, user_id TEXT, role TEXT)",
		"CREATE TABLE organisations (id TEXT PRIMARY KEY)",
		"CREATE TABLE organisation_teams (id TEXT PRIMARY KEY, organisation_id TEXT)",
		"CREATE TABLE organisation_team_members (team_id TEXT, membership_id INTEGER)",
		"CREATE TABLE organisation_team_repositories (team_id TEXT, repository_id TEXT, generation INTEGER)",
		"CREATE TABLE users (id TEXT PRIMARY KEY, suspended BOOL DEFAULT FALSE)",
		"CREATE TABLE operation (id INTEGER PRIMARY KEY, allowed BOOL)",
		"INSERT INTO projects VALUES ('project','org')",
		"INSERT INTO repositories (id, project_id, owner_id) VALUES ('repo','project','owner')",
		"INSERT INTO operation VALUES (1,FALSE)",
	} {
		exec(statement)
	}
	for _, trial := range []struct {
		label, direct, org string
		canonical, issues  bool
	}{
		{"owner", "", "", true, true},
		{"no grant", "", "", false, false},
		{"direct reader", "read", "", false, false},
		{"direct writer", "write", "", true, true},
		{"direct admin", "admin", "", true, true},
		{"legacy viewer", "viewer", "", false, false},
		{"legacy developer", "developer", "", false, true},
		{"legacy owner", "owner", "", false, true},
		{"guest", "", "guest", false, false},
		{"reporter", "", "reporter", false, false},
		{"org developer", "", "developer", true, true},
		{"org maintainer", "", "maintainer", true, true},
		{"org owner", "", "owner", true, true},
		{"mixed roles additive", "read", "developer", true, true},
		{"invalid roles", "other", "other", false, false},
	} {
		t.Run(trial.label, func(t *testing.T) {
			actor := trial.label
			exec("INSERT INTO users (id) VALUES (?)", actor)
			exec("INSERT INTO repository_collaborators VALUES ('repo',?,?)", actor, trial.direct)
			exec("INSERT INTO memberships (organisation_id,user_id,role) VALUES ('org',?,?)", actor, trial.org)
			for _, entry := range []struct {
				policy Policy
				want   bool
			}{{Canonical, trial.canonical}, {IssueCompatibility, trial.issues}} {
				var read, written bool
				bound := entry.policy.SQL(PushRepository, "r", "?")
				if err := conn.QueryRowContext(t.Context(), "SELECT "+bound+" FROM repositories r", actor, actor, actor).Scan(&read); err != nil {
					t.Fatal(err)
				}
				correlated := entry.policy.SQL(PushRepository, "r", "u.id")
				exec("UPDATE operation SET allowed=FALSE")
				exec("UPDATE operation SET allowed=TRUE WHERE EXISTS (SELECT 1 FROM repositories r JOIN users u ON u.id=? AND u.suspended=FALSE WHERE r.archived=FALSE AND "+correlated+")", actor)
				if err := conn.QueryRowContext(t.Context(), "SELECT allowed FROM operation").Scan(&written); err != nil {
					t.Fatal(err)
				}
				goGrant := actor == "owner" || entry.policy.DirectAllows(trial.direct, PushRepository) || MembershipAllows(trial.org, PushRepository)
				if read != entry.want || written != entry.want || goGrant != entry.want {
					t.Fatalf("policy %v: expected %v, Go=%v SQL=%v final write=%v", entry.policy, entry.want, goGrant, read, written)
				}
			}
		})
	}
}

func TestPredicateBindsWithEverySupportedDialect(t *testing.T) {
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, dialect := range []gorm.Dialector{
		sqlite.Open(":memory:"),
		postgres.New(postgres.Config{Conn: conn}),
		mysql.New(mysql.Config{Conn: conn, SkipInitializeWithVersion: true}),
	} {
		t.Run(dialect.Name(), func(t *testing.T) {
			db, err := gorm.Open(dialect, &gorm.Config{DryRun: true, DisableAutomaticPing: true})
			if err != nil {
				t.Fatal(err)
			}
			const actor = "actor is data, not SQL"
			bound := Canonical.SQL(PushRepository, "r", "?")
			correlated := IssueCompatibility.SQL(PushRepository, "r", "u.id")
			res := db.Raw("SELECT "+bound+", "+correlated+" FROM repositories r JOIN users u ON u.id=?", actor, actor, actor, actor)
			stmt := res.Statement.SQL.String()
			if res.Error != nil || !slices.Equal(res.Statement.Vars, []any{actor, actor, actor, actor}) || strings.Contains(stmt, actor) {
				t.Fatalf("unexpected SQL binding %q (%+v, %v)", stmt, res.Statement.Vars, res.Error)
			}
			if dialect.Name() == "postgres" {
				for _, bind := range []string{"$1", "$2", "$3", "$4"} {
					if !strings.Contains(stmt, bind) || strings.Contains(stmt, "?") {
						t.Fatalf("missing final PostgreSQL binder %s: %s", bind, stmt)
					}
				}
			} else if strings.Count(stmt, "?") != 4 {
				t.Fatalf("wrong positional bind count: %s", stmt)
			}
		})
	}
}
