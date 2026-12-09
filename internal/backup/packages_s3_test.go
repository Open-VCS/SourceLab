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

	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/testfixture"
	"github.com/google/uuid"
)

func TestS3PackagesArchivingAndRecovery(t *testing.T) {
	sourceCfg := testfixture.S3(t, "sourcelab-primary")
	destCfg := testfixture.S3(t, "sourcelab-destination")
	ctx := t.Context()
	cfg, spool, fs, legacyBytes, _ := createPackageBackupFixture(t)
	cfg.PackageS3 = sourceCfg
	defer spool.Close()
	remote, err := packageblob.NewS3(sourceCfg)
	if err != nil {
		t.Fatal(err)
	}
	remoteDest, err := packageblob.NewS3(destCfg)
	if err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte("portable S3 object\x00"), 18000)
	obj := PackageObject{ID: uuid.NewString(), Size: int64(len(data)), SHA256: HashBytes(data), Backend: "s3"}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = remote.Delete(ctx, obj.ID)
		_ = remoteDest.Delete(ctx, obj.ID)
	})
	if err := publishRestoredPackageTo(ctx, spool, remote, obj, bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.ExecContext(ctx, `INSERT INTO repository_packages
		(id, repository_id, name, version, version_key, filename, sha256, size_bytes, created_at, storage_backend)
		VALUES (?, 'repo-1', 'artifact', '3.0', '3.0', 'artifact.bin', ?, ?, ?, 's3')`,
		obj.ID, obj.SHA256, obj.Size, time.Now().UTC().Format(time.RFC3339))
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := checkIncrementalPackageInputs(ctx, cfg, ScopeFull); err == nil || !strings.Contains(err.Error(), "full tar") {
		t.Fatalf("S3 incremental guard: %v", err)
	}
	missingConfig := cfg
	missingConfig.PackageS3 = packageblob.S3Config{}
	if _, err := Create(ctx, missingConfig); err == nil || !strings.Contains(err.Error(), "S3 package references") {
		t.Fatalf("backup silently lost external objects: %v", err)
	}
	if _, err := Create(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	m, err := Verify(ctx, cfg.OutputPath)
	wanted := []PackageObject{fs, obj}
	slices.SortFunc(wanted, func(a, b PackageObject) int { return strings.Compare(a.ID, b.ID) })
	if err != nil || m.FormatVersion != ObjectPackageFormatVersion || !slices.Equal(wanted, m.PackageObjects) {
		t.Fatalf("mixed full archive manifest %+v: %v", m, err)
	}
	for _, note := range m.Notes {
		if strings.Contains(note, sourceCfg.SecretKey) || strings.Contains(note, sourceCfg.Endpoint) {
			t.Fatal("backup leaked storage settings")
		}
	}

	dir := t.TempDir()
	target := RestoreOptions{
		ArchivePath: cfg.OutputPath, DatabaseURL: "sqlite://" + filepath.Join(dir, "restored.sqlite"), Confirm: true,
		Roots:       []Root{{RootKindRepositories, filepath.Join(dir, "repos")}, {RootKindLoreData, filepath.Join(dir, "lore")}},
		PackageRoot: filepath.Join(dir, "packages"),
	}
	if _, err := Restore(ctx, target); err == nil || !strings.Contains(err.Error(), "destination S3 package") {
		t.Fatalf("restore without remote config: %v", err)
	}
	target.PackageS3 = destCfg
	if _, err := Restore(ctx, target); err != nil {
		t.Fatal(err)
	}
	spoolDest, err := packageblob.Open(target.PackageRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer spoolDest.Close()
	for _, check := range wanted {
		payload, err := openVerifiedPackageObject(ctx, spoolDest, remoteDest, check)
		if err != nil {
			t.Fatal(err)
		}
		got, err := io.ReadAll(payload)
		_ = payload.Close()
		if err != nil || int64(len(got)) != check.Size || HashBytes(got) != check.SHA256 {
			t.Fatalf("restored object bytes: %v", err)
		}
	}
	restoredDB, err := store.Open(ctx, target.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer restoredDB.Close()
	var gotLegacy []byte
	if err := restoredDB.QueryRowContext(ctx, "SELECT payload FROM repository_package_blobs WHERE package_id='legacy-blob'").Scan(&gotLegacy); err != nil || !bytes.Equal(legacyBytes, gotLegacy) {
		t.Fatalf("database payload changed: %v", err)
	}
	if refs, err := snapshotPackageObjects(ctx, target.DatabaseURL); err != nil || !slices.Equal(refs, wanted) {
		t.Fatalf("database references changed: %+v %v", refs, err)
	}

	sqlOnly := cfg
	sqlOnly.Scope, sqlOnly.Roots = ScopeDatabase, nil
	sqlOnly.OutputPath = filepath.Join(t.TempDir(), "db-only.tar.gz")
	m, err = Create(ctx, sqlOnly)
	if err != nil || len(m.Roots) != 0 || !slices.Equal(wanted, m.PackageObjects) {
		t.Fatalf("database-only inventory %+v %v", m, err)
	}
	sqlTargetPath := filepath.Join(t.TempDir(), "restored.sqlite")
	sqlTarget := RestoreOptions{ArchivePath: sqlOnly.OutputPath, DatabaseURL: "sqlite://" + sqlTargetPath,
		DatabaseOnly: true, Confirm: true, PackageRoot: cfg.PackageRoot, PackageS3: destCfg}
	// The same byte-identical S3 objects in a verified recovered bucket are
	// sufficient, but a missing object must stop before SQL is installed.
	if err := remoteDest.Delete(ctx, obj.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(ctx, sqlTarget); err == nil || !strings.Contains(err.Error(), "absent or invalid") {
		t.Fatalf("missing S3 data did not stop database restore: %v", err)
	}
	if _, err := os.Stat(sqlTargetPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("database installed before object verification: %v", err)
	}
	sqlTarget.PackageS3 = sourceCfg
	if _, err := Restore(ctx, sqlTarget); err != nil {
		t.Fatal(err)
	}
}
