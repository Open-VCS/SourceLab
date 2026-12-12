//go:build linux

package backup

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/VersionLab/internal/packageblob"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func TestResticFilesystemPackageSnapshotPairedRestore(t *testing.T) {
	restic, err := exec.LookPath("restic")
	if err != nil {
		t.Skip("stock restic required for the paired incremental integration")
	}
	ctx := t.Context()
	fixture := t.TempDir()
	resticPath := filepath.Join(fixture, "restic")
	password := filepath.Join(fixture, "password")
	if err := os.WriteFile(password, []byte("local-fixture-secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runRestic := func(args ...string) {
		t.Helper()
		task := exec.CommandContext(ctx, restic, append([]string{"--no-cache", "--repo", resticPath, "--password-file", password}, args...)...)
		if output, err := task.CombinedOutput(); err != nil {
			t.Fatalf("restic %v: %v: %s", args, err, output)
		}
	}
	runRestic("init")
	repositories, lore := filepath.Join(fixture, "repo-src"), filepath.Join(fixture, "lore-src")
	for _, dir := range []string{repositories, lore} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "tracked.txt"), []byte(filepath.Base(dir)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	packages := filepath.Join(fixture, "package-src")
	source, err := packageblob.Open(packages)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	databaseURL := "sqlite:" + filepath.Join(fixture, "source.db")
	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	const payload = "filesystem bytes from a single paired snapshot"
	const legacy = "independent old SQLite blobs must survive"
	data := []byte(payload)
	id, oldID, orphanID := uuid.NewString(), uuid.NewString(), uuid.NewString()
	finalize := func(id string, value []byte) {
		t.Helper()
		staged, err := source.Stage(ctx, bytes.NewReader(value), int64(len(value)))
		if err != nil {
			t.Fatal(err)
		}
		defer staged.Close()
		release, err := source.Acquire(ctx, false)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		if err := source.Publish(staged, id); err != nil {
			t.Fatal(err)
		}
	}
	finalize(id, data)
	finalize(orphanID, []byte("unreferenced object must not be in the snapshot"))
	seed := func(id, backend, version, contents string) {
		t.Helper()
		digest := sha256.Sum256([]byte(contents))
		_, err := db.Exec(`INSERT INTO repository_packages
			(id, repository_id, name, version, version_key, filename, sha256, size_bytes, created_at, storage_backend)
			VALUES (?, 'repo', 'package', ?, ?, 'asset.bin', ?, ?, '2026-12-08', ?)`,
			id, version, version, hex.EncodeToString(digest[:]), len(contents), backend)
		if err != nil {
			t.Fatal(err)
		}
	}
	seed(id, "filesystem", "v2", payload)
	seed(oldID, "database", "v1", legacy)
	if _, err := db.Exec("INSERT INTO repository_package_blobs (package_id, payload) VALUES (?, ?)", oldID, []byte(legacy)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	s := Schedule{
		StateFile: filepath.Join(fixture, "source-backup-status.json"),
		Policy:    Policy{Enabled: true, Mode: ModeIncremental, Scope: ScopeFull, ResticPasswordFile: password},
		CreateOptions: CreateOptions{DatabaseURL: databaseURL, PackageRoot: packages, VersionLabVersion: "test", LoreVersion: "0.15.0",
			Roots: []Root{{RootKindRepositories, repositories}, {RootKindLoreData, lore}},
		},
	}
	snapshot, err := s.incremental(ctx, ScopeFull, resticPath)
	if err != nil || !validSnapshotID(snapshot) {
		t.Fatalf("package incremental snapshot: %s %v", snapshot, err)
	}
	extraction := filepath.Join(fixture, "extracted")
	if err := os.Mkdir(extraction, 0o700); err != nil {
		t.Fatal(err)
	}
	runRestic("restore", snapshot, "--target", extraction, "--verify")
	manifestRel := strings.TrimPrefix(filepath.ToSlash(filepath.Join(s.StateFile+".restic-stage", ManifestName)), "/")
	extractedPackageDir := filepath.Join(extraction, strings.TrimPrefix(source.ObjectsPath(), "/"))
	if _, err := os.Lstat(filepath.Join(extractedPackageDir, orphanID)); !os.IsNotExist(err) {
		t.Fatalf("snapshot contains orphan or could not check it: %v", err)
	}
	restoredPackageRoot := filepath.Join(fixture, "package-restore")
	restoredDatabase := filepath.Join(fixture, "restored.db")
	restore := ExtractedIncrementalOptions{ExtractionRoot: extraction, ManifestPath: manifestRel,
		RestoreOptions: RestoreOptions{DatabaseURL: "sqlite:" + restoredDatabase,
			Roots:       []Root{{RootKindRepositories, filepath.Join(fixture, "repo-restore")}, {RootKindLoreData, filepath.Join(fixture, "lore-restore")}},
			PackageRoot: restoredPackageRoot, Confirm: true}}
	alias := filepath.Join(fixture, "alias")
	if err := os.Symlink(extraction, alias); err != nil {
		t.Fatal(err)
	}
	invalid := restore
	invalid.PackageRoot = filepath.Join(alias, "not-a-valid-destination")
	if _, err := RestoreExtractedIncremental(ctx, invalid); err == nil {
		t.Fatal("paired restore accepted a destination aliased into its source")
	}
	actual := filepath.Join(extractedPackageDir, id)
	if err := os.Remove(actual); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreExtractedIncremental(ctx, restore); err == nil {
		t.Fatal("paired restore accepted a missing package object")
	}
	if err := os.WriteFile(actual, []byte(strings.Repeat("x", len(data))), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreExtractedIncremental(ctx, restore); err == nil {
		t.Fatal("paired restore accepted corrupted external bytes")
	}
	for _, path := range []string{restoredDatabase, restoredPackageRoot, restore.Roots[0].Path} {
		if _, err := os.Lstat(path); !os.IsNotExist(err) {
			t.Fatalf("corruption check wrote %s: %v", path, err)
		}
	}
	if err := os.WriteFile(actual, data, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("verifying paired restore from local restic snapshot %s", snapshot)
	restore.DryRun = true
	if _, err := RestoreExtractedIncremental(ctx, restore); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(restoredDatabase); !os.IsNotExist(err) {
		t.Fatalf("dry run wrote database: %v", err)
	}
	restore.DryRun = false
	verified, err := RestoreExtractedIncremental(ctx, restore)
	if err != nil || len(verified.PackageObjects) != 1 || verified.PackageObjects[0].ID != id {
		t.Fatalf("paired restore: %+v %v", verified, err)
	}
	target, err := packageblob.Open(restoredPackageRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer target.Close()
	hash := sha256.Sum256(data)
	file, err := target.OpenVerified(ctx, id, int64(len(data)), hex.EncodeToString(hash[:]))
	if err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(file)
	_ = file.Close()
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("paired restore package bytes: %q %v", got, err)
	}
	restored, err := store.Open(ctx, restore.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var gotLegacy []byte
	if err := restored.QueryRowContext(ctx, "SELECT payload FROM repository_package_blobs WHERE package_id = ?", oldID).Scan(&gotLegacy); err != nil || string(gotLegacy) != legacy {
		t.Fatalf("restored legacy payload: %q %v", gotLegacy, err)
	}
	for i, original := range []string{repositories, lore} {
		bytes, err := os.ReadFile(filepath.Join(restore.Roots[i].Path, "tracked.txt"))
		if err != nil || string(bytes) != filepath.Base(original) {
			t.Fatalf("restored storage tree: %q %v", bytes, err)
		}
	}
	if _, err := RestoreExtractedIncremental(ctx, restore); err == nil {
		t.Fatal("clean-only restore unexpectedly overwrote a live destination")
	}
}
