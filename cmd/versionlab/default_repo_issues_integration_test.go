package main

import (
	"net/http"
	"os"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
)

func TestOfficialNewRepositoryIssueDefault(t *testing.T) {
	binary, server := os.Getenv("VERSIONLAB_TEST_LORE"), os.Getenv("VERSIONLAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore CLI/loreserver required")
	}
	d := startMirrorInstance(t, binary, server)
	const configPath = "/api/v1/admin/configuration"
	var snapshot instanceconfig.Snapshot
	create := func(slug string, issues bool) string {
		t.Helper()
		var repo struct {
			ID            string
			IssuesEnabled *bool `json:"issues_enabled"`
			PullsEnabled  bool  `json:"pulls_enabled"`
		}
		drillJSON(t, d.owner, http.MethodPost, "/api/v1/projects/"+mirrorProjectID+"/repos",
			map[string]string{"slug": slug, "visibility": "private"}, &repo, http.StatusCreated)
		if repo.ID == "" || repo.IssuesEnabled == nil || *repo.IssuesEnabled != issues || !repo.PullsEnabled {
			t.Fatalf("unexpected feature flags for %s: %+v", slug, repo)
		}
		return "/api/v1/repos/" + repo.ID
	}

	old := create("issues-before-policy", true)
	drillJSON(t, d.owner, http.MethodGet, configPath, nil, &snapshot, http.StatusOK)
	drillJSON(t, d.owner, http.MethodPatch, configPath, map[string]any{
		"revision": snapshot.Revision, "changes": map[string]bool{instanceconfig.DefaultRepositoryIssuesEnabledKey: false},
	}, nil, http.StatusOK)
	fresh := create("issues-disabled-at-creation", false)
	issue := map[string]string{"title": "A checked issue", "body": "Created with the issue endpoint."}
	drillJSON(t, d.owner, http.MethodPost, old+"/issues", issue, nil, http.StatusCreated)
	drillJSON(t, d.owner, http.MethodPost, fresh+"/issues", issue, nil, http.StatusConflict)
	drillJSON(t, d.owner, http.MethodPatch, fresh, map[string]bool{"issues_enabled": true}, nil, http.StatusOK)
	drillJSON(t, d.owner, http.MethodPost, fresh+"/issues", issue, nil, http.StatusCreated)
	create("default-remains-disabled-after-override", false)
}
