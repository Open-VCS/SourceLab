package instanceconfig

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilesystemPackageConfigurationDefaultsAndLimits(t *testing.T) {
	load := func(overrides map[string]string) (*Manager, error) {
		return Open(filepath.Join(t.TempDir(), "versionlab.toml"), Options{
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
		{"relative root", map[string]string{"VERSIONLAB_PACKAGE_STORAGE_ROOT": "packages"}, "packages.storage_root"},
		{"noncanonical root", map[string]string{"VERSIONLAB_PACKAGE_STORAGE_ROOT": "/data/packages/"}, "packages.storage_root"},
		{"overlap", map[string]string{"VERSIONLAB_PACKAGE_STORAGE_ROOT": "/state", "VERSIONLAB_REPOSITORY_ROOT": "/state/project"}, "overlap"},
		{"deadline", map[string]string{"VERSIONLAB_PACKAGE_TRANSFER_TIMEOUT_SECONDS": "3601"}, "packages.transfer_timeout_seconds"},
		{"excess file limit", map[string]string{"VERSIONLAB_PACKAGE_MAX_FILE_BYTES": "1073741825"}, "packages.max_file_bytes"},
		{"file exceeds quota", map[string]string{"VERSIONLAB_PACKAGE_MAX_REPOSITORY_BYTES": "2097152"}, "must not exceed"},
		{"incremental accepts package root", map[string]string{"VERSIONLAB_PACKAGE_STORAGE_ROOT": "/data/packages", "VERSIONLAB_BACKUPS_ENABLED": "true", "VERSIONLAB_BACKUPS_MODE": "incremental"}, ""},
		{"legacy incremental still accepted", map[string]string{"VERSIONLAB_BACKUPS_ENABLED": "true", "VERSIONLAB_BACKUPS_MODE": "incremental"}, ""},
		{"valid dedicated package root", map[string]string{"VERSIONLAB_PACKAGE_STORAGE_ROOT": "/data/packages", "VERSIONLAB_REPOSITORY_ROOT": "/data/repos"}, ""},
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

func TestS3PackagesUseExplicitMountedSecretsWithoutDisclosure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "versionlab.toml")
	mountedPath := filepath.Join(dir, "fixture-s3-private-key")
	const fixtureSecret = "fixture-local-s3-credential-do-not-show"
	const fixtureAccess = "fixture-local-s3-access"
	if err := os.WriteFile(mountedPath, []byte(fixtureSecret+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	vars := map[string]string{
		"VERSIONLAB_PACKAGE_STORAGE_ROOT":       filepath.Join(dir, "spool"),
		"VERSIONLAB_PACKAGE_S3_BUCKET":          "private-fixture",
		"VERSIONLAB_PACKAGE_S3_PREFIX":          "forge/packages",
		"VERSIONLAB_PACKAGE_S3_ENDPOINT":        "https://s3.example.test:9443",
		"VERSIONLAB_PACKAGE_S3_PATH_STYLE":      "true",
		"VERSIONLAB_PACKAGE_S3_ACCESS_KEY":      fixtureAccess,
		"VERSIONLAB_PACKAGE_S3_SECRET_KEY_FILE": mountedPath,
	}
	resolve := func() (*Manager, error) {
		return Open(path, Options{Validate: ValidateRuntime, Getenv: func(k string) (string, bool) {
			value, ok := vars[k]
			return value, ok
		}})
	}
	manager, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	cfg := PackageS3Config(manager.Values())
	if !cfg.Enabled() || cfg.SecretKey != fixtureSecret || cfg.AccessKey != fixtureAccess || !cfg.PathStyle {
		t.Fatal("explicit environment and mounted secret did not configure the S3 backend")
	}
	wire, err := json.Marshal(manager.Snapshot())
	disk, diskErr := os.ReadFile(path)
	if err != nil || diskErr != nil {
		t.Fatalf("read configuration: %v %v", err, diskErr)
	}
	for _, private := range []string{fixtureSecret, fixtureAccess, mountedPath} {
		if strings.Contains(string(wire), private) || strings.Contains(string(disk), private) {
			t.Fatal("S3 credentials escaped private configuration")
		}
	}
	vars["VERSIONLAB_PACKAGE_S3_ENDPOINT"] = "http://s3.example.test"
	if _, err := resolve(); err == nil || !strings.Contains(err.Error(), "HTTPS origin") {
		t.Fatalf("insecure endpoint was accepted: %v", err)
	}
	vars["VERSIONLAB_PACKAGE_S3_ENDPOINT"] = "https://s3.example.test:9443"
	vars["VERSIONLAB_BACKUPS_ENABLED"], vars["VERSIONLAB_BACKUPS_MODE"] = "true", "incremental"
	if _, err := resolve(); err == nil || !strings.Contains(err.Error(), "full tar archives") {
		t.Fatalf("S3 with unfinished incremental support was accepted: %v", err)
	}
}
