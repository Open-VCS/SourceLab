package main

import (
	"net/http"
	"os"
	"os/exec"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestOfficialInstanceIssueIntake(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore CLI/loreserver required")
	}
	web, script := os.Getenv("SOURCELAB_TEST_ISSUE_INTAKE_WEB"), os.Getenv("SOURCELAB_TEST_ISSUE_INTAKE_BROWSER")
	d := startMirrorInstanceWithAuthAndWeb(t, binary, server, false, web)
	var repo mirrorRepo
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/projects/"+mirrorProjectID+"/repos",
		map[string]string{"slug": "intake", "visibility": "private"}, &repo, http.StatusCreated)
	base := "/api/v1/repos/" + repo.ID
	var permissions struct {
		CanCreate   bool   `json:"can_create_issue"`
		Restriction string `json:"issue_creation_restriction"`
	}
	checkPermissions := func(want bool) {
		t.Helper()
		permissions.Restriction = ""
		drillJSON(t, d.owner, http.MethodGet, base+"/permissions", nil, &permissions, http.StatusOK)
		if permissions.CanCreate != want || (permissions.Restriction == "") != want {
			t.Fatalf("creation permission = %+v, want allow %t", permissions, want)
		}
	}
	setPolicy := func(allow bool) {
		t.Helper()
		const config = "/api/v1/admin/configuration"
		var snapshot instanceconfig.Snapshot
		drillJSON(t, d.owner, http.MethodGet, config, nil, &snapshot, http.StatusOK)
		drillJSON(t, d.owner, http.MethodPatch, config, map[string]any{"revision": snapshot.Revision,
			"changes": map[string]bool{instanceconfig.AllowNewIssuesKey: allow}}, nil, http.StatusOK)
	}
	checkPermissions(true)
	var old struct {
		ID string `json:"id"`
	}
	issue := map[string]string{"title": "Existing issue", "body": "Before the pause."}
	drillJSON(t, d.owner, http.MethodPost, base+"/issues", issue, &old, http.StatusCreated)
	setPolicy(false)
	checkPermissions(false)
	drillJSON(t, d.owner, http.MethodPost, base+"/issues", issue, nil, http.StatusConflict)
	drillJSON(t, d.owner, http.MethodGet, base+"/issues/"+old.ID, nil, nil, http.StatusOK)
	drillJSON(t, d.owner, http.MethodPatch, base+"/issues/"+old.ID,
		map[string]string{"title": "Existing issue updated", "body": "Updated during the pause.", "state": "open"}, nil, http.StatusOK)
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/issues/"+old.ID+"/comments",
		map[string]string{"body": "Comments still work."}, nil, http.StatusCreated)

	t.Run("DesktopAndMobileBrowser", func(t *testing.T) {
		if web == "" || script == "" {
			t.Skip("built frontend and issue intake browser script required")
		}
		out, err := exec.CommandContext(t.Context(), "node", script, d.webURL).CombinedOutput()
		if err != nil {
			t.Fatalf("intake UI: %v\n%s", err, out)
		}
		t.Log(string(out))
	})

	setPolicy(true)
	checkPermissions(true)
	drillJSON(t, d.owner, http.MethodPost, base+"/issues", issue, nil, http.StatusCreated)
}
