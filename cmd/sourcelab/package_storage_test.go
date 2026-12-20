package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenPackageStoreKeepsLegacyAndFailsClosed(t *testing.T) {
	root := t.TempDir()
	dbURL := "sqlite://" + filepath.Join(root, "sourcelab.db")
	db, err := openMigratedDatabase(t.Context(), config{databaseURL: dbURL})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cfg := config{databaseURL: dbURL, repoRoot: filepath.Join(root, "repos"), loreDataRoot: filepath.Join(root, "lore")}
	blobs, err := openPackageStore(t.Context(), db, cfg)
	if err != nil || blobs != nil {
		t.Fatalf("unconfigured empty database: %p %v", blobs, err)
	}

	cfg.packageRoot = root
	cfg.packageMaxFile = 256 << 20
	cfg.packageMaxRepo = 2 << 30
	cfg.packageTimeout = 600 * time.Second
	if _, err := openPackageStore(t.Context(), db, cfg); err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("a package root containing repository/DB paths should fail: %v", err)
	}
	cfg.packageRoot = filepath.Join(root, "packages")
	if err := os.Mkdir(cfg.packageRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := openPackageStore(t.Context(), db, cfg); err == nil {
		t.Fatal("public package volume must not be accepted")
	}
	if err := os.Chmod(cfg.packageRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	blobs, err = openPackageStore(t.Context(), db, cfg)
	if err != nil || blobs == nil {
		t.Fatalf("valid private package volume: %p %v", blobs, err)
	}
	defer blobs.Close()
	const packageID = "cdf8c2f8-2074-45cc-962c-29445488834c"
	if _, err := db.ExecContext(t.Context(), `INSERT INTO repository_packages (id, repository_id, name, version, version_key, filename, sha256, size_bytes, created_at, storage_backend)
		VALUES (?, 'repo', 'asset', 'v1', 'v1', 'asset.zip', 'digest', 3, 'now', 'filesystem')`, packageID); err != nil {
		t.Fatal(err)
	}
	if _, err := openPackageStore(t.Context(), db, cfg); err == nil || !strings.Contains(err.Error(), "mount the existing package volume") {
		t.Fatalf("live external database row with an empty package directory should fail: %v", err)
	}
	if err := os.WriteFile(filepath.Join(blobs.ObjectsPath(), packageID), []byte("zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	reopened, err := openPackageStore(t.Context(), db, cfg)
	if err != nil || reopened == nil {
		t.Fatalf("mount with existing referenced file: %p %v", reopened, err)
	}
	defer reopened.Close()

	cfg.packageRoot = filepath.Join(root, "missing")
	if _, err := openPackageStore(t.Context(), db, cfg); err == nil || !strings.Contains(err.Error(), "mount the existing package volume") {
		t.Fatalf("live external database row with missing package volume should fail: %v", err)
	}
	cfg.packageRoot = ""
	if _, err := openPackageStore(t.Context(), db, cfg); err == nil || !strings.Contains(err.Error(), "require packages.storage_root") {
		t.Fatalf("live external database row with no package configuration should fail: %v", err)
	}
}

func TestPackageCleanupIsBoundedAndCanceled(t *testing.T) {
	started := make(chan bool, 1)
	var messages bytes.Buffer
	stop := startPackageCleanup(t.Context(), func(ctx context.Context) error {
		deadline, bounded := ctx.Deadline()
		started <- bounded && time.Until(deadline) <= 20*time.Second
		<-ctx.Done()
		return errors.New("fixture has stopped")
	}, &messages)
	defer stop()
	select {
	case bounded := <-started:
		if !bounded {
			t.Fatal("cleanup did not receive a bounded context")
		}
	case <-time.After(time.Second):
		t.Fatal("cleanup did not start promptly")
	}
	stop()
	if messages.Len() != 0 {
		t.Fatalf("shutdown cancellation should not be reported as a cleanup failure: %s", messages.String())
	}
}

func TestS3PackageStartupRejectsMissingConfiguration(t *testing.T) {
	root := t.TempDir()
	cfg := config{databaseURL: "sqlite://" + filepath.Join(root, "sourcelab.db"), packageRoot: filepath.Join(root, "packages")}
	db, err := openMigratedDatabase(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, err := openRemotePackageStore(t.Context(), db, cfg)
	if err != nil || got != nil {
		t.Fatalf("an ordinary installation attempted S3: %p %v", got, err)
	}
	if _, err := db.ExecContext(t.Context(), `INSERT INTO repository_packages
		(id, repository_id, name, version, version_key, filename, sha256, size_bytes, created_at, storage_backend)
		VALUES ('fixture-id', 'repo', 'artifact', 'v1', 'v1', 'artifact.zip', 'digest', 3, 'now', 's3')`); err != nil {
		t.Fatal(err)
	}
	if _, err := openRemotePackageStore(t.Context(), db, cfg); err == nil || !strings.Contains(err.Error(), "active S3 packages require") {
		t.Fatalf("an active remote row without object storage could start: %v", err)
	}
}
