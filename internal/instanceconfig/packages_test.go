package instanceconfig

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestFilesystemPackageConfigurationDefaultsAndLimits(t *testing.T) {
	load := func(overrides map[string]string) (*Manager, error) {
		return Open(filepath.Join(t.TempDir(), "sourcelab.toml"), Options{
			Validate: ValidateRuntime,
			Getenv: func(key string) (string, bool) {
				value, ok := overrides[key]
				return value, ok
			},
		})
	}
	cfg, err := load(nil)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{
		"packages.storage_root":             "",
		"packages.max_file_bytes":           DefaultPackageMaxFileBytes,
		"packages.max_repository_bytes":     DefaultPackageMaxRepositoryBytes,
		"packages.transfer_timeout_seconds": DefaultPackageTimeoutSeconds,
	} {
		if got := cfg.Value(key); got != want {
			t.Fatalf("%s = %v, want %v", key, got, want)
		}
	}
	for _, scenario := range []struct {
		name string
		vars map[string]string
		want string
	}{
		{"relative root", map[string]string{"SOURCELAB_PACKAGE_STORAGE_ROOT": "packages"}, "packages.storage_root"},
		{"noncanonical root", map[string]string{"SOURCELAB_PACKAGE_STORAGE_ROOT": "/data/packages/"}, "packages.storage_root"},
		{"overlap", map[string]string{"SOURCELAB_PACKAGE_STORAGE_ROOT": "/state", "SOURCELAB_REPOSITORY_ROOT": "/state/project"}, "overlap"},
		{"deadline", map[string]string{"SOURCELAB_PACKAGE_TRANSFER_TIMEOUT_SECONDS": "3601"}, "packages.transfer_timeout_seconds"},
		{"excess file limit", map[string]string{"SOURCELAB_PACKAGE_MAX_FILE_BYTES": "1073741825"}, "packages.max_file_bytes"},
		{"file exceeds quota", map[string]string{"SOURCELAB_PACKAGE_MAX_REPOSITORY_BYTES": "2097152"}, "must not exceed"},
		{"incremental accepts package root", map[string]string{"SOURCELAB_PACKAGE_STORAGE_ROOT": "/data/packages", "SOURCELAB_BACKUPS_ENABLED": "true", "SOURCELAB_BACKUPS_MODE": "incremental"}, ""},
		{"legacy incremental still accepted", map[string]string{"SOURCELAB_BACKUPS_ENABLED": "true", "SOURCELAB_BACKUPS_MODE": "incremental"}, ""},
		{"valid dedicated package root", map[string]string{"SOURCELAB_PACKAGE_STORAGE_ROOT": "/data/packages", "SOURCELAB_REPOSITORY_ROOT": "/data/repos"}, ""},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			_, err := load(scenario.vars)
			if scenario.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), scenario.want) {
				t.Fatalf("got %v; expected %q", err, scenario.want)
			}
		})
	}
}
