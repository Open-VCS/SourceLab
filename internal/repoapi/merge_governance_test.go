package repoapi

import (
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/projectapi"
	"github.com/google/uuid"
)

func TestMergeGovernanceInheritanceAndAuthority(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	t.Setenv("VERSIONLAB_MINIMUM_WEB_MERGE_APPROVALS", "2")
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	projectapi.Register(mux, db, testUserID, config)
	RegisterWithOptions(mux, db, testUserID, nil, Options{Configuration: config, Root: t.TempDir()})
	orgPath := "/api/v1/teams/" + seed.TeamNamespaceID + "/merge-governance"
	repoPath := "/api/v1/repos/" + repo + "/pull-settings"
	for _, tc := range []struct {
		user, method, path string
		minimum, status    int
	}{
		{"", "GET", orgPath, 0, 401},
		{seed.OutsiderID, "GET", orgPath, 0, 403},
		{seed.OutsiderID, "PUT", orgPath, 1, 403},
		{seed.OwnerID, "PUT", "/api/v1/teams/" + uuid.NewString() + "/merge-governance", 1, 403},
		{seed.OwnerID, "PUT", orgPath, 21, 422},
	} {
		rec := request(t, mux, tc.method, tc.path, tc.user, map[string]int{"minimum_approvals": tc.minimum})
		if rec.Code != tc.status {
			t.Fatalf("%s %s: got %d want %d: %s", tc.method, tc.path, rec.Code, tc.status, rec.Body)
		}
	}
	set := func(method, path string, minimum int) *approvalPolicy {
		t.Helper()
		rec := request(t, mux, method, path, seed.OwnerID, map[string]int{"minimum_approvals": minimum})
		if rec.Code != 200 || rec.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		if path == repoPath {
			return decode[pullSettings](t, rec).ApprovalPolicy
		}
		return nil
	}
	set("PUT", orgPath, 3)
	if got := set("PATCH", repoPath, 1); got == nil || *got != (approvalPolicy{Instance: 2, TeamNamespace: 3, Effective: 3}) {
		t.Fatalf("repository attempted to weaken teamNamespace floor: %+v", got)
	}
	if got := set("PATCH", repoPath, 4); got == nil || got.Effective != 4 {
		t.Fatalf("stricter override ineffective: %+v", got)
	}
	if got := set("PATCH", repoPath, 0); got == nil || got.Effective != 3 {
		t.Fatalf("repository reset did not inherit: %+v", got)
	}
	set("PUT", orgPath, 0)
	rec := request(t, mux, "GET", repoPath, seed.OwnerID, nil)
	if got := decode[pullSettings](t, rec).ApprovalPolicy; got == nil || *got != (approvalPolicy{Instance: 2, TeamNamespace: 0, Effective: 2}) {
		t.Fatalf("teamNamespace reset weakened instance floor: %+v", got)
	}
	if _, err := db.Exec("UPDATE users SET suspended=TRUE WHERE id=?", seed.OwnerID); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, mux, "PUT", orgPath, seed.OwnerID, map[string]int{"minimum_approvals": 3}); rec.Code != 403 {
		t.Fatalf("suspended owner changed policy: %d %s", rec.Code, rec.Body)
	}
}
