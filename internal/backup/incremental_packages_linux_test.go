//go:build linux

package backup

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestFilesystemPackagesRealResticIncrementalSnapshot(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("stock restic is not installed")
	}
	cfg, blobs, ref, _, body := createPackageBackupFixture(t)
	dest, pass := filepath.Join(t.TempDir(), "restic"), filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(pass, []byte("disposable-test-password"), 0600); err != nil {
		t.Fatal(err)
	}
	restic := func(args ...string) {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "restic", append([]string{"--no-cache", "--repo", dest, "--password-file", pass}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("restic %v: %v\n%s", args, err, out)
		}
	}
	restic("init")
	s := Schedule{StateFile: filepath.Join(t.TempDir(), "scheduled.json"), CreateOptions: cfg, Policy: Policy{ResticPasswordFile: pass}}
	orphan := filepath.Join(blobs.ObjectsPath(), "unreferenced")
	if err := os.WriteFile(orphan, []byte("never snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for range 2 {
		id, err := s.incremental(t.Context(), ScopeFull, dest)
		if err != nil {
			t.Fatal(err)
		}
		ids[id] = true
		extract := t.TempDir()
		restic("restore", id, "--target", extract)
		stage := filepath.Join(extract, s.StateFile+".restic-stage")
		data, err := os.ReadFile(filepath.Join(stage, "manifest.json"))
		if err != nil {
			t.Fatal(err)
		}
		var m incrementalSnapshot
		if err := json.Unmarshal(data, &m); err != nil {
			t.Fatal(err)
		}
		if err := m.validatePackageSnapshot(); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(m.PackageObjects, []PackageObject{ref}) {
			t.Fatalf("package references = %+v", m.PackageObjects)
		}
		got, err := os.ReadFile(filepath.Join(extract, m.PackageObjectsRoot, ref.ID))
		if err != nil || !slices.Equal(got, body) {
			t.Fatalf("restored bytes mismatch (%d bytes): %v", len(got), err)
		}
		if _, err := os.Stat(filepath.Join(extract, orphan)); !os.IsNotExist(err) {
			t.Fatalf("orphan archived: %v", err)
		}
		if err := checkSQLitePackageSnapshot(t.Context(), filepath.Join(stage, m.DatabaseFile), []PackageObject{ref}); err != nil {
			t.Fatal(err)
		}
	}
	if len(ids) != 2 {
		t.Fatal("expected two distinct encrypted restic snapshots")
	}
}
