package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/mirrorconfig"
)

func TestOperatorMirrorManifestReloadsWithoutRestart(t *testing.T) {
	temp := t.TempDir()
	directory := filepath.Join(temp, "mirror-manifests")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	manifestPath := filepath.Join(directory, "peers.toml")
	settingsPath := filepath.Join(temp, "versionlab.toml")
	workspace := filepath.Join(temp, "workspace")
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	replace := func(path, data string) {
		t.Helper()
		stage := path + ".temp"
		if err := os.WriteFile(stage, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(stage, path); err != nil {
			t.Fatal(err)
		}
	}
	replace(settingsPath, "[mirroring]\npeer_manifest = ''\n")
	manager, err := instanceconfig.Open(settingsPath, instanceconfig.Options{})
	if err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf(`workspace_root = %q
[[peers]]
id = "git-peer"
label = "Example Git"
kind = "git"
repository_id = "c0ae38d9-92ac-4fce-98a4-dc106b98f256"
url = "https://git.example.com/team/repo.git"
allowed_origin = "https://git.example.com"
branch = "main"
`, workspace)
	replace(manifestPath, manifest)
	var warnings bytes.Buffer
	get, stop := watchMirrorManifest(t.Context(), settingsPath, func() string {
		return lookupRuntimeSetting(manager, "mirroring.peer_manifest", "")
	}, &warnings, time.Millisecond)
	defer stop()
	if get() != nil {
		t.Fatal("a worker without an operator catalogue exposed peers")
	}
	wait := func(ok func(*mirrorconfig.Config) bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !ok(get()) {
			if time.Now().After(deadline) {
				t.Fatal("manifest generation did not reload")
			}
			time.Sleep(time.Millisecond)
		}
	}
	replace(settingsPath, fmt.Sprintf("[mirroring]\npeer_manifest = %q\n", manifestPath))
	if _, err := manager.Reload(); err != nil {
		t.Fatal(err)
	}
	wait(func(c *mirrorconfig.Config) bool { return c != nil && c.Peers[0].Branch == "main" })
	replace(manifestPath, strings.Replace(manifest, `branch = "main"`, `branch = "stable"`, 1))
	wait(func(c *mirrorconfig.Config) bool { return c != nil && c.Peers[0].Branch == "stable" })
	replace(manifestPath, manifest+"secret = 'should-not-log'\n")
	wait(func(c *mirrorconfig.Config) bool { return c == nil })
	replace(manifestPath, manifest)
	wait(func(c *mirrorconfig.Config) bool { return c != nil && c.Peers[0].Branch == "main" })
	// Switch from the original operator path to a browser-selected name and
	// clear it, with the same watcher and no SIGHUP.
	otherPath := filepath.Join(directory, "stable.toml")
	replace(otherPath, strings.Replace(manifest, `branch = "main"`, `branch = "stable"`, 1))
	update := func(value string) instanceconfig.Snapshot {
		t.Helper()
		encoded, _ := json.Marshal(value)
		snap, err := manager.Update(manager.Snapshot().Revision, map[string]json.RawMessage{"mirroring.peer_manifest": encoded})
		if err != nil {
			t.Fatal(err)
		}
		return snap
	}
	update("stable.toml")
	if c := get(); c == nil || c.Peers[0].Branch != "stable" {
		t.Fatal("browser save did not activate the selected catalogue")
	}
	persisted, err := instanceconfig.Open(settingsPath, instanceconfig.Options{})
	if err != nil || persisted.Value("mirroring.peer_manifest") != "stable.toml" {
		t.Fatalf("browser selection did not persist: %v", err)
	}
	update("")
	if get() != nil {
		t.Fatal("browser clear left an old peer catalogue active")
	}
	stop()
	if report := warnings.String(); !strings.Contains(report, "peers unavailable") || strings.Contains(report, "should-not-log") || strings.Contains(report, temp) {
		t.Fatalf("manifest warnings missing or unsafe: %s", report)
	}
}

func TestManagedMirrorWorkspaceDoesNotEnterBackups(t *testing.T) {
	temp := t.TempDir()
	repos, lore := filepath.Join(temp, "repos"), filepath.Join(temp, "lore")
	for _, dir := range []string{repos, lore} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	actual := prepareMirrorWorkspace(repos, lore)
	if actual != "" {
		t.Cleanup(func() { _ = os.RemoveAll(actual) })
	}
	parent, err := filepath.EvalSymlinks(temp)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(actual) != parent {
		t.Fatalf("mirror scratch is not a sibling of the backup roots: %q", actual)
	}
	if st, err := os.Stat(actual); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("mirror scratch is not private: %v", err)
	}
}
