package repoapi

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/previewplugins"
)

func testPreviewManager(t *testing.T, plugins ...previewplugins.ID) *instanceconfig.Manager {
	t.Helper()
	manager, err := instanceconfig.Open(filepath.Join(t.TempDir(), "versionlab.toml"), instanceconfig.Options{
		Getenv: func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range plugins {
		setTestPlugin(t, manager, id, true)
	}
	return manager
}

func setTestPlugin(t *testing.T, manager *instanceconfig.Manager, id previewplugins.ID, enabled bool) {
	t.Helper()
	d, _ := previewplugins.Lookup(id)
	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{
		d.SettingKey(): json.RawMessage(strconv.FormatBool(enabled)),
	}); err != nil {
		t.Fatal(err)
	}
}

func TestPreviewPluginsDefaultOffAndToggleLive(t *testing.T) {
	manager := testPreviewManager(t)
	mux := http.NewServeMux()
	db := newTestDB(t)
	RegisterWithOptions(mux, db, testUserID, nil, Options{Configuration: manager, Root: t.TempDir()})
	const base = "/api/v1/repos/not-a-repo"
	assertStatus := func(path string, status int) {
		t.Helper()
		resp := request(t, mux, http.MethodGet, path, "", nil)
		if resp.Code != status {
			t.Fatalf("%s status: got %d, want %d: %s", path, resp.Code, status, resp.Body)
		}
	}
	for _, tc := range []struct {
		id    previewplugins.ID
		paths []string
	}{
		{previewplugins.Raster, []string{base + "/raw?preview=image", base + "/raw?preview=raster"}},
		{previewplugins.Media, []string{base + "/media-preview"}},
		{previewplugins.GLB, []string{base + "/glb-preview"}},
		{previewplugins.Unreal, []string{base + "/unreal-metadata-preview"}},
	} {
		assertAvailability := func(expected bool) {
			t.Helper()
			resp := request(t, mux, http.MethodGet, PreviewPluginsPath, "", nil)
			if resp.Code != 200 || resp.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("availability is not live, public metadata: %d %v", resp.Code, resp.Header())
			}
			got := decode[struct {
				Plugins []previewPluginAvailability `json:"plugins"`
			}](t, resp)
			if len(got.Plugins) != len(previewplugins.All()) {
				t.Fatalf("unexpected plugin inventory: %+v", got.Plugins)
			}
			for _, p := range got.Plugins {
				if p.Enabled != (p.ID == tc.id && expected) || p.Name == "" || p.Description == "" {
					t.Fatalf("unexpected plugin availability: %+v", p)
				}
			}
		}
		assertAvailability(false)
		for _, path := range tc.paths {
			assertStatus(path, 404)
		}
		setTestPlugin(t, manager, tc.id, true)
		assertAvailability(true)
		for _, path := range tc.paths {
			assertStatus(path, 422)
		}
		setTestPlugin(t, manager, tc.id, false)
		assertAvailability(false)
		for _, path := range tc.paths {
			assertStatus(path, 404)
		}
	}
	assertStatus(base+"/raw?download=1", 422)
}
