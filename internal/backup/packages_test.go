//go:build linux

package backup

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/packageblob"
	"github.com/Open-VCS/VersionLab/internal/store"
)

const packageFixtureID = "38a4f5a9-65f5-4e4f-9f2b-fbac9d7b1efe"
const packageOrphanID = "38a4f5a9-65f5-4e4f-9f2b-fbac9d7b1eff"

func createPackageBackupFixture(t *testing.T) (CreateOptions, *packageblob.Store, PackageObject, []byte, []byte) {
	t.Helper()
	return createPackageBackupFixtureForDatabase(t, "")
}

func createPackageBackupFixtureForDatabase(t *testing.T, databaseURL string) (CreateOptions, *packageblob.Store, PackageObject, []byte, []byte) {
	t.Helper()
	ctx := t.Context()
	dir := t.TempDir()
	if databaseURL == "" {
		databaseURL = "sqlite://" + filepath.Join(dir, "db.sqlite")
	}
	config := CreateOptions{
		DatabaseURL:       databaseURL,
		PackageRoot:       filepath.Join(dir, "package-store"),
		OutputPath:        filepath.Join(dir, "full.tar.gz"),
		VersionLabVersion: "package-backup-test",
		LoreVersion:       "0.15.0",
		Scope:             ScopeFull,
		Roots: []Root{
			{Kind: RootKindRepositories, Path: filepath.Join(dir, "repos")},
			{Kind: RootKindLoreData, Path: filepath.Join(dir, "lore")},
		},
	}
	for _, root := range config.Roots {
		if err := os.Mkdir(root.Path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	blobs, err := packageblob.Open(config.PackageRoot)
	if err != nil {
		t.Fatal(err)
	}
	legacy := []byte{0, 0xff, '\n', 0x1a, 0x27}
	payload := append([]byte("large package payload\x00"), bytes.Repeat([]byte{3, 6, 9, 12}, 3<<20)...)
	ref := PackageObject{ID: packageFixtureID, Size: int64(len(payload)), SHA256: HashBytes(payload)}
	unlock, err := blobs.Acquire(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for _, item := range []PackageObject{ref, {ID: packageOrphanID, Size: ref.Size, SHA256: ref.SHA256}} {
		if err := publishRestoredPackage(ctx, blobs, item, bytes.NewReader(payload)); err != nil {
			t.Fatal(err)
		}
	}
	db, err := store.Open(ctx, config.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		id      string
		version string
		data    []byte
		backend string
	}{
		{"legacy-blob", "1.0", legacy, "database"},
		{ref.ID, "2.0", payload, "filesystem"},
	} {
		if _, err := db.ExecContext(ctx, `INSERT INTO repository_packages
			(id, repository_id, name, version, version_key, filename, sha256, size_bytes, created_at, storage_backend)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			row.id, "repo-1", "artifact", row.version, row.version, "artifact.bin",
			HashBytes(row.data), len(row.data), time.Now().UTC().Format(time.RFC3339), row.backend); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO repository_package_blobs (package_id, payload) VALUES ('legacy-blob', ?)`, legacy); err != nil {
		t.Fatal(err)
	}
	return config, blobs, ref, legacy, payload
}

func TestFilesystemPackagesFullArchiveAndRestore(t *testing.T) {
	for _, suffix := range []string{".tar.gz", ".tar.xz"} {
		t.Run(suffix[1:], func(t *testing.T) {
			ctx := t.Context()
			cfg, _, ref, legacy, payload := createPackageBackupFixture(t)
			cfg.OutputPath += suffix
			if _, err := Create(ctx, cfg); err != nil {
				t.Fatal(err)
			}
			manifest, err := Verify(ctx, cfg.OutputPath)
			if err != nil {
				t.Fatal(err)
			}
			if manifest.FormatVersion != PackageFormatVersion || !slices.Equal(manifest.PackageObjects, []PackageObject{ref}) {
				t.Fatalf("unexpected package manifest: %+v", manifest)
			}
			if root := rootByKind(manifest, RootKindPackageObjects); root.Files != 1 || root.Bytes != ref.Size {
				t.Fatalf("package root archived staging/orphan or omitted a live object: %+v", root)
			}
			dir := t.TempDir()
			restore := RestoreOptions{
				ArchivePath: cfg.OutputPath, DatabaseURL: "sqlite://" + filepath.Join(dir, "restore.sqlite"), Confirm: true,
				Roots: []Root{{RootKindRepositories, filepath.Join(dir, "repos")}, {RootKindLoreData, filepath.Join(dir, "lore")}},
			}
			if _, err := Restore(ctx, restore); err == nil || !strings.Contains(err.Error(), "private package store") {
				t.Fatalf("restore without package root = %v", err)
			}
			restore.PackageRoot = filepath.Join(dir, "packages")
			if _, err := Restore(ctx, restore); err != nil {
				t.Fatal(err)
			}
			db, err := store.Open(ctx, restore.DatabaseURL)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var legacyRestored []byte
			if err := db.QueryRowContext(ctx, "SELECT payload FROM repository_package_blobs WHERE package_id = 'legacy-blob'").Scan(&legacyRestored); err != nil || !bytes.Equal(legacyRestored, legacy) {
				t.Fatalf("legacy payload changed on restore: %x %v", legacyRestored, err)
			}
			objects, err := snapshotPackageObjects(ctx, restore.DatabaseURL)
			if err != nil || !slices.Equal(objects, []PackageObject{ref}) {
				t.Fatalf("restored package references = %+v %v", objects, err)
			}
			blobs, err := packageblob.Open(restore.PackageRoot)
			if err != nil {
				t.Fatal(err)
			}
			file, err := blobs.OpenVerified(ctx, ref.ID, ref.Size, ref.SHA256)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			data, err := io.ReadAll(file)
			if err != nil || !bytes.Equal(payload, data) {
				t.Fatalf("filesystem bytes changed: %v", err)
			}
			if _, err := os.Lstat(filepath.Join(blobs.ObjectsPath(), packageOrphanID)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("orphan unexpectedly restored: %v", err)
			}
		})
	}
}

func TestFilesystemPackagesDatabaseOnlyBackup(t *testing.T) {
	cfg, blobs, ref, legacy, payload := createPackageBackupFixture(t)
	fullWithoutStore := cfg
	fullWithoutStore.PackageRoot = ""
	if _, err := Create(t.Context(), fullWithoutStore); err == nil || !strings.Contains(err.Error(), "require the configured package store") {
		t.Fatalf("full backup without configured package store = %v", err)
	}
	cfg.Scope, cfg.Roots = ScopeDatabase, nil
	if _, err := Create(t.Context(), cfg); err != nil {
		t.Fatal(err)
	}
	manifest, err := Verify(t.Context(), cfg.OutputPath)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.FormatVersion != PackageFormatVersion || !slices.Equal(manifest.PackageObjects, []PackageObject{ref}) || len(manifest.Roots) != 0 {
		t.Fatalf("database-only filesystem manifest = %+v", manifest)
	}
	dest := filepath.Join(t.TempDir(), "new.sqlite")
	if _, err := Restore(t.Context(), RestoreOptions{
		ArchivePath: cfg.OutputPath, DatabaseURL: "sqlite://" + dest,
		DatabaseOnly: true, Confirm: true,
	}); err == nil || !strings.Contains(err.Error(), "restore a full archive instead") {
		t.Fatalf("database-only restore = %v", err)
	}
	if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed database-only restore touched destination: %v", err)
	}
	opts := RestoreOptions{ArchivePath: cfg.OutputPath, DatabaseURL: "sqlite://" + dest,
		DatabaseOnly: true, Confirm: true, PackageRoot: cfg.PackageRoot}
	checkUntouched := func() {
		t.Helper()
		if _, err := os.Lstat(dest); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("failed or dry restore touched database: %v", err)
		}
	}
	absent := opts
	absent.DryRun = true
	absent.PackageRoot = filepath.Join(t.TempDir(), "uninitialized")
	if _, err := Restore(t.Context(), absent); err == nil {
		t.Fatal("dry run accepted missing volume")
	}
	if _, err := os.Lstat(absent.PackageRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dry run initialized package volume: %v", err)
	}
	object := filepath.Join(blobs.ObjectsPath(), ref.ID)
	for _, damaged := range []bool{false, true} {
		if damaged {
			if err := os.WriteFile(object, bytes.Repeat([]byte{'x'}, len(payload)), 0o600); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Remove(object); err != nil {
			t.Fatal(err)
		}
		if _, err := Restore(t.Context(), opts); err == nil || !strings.Contains(err.Error(), "absent or invalid") {
			t.Fatalf("restore accepted missing/corrupt object: %v", err)
		}
		checkUntouched()
	}
	if err := os.WriteFile(object, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	unlock, err := blobs.Acquire(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	short, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	if _, err := Restore(short, opts); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("restore did not wait for the package lock: %v", err)
	}
	checkUntouched()
	unlock()
	dry := opts
	dry.DryRun = true
	if _, err := Restore(t.Context(), dry); err != nil {
		t.Fatal(err)
	}
	checkUntouched()
	if _, err := Restore(t.Context(), opts); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), opts.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var actual []byte
	if err := db.QueryRowContext(t.Context(), "SELECT payload FROM repository_package_blobs WHERE package_id = 'legacy-blob'").Scan(&actual); err != nil || !bytes.Equal(actual, legacy) {
		t.Fatalf("legacy payload changed on standalone recovery: %v", err)
	}
	if objects, err := snapshotPackageObjects(t.Context(), opts.DatabaseURL); err != nil || !slices.Equal(objects, []PackageObject{ref}) {
		t.Fatalf("restored refs %v, err %v", objects, err)
	}
	if got, err := os.ReadFile(object); err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("standalone restore mutated package payload: %v", err)
	}

}

func TestFilesystemPackagesBackupFencesWritersAndRejectsCorruption(t *testing.T) {
	cfg, blobs, ref, _, _ := createPackageBackupFixture(t)
	release, err := blobs.Acquire(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Millisecond)
	defer cancel()
	if _, err := Create(ctx, cfg); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("backup did not wait for in-flight finalization: %v", err)
	}
	release()
	if err := os.WriteFile(filepath.Join(blobs.ObjectsPath(), ref.ID), []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Create(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "failed integrity verification") {
		t.Fatalf("corrupt filesystem payload backup = %v", err)
	}
	if _, err := os.Lstat(cfg.OutputPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed backup published an archive: %v", err)
	}
}

func TestFilesystemPackagesBackupRejectsAliasedRootOverlap(t *testing.T) {
	cfg, _, _, _, _ := createPackageBackupFixture(t)
	link := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(cfg.PackageRoot, link); err != nil {
		t.Fatal(err)
	}
	cfg.Roots[0].Path = filepath.Join(link, "objects")
	if _, err := Create(t.Context(), cfg); err == nil || !strings.Contains(err.Error(), "filesystem package store overlaps") {
		t.Fatalf("backup accepted physically overlapping roots: %v", err)
	}
}
