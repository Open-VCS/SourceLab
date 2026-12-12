package projectapi

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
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

	if err := store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	return newSQLStore(db)
}

func TestSQLStoreTeamNamespaceLifecycle(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)
	now := time.Now().UTC()

	org := teamNamespace{ID: newUUID(), Slug: "acme", Name: "Acme", CreatedAt: now}
	if err := st.CreateTeamNamespace(ctx, org, "owner-1"); err != nil {
		t.Fatalf("CreateTeamNamespace: %v", err)
	}

	m, err := st.FindMembershipByOrgAndUser(ctx, org.ID, "owner-1")
	if err != nil {
		t.Fatalf("FindMembershipByOrgAndUser: %v", err)
	}
	if m.Role != roleOwner {
		t.Fatalf("owner role = %q", m.Role)
	}

	orgs, err := st.ListTeamNamespacesForUser(ctx, "owner-1", false)
	if err != nil {
		t.Fatalf("ListTeamNamespacesForUser: %v", err)
	}
	if len(orgs) != 1 || orgs[0].ID != org.ID {
		t.Fatalf("ListTeamNamespacesForUser = %+v", orgs)
	}

	updated, err := st.UpdateTeamNamespace(ctx, org.ID, "acme-renamed", "Acme Renamed")
	if err != nil {
		t.Fatalf("UpdateTeamNamespace: %v", err)
	}
	if updated.Slug != "acme-renamed" || updated.Name != "Acme Renamed" {
		t.Fatalf("updated teamNamespace = %+v", updated)
	}

	if err := st.DeleteTeamNamespace(ctx, org.ID); err != nil {
		t.Fatalf("DeleteTeamNamespace: %v", err)
	}
	if _, err := st.GetTeamNamespace(ctx, org.ID); !errors.Is(err, errStoreNotFound) {
		t.Fatalf("GetTeamNamespace after delete = %v, want not found", err)
	}
}

func TestSQLStoreMembershipAndProjectLifecycle(t *testing.T) {
	ctx := context.Background()
	st := newTestStore(t)

	org := teamNamespace{ID: newUUID(), Slug: "acme", Name: "Acme", CreatedAt: time.Now().UTC()}
	if err := st.CreateTeamNamespace(ctx, org, "owner-1"); err != nil {
		t.Fatalf("CreateTeamNamespace: %v", err)
	}

	member := membership{ID: newUUID(), TeamID: org.ID, UserID: "member-1", Role: roleDeveloper, CreatedAt: time.Now().UTC()}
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

	members, err := st.ListMembershipsForTeamNamespace(ctx, org.ID)
	if err != nil {
		t.Fatalf("ListMembershipsForTeamNamespace: %v", err)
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

	p := project{ID: newUUID(), TeamID: org.ID, Slug: "core", Name: "Core", CreatedAt: time.Now().UTC()}
	if err := st.CreateProject(ctx, p); err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	projects, err := st.ListProjectsForTeamNamespace(ctx, org.ID)
	if err != nil {
		t.Fatalf("ListProjectsForTeamNamespace: %v", err)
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

func TestListTeamNamespacesOwnedByCaller(t *testing.T) {
	ctx := t.Context()
	st := newTestStore(t)
	now := time.Now().UTC()
	owned := teamNamespace{ID: newUUID(), Slug: "own", Name: "Own", CreatedAt: now}
	other := teamNamespace{ID: newUUID(), Slug: "other", Name: "Other", CreatedAt: now}
	if err := st.CreateTeamNamespace(ctx, owned, "caller"); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateTeamNamespace(ctx, other, "other"); err != nil {
		t.Fatal(err)
	}
	member := membership{ID: newUUID(), TeamID: other.ID, UserID: "caller", Role: roleMaintainer, CreatedAt: now}
	if err := st.CreateMembership(ctx, member); err != nil {
		t.Fatal(err)
	}
	all, err := st.ListTeamNamespacesForUser(ctx, "caller", false)
	if err != nil || len(all) != 2 {
		t.Fatalf("expected unchanged unfiltered list: %+v (%v)", all, err)
	}
	ownedByCaller, err := st.ListTeamNamespacesForUser(ctx, "caller", true)
	if err != nil || len(ownedByCaller) != 1 || ownedByCaller[0].ID != owned.ID {
		t.Fatalf("owner filter should exclude maintainer's teamNamespace: %+v (%v)", ownedByCaller, err)
	}
}
