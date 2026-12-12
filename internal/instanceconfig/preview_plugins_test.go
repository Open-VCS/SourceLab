package instanceconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/previewplugins"
)

func TestPreviewPluginSettingsOffAndLive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	if err := os.WriteFile(path, []byte("[instance]\nname = 'old configuration'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := Open(path, Options{Getenv: func(string) (string, bool) { return "", false }, Validate: ValidateRuntime})
	if err != nil {
		t.Fatal(err)
	}
	if PreviewPluginEnabled(nil, previewplugins.Raster) || PreviewPluginEnabled(manager, previewplugins.ID("unknown")) {
		t.Fatal("unconfigured or unknown plugins must be disabled")
	}
	for _, plugin := range previewplugins.All() {
		key := plugin.SettingKey()
		if got := manager.Value(key); got != false {
			t.Fatalf("%s default = %#v", key, got)
		}
		if PreviewPluginEnabled(manager, plugin.ID) {
			t.Fatalf("%s was enabled by default", key)
		}
		for _, enabled := range []bool{true, false} {
			expected, err := json.Marshal(enabled)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{key: expected}); err != nil {
				t.Fatalf("live update %s: %v", key, err)
			}
			if got := PreviewPluginEnabled(manager, plugin.ID); got != enabled {
				t.Fatalf("%s did not change live: %t != %t", key, got, enabled)
			}
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "[preview_plugins]") {
		t.Fatalf("older config was not reconciled: %v", err)
	}
}

func TestPreviewPluginEnvironmentOverridesAreIndependentAndReadOnly(t *testing.T) {
	env := map[string]string{
		"VERSIONLAB_PREVIEW_RASTER": "true",
		"VERSIONLAB_PREVIEW_MEDIA":  "false",
	}
	manager, err := Open(filepath.Join(t.TempDir(), "versionlab.toml"), Options{Getenv: func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}})
	if err != nil {
		t.Fatal(err)
	}
	if !PreviewPluginEnabled(manager, previewplugins.Raster) ||
		PreviewPluginEnabled(manager, previewplugins.Media) ||
		PreviewPluginEnabled(manager, previewplugins.GLB) {
		t.Fatal("effective values did not honor the independent environment overrides")
	}
	raster, _ := previewplugins.Lookup(previewplugins.Raster)
	if _, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{raster.SettingKey(): json.RawMessage("false")}); err == nil {
		t.Fatal("browser update bypassed an environment override")
	}
}
