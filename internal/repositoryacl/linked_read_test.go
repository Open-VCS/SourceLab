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

func TestLinkedReadFiltersStoredRolesBeforePagination(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "linked.db")), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	exec := func(query string, args ...any) {
		t.Helper()
		if err := db.WithContext(t.Context()).Exec(query, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("CREATE TABLE repositories (id VARCHAR(36) PRIMARY KEY, project_id VARCHAR(36), owner_id VARCHAR(36), visibility VARCHAR(16), provisioning_state VARCHAR(16))")
	exec("CREATE TABLE projects (id VARCHAR(36) PRIMARY KEY, organisation_id VARCHAR(36))")
	exec("CREATE TABLE memberships (organisation_id VARCHAR(36), user_id VARCHAR(36), role VARCHAR(16))")
	exec("CREATE TABLE repository_collaborators (repository_id VARCHAR(36), user_id VARCHAR(36), role VARCHAR(16))")
	exec("INSERT INTO projects VALUES ('p','my-org'),('q','other-org')")
	exec(`INSERT INTO repositories VALUES
		('00-foreign','q','someone','private','active'),
		('01-public','q','someone','public','active'),
		('02-direct','q','someone','private','active'),
		('03-owned','q','caller','private','active'),
		('04-both','p','someone','private','active'),
		('05-inactive','p','caller','private','pending')`)
	for _, role := range []string{"guest", "reporter", "developer", "maintainer", "owner", "bad"} {
		exec("INSERT INTO memberships VALUES ('my-org',?,?)", "member/"+role, role)
	}
	for _, role := range []string{"read", "write", "admin", "viewer", "bad"} {
		exec("INSERT INTO repository_collaborators VALUES ('02-direct',?,?)", "collab/"+role, role)
	}
	exec("INSERT INTO memberships VALUES ('my-org','caller','guest')")
	exec("INSERT INTO repository_collaborators VALUES ('02-direct','caller','write'),('04-both','caller','admin')")
	read := func(actor string, public bool, limit, offset int) []string {
		t.Helper()
		sql, binds := LinkedRead(actor)
		if public {
			sql = "(r.visibility = 'public' OR " + sql + ")"
		}
		var ids []string
		q := db.Table("repositories r").Where("r.provisioning_state = 'active' AND "+sql, binds...).
			Order("r.id").Limit(limit).Offset(offset)
		if err := q.Pluck("r.id", &ids).Error; err != nil {
			t.Fatal(err)
		}
		return ids
	}
	assertRows := func(got, want []string) {
		t.Helper()
		if !slices.Equal(got, want) {
			t.Fatalf("linked read got %v, want %v", got, want)
		}
	}
	for _, role := range []string{"guest", "reporter", "developer", "maintainer", "owner", "bad"} {
		expect := []string{"04-both"}
		if !MembershipAllows(role, ViewRepository) {
			expect = nil
		}
		assertRows(read("member/"+role, false, 20, 0), expect)
	}
	for _, role := range []string{"read", "write", "admin", "viewer", "bad"} {
		expect := []string{"02-direct"}
		if !DirectAllows(role, ViewRepository) {
			expect = nil
		}
		assertRows(read("collab/"+role, false, 20, 0), expect)
	}
	assertRows(read("caller", false, 2, 0), []string{"02-direct", "03-owned"})
	assertRows(read("caller", false, 2, 2), []string{"04-both"})
	assertRows(read("caller", true, 2, 0), []string{"01-public", "02-direct"})
	assertRows(read("caller", true, 2, 2), []string{"03-owned", "04-both"})
	exec("DELETE FROM memberships WHERE user_id='caller'")
	assertRows(read("caller", false, 20, 0), []string{"02-direct", "03-owned", "04-both"})
	exec("DELETE FROM repository_collaborators WHERE user_id='caller'")
	assertRows(read("caller", false, 20, 0), []string{"03-owned"})
	assertRows(read("caller", true, 20, 0), []string{"01-public", "03-owned"})
}

// GORM expands role lists in both Where and Raw/CTE consumers. Check driver
// rebinding without requiring a live PostgreSQL or MySQL server.
func TestLinkedReadBindsWithAllSupportedDialects(t *testing.T) {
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
			const actor = "fixture-actor"
			predicate, args := LinkedRead(actor)
			query := db.Raw("WITH eligible AS (SELECT r.id FROM repositories r WHERE "+predicate+") SELECT id FROM eligible", args...)
			if query.Error != nil {
				t.Fatal(query.Error)
			}
			stmt := query.Statement.SQL.String()
			actual := make([]string, len(query.Statement.Vars))
			for i, v := range query.Statement.Vars {
				actual[i], _ = v.(string)
			}
			want := []string{actor, actor, "read", "write", "admin", actor, "guest", "reporter", "developer", "maintainer", "owner"}
			if !slices.Equal(actual, want) || strings.Contains(stmt, actor) {
				t.Fatalf("binding/provenance changed: sql %q vars %v", stmt, actual)
			}
			if dialect.Name() == "postgres" {
				if !strings.Contains(stmt, "IN ($3,$4,$5)") || !strings.Contains(stmt, "IN ($7,$8,$9,$10,$11)") {
					t.Fatalf("bad PostgreSQL binding: %s", stmt)
				}
			} else if strings.Count(stmt, "?") != len(want) {
				t.Fatalf("bad %s binding: %s", dialect.Name(), stmt)
			}
		})
	}
}
