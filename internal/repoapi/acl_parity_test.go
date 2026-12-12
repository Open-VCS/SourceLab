package repoapi

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/loreauth"
	"github.com/google/uuid"
)

// Exercise both entry points against the same live rows, not the shared role
// helpers themselves. Permissions intentionally differ where the old web and
// native protocols have different responsibilities (archive and reporting).
func TestRepositoryWebAndNativePermissionParity(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	native := strings.Repeat("a", 32)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", native, repo)
	path := "/api/v1/repos/" + repo + "/permissions"
	mux := newTestMux(t, db, &fakeCLI{}, t.TempDir())
	authority := loreauth.SQLRepositoryAccess{DB: db}
	for _, ex := range []struct {
		name, org, collaborator, visibility                              string
		archived, siteAdmin, owner, anonymous, read, write, admin, issue bool
		nativeAdmin, nativeOwner                                         bool
	}{
		{name: "stranger"},
		{name: "global admin does not become repo admin", siteAdmin: true},
		{name: "guest", org: "guest", read: true},
		{name: "reporter", org: "reporter", read: true, issue: true},
		{name: "developer", org: "developer", read: true, write: true, issue: true},
		{name: "maintainer", org: "maintainer", read: true, write: true, admin: true, issue: true, nativeAdmin: true},
		{name: "teamNamespace owner", org: "owner", read: true, write: true, admin: true, issue: true, nativeAdmin: true, nativeOwner: true},
		{name: "repo owner", owner: true, read: true, write: true, admin: true, issue: true, nativeAdmin: true, nativeOwner: true},
		{name: "collaborator read", collaborator: "read", read: true},
		{name: "collaborator write", collaborator: "write", read: true, write: true, issue: true},
		{name: "collaborator admin", collaborator: "admin", read: true, write: true, admin: true, issue: true, nativeAdmin: true},
		{name: "direct weak does not mask strong membership", collaborator: "read", org: "developer", read: true, write: true, issue: true},
		{name: "membership weak does not mask strong direct", collaborator: "admin", org: "guest", read: true, write: true, admin: true, issue: true, nativeAdmin: true},
		{name: "unknown role grants nothing", collaborator: "other", org: "other"},
		{name: "archive read retained and native write capped", owner: true, archived: true, read: true, admin: true},
		{name: "public anonymous", visibility: "public", anonymous: true, read: true},
		{name: "public visitor", visibility: "public", read: true},
	} {
		t.Run(ex.name, func(t *testing.T) {
			actor := seed.OutsiderID
			if ex.owner {
				actor = seed.OwnerID
			}
			if ex.anonymous {
				actor = ""
			}
			exec("UPDATE users SET is_admin=? WHERE id=?", ex.siteAdmin, seed.OutsiderID)
			exec("DELETE FROM memberships WHERE user_id=?", seed.OutsiderID)
			exec("DELETE FROM repository_collaborators WHERE user_id=?", seed.OutsiderID)
			if ex.org != "" {
				exec("INSERT INTO memberships(id,team_id,user_id,role,created_at) VALUES(?,?,?,?,?)", uuid.NewString(), seed.TeamNamespaceID, seed.OutsiderID, ex.org, nowTimestamp())
			}
			if ex.collaborator != "" {
				exec("INSERT INTO repository_collaborators(id,repository_id,user_id,role,created_at) VALUES(?,?,?,?,?)", uuid.NewString(), repo, seed.OutsiderID, ex.collaborator, nowTimestamp())
			}
			visibility := ex.visibility
			if visibility == "" {
				visibility = "private"
			}
			exec("UPDATE repositories SET visibility=?,archived=? WHERE id=?", visibility, ex.archived, repo)
			res := request(t, mux, http.MethodGet, path, actor, nil)
			if !ex.read {
				if res.Code != http.StatusNotFound {
					t.Fatalf("private repo leaked via web: %d %s", res.Code, res.Body)
				}
			} else {
				got := decode[repositoryPermissionsResponse](t, res)
				if res.Code != http.StatusOK || !got.CanView || got.CanWrite != ex.write || got.CanAdmin != ex.admin || got.CanCreateIssue != ex.issue || got.Archived != ex.archived {
					t.Fatalf("bad web permissions: %d %s", res.Code, res.Body)
				}
			}
			got, err := authority.Permissions(t.Context(), actor, "urc-"+native)
			if err != nil {
				t.Fatal(err)
			}
			for action, want := range map[string]bool{"read": ex.read, "write": ex.write, "admin": ex.nativeAdmin, "push-protected": ex.nativeAdmin, "set-protected": ex.nativeAdmin, "owner": ex.nativeOwner, "obliterate": ex.nativeOwner} {
				if slices.Contains(got, action) != want {
					t.Fatalf("native actions %v did not match %s=%t", got, action, want)
				}
			}
			rows, _, err := authority.ListReadable(t.Context(), actor, "urc", "", 100)
			if err != nil || (len(rows) == 1) != ex.read {
				t.Fatalf("native catalog mismatch: %#v %v", rows, err)
			}
		})
	}
}
