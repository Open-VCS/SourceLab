package loreauth

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "github.com/glebarez/go-sqlite"
)

func newSQLTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	statements := []string{
		`CREATE TABLE username_aliases (name_key TEXT PRIMARY KEY, user_id TEXT NOT NULL)`,
		`CREATE TABLE users (id text NOT NULL PRIMARY KEY, username text NOT NULL, suspended BOOLEAN NOT NULL DEFAULT FALSE)`,
		`CREATE TABLE organisations (id TEXT PRIMARY KEY)`,
		`CREATE TABLE lore_tokens (
			user_id text NOT NULL, scopes text NOT NULL, expires_at text NOT NULL,
			revoked_at text, jti text NOT NULL PRIMARY KEY)`,
		`CREATE TABLE organisation_teams (id TEXT PRIMARY KEY, organisation_id TEXT)`,
		`CREATE TABLE organisation_team_members (team_id TEXT, membership_id TEXT)`,
		`CREATE TABLE organisation_team_repositories (team_id TEXT, repository_id TEXT, generation INTEGER)`,
		`CREATE TABLE projects (id text NOT NULL PRIMARY KEY, organisation_id text NOT NULL)`,
		`CREATE TABLE repositories (
			id text NOT NULL PRIMARY KEY, project_id text NOT NULL, owner_id text NOT NULL,
			visibility text NOT NULL, archived integer NOT NULL DEFAULT 0, team_grant_generation integer NOT NULL DEFAULT 0,
			lore_repository_id text, provisioning_state text NOT NULL)`,
		`CREATE TABLE repository_collaborators (repository_id text NOT NULL, user_id text NOT NULL, role text NOT NULL)`,
		`CREATE TABLE memberships (id text PRIMARY KEY, organisation_id text NOT NULL, user_id text NOT NULL, role text NOT NULL, created_at text NOT NULL)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("create schema: %v", err)
		}
	}
	return db
}

func TestSQLTokenStoreReadsPersistedState(t *testing.T) {
	db := newSQLTestDB(t)
	now := time.Unix(1_800_000_000, 0).UTC()
	if _, err := db.Exec(`INSERT INTO lore_tokens (user_id, scopes, expires_at, revoked_at, jti)
		VALUES (?, ?, ?, NULL, ?)`, "alice", "lore:read lore:write", now.Add(time.Hour).Format(time.RFC3339Nano), "jti-1"); err != nil {
		t.Fatalf("insert token: %v", err)
	}

	store := SQLTokenStore{DB: db}
	record, found, err := store.FindTokenByJTI(context.Background(), "jti-1")
	if err != nil || !found {
		t.Fatalf("FindTokenByJTI: found=%v err=%v", found, err)
	}
	if record.UserID != "alice" || record.Scopes != "lore:read lore:write" || record.RevokedAt != nil {
		t.Fatalf("unexpected record: %+v", record)
	}
	if !record.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("expiry = %v", record.ExpiresAt)
	}

	if _, found, err := store.FindTokenByJTI(context.Background(), "missing"); err != nil || found {
		t.Fatalf("missing token found=%v err=%v", found, err)
	}
}

func TestSQLUserDirectory(t *testing.T) {
	db := newSQLTestDB(t)
	if _, err := db.Exec(`INSERT INTO users (id, username) VALUES ('alice', 'alice'), ('bob', 'bob')`); err != nil {
		t.Fatalf("insert users: %v", err)
	}
	directory := SQLUserDirectory{DB: db}

	infos, err := directory.UserInfo(context.Background(), "", []string{"bob", "missing", "alice"})
	if err != nil {
		t.Fatalf("UserInfo: %v", err)
	}
	if len(infos) != 2 || infos[0].UserID != "bob" || infos[1].UserID != "alice" {
		t.Fatalf("unexpected infos: %+v", infos)
	}
	info, found, err := directory.UserIDByDisplayName(context.Background(), "", "alice")
	if err != nil || !found || info.UserID != "alice" {
		t.Fatalf("UserIDByDisplayName = %+v, %v, %v", info, found, err)
	}
	if _, err := db.Exec(`INSERT INTO username_aliases (name_key,user_id) VALUES ('former-alice','alice'),('retired-owner','gone')`); err != nil {
		t.Fatal(err)
	}
	info, found, err = directory.UserIDByDisplayName(t.Context(), "", "FORMER-ALICE")
	if err != nil || !found || info.UserID != "alice" || info.DisplayName != "alice" {
		t.Fatalf("alias did not resolve to canonical native identity: %+v, %v, %v", info, found, err)
	}
	if _, found, err := directory.UserIDByDisplayName(t.Context(), "", "retired-owner"); err != nil || found {
		t.Fatalf("alias resolved an absent user: %v, %v", found, err)
	}

}

func TestSQLRepositoryAccessPrecedence(t *testing.T) {
	db := newSQLTestDB(t)
	setup := []string{
		`INSERT INTO users (id, username) VALUES
			('alice','alice'), ('bob','bob'), ('carol','carol'), ('dave','dave'), ('erin','erin')`,
		`INSERT INTO projects (id, organisation_id) VALUES ('project-1', 'org-1')`,
		`INSERT INTO repositories (id, project_id, owner_id, visibility, lore_repository_id, provisioning_state) VALUES
			('repo-1','project-1','alice','private','abc','active'),
			('repo-public','project-1','alice','public','pub','active')`,
		`INSERT INTO repository_collaborators (repository_id, user_id, role) VALUES ('repo-1','bob','write')`,
		`INSERT INTO memberships (organisation_id, user_id, role, created_at) VALUES
			('org-1','carol','maintainer','2026-01-01T00:00:00Z'),
			('org-1','dave','guest','2026-01-01T00:00:00Z')`,
	}
	for _, statement := range setup {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	access := SQLRepositoryAccess{DB: db}
	ctx := context.Background()

	cases := []struct {
		user     string
		resource string
		want     []string
	}{
		{"alice", "urc-abc", []string{"read", "write", "owner", "admin", "migrate", "push-protected", "set-protected", "obliterate", "presign"}},
		{"bob", "urc-abc", []string{"read", "write"}},
		{"carol", "urc-abc", []string{"read", "write", "admin", "migrate", "push-protected", "set-protected"}},
		{"dave", "urc-abc", []string{"read"}},
		{"erin", "urc-abc", nil},
		{"erin", "urc-pub", []string{"read"}},
		{"alice", "urc-missing", nil},
	}
	for _, tc := range cases {
		got, err := access.Permissions(ctx, tc.user, tc.resource)
		if err != nil {
			t.Fatalf("%s/%s: %v", tc.user, tc.resource, err)
		}
		if len(got) != len(tc.want) {
			t.Fatalf("%s/%s = %v, want %v", tc.user, tc.resource, got, tc.want)
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Fatalf("%s/%s = %v, want %v", tc.user, tc.resource, got, tc.want)
			}
		}
	}
}

func TestSQLRepositoryAccessListReadable(t *testing.T) {
	db := newSQLTestDB(t)
	setup := []string{
		`INSERT INTO users (id, username) VALUES ('alice','alice'), ('erin','erin')`,
		`INSERT INTO projects (id, organisation_id) VALUES ('project-1', 'org-1')`,
		`INSERT INTO repositories (id, project_id, owner_id, visibility, lore_repository_id, provisioning_state) VALUES
			('repo-1','project-1','alice','private','abc','active'),
			('repo-public','project-1','alice','public','pub','active'),
			('repo-pending','project-1','alice','public','pending','provisioning')`,
	}
	for _, statement := range setup {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	access := SQLRepositoryAccess{DB: db}

	grants, next, err := access.ListReadable(context.Background(), "erin", "urc", "", 10)
	if err != nil {
		t.Fatalf("ListReadable: %v", err)
	}
	if next != "" {
		t.Fatalf("unexpected next token %q", next)
	}
	if len(grants) != 1 || grants[0].ResourceID != "urc-pub" {
		t.Fatalf("erin grants = %+v", grants)
	}

	grants, _, err = access.ListReadable(context.Background(), "alice", "urc", "", 10)
	if err != nil {
		t.Fatalf("ListReadable alice: %v", err)
	}
	if len(grants) != 2 {
		t.Fatalf("alice grants = %+v", grants)
	}
}

func TestSQLRepositoryAccessReflectsVisibilityAndArchiveChanges(t *testing.T) {
	db := newSQLTestDB(t)
	setup := []string{
		`INSERT INTO users (id, username) VALUES ('alice','alice'), ('erin','erin')`,
		`INSERT INTO projects (id, organisation_id) VALUES ('project-1', 'org-1')`,
		`INSERT INTO repositories (id, project_id, owner_id, visibility, archived, lore_repository_id, provisioning_state) VALUES
			('repo-1','project-1','alice','private',0,'abc','active')`,
	}
	for _, statement := range setup {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("setup: %v", err)
		}
	}
	access := SQLRepositoryAccess{DB: db}
	ctx := context.Background()

	// Visibility changes are read live from SourceLab's database.
	if got, err := access.Permissions(ctx, "erin", "urc-abc"); err != nil || len(got) != 0 {
		t.Fatalf("private permissions = %v, %v", got, err)
	}
	if _, err := db.Exec(`UPDATE repositories SET visibility = 'public' WHERE id = 'repo-1'`); err != nil {
		t.Fatal(err)
	}
	if got, err := access.Permissions(ctx, "erin", "urc-abc"); err != nil || len(got) != 1 || got[0] != "read" {
		t.Fatalf("public permissions = %v, %v", got, err)
	}

	// Archiving keeps read access but removes every write action, including
	// for the repository owner.
	if _, err := db.Exec(`UPDATE repositories SET archived = 1 WHERE id = 'repo-1'`); err != nil {
		t.Fatal(err)
	}
	got, err := access.Permissions(ctx, "alice", "urc-abc")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != "read" {
		t.Fatalf("archived owner permissions = %v, want read only", got)
	}
	if _, err := db.Exec(`UPDATE repositories SET archived = 0 WHERE id = 'repo-1'`); err != nil {
		t.Fatal(err)
	}
	got, err = access.Permissions(ctx, "alice", "urc-abc")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) <= 2 || got[2] != "owner" {
		t.Fatalf("unarchived owner permissions = %v", got)
	}
}
