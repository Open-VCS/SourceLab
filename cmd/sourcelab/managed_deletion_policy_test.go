package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

func TestOfficialManagedRepositoryDeletionPauseIsLive(t *testing.T) {
	binary, server := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	if binary == "" || server == "" {
		t.Skip("official Lore tools are not configured")
	}
	d := startMirrorInstance(t, binary, server)
	repo := d.create(t, "keep-until-policy-allows")
	const filename = "keep.txt"
	const content = "keep the original native history\n"
	revision := d.seed(t, repo, filename, []byte(content))
	path := "/api/v1/repos/" + repo.ID
	const configuration = "/api/v1/admin/configuration"

	set := func(enabled bool) {
		t.Helper()
		var before, after instanceconfig.Snapshot
		drillJSON(t, d.owner, http.MethodGet, configuration, nil, &before, http.StatusOK)
		drillJSON(t, d.owner, http.MethodPatch, configuration, map[string]any{
			"revision": before.Revision,
			"changes":  map[string]bool{instanceconfig.AllowManagedRepositoryDeletionKey: enabled},
		}, &after, http.StatusOK)
		var found bool
		for _, setting := range after.Settings {
			if setting.Key != instanceconfig.AllowManagedRepositoryDeletionKey {
				continue
			}
			found = !setting.RestartPending && !setting.RestartRequired
		}
		if !found {
			t.Fatal("managed deletion policy did not apply live")
		}
	}
	set(false)
	// Both may be paused, but clearing the narrower Team setting cannot enable deletion.
	teamPolicy := "/api/v1/teams/" + mirrorTeamNamespaceID + "/deletion-policy"
	for _, value := range []string{"paused", "inherit"} {
		var view struct {
			Policy     string
			Instance   string `json:"instance_deletion"`
			Effective  string `json:"effective_deletion"`
			Applicable bool
		}
		drillJSON(t, d.owner, http.MethodPut, teamPolicy, map[string]string{"policy": value}, &view, 200)
		if view.Policy != value || !view.Applicable || view.Instance != "paused" || view.Effective != "paused" {
			t.Fatalf("instance pause after Team %s: %+v", value, view)
		}
	}
	status, raw := d.owner.request(t, http.MethodGet, path+"/settings?include_storage=false", nil)
	var settings struct {
		Allowed *bool  `json:"managed_deletion_allowed"`
		Scope   string `json:"managed_deletion_pause_scope"`
	}
	if status != http.StatusOK || json.Unmarshal(raw, &settings) != nil || settings.Allowed == nil || *settings.Allowed || settings.Scope != "instance" {
		t.Fatalf("settings did not expose the paused policy: %d %s", status, raw)
	}
	req := map[string]string{"confirm": "keep-until-policy-allows"}
	if status, raw := d.owner.request(t, http.MethodDelete, path, req); status != http.StatusForbidden ||
		!strings.Contains(string(raw), "you can still archive it") {
		t.Fatalf("paused deletion was not rejected: %d %s", status, raw)
	}
	remote := d.loreURL + "/" + repo.Native
	home := filepath.Join(t.TempDir(), "native-home")
	mirrorLogin(t, binary, t.TempDir(), home, d.ca, d.webURL, remote, d.owner.createManagedToken(t, "verify-undeleted"))
	checkout := filepath.Join(t.TempDir(), "checkout")
	mirrorCLI(t, binary, t.TempDir(), home, d.ca, "clone", remote, checkout, "--revision", revision)
	if data, err := os.ReadFile(filepath.Join(checkout, filename)); err != nil || string(data) != content {
		t.Fatalf("blocked deletion damaged the native repository: %q %v", data, err)
	}

	drillJSON(t, d.owner, http.MethodPost, path+"/archive", nil, nil, http.StatusOK)
	drillJSON(t, d.owner, http.MethodPost, path+"/unarchive", nil, nil, http.StatusOK)
	set(true)
	drillJSON(t, d.owner, http.MethodDelete, path, req, nil, http.StatusNoContent)
	if status, raw := d.owner.request(t, http.MethodGet, path+"/settings", nil); status != http.StatusNotFound {
		t.Fatalf("normal deletion did not remove metadata: %d %s", status, raw)
	}
}

func TestOfficialTeamManagedDeletionBrowser(t *testing.T) {
	cli, daemon := os.Getenv("SOURCELAB_TEST_LORE"), os.Getenv("SOURCELAB_TEST_LORESERVER")
	web, script := os.Getenv("SOURCELAB_TEST_DELETION_WEB"), os.Getenv("SOURCELAB_TEST_DELETION_BROWSER")
	if cli == "" || daemon == "" || web == "" || script == "" {
		t.Skip("official Lore, compiled SourceLab UI and Chromium driver required")
	}
	// Never inherit credentials from the operator.
	for _, key := range []string{"LORE_TOKEN", "LORE_ACCESS_TOKEN", "LORE_IDENTITY_TOKEN", "LORE_TLS_INSECURE", "LORE_INSECURE", "SOURCELAB_LORE_TLS_INSECURE"} {
		t.Setenv(key, "")
	}
	d := startMirrorInstanceWithAuthAndWeb(t, cli, daemon, false, web)
	t.Cleanup(d.stop)
	var team, project struct{ ID string }
	drillJSON(t, d.owner, "POST", "/api/v1/teams", map[string]string{"slug": "deletion-policy", "name": "Deletion policy"}, &team, 201)
	policy := "/api/v1/teams/" + team.ID + "/deletion-policy"
	drillJSON(t, d.owner, "POST", "/api/v1/teams/"+team.ID+"/projects", map[string]string{"slug": "policy", "name": "Policy"}, &project, 201)
	outsider := newSessionClient(t, d.webURL)
	outsider.register(t, "deletionviewer", "deletionviewer@example.test", "disposable-strong-password")
	drillJSON(t, outsider, "GET", policy, nil, nil, 403)
	drillJSON(t, outsider, "PUT", policy, map[string]string{"policy": "paused"}, nil, 403)
	for _, width := range []string{"1440", "390"} {
		t.Run(width, func(t *testing.T) {
			slug := "delete-policy-" + width
			var repo mirrorRepo
			drillJSON(t, d.owner, "POST", "/api/v1/projects/"+project.ID+"/repos", map[string]string{"slug": slug, "visibility": "private"}, &repo, 201)
			d.seed(t, repo, "README.md", []byte("Native history retained while paused."))
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, "node", script, d.webURL, width, team.ID, repo.ID, slug).CombinedOutput()
			if err != nil {
				t.Fatalf("signed-in browser failed: %v\n%s", err, out)
			}
			t.Log(string(out))
		})
	}
}
