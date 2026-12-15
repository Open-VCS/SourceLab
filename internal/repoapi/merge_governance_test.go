package repoapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
	"github.com/google/uuid"
)

func TestMergeGovernanceInheritanceAndAuthority(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	t.Setenv("SOURCELAB_MINIMUM_WEB_MERGE_APPROVALS", "2")
	config, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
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

func TestCodeOwnerApprovalInheritanceAndReset(t *testing.T) {
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	t.Setenv("SOURCELAB_REQUIRE_CODE_OWNER_APPROVAL", "")
	cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	projectapi.Register(mux, db, testUserID, cfg)
	RegisterWithOptions(mux, db, testUserID, nil, Options{Configuration: cfg, Root: t.TempDir()})
	teamPath := "/api/v1/teams/" + seed.TeamNamespaceID + "/merge-governance"
	repoPath := "/api/v1/repos/" + repo + "/pull-settings"
	set := func(method, path, actor string, enabled bool, code int) pullSettings {
		t.Helper()
		rec := request(t, mux, method, path, actor, map[string]bool{"require_code_owner_approval": enabled})
		if rec.Code != code {
			t.Fatalf("%s %s: got %d want %d: %s", method, path, rec.Code, code, rec.Body)
		}
		if path == repoPath && code == 200 {
			return decode[pullSettings](t, rec)
		}
		return pullSettings{}
	}
	set("PUT", teamPath, seed.OutsiderID, true, 403)
	set("PUT", teamPath, seed.OwnerID, true, 200)
	assert := func(want mergeRequirementPolicy) {
		t.Helper()
		got := set("PATCH", repoPath, seed.OwnerID, false, 200)
		if got.RequireCodeOwnerApproval || got.CodeOwnerApprovalPolicy == nil || *got.CodeOwnerApprovalPolicy != want {
			t.Fatalf("expected local reset with %+v, received %+v", want, got.CodeOwnerApprovalPolicy)
		}
	}
	assert(mergeRequirementPolicy{TeamNamespace: true, Effective: true})
	set("PUT", teamPath, seed.OwnerID, false, 200)
	assert(mergeRequirementPolicy{})
	if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RequireCodeOwnerApprovalKey: json.RawMessage("true")}); err != nil {
		t.Fatal(err)
	}
	assert(mergeRequirementPolicy{Instance: true, Effective: true})
}
