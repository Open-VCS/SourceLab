package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func TestSQLiteInstallStagingFailureLeavesExistingDatabaseAndSidecars(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(root, "sourcelab.db")
	writeRestoreFixture(t, destination, "original")
	writeRestoreFixture(t, destination+"-wal", "original WAL")
	writeRestoreFixture(t, destination+"-shm", "original SHM")

	if _, err := installSQLiteDatabase(filepath.Join(root, "missing-backup.db"), destination, true); err == nil {
		t.Fatal("restore unexpectedly installed a missing backup")
	}
	assertRestoreFixture(t, destination, "original")
	assertRestoreFixture(t, destination+"-wal", "original WAL")
	assertRestoreFixture(t, destination+"-shm", "original SHM")
}

func writeRestoreFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}

func assertRestoreFixture(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Fatalf("read %s: got %q (err %v); want %q", path, got, err, want)
	}
}

func TestSQLiteInstallKeepsTwoDistinctRollbackCopiesWithSidecars(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "backup.db")
	destination := filepath.Join(root, "sourcelab.db")
	writeRestoreFixture(t, destination, "original")
	writeRestoreFixture(t, destination+"-wal", "original WAL")
	writeRestoreFixture(t, destination+"-shm", "original SHM")
	writeRestoreFixture(t, source, "first restored")

	first, err := installSQLiteDatabase(source, destination, true)
	if err != nil {
		t.Fatal(err)
	}
	writeRestoreFixture(t, destination+"-wal", "first WAL")
	writeRestoreFixture(t, destination+"-shm", "first SHM")
	writeRestoreFixture(t, source, "second restored")

	second, err := installSQLiteDatabase(source, destination, true)
	if err != nil {
		t.Fatal(err)
	}
	if first == "" || second == "" || first == second {
		t.Fatalf("restore did not preserve distinct recovery paths: %q, %q", first, second)
	}
	assertRestoreFixture(t, first, "original")
	assertRestoreFixture(t, first+"-wal", "original WAL")
	assertRestoreFixture(t, first+"-shm", "original SHM")
	assertRestoreFixture(t, second, "first restored")
	assertRestoreFixture(t, second+"-wal", "first WAL")
	assertRestoreFixture(t, second+"-shm", "first SHM")
	assertRestoreFixture(t, destination, "second restored")
}

func TestSQLiteInstallRefusesOrphanSidecar(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "backup.db")
	writeRestoreFixture(t, source, "restore candidate")
	destination := filepath.Join(root, "sourcelab.db")
	writeRestoreFixture(t, destination+"-wal", "orphan WAL")

	if _, err := installSQLiteDatabase(source, destination, true); err == nil {
		t.Fatal("restore installed a database next to an orphan WAL")
	}
	if _, err := os.Lstat(destination); !os.IsNotExist(err) {
		t.Fatalf("restore wrote to the database path: %v", err)
	}
	assertRestoreFixture(t, destination+"-wal", "orphan WAL")
}

func TestSQLiteInstallFailedPromotionRestoresOriginalFiles(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(root, "sourcelab.db")
	writeRestoreFixture(t, destination, "original")
	writeRestoreFixture(t, destination+"-wal", "original WAL")
	writeRestoreFixture(t, destination+"-shm", "original SHM")

	if _, err := replaceSQLiteDatabase(filepath.Join(root, "missing-staged.db"), destination); err == nil {
		t.Fatal("restore unexpectedly promoted a missing database")
	}
	assertRestoreFixture(t, destination, "original")
	assertRestoreFixture(t, destination+"-wal", "original WAL")
	assertRestoreFixture(t, destination+"-shm", "original SHM")
}

func TestSQLiteArchiveOverwriteKeepsReadablePreviousDatabase(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	source, destination := filepath.Join(root, "source.db"), filepath.Join(root, "destination.db")
	writeDatabase := func(path, value string) {
		t.Helper()
		db, err := store.Open(ctx, "sqlite://"+path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := store.Migrate(ctx, db); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, "INSERT INTO app_metadata (key, value, updated_at) VALUES (?, ?, ?)", "restore-test", value, "2026-12-13T00:00:00Z"); err != nil {
			t.Fatal(err)
		}
	}
	readDatabase := func(path, want string) {
		t.Helper()
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
		db, err := store.Open(ctx, "sqlite://"+path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var value string
		err = db.QueryRowContext(ctx, "SELECT value FROM app_metadata WHERE key=?", "restore-test").Scan(&value)
		if err != nil || value != want {
			t.Fatalf("incorrect metadata in %s: %q (%v), want %q", path, value, err, want)
		}
	}
	writeDatabase(source, "from backup")
	writeDatabase(destination, "before restore")
	archive := filepath.Join(root, "database.tar.gz")
	if _, err := Create(ctx, CreateOptions{
		Scope: ScopeDatabase, DatabaseURL: "sqlite://" + source, OutputPath: archive,
		SourceLabVersion: "0.1.0", LoreVersion: "0.15.0",
	}); err != nil {
		t.Fatal(err)
	}
	opts := RestoreOptions{ArchivePath: archive, DatabaseURL: "sqlite://" + destination, Confirm: true, DatabaseOnly: true, Overwrite: true}
	restored, err := Restore(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	for _, note := range restored.Notes {
		if previous, ok := strings.CutPrefix(note, "previous SQLite database moved to "); ok {
			readDatabase(previous, "before restore")
			readDatabase(destination, "from backup")
			return
		}
	}
	t.Fatal("restore omitted the previous database path")
}
