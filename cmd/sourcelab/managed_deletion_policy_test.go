package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
	status, raw := d.owner.request(t, http.MethodGet, path+"/settings?include_storage=false", nil)
	var settings struct {
		Allowed *bool `json:"managed_deletion_allowed"`
	}
	if status != http.StatusOK || json.Unmarshal(raw, &settings) != nil || settings.Allowed == nil || *settings.Allowed {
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
