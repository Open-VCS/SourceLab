package main

import (
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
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
	db, err := store.Open(t.Context(), "sqlite:"+d.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var teamID string
	if err := db.QueryRow("SELECT team_id FROM projects WHERE id=?", mirrorProjectID).Scan(&teamID); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/teams/" + teamID + "/issue-intake"
	outsider := newSessionClient(t, d.webURL)
	outsider.register(t, "issue-intake-outsider", "issue-intake-outsider@example.test", "disposable-fixture-password")
	drillJSON(t, outsider, http.MethodPut, path, map[string]string{"policy": "paused"}, nil, http.StatusForbidden)
	drillJSON(t, d.owner, http.MethodPut, path, map[string]string{"policy": "paused"}, nil, http.StatusOK)
	checkPermissions(false)
	if !strings.Contains(permissions.Restriction, "team owner") {
		t.Fatalf("Team explanation missing: %+v", permissions)
	}
	drillJSON(t, d.owner, http.MethodPost, base+"/issues", issue, nil, http.StatusConflict)
	var unrelated, project struct{ ID string }
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/teams", map[string]string{"name": "Other Team", "slug": "other-intake"}, &unrelated, http.StatusCreated)
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/teams/"+unrelated.ID+"/projects", map[string]string{"name": "Other project", "slug": "other"}, &project, http.StatusCreated)
	var otherRepo mirrorRepo
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/projects/"+project.ID+"/repos", map[string]string{"slug": "other-repo", "visibility": "private"}, &otherRepo, http.StatusCreated)
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/repos/"+otherRepo.ID+"/issues", issue, nil, http.StatusCreated)
	drillJSON(t, d.owner, http.MethodPatch, base+"/issues/"+old.ID, map[string]string{"title": "Existing issue during Team pause", "body": "Still editable.", "state": "open"}, nil, http.StatusOK)
	drillJSON(t, d.owner, http.MethodPost, "/api/v1/issues/"+old.ID+"/comments", map[string]string{"body": "Comment during Team pause."}, nil, http.StatusCreated)
	setPolicy(false)
	drillJSON(t, d.owner, http.MethodPut, path, map[string]string{"policy": "inherit"}, nil, http.StatusOK)
	checkPermissions(false)
	if !strings.Contains(permissions.Restriction, "instance administrator") {
		t.Fatalf("instance explanation missing: %+v", permissions)
	}
	drillJSON(t, d.owner, http.MethodPost, base+"/issues", issue, nil, http.StatusConflict)
	setPolicy(true)
	checkPermissions(true)
	drillJSON(t, d.owner, http.MethodPost, base+"/issues", issue, nil, http.StatusCreated)

	t.Run("RepositoryResetCannotOverrideParents", func(t *testing.T) {
		var view struct {
			IssueIntake struct {
				Paused    bool   `json:"repository_paused"`
				Inherited string `json:"inherited_restriction"`
				Effective string `json:"effective_restriction"`
			} `json:"issue_intake"`
		}
		setRepositoryPause := func(paused bool) {
			t.Helper()
			drillJSON(t, d.owner, http.MethodPatch, base, map[string]bool{"pause_new_issues": paused}, nil, http.StatusOK)
		}
		checkIntake := func(local bool, inherited, effective string) {
			t.Helper()
			drillJSON(t, d.owner, http.MethodGet, base+"/settings?include_storage=false", nil, &view, http.StatusOK)
			if view.IssueIntake.Paused != local || !strings.Contains(view.IssueIntake.Inherited, inherited) ||
				!strings.Contains(view.IssueIntake.Effective, effective) ||
				(view.IssueIntake.Inherited == "") != (inherited == "") || (view.IssueIntake.Effective == "") != (effective == "") {
				t.Fatalf("unexpected issue intake: %+v", view.IssueIntake)
			}
			checkPermissions(effective == "")
			view.IssueIntake.Inherited, view.IssueIntake.Effective = "", ""
		}
		drillJSON(t, outsider, http.MethodPatch, base, map[string]bool{"pause_new_issues": true}, nil, http.StatusForbidden)
		checkIntake(false, "", "")
		setRepositoryPause(true)
		checkIntake(true, "", "repository administrator")
		drillJSON(t, d.owner, http.MethodPost, base+"/issues", issue, nil, http.StatusConflict)
		drillJSON(t, d.owner, http.MethodPatch, base+"/issues/"+old.ID,
			map[string]string{"title": "Existing issue during repository pause", "body": "Edit during local pause.", "state": "open"}, nil, http.StatusOK)
		drillJSON(t, d.owner, http.MethodPost, "/api/v1/issues/"+old.ID+"/comments",
			map[string]string{"body": "Existing comments remain available."}, nil, http.StatusCreated)
		drillJSON(t, d.owner, http.MethodPost, "/api/v1/repos/"+otherRepo.ID+"/issues", issue, nil, http.StatusCreated)
		drillJSON(t, d.owner, http.MethodPut, path, map[string]string{"policy": "paused"}, nil, http.StatusOK)
		setRepositoryPause(false)
		checkIntake(false, "team owner", "team owner")
		drillJSON(t, d.owner, http.MethodPost, base+"/issues", issue, nil, http.StatusConflict)
		setPolicy(false)
		checkIntake(false, "instance administrator", "instance administrator")
		setPolicy(true)
		drillJSON(t, d.owner, http.MethodPut, path, map[string]string{"policy": "inherit"}, nil, http.StatusOK)
		checkIntake(false, "", "")
		drillJSON(t, d.owner, http.MethodPost, base+"/issues", issue, nil, http.StatusCreated)
	})
	t.Run("IssueCollaboratorCapability", func(t *testing.T) {
		var public mirrorRepo
		drillJSON(t, d.owner, http.MethodPost, "/api/v1/projects/"+mirrorProjectID+"/repos",
			map[string]string{"slug": "legacy-issues", "visibility": "public"}, &public, http.StatusCreated)
		publicPath := "/api/v1/repos/" + public.ID
		var actions struct {
			Create  bool `json:"can_create_issue"`
			Comment bool `json:"can_comment_on_issue"`
			Write   bool `json:"can_write"`
			Admin   bool `json:"can_admin"`
		}
		drillJSON(t, outsider, http.MethodGet, publicPath+"/permissions", nil, &actions, http.StatusOK)
		if actions.Create || actions.Comment || actions.Write || actions.Admin {
			t.Fatalf("unrelated public reader received actions: %+v", actions)
		}
		drillJSON(t, outsider, http.MethodPost, publicPath+"/issues", issue, nil, http.StatusForbidden)
		writer := newSessionClient(t, d.webURL)
		writerID := writer.register(t, "issue-writer", "issue-writer@example.test", "disposable-strong-password")
		// This spelling exists in older databases but cannot be assigned by today's web API.
		insertRepositoryCollaborator(t, d.dbPath, public.ID, writerID, "developer")
		drillJSON(t, writer, http.MethodGet, publicPath+"/permissions", nil, &actions, http.StatusOK)
		if !actions.Create || !actions.Comment || actions.Write || actions.Admin {
			t.Fatalf("legacy issue-only actions: %+v", actions)
		}
		drillJSON(t, writer, http.MethodPost, publicPath+"/issues", issue, nil, http.StatusCreated)
		t.Run("DesktopAndMobileBrowser", func(t *testing.T) {
			if web == "" || script == "" {
				t.Skip("built frontend and issue intake browser script required")
			}
			for _, mode := range []string{"legacy", "reader"} {
				t.Run(mode, func(t *testing.T) {
					if out, err := exec.CommandContext(t.Context(), "node", script, d.webURL, mode).CombinedOutput(); err != nil {
						t.Fatalf("%s issue capability UI: %v\n%s", mode, err, out)
					}
				})
			}
		})
		// Visibility remains a separate canonical decision, not an issue role alias.
		drillJSON(t, d.owner, http.MethodPatch, publicPath, map[string]string{"visibility": "private"}, nil, http.StatusOK)
		drillJSON(t, writer, http.MethodGet, publicPath+"/permissions", nil, nil, http.StatusNotFound)
	})
	t.Run("RepositoryAdminBrowser", func(t *testing.T) {
		if web == "" || script == "" {
			t.Skip("built frontend and issue intake browser script required")
		}
		if out, err := exec.CommandContext(t.Context(), "node", script, d.webURL, "repository").CombinedOutput(); err != nil {
			t.Fatalf("repository intake UI: %v\n%s", err, out)
		} else {
			t.Log(string(out))
		}
	})

}
