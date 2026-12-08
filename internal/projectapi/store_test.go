package projectapi

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "github.com/glebarez/go-sqlite"
)

func newTestStore(t *testing.T) *sqlStore {
	t.Helper()
	db, err := sql.Open("sqlite", t.TempDir()+"/projectapi.db")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })

	for _, statement := range []string{
		`CREATE TABLE organisations (id TEXT PRIMARY KEY, slug TEXT NOT NULL, name TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE users (id TEXT PRIMARY KEY, username TEXT NOT NULL, suspended INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE memberships (id TEXT PRIMARY KEY, organisation_id TEXT NOT NULL, user_id TEXT NOT NULL, role TEXT NOT NULL, created_at TEXT NOT NULL)`,
		`CREATE TABLE projects (id TEXT PRIMARY KEY, organisation_id TEXT NOT NULL, slug TEXT NOT NULL, name TEXT NOT NULL, created_at TEXT NOT NULL)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("create schema: %v", err)
		}
	}
	return newSQLStore(db)
}

func TestSQLStoreOrganisationLifecycle(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	now := time.Now().UTC()

	org := organisation{ID: newUUID(), Slug: "acme", Name: "Acme", CreatedAt: now}
	if err := st.CreateOrganisation(ctx, org, "owner-1"); err != nil {
		t.Fatalf("CreateOrganisation: %v", err)
	}

	m, err := st.FindMembershipByOrgAndUser(ctx, org.ID, "owner-1")
	if err != nil {
		t.Fatalf("FindMembershipByOrgAndUser: %v", err)
	}
	if m.Role != roleOwner {
		t.Fatalf("owner role = %q", m.Role)
	}

	orgs, err := st.ListOrganisationsForUser(ctx, "owner-1")
	if err != nil {
		t.Fatalf("ListOrganisationsForUser: %v", err)
	}
	if len(orgs) != 1 || orgs[0].ID != org.ID {
		t.Fatalf("ListOrganisationsForUser = %+v", orgs)
	}

	updated, err := st.UpdateOrganisation(ctx, org.ID, "acme-renamed", "Acme Renamed")
	if err != nil {
		t.Fatalf("UpdateOrganisation: %v", err)
	}
	if updated.Slug != "acme-renamed" || updated.Name != "Acme Renamed" {
		t.Fatalf("updated organisation = %+v", updated)
	}

	if err := st.DeleteOrganisation(ctx, org.ID); err != nil {
		t.Fatalf("DeleteOrganisation: %v", err)
	}
	if _, err := st.GetOrganisation(ctx, org.ID); !errors.Is(err, errStoreNotFound) {
		t.Fatalf("GetOrganisation after delete = %v, want not found", err)
	}
}

func TestSQLStoreMembershipAndProjectLifecycle(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	org := organisation{ID: newUUID(), Slug: "acme", Name: "Acme", CreatedAt: time.Now().UTC()}
	if err := st.CreateOrganisation(ctx, org, "owner-1"); err != nil {
		t.Fatalf("CreateOrganisation: %v", err)
	}

	member := membership{ID: newUUID(), OrganisationID: org.ID, UserID: "member-1", Role: roleDeveloper, CreatedAt: time.Now().UTC()}
	if err := st.CreateMembership(ctx, member); err != nil {
		t.Fatalf("CreateMembership: %v", err)
	}
	updated, err := st.UpdateMembershipRole(ctx, member.ID, roleMaintainer)
	if err != nil {
		t.Fatalf("UpdateMembershipRole: %v", err)
	}
	if updated.Role != roleMaintainer {
		t.Fatalf("role = %q", updated.Role)
	}

	members, err := st.ListMembershipsForOrganisation(ctx, org.ID)
	if err != nil {
		t.Fatalf("ListMembershipsForOrganisation: %v", err)
	}
	if len(members) != 2 {
		t.Fatalf("members = %d, want 2", len(members))
	}

	if err := st.DeleteMembership(ctx, member.ID); err != nil {
		t.Fatalf("DeleteMembership: %v", err)
	}
	if _, err := st.FindMembershipByID(ctx, member.ID); !errors.Is(err, errStoreNotFound) {
		t.Fatalf("FindMembershipByID after delete = %v, want not found", err)
	}

	p := project{ID: newUUID(), OrganisationID: org.ID, Slug: "core", Name: "Core", CreatedAt: time.Now().UTC()}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	projects, err := st.ListProjectsForOrganisation(ctx, org.ID)
	if err != nil {
		t.Fatalf("ListProjectsForOrganisation: %v", err)
	}
	if len(projects) != 1 || projects[0].ID != p.ID {
		t.Fatalf("projects = %+v", projects)
	}

	updatedProject, err := st.UpdateProject(ctx, p.ID, "core-2", "Core 2")
	if err != nil {
		t.Fatalf("UpdateProject: %v", err)
	}
	if updatedProject.Slug != "core-2" || updatedProject.Name != "Core 2" {
		t.Fatalf("updated project = %+v", updatedProject)
	}
	if err := st.DeleteProject(ctx, p.ID); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	if _, err := st.GetProject(ctx, p.ID); !errors.Is(err, errStoreNotFound) {
		t.Fatalf("GetProject after delete = %v, want not found", err)
	}
}
