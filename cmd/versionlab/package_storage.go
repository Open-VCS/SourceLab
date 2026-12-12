package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/packageblob"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func openPackageStore(ctx context.Context, db *sql.DB, cfg config) (*packageblob.Store, error) {
	var firstObject string
	var firstSize int64
	err := db.QueryRowContext(ctx, "SELECT id, size_bytes FROM repository_packages WHERE storage_backend = ? AND removed_at IS NULL LIMIT 1", "filesystem").Scan(&firstObject, &firstSize)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("could not check filesystem package storage references")
	}
	hasExternal := err == nil
	if cfg.packageRoot == "" {
		if hasExternal {
			return nil, errors.New("filesystem-backed packages require packages.storage_root")
		}
		return nil, nil
	}
	if cfg.packageMaxFile < 1 || cfg.packageMaxFile > 1<<30 || cfg.packageMaxRepo < cfg.packageMaxFile || cfg.packageMaxRepo > 1<<40 ||
		cfg.packageTimeout < 30*time.Second || cfg.packageTimeout > time.Hour {
		return nil, errors.New("invalid filesystem package size limits or transfer timeout")
	}
	if err := checkPackageStorageIsolation(cfg); err != nil {
		return nil, err
	}
	if hasExternal {
		if err := verifyExistingPackageMount(cfg.packageRoot, firstObject, firstSize); err != nil {
			return nil, err
		}
	}
	blobs, err := packageblob.Open(cfg.packageRoot)
	if err != nil {
		return nil, fmt.Errorf("open filesystem package storage: %w", err)
	}
	return blobs, nil
}

func openRemotePackageStore(ctx context.Context, db *sql.DB, cfg config) (*packageblob.S3Store, error) {
	var id, digest string
	var size int64
	err := db.QueryRowContext(ctx, "SELECT id, size_bytes, sha256 FROM repository_packages WHERE storage_backend = 's3' AND removed_at IS NULL LIMIT 1").Scan(&id, &size, &digest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, errors.New("could not check S3 package storage references")
	}
	if !cfg.packageS3.Enabled() {
		if err == nil {
			return nil, errors.New("active S3 packages require their configured bucket and private prefix")
		}
		return nil, nil
	}
	if cfg.packageRoot == "" {
		return nil, errors.New("S3 packages require a dedicated private staging volume")
	}
	remote, err := packageblob.NewS3(cfg.packageS3)
	if err != nil {
		return nil, err
	}
	probe, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := remote.Check(probe); err != nil {
		return nil, errors.New("cannot access the configured S3 package bucket prefix")
	}
	if id != "" {
		if err := remote.CheckObject(probe, id, size, digest); err != nil {
			return nil, errors.New("S3 package objects unavailable; check the existing bucket and package prefix")
		}
	}
	return remote, nil
}

// Do not accept an empty replacement volume for an existing registry. Each
// requested object still undergoes full checksum verification at download.
func verifyExistingPackageMount(root, object string, size int64) error {
	unavailable := errors.New("filesystem package objects are unavailable; mount the existing package volume before starting")
	objects := filepath.Join(root, "objects")
	if info, err := os.Lstat(objects); err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return unavailable
	}
	id, err := uuid.Parse(object)
	if err != nil || id.String() != object || size < 1 {
		return errors.New("invalid filesystem package storage reference")
	}
	if info, err := os.Lstat(filepath.Join(objects, object)); err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return unavailable
	}
	return nil
}

func checkPackageStorageIsolation(cfg config) error {
	root := cfg.packageRoot
	if !filepath.IsAbs(root) || filepath.Clean(root) != root || filepath.Dir(root) == root {
		return errors.New("packages.storage_root must be a dedicated canonical absolute directory")
	}
	locations := []struct{ name, path string }{
		{"repository workspace", cfg.repoRoot},
		{"Lore data directory", cfg.loreDataRoot},
		{"web assets", cfg.webDir},
		{"instance configuration", cfg.configurationPath},
		{"Lore signing key", cfg.loreSigningKeyFile},
	}
	if cfg.configuration != nil {
		for _, setting := range []string{"backups.storage_root", "database_backups.storage_root"} {
			path, _ := cfg.configuration.Value(setting).(string)
			if setting == "database_backups.storage_root" && path == "" {
				path = filepath.Join(filepath.Dir(cfg.configuration.Path()), "database-backups")
			}
			locations = append(locations, struct{ name, path string }{setting, path})
		}
	}
	_, dbPath, err := store.DatabaseLocation(cfg.databaseURL)
	if err != nil {
		return errors.New("could not check database location for filesystem package storage")
	}
	locations = append(locations, struct{ name, path string }{"SQLite database", dbPath})
	within := func(base, target string) bool {
		rel, err := filepath.Rel(base, target)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	for _, location := range locations {
		if location.path == "" {
			continue
		}
		abs, err := filepath.Abs(location.path)
		if err != nil {
			return fmt.Errorf("could not check package storage overlap with %s", location.name)
		}
		resolved := canonicalMirrorPath(abs)
		if within(root, abs) || within(abs, root) || within(root, resolved) || within(resolved, root) {
			return fmt.Errorf("packages.storage_root must not overlap %s", location.name)
		}
	}
	return nil
}

func startPackageCleanup(ctx context.Context, clean func(context.Context) error, status io.Writer) func() {
	if clean == nil {
		return func() {}
	}
	return startPeriodicMaintenance(ctx, 10*time.Minute, 20*time.Second, clean, func() {
		fmt.Fprintln(status, "versionlab: package storage cleanup did not complete; it will retry")
	})
}

func startPeriodicMaintenance(ctx context.Context, interval, timeout time.Duration, run func(context.Context) error, failed func()) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for ctx.Err() == nil {
			bounded, release := context.WithTimeout(ctx, timeout)
			err := run(bounded)
			release()
			if err != nil && ctx.Err() == nil {
				failed()
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() {
		cancel()
		<-done
	}
}
