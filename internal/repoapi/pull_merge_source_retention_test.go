package repoapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/projectapi"
)

func TestMergeSourceRetentionLiveAPI(t *testing.T) {
	if !mergeScratchAvailable {
		t.Skip("native merge queue not available on this platform")
	}
	db := newPullSettingsDB(t)
	seed := seedBase(t, db)
	repo, _ := insertActiveRepository(t, db, seed, "private")
	base, head := strings.Repeat("a", 64), strings.Repeat("b", 64)
	id := seedChecklistPull(t, db, seed.OwnerID, repo, base, head, strings.Repeat("c", 32), strings.Repeat("d", 32))
	if _, err := db.Exec("UPDATE repositories SET lore_repository_id=? WHERE id=?", strings.Repeat("f", 32), repo); err != nil {
		t.Fatal(err)
	}
	cfg, err := instanceconfig.Open(filepath.Join(t.TempDir(), "sourcelab.toml"), instanceconfig.Options{
		Seed: map[string]any{queueMergeSetting: true}, Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	projectapi.Register(mux, db, testUserID, cfg)
	server := RegisterWithOptions(mux, db, testUserID, nil, Options{Root: t.TempDir(), Configuration: cfg, RemoteBaseURL: "lore://127.0.0.1:1"})
	server.mergeQueueWorker = true // Exercise queue admission without starting the worker.
	mergePath := "/api/v1/repos/" + repo + "/pulls/" + id + "/merge"
	teamPath := "/api/v1/teams/" + seed.TeamNamespaceID + "/merge-governance"
	repoPath := "/api/v1/repos/" + repo + "/pull-settings"
	set := func(method, path, actor string, retain bool, status int) {
		t.Helper()
		res := request(t, mux, method, path, actor, map[string]bool{"retain_merge_source_branch": retain})
		if res.Code != status {
			t.Fatalf("%s %s: %d want %d: %s", method, path, res.Code, status, res.Body)
		}
	}
	assert := func(local bool, policy mergeRequirementPolicy) {
		t.Helper()
		res := request(t, mux, http.MethodGet, repoPath, seed.OwnerID, nil)
		if res.Code != 200 {
			t.Fatalf("get settings: %d %s", res.Code, res.Body)
		}
		got := decode[pullSettings](t, res)
		if got.RetainMergeSourceBranch != local || got.MergeSourceBranchPolicy == nil || *got.MergeSourceBranchPolicy != policy {
			t.Fatalf("got local=%t policy=%+v; want local=%t policy=%+v", got.RetainMergeSourceBranch, got.MergeSourceBranchPolicy, local, policy)
		}
		for _, checklist := range []bool{false, true} {
			req := httptest.NewRequest(http.MethodGet, mergePath, nil)
			req.Header.Set("X-Test-User", seed.OwnerID)
			if checklist {
				req.Header.Set("X-SourceLab-Merge-Checklist", "1")
			}
			res := httptest.NewRecorder()
			mux.ServeHTTP(res, req)
			if res.Code != 200 || decode[pullMergeResponse](t, res).RetainSourceBranch != policy.Effective {
				t.Fatalf("readiness (checklist=%t) did not expose effective source retention: %d %s", checklist, res.Code, res.Body)
			}
		}
	}
	reject := func(path string, payload map[string]any) {
		t.Helper()
		res := request(t, mux, http.MethodPost, path, seed.OwnerID, payload)
		if res.Code != http.StatusForbidden || !strings.Contains(res.Body.String(), "merge policy keeps the source branch") {
			t.Fatalf("protected source deletion was not rejected in admission: %d %s", res.Code, res.Body)
		}
	}
	set(http.MethodPut, teamPath, seed.OutsiderID, true, http.StatusForbidden)
	assert(false, mergeRequirementPolicy{})
	set(http.MethodPut, teamPath, seed.OwnerID, true, http.StatusOK)
	set(http.MethodPatch, repoPath, seed.OwnerID, false, http.StatusOK)
	assert(false, mergeRequirementPolicy{TeamNamespace: true, Effective: true})
	reject(mergePath, map[string]any{"head_revision": head, "delete_source_branch": true})
	jobPath := mergePath + "-job"
	reject(jobPath, map[string]any{"head_revision": head, "base_revision": base, "delete_source_branch": true})
	set(http.MethodPatch, repoPath, seed.OwnerID, true, http.StatusOK)
	set(http.MethodPut, teamPath, seed.OwnerID, false, http.StatusOK)
	assert(true, mergeRequirementPolicy{Effective: true})
	set(http.MethodPatch, repoPath, seed.OwnerID, false, http.StatusOK)
	assert(false, mergeRequirementPolicy{})
	if _, err := cfg.Update(cfg.Snapshot().Revision, map[string]json.RawMessage{instanceconfig.RetainMergeSourceBranchKey: json.RawMessage("true")}); err != nil {
		t.Fatal(err)
	}
	assert(false, mergeRequirementPolicy{Instance: true, Effective: true})
	res := request(t, mux, http.MethodPost, jobPath, seed.OwnerID, map[string]any{"head_revision": head, "base_revision": base})
	if res.Code != http.StatusAccepted {
		t.Fatalf("retention must not block ordinary queue requests: %d %s", res.Code, res.Body)
	}
	res = request(t, mux, http.MethodPost, mergePath, seed.OwnerID, map[string]any{"head_revision": head})
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "Use the background merge job") {
		t.Fatalf("direct ordinary request hit the wrong fence: %d %s", res.Code, res.Body)
	}
	revision := strings.Repeat("e", 64)
	if _, err := db.Exec("UPDATE pull_requests SET state='merged', merged_revision=? WHERE id=?", revision, id); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE web_merge_jobs SET state='merged', revision=? WHERE pull_id=?", revision, id); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"head_revision": head, "delete_source_branch": true}
	res = request(t, mux, http.MethodPost, mergePath, seed.OwnerID, payload)
	if res.Code != http.StatusOK {
		t.Fatalf("retry lost the recorded merge: %d %s", res.Code, res.Body)
	}
	record := decode[pullMergeResponse](t, res)
	if record.State != "merged" || record.Revision != revision || record.SourceBranchDeleted ||
		!strings.Contains(record.SourceBranchDeleteError, "merge policy keeps the source branch") {
		t.Fatalf("retry's archive request must not change the existing outcome: %s", res.Body)
	}
}
