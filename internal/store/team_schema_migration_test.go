package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestTeamSchemaMigrationSQLite(t *testing.T) {
	db, err := Open(t.Context(), "sqlite://"+filepath.Join(t.TempDir(), "legacy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exerciseTeamSchemaUpgrade(t, db, DialectSQLite)
}

// Matrix databases must be disposable or empty. CI gives each backend its
// own fixture database; never configure this test against production.
func TestTeamSchemaMigrationEngineMatrix(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("VERSIONLAB_TEST_TEAM_SCHEMA_DATABASE_URLS"))
	if raw == "" {
		t.Skip("Set VERSIONLAB_TEST_TEAM_SCHEMA_DATABASE_URLS to disposable PostgreSQL, MySQL and MariaDB databases")
	}
	for i, url := range strings.Split(raw, ",") {
		t.Run(strconv.Itoa(i), func(t *testing.T) {
			db, err := Open(t.Context(), strings.TrimSpace(url))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			dialect, _ := DialectOf(db)
			exerciseTeamSchemaUpgrade(t, db, dialect)
		})
	}
}

func exerciseTeamSchemaUpgrade(t *testing.T, db *sql.DB, dialect Dialect) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	// Check all relevant tables before any DDL. Never mutate a populated
	// database accidentally supplied as a disposable fixture.
	fixtureTables := []string{
		"organisations", "memberships", "projects", "organisation_teams",
		"organisation_team_members", "organisation_team_repositories", "organisation_invitations",
		"repository_creations", "instance_usage_trends", "ci_shared_pool_runners", "ci_pool_share_grants",
	}
	for _, rename := range teamTableRenames {
		fixtureTables = append(fixtureTables, rename.new)
	}
	for _, table := range fixtureTables {
		found, err := tableExistsDB(ctx, db, dialect, table)
		if err != nil || found {
			t.Fatalf("a disposable empty schema is required; check table %s: %v", table, err)
		}
	}
	// Empty migration cannot generate or move tables; only model startup does.
	if err := migrateTeamSchema(ctx, db, dialect); err != nil {
		t.Fatal(err)
	}
	const legacyTeam = "old-owning-namespace"
	const legacyGroup = "old-ACL-group"
	statements := []string{
		"CREATE TABLE organisations (id VARCHAR(36) PRIMARY KEY, slug VARCHAR(255) NOT NULL)",
		"CREATE UNIQUE INDEX idx_organisations_slug ON organisations(slug)",
		"CREATE TABLE memberships (id VARCHAR(36) PRIMARY KEY, organisation_id VARCHAR(36) NOT NULL, user_id VARCHAR(36) NOT NULL, FOREIGN KEY(organisation_id) REFERENCES organisations(id))",
		"CREATE UNIQUE INDEX idx_memberships_organisation_user ON memberships(organisation_id, user_id)",
		"CREATE TABLE projects (id VARCHAR(36) PRIMARY KEY, organisation_id VARCHAR(36) NOT NULL, slug VARCHAR(255) NOT NULL, FOREIGN KEY(organisation_id) REFERENCES organisations(id))",
		"CREATE UNIQUE INDEX idx_projects_organisation_slug ON projects(organisation_id, slug)",
		"CREATE TABLE organisation_teams (id VARCHAR(36) PRIMARY KEY, organisation_id VARCHAR(36) NOT NULL, name_key VARCHAR(80) NOT NULL, owner_membership_id VARCHAR(36), FOREIGN KEY(organisation_id) REFERENCES organisations(id))",
		"CREATE UNIQUE INDEX idx_org_team_name ON organisation_teams(organisation_id, name_key)",
		"CREATE INDEX idx_organisation_teams_owner_membership_id ON organisation_teams(owner_membership_id)",
		"CREATE TABLE organisation_team_members (team_id VARCHAR(36) NOT NULL, membership_id VARCHAR(36) NOT NULL, PRIMARY KEY(team_id, membership_id), FOREIGN KEY(team_id) REFERENCES organisation_teams(id), FOREIGN KEY(membership_id) REFERENCES memberships(id))",
		"CREATE INDEX idx_organisation_team_members_membership_id ON organisation_team_members(membership_id)",
		"CREATE TABLE organisation_team_repositories (team_id VARCHAR(36) NOT NULL, repository_id VARCHAR(36) NOT NULL, generation INTEGER NOT NULL, assignment_epoch VARCHAR(36) NOT NULL, PRIMARY KEY(team_id, repository_id), FOREIGN KEY(team_id) REFERENCES organisation_teams(id))",
		"CREATE TABLE organisation_invitations (id VARCHAR(36) PRIMARY KEY, organisation_id VARCHAR(36) NOT NULL, team_id VARCHAR(36) NOT NULL, team_scope VARCHAR(64) NOT NULL, recipient_id VARCHAR(36) NOT NULL)",
		"CREATE UNIQUE INDEX idx_org_invite_recipient ON organisation_invitations(organisation_id,recipient_id)",
		"CREATE TABLE repository_creations (repository_id VARCHAR(36) PRIMARY KEY, governing_org_id VARCHAR(36), governing_team_id VARCHAR(36))",
		"CREATE INDEX idx_repository_creations_governing_org_id ON repository_creations(governing_org_id)",
		"CREATE INDEX idx_repository_creations_governing_team_id ON repository_creations(governing_team_id)",
		"CREATE TABLE instance_usage_trends (utc_day_key INTEGER PRIMARY KEY, teams INTEGER NOT NULL)",
		"CREATE TABLE ci_shared_pool_runners (id VARCHAR(36) PRIMARY KEY, scope VARCHAR(12) NOT NULL, scope_id VARCHAR(36) NOT NULL, organisation_id VARCHAR(36) NOT NULL)",
		"CREATE TABLE ci_pool_share_grants (id VARCHAR(36) PRIMARY KEY, scope VARCHAR(12) NOT NULL, scope_id VARCHAR(36) NOT NULL, team_epoch VARCHAR(36) NOT NULL)",
	}
	for _, q := range statements {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatalf("legacy fixture: %s: %v", q, err)
		}
	}
	for _, row := range []struct {
		q    string
		args []any
	}{
		{"INSERT INTO organisations VALUES (?,?)", []any{legacyTeam, "studio"}},
		{"INSERT INTO memberships VALUES (?,?,?)", []any{"member", legacyTeam, "user"}},
		{"INSERT INTO projects VALUES (?,?,?)", []any{"project", legacyTeam, "one"}},
		{"INSERT INTO organisation_teams VALUES (?,?,?,?)", []any{legacyGroup, legacyTeam, "art", "member"}},
		{"INSERT INTO organisation_team_members VALUES (?,?)", []any{legacyGroup, "member"}},
		{"INSERT INTO organisation_team_repositories VALUES (?,?,?,?)", []any{legacyGroup, "repo", 37, "assignment-epoch"}},
		{"INSERT INTO organisation_invitations VALUES (?,?,?,?,?)", []any{"invite", legacyTeam, legacyGroup, "scope-hash", "recipient"}},
		{"INSERT INTO repository_creations VALUES (?,?,?)", []any{"repo", legacyTeam, legacyGroup}},
		{"INSERT INTO instance_usage_trends VALUES (?,?)", []any{8, 5}},
		{"INSERT INTO ci_shared_pool_runners VALUES (?,?,?,?)", []any{"runner", "team", legacyGroup, legacyTeam}},
		{"INSERT INTO ci_shared_pool_runners VALUES (?,?,?,?)", []any{"instance", "instance", "", ""}},
		{"INSERT INTO ci_pool_share_grants VALUES (?,?,?,?)", []any{"grant", "team", legacyGroup, "assignment-epoch"}},
	} {
		if _, err := db.ExecContext(ctx, row.q, row.args...); err != nil {
			t.Fatalf("legacy row: %s: %v", row.q, err)
		}
	}
	if dialect == DialectMySQL {
		// Resume a partially committed, interrupted upgrade after moving the
		// table and freeing the column name reserved for the owning team.
		for _, q := range []string{
			"ALTER TABLE organisation_invitations RENAME TO team_invitations",
			"ALTER TABLE team_invitations RENAME COLUMN team_id TO access_group_id",
			"ALTER TABLE repository_creations RENAME INDEX idx_repository_creations_governing_team_id TO idx_repository_creations_governing_access_group_id",
		} {
			if _, err := db.ExecContext(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := 0; i < 2; i++ {
		if err := migrateTeamSchema(ctx, db, dialect); err != nil {
			t.Fatalf("upgrade pass %d: %v", i, err)
		}
	}
	var team, group, epoch, member, project, slug string
	var generation int
	err := db.QueryRowContext(ctx, `SELECT t.id,g.id,r.assignment_epoch,m.id,p.id,t.slug,r.generation
		FROM teams t JOIN access_groups g ON g.team_id=t.id
		JOIN access_group_members a ON a.access_group_id=g.id
		JOIN memberships m ON m.id=a.membership_id AND m.team_id=t.id
		JOIN projects p ON p.team_id=t.id
		JOIN access_group_repositories r ON r.access_group_id=g.id WHERE r.repository_id='repo'`).
		Scan(&team, &group, &epoch, &member, &project, &slug, &generation)
	if err != nil || team != legacyTeam || group != legacyGroup || epoch != "assignment-epoch" || member != "member" || project != "project" || slug != "studio" || generation != 37 {
		t.Fatalf("grant after upgrade: %q %q %q %q %q %q %d: %v", team, group, epoch, member, project, slug, generation, err)
	}
	for _, check := range []struct {
		query, want string
	}{
		{"SELECT access_group_scope FROM team_invitations WHERE access_group_id='old-ACL-group' AND team_id='old-owning-namespace'", "scope-hash"},
		{"SELECT governing_access_group_id FROM repository_creations WHERE governing_team_id='old-owning-namespace'", legacyGroup},
		{"SELECT scope FROM ci_shared_pool_runners WHERE id='runner' AND team_id='old-owning-namespace' AND scope_id='old-ACL-group'", "access_group"},
		{"SELECT scope FROM ci_shared_pool_runners WHERE id='instance'", "instance"},
		{"SELECT access_group_epoch FROM ci_pool_share_grants WHERE scope='access_group' AND scope_id='old-ACL-group'", "assignment-epoch"},
		{"SELECT access_groups FROM instance_usage_trends WHERE utc_day_key=8", "5"},
	} {
		var got string
		if err := db.QueryRowContext(ctx, check.query).Scan(&got); err != nil || got != check.want {
			t.Fatalf("%s => %q, want %q: %v", check.query, got, check.want, err)
		}
	}
	for _, q := range []string{
		"INSERT INTO teams VALUES ('duplicate','studio')",
		"INSERT INTO projects VALUES ('duplicate','old-owning-namespace','one')",
		"INSERT INTO access_groups VALUES ('duplicate','old-owning-namespace','art','member')",
		"INSERT INTO access_group_members VALUES ('old-ACL-group','member')",
	} {
		if _, err := db.ExecContext(ctx, q); err == nil {
			t.Fatalf("duplicate row accepted: %s", q)
		}
	}
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	for _, old := range teamTableRenames {
		exists, err := teamSchemaTableExists(ctx, conn, dialect, old.old)
		if err != nil || exists {
			t.Fatalf("legacy table %s still exists: %v", old.old, err)
		}
	}
	idx, err := teamSchemaIndexes(ctx, conn, dialect, "projects")
	if err != nil {
		t.Fatal(err)
	}
	if _, exists := idx["idx_projects_organisation_slug"]; exists {
		t.Fatal("old project index remains")
	}
	if _, exists := idx["idx_projects_team_slug"]; !exists {
		t.Fatal("new project index missing")
	}
	// Release the connection before cleanup (SQLite's pool can have one
	// connection). Leave the matrix fixture database clean for startup tests.
	_ = conn.Close()
	for _, table := range []string{
		"ci_pool_share_grants", "ci_shared_pool_runners", "instance_usage_trends", "repository_creations",
		"team_invitations", "access_group_repositories", "access_group_members", "access_groups", "projects", "memberships", "teams",
	} {
		if _, err := db.ExecContext(ctx, "DROP TABLE "+quoteIdent(dialect, table)); err != nil {
			t.Fatalf("cleanup fixture table %s: %v", table, err)
		}
	}

}

func TestTeamSchemaMigrationRefusesCollisionWithoutChangingData(t *testing.T) {
	db, err := Open(t.Context(), "sqlite://"+filepath.Join(t.TempDir(), "collision.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, q := range []string{
		"CREATE TABLE organisations (id TEXT PRIMARY KEY)",
		"CREATE TABLE memberships (id TEXT PRIMARY KEY, organisation_id TEXT, team_id TEXT)",
		"INSERT INTO organisations VALUES ('legacy-team')",
		"INSERT INTO memberships VALUES ('member','legacy','manual')",
	} {
		if _, err := db.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	err = migrateTeamSchema(t.Context(), db, DialectSQLite)
	if err == nil || !strings.Contains(err.Error(), "both exist") {
		t.Fatalf("expected ambiguous column error; got %v", err)
	}
	var id string
	if err := db.QueryRowContext(t.Context(), "SELECT id FROM organisations").Scan(&id); err != nil || id != "legacy-team" {
		t.Fatalf("legacy owning team lost: %q, %v", id, err)
	}
}
