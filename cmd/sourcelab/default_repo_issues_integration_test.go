package main

import (
	"net/http"
	"os"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestOfficialNewRepositoryIssueDefault(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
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
		path := "/api/v1/repos/" + repo.ID
		var capabilities struct {
			CanCreate bool   `json:"can_create_issue"`
			Reason    string `json:"issue_creation_restriction"`
		}
		drillJSON(t, d.owner, http.MethodGet, path+"/permissions", nil, &capabilities, http.StatusOK)
		if capabilities.CanCreate != issues || capabilities.Reason != "" {
			t.Fatalf("owner capabilities must reflect the new repository's issue default, not a policy pause: %+v", capabilities)
		}
		return path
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
	teamPath := "/api/v1/teams/" + mirrorTeamNamespaceID + "/issue-defaults"
	var current struct {
		Default          string `json:"default"`
		InstanceEnabled  bool   `json:"instance_enabled"`
		EffectiveEnabled bool   `json:"effective_enabled"`
	}
	drillJSON(t, d.owner, http.MethodGet, teamPath, nil, &current, http.StatusOK)
	if current.Default != "inherit" || current.InstanceEnabled || current.EffectiveEnabled {
		t.Fatalf("unexpected inherited default: %+v", current)
	}
	drillJSON(t, d.owner, http.MethodPut, teamPath, map[string]string{"default": "enabled"}, &current, http.StatusOK)
	if current.Default != "enabled" || current.InstanceEnabled || !current.EffectiveEnabled {
		t.Fatalf("unexpected team override: %+v", current)
	}
	newTeamRepo := create("team-default-enabled", true)
	drillJSON(t, d.owner, http.MethodPut, teamPath, map[string]string{"default": "inherit"}, &current, http.StatusOK)
	create("team-default-reset", false)
	drillJSON(t, d.owner, http.MethodPost, newTeamRepo+"/issues", issue, nil, http.StatusCreated)
}
