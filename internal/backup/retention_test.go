package backup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestRetentionNeverFollowsArchiveReplacements(t *testing.T) {
	dir := t.TempDir()
	other := t.TempDir()
	target := filepath.Join(other, "target")
	if err := os.WriteFile(target, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	add := func(dir, name string, scope Scope) scheduledFullArchive {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte("archive"), 0o600); err != nil {
			t.Fatal(err)
		}
		entry, err := recordScheduledFull(dir, name, "versionlab", scope)
		if err != nil {
			t.Fatal(err)
		}
		return entry
	}
	older := add(dir, "versionlab-full-20260101T010000Z.tar.gz", ScopeFull)
	newer := add(dir, "versionlab-full-20260102T010000Z.tar.gz", ScopeFull)
	database := add(dir, "versionlab-database-20260101T010000Z.tar.gz", ScopeDatabase)
	elsewhere := add(other, older.Name, ScopeFull)
	original := filepath.Join(dir, older.Name)
	if err := os.Remove(original); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, original); err != nil {
		t.Fatal(err)
	}
	j := scheduleJournal{FullArchives: []scheduledFullArchive{older, newer, database, elsewhere}}
	if err := pruneScheduledFull(context.Background(), &j, newer, 1); err != nil {
		t.Fatal(err)
	}
	link, err := os.Readlink(original)
	if err != nil || link != target || len(j.FullArchives) != 3 {
		t.Fatalf("replaced file or unrelated inventory touched: %q %v %+v", link, err, j.FullArchives)
	}
	for _, entry := range j.FullArchives {
		if _, err := os.Stat(filepath.Join(entry.Destination, entry.Name)); err != nil {
			t.Fatal(err)
		}
	}
}
