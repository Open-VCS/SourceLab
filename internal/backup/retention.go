package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// ArchivePresence is a read-only metadata check, not archive verification.
type ArchivePresence string

const (
	archiveMatchesRecord ArchivePresence = "matches_record"
	archiveMissing       ArchivePresence = "missing"
	archiveChanged       ArchivePresence = "changed"
	archiveUnavailable   ArchivePresence = "unavailable"
	archiveNotChecked    ArchivePresence = "not_checked"
)

func (s Schedule) verifiedArchivePresence(j scheduleJournal) ArchivePresence {
	if j.LastSuccessAt == nil || j.Archive == "" || s.Policy.Mode == ModeIncremental {
		return ""
	}
	// Do not probe locations from previous configurations, or use a journal
	// entry as a pathname without matching the current destination and name.
	destination := filepath.Join(s.Policy.StorageRoot, s.Policy.Destination)
	for _, archive := range j.FullArchives {
		if archive.Name != j.Archive || archive.Destination != destination ||
			archive.Scope != s.Policy.Scope || !archive.validName() {
			continue
		}
		dest, err := s.destination()
		if err != nil {
			return archiveUnavailable
		}
		root, err := os.OpenRoot(dest)
		if err != nil {
			return archiveUnavailable
		}
		defer root.Close()
		info, err := root.Lstat(archive.Name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return archiveMissing
		case err != nil:
			return archiveUnavailable
		case !archive.matches(info):
			return archiveChanged
		default:
			return archiveMatchesRecord
		}
	}
	return archiveNotChecked
}

type scheduledFullArchive struct {
	Destination string
	Name        string
	Prefix      string
	Scope       Scope
	Size        int64
	Modified    int64
}

func recordScheduledFull(destination, name, prefix string, scope Scope) (scheduledFullArchive, error) {
	info, err := os.Lstat(filepath.Join(destination, name))
	if err != nil {
		return scheduledFullArchive{}, err
	}
	if !info.Mode().IsRegular() {
		return scheduledFullArchive{}, errors.New("expected a regular archive file")
	}
	return scheduledFullArchive{destination, name, prefix, scope, info.Size(), info.ModTime().UnixNano()}, nil
}

func (a scheduledFullArchive) matches(info fs.FileInfo) bool {
	return info.Mode().IsRegular() && a.Size == info.Size() && a.Modified == info.ModTime().UnixNano()
}

// archiveFamily accepts the historical prefixes only to preserve the
// existing scheduler's journal and retention policy through the rename.
func archiveFamily(prefix string) string {
	switch prefix {
	case "versionlab", "sourcelab":
		return "versionlab"
	case "versionlab-sql", "sourcelab-sql":
		return "versionlab-sql"
	default:
		return ""
	}
}

func validArchivePrefix(prefix string) bool { return archiveFamily(prefix) != "" }

func (a scheduledFullArchive) validName() bool {
	_, valid := a.stamp()
	return valid
}

func (a scheduledFullArchive) stamp() (time.Time, bool) {
	if !validArchivePrefix(a.Prefix) {
		return time.Time{}, false
	}
	date, ok := strings.CutPrefix(a.Name, a.Prefix+"-"+string(a.Scope)+"-")
	date, suffix := strings.CutSuffix(date, ".tar.gz")
	if !suffix {
		date, suffix = strings.CutSuffix(date, ".tar.xz")
	}
	const format = "20060102T150405Z"
	stamp, err := time.Parse(format, date)
	return stamp, ok && suffix && err == nil && stamp.Format(format) == date
}

// Rotation owns only entries recorded by this scheduler after verification.
// Files merely resembling scheduled archive names are never adopted or removed.
func syncBackupDirectory(dir *os.File) error {
	defer dir.Close()
	return dir.Sync()
}

func pruneScheduledFull(ctx context.Context, journal *scheduleJournal, newest scheduledFullArchive, keep int) error {
	root, err := os.OpenRoot(newest.Destination)
	if err != nil {
		return fmt.Errorf("open full-backup retention destination: %w", err)
	}
	defer root.Close()
	// Create syncs the archive bytes before rename. Sync the destination
	// directory before deleting any older recovery point.
	dir, err := root.Open(".")
	if err != nil {
		return fmt.Errorf("open archive directory for sync: %w", err)
	}
	if err := syncBackupDirectory(dir); err != nil {
		return fmt.Errorf("persist new archive before retention: %w", err)
	}
	// Never rotate against a vanished or externally replaced recovery point.
	current, err := root.Lstat(newest.Name)
	if err != nil || !newest.matches(current) {
		return errors.New("the newly verified archive is no longer available for safe retention")
	}

	type datedArchive struct {
		scheduledFullArchive
		stamp time.Time
	}
	var candidates []datedArchive
	managed := make([]scheduledFullArchive, 0, len(journal.FullArchives))
	var pruneErr error
	for _, entry := range journal.FullArchives {
		stamp, valid := entry.stamp()
		if entry.Destination != newest.Destination || entry.Scope != newest.Scope ||
			archiveFamily(entry.Prefix) != archiveFamily(newest.Prefix) || !valid {
			managed = append(managed, entry)
			continue
		}
		info, err := root.Lstat(entry.Name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			// An operator already removed this file.
		case err != nil:
			// Cannot determine if this is a usable backup. Do not rotate at all.
			return fmt.Errorf("inspect full archive %s for retention: %w", entry.Name, err)
		case !entry.matches(info):
			// An operator replaced this file. We no longer own it.
		default:
			candidates = append(candidates, datedArchive{entry, stamp})
		}
	}
	slices.SortFunc(candidates, func(a, b datedArchive) int {
		if order := b.stamp.Compare(a.stamp); order != 0 {
			return order
		}
		return strings.Compare(b.Name, a.Name)
	})
	// Always retain the newly verified recovery point, even if the wall clock
	// was moved backwards between runs.
	remaining := keep - 1
	for _, candidate := range candidates {
		entry := candidate.scheduledFullArchive
		switch {
		case entry.Name == newest.Name:
			managed = append(managed, entry)
		case remaining > 0:
			remaining--
			managed = append(managed, entry)
		case ctx.Err() != nil:
			managed = append(managed, entry)
		default:
			info, err := root.Lstat(entry.Name)
			if errors.Is(err, fs.ErrNotExist) || (err == nil && !entry.matches(info)) {
				continue
			}
			if err == nil {
				err = root.Remove(entry.Name)
			}
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				managed = append(managed, entry)
				pruneErr = errors.Join(pruneErr, fmt.Errorf("remove expired full archive %s: %w", entry.Name, err))
			}
		}
	}
	journal.FullArchives = managed
	return errors.Join(pruneErr, ctx.Err())
}
