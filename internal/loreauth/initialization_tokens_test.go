package loreauth

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestInitializationTokenGrantsOnlyLiveUnpublishedReservation(t *testing.T) {
	db := newSQLTestDB(t)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE repository_creations (
		repository_id TEXT, project_id TEXT, owner_id TEXT, lore_id TEXT, lease_id TEXT,
		lease_until INTEGER, initial_files TEXT)`)
	exec(`INSERT INTO users (id, username) VALUES ('alice','alice'), ('bob','bob')`)
	exec(`INSERT INTO projects (id, organisation_id) VALUES ('project', 'org')`)
	exec(`INSERT INTO memberships (id, organisation_id, user_id, role, created_at)
		VALUES ('member','org','alice','maintainer','2026-01-01T00:00:00Z')`)
	id := strings.Repeat("a", 32)
	resource := "urc-" + id
	future := time.Now().Add(time.Minute).Unix()
	exec(`INSERT INTO repository_creations VALUES ('repository','project','alice',?,'lease-id',?,'hash')`, id, future)

	service := Service{repos: SQLRepositoryAccess{DB: db}}
	scoped := Identity{UserID: "alice", RepositoryID: "lease-id", ResourceID: resource,
		JTI: RepositoryInitializationTokenJTI("ephemeral"), Scopes: ScopeReadWrite}
	check := func(token Identity, requested string, wanted []string) {
		t.Helper()
		got, err := service.identityPermissions(t.Context(), token, requested)
		if err != nil || !slices.Equal(got, wanted) {
			t.Fatalf("repository permissions = %v %v, want %v", got, err, wanted)
		}
	}
	check(scoped, resource, []string{"read", "write"})
	check(scoped, "urc-"+strings.Repeat("b", 32), nil)
	check(Identity{UserID: "alice", Scopes: ScopeReadWrite}, resource, nil)
	other := scoped
	other.UserID = "bob"
	check(other, resource, nil)
	exec(`UPDATE memberships SET role = 'developer'`)
	check(scoped, resource, nil)
	exec(`UPDATE memberships SET role = 'owner'`)
	exec(`UPDATE repository_creations SET lease_until = 0`)
	check(scoped, resource, nil)
	exec(`UPDATE repository_creations SET lease_until = ?, lease_id = 'new-lease'`, future)
	check(scoped, resource, nil)
	exec(`UPDATE repository_creations SET lease_id = 'lease-id'`)
	exec(`INSERT INTO repositories (id, project_id, owner_id, visibility, lore_repository_id, provisioning_state)
		VALUES ('repository','project','alice','private',?,'active')`, id)
	check(scoped, resource, nil)
}
