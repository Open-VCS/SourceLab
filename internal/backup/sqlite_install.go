package backup

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

func installSQLiteDatabase(source, destination string, overwrite bool) (string, error) {
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fmt.Errorf("backup: create database directory: %w", err)
	}
	present, err := preflightSQLiteInstall(destination, overwrite)
	if err != nil {
		return "", err
	}

	// Prepare the new database on the destination filesystem before moving
	// anything. A copy, permission or disk-space failure must not take the
	// old database away from its configured path.
	tmp, err := os.CreateTemp(parent, ".sourcelab-restore-*.db")
	if err != nil {
		return "", fmt.Errorf("backup: create database staging file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	src, err := os.Open(source)
	if err != nil {
		return "", fmt.Errorf("backup: open staged database: %w", err)
	}
	defer func() { _ = src.Close() }()
	if _, err := io.Copy(tmp, src); err != nil {
		return "", fmt.Errorf("backup: stage database: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return "", fmt.Errorf("backup: flush database: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		return "", fmt.Errorf("backup: secure database: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", fmt.Errorf("backup: close database: %w", err)
	}
	if present {
		return replaceSQLiteDatabase(tmpName, destination)
	}
	if err := os.Rename(tmpName, destination); err != nil {
		return "", fmt.Errorf("backup: install database: %w", err)
	}
	return "", nil
}

var sqliteSidecarSuffixes = [...]string{"-wal", "-shm"}

func preflightSQLiteInstall(destination string, overwrite bool) (bool, error) {
	info, err := os.Lstat(destination)
	if err == nil {
		if !info.Mode().IsRegular() {
			return false, fmt.Errorf("backup: SQLite destination %q is not a regular file", destination)
		}
		if !overwrite {
			return false, fmt.Errorf("backup: SQLite database %q already exists (pass --overwrite to replace it)", destination)
		}
		return true, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("backup: inspect SQLite destination: %w", err)
	}
	for _, suffix := range sqliteSidecarSuffixes {
		if _, err := os.Lstat(destination + suffix); err == nil {
			return false, fmt.Errorf("backup: SQLite destination %q has a sidecar without its database; preserve it and choose a clean destination", destination+suffix)
		} else if !errors.Is(err, os.ErrNotExist) {
			return false, fmt.Errorf("backup: inspect SQLite sidecar: %w", err)
		}
	}
	return false, nil
}

func replaceSQLiteDatabase(staged, destination string) (string, error) {
	parent, name := filepath.Dir(destination), filepath.Base(destination)
	dir, err := os.MkdirTemp(parent, name+".pre-restore-"+time.Now().UTC().Format("20060102T150405Z")+"-")
	if err != nil {
		return "", fmt.Errorf("backup: reserve previous SQLite database location: %w", err)
	}
	aside := filepath.Join(dir, name)
	var moved []string
	recoverOriginal := func(cause error) (string, error) {
		var rollbackErr error
		for _, suffix := range moved {
			if err := os.Rename(aside+suffix, destination+suffix); err != nil {
				rollbackErr = errors.Join(rollbackErr, err)
			}
		}
		if rollbackErr != nil {
			return aside, errors.Join(cause, fmt.Errorf("backup: could not restore all original SQLite files; remaining files are at %q: %w", dir, rollbackErr))
		}
		_ = os.Remove(dir)
		return "", cause
	}
	if err := os.Rename(destination, aside); err != nil {
		return recoverOriginal(fmt.Errorf("backup: move existing database aside: %w", err))
	}
	moved = append(moved, "")
	for _, suffix := range sqliteSidecarSuffixes {
		if err := os.Rename(destination+suffix, aside+suffix); err == nil {
			moved = append(moved, suffix)
		} else if !errors.Is(err, os.ErrNotExist) {
			return recoverOriginal(fmt.Errorf("backup: move existing database sidecar aside: %w", err))
		}
	}
	if err := os.Rename(staged, destination); err != nil {
		return recoverOriginal(fmt.Errorf("backup: install database: %w", err))
	}
	return aside, nil
}
