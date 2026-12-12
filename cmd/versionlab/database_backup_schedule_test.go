package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/backup"
	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/store"
)

func databaseBackupFixture(t *testing.T, settings string) config {
	t.Helper()
	path := filepath.Join(t.TempDir(), "versionlab.toml")
	if settings != "" {
		if err := os.WriteFile(path, []byte(settings), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	manager, err := instanceconfig.Open(path, instanceconfig.Options{
		Validate: instanceconfig.ValidateRuntime,
		Getenv:   func(string) (string, bool) { return "", false },
	})
	if err != nil {
		t.Fatal(err)
	}
	cfg := configFromManager(manager, path)
	cfg.databaseURL = "sqlite://" + filepath.Join(filepath.Dir(path), "live.db")
	return cfg
}

func requireMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("expected untouched path %q; stat = %v", path, err)
	}
}

func TestIndependentDatabaseBackupCreatesPrivateVerifiedRestorePoint(t *testing.T) {
	cfg := databaseBackupFixture(t, "")
	ctx := t.Context()
	dir := filepath.Dir(cfg.configurationPath)
	online, err := store.Open(ctx, cfg.databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer online.Close()
	if _, err := online.ExecContext(ctx, "CREATE TABLE backup_probe(message TEXT); INSERT INTO backup_probe VALUES ('online snapshot')"); err != nil {
		t.Fatal(err)
	}

	schedule, defaultRoot, err := independentDatabaseBackup(cfg)
	if err != nil || !defaultRoot || !schedule.Policy.Enabled || schedule.Policy.Scope != backup.ScopeDatabase ||
		schedule.Policy.Mode != backup.ModeFull || schedule.Policy.DailyUTC != "02:00" ||
		schedule.Policy.StorageRoot != filepath.Join(dir, "database-backups") ||
		schedule.StateFile == scheduledBackup(cfg).StateFile || len(schedule.CreateOptions.Roots) != 2 ||
		schedule.ArchivePrefix != "versionlab-sql" || schedule.Policy.FullKeep != 7 || schedule.Policy.Frequency != "daily" ||
		schedule.CreateOptions.CompressionFormat != backup.Gzip {
		t.Fatalf("unexpected independent schedule: %+v (%v)", schedule, err)
	}
	beforeDue := time.Date(2026, 12, 8, 1, 59, 0, 0, time.UTC)
	if ran, err := tryIndependentDatabaseBackup(ctx, cfg, beforeDue); ran || err != nil {
		t.Fatalf("ran before due: %v %v", ran, err)
	}
	requireMissing(t, schedule.Policy.StorageRoot)
	requireMissing(t, schedule.StateFile)
	atDue := beforeDue.Add(time.Minute)
	if ran, err := tryIndependentDatabaseBackup(ctx, cfg, atDue); !ran || err != nil {
		t.Fatalf("default did not run when due: %v %v", ran, err)
	}
	status, err := schedule.Status(atDue)
	if err != nil || status.Result != "verified" || status.ArchivePresence != "matches_record" || !strings.HasPrefix(status.Archive, "versionlab-sql-database-") ||
		status.NextRunAt == nil || !status.NextRunAt.Equal(atDue.AddDate(0, 0, 1)) {
		t.Fatalf("unexpected database backup status: %+v (%v)", status, err)
	}
	if folder, err := os.Stat(schedule.Policy.StorageRoot); err != nil || folder.Mode().Perm() != 0o700 {
		t.Fatalf("backup folder not private: %v (%v)", folder, err)
	}
	archive := filepath.Join(schedule.Policy.StorageRoot, status.Archive)
	if file, err := os.Stat(archive); err != nil || file.Mode().Perm()&0o077 != 0 {
		t.Fatalf("backup archive not private: %v (%v)", file, err)
	}
	manifest, err := backup.Verify(ctx, archive)
	if err != nil || manifest.Scope != backup.ScopeDatabase || len(manifest.Roots) != 0 {
		t.Fatalf("database archive contains more than the database: %+v (%v)", manifest, err)
	}
	target := "sqlite://" + filepath.Join(dir, "restore.db")
	if _, err := backup.Restore(ctx, backup.RestoreOptions{
		ArchivePath: archive, DatabaseURL: target, DatabaseOnly: true, Confirm: true,
	}); err != nil {
		t.Fatal(err)
	}
	restored, err := store.Open(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	var data string
	if err := restored.QueryRowContext(ctx, "SELECT message FROM backup_probe").Scan(&data); err != nil || data != "online snapshot" {
		t.Fatalf("restored probe = %q (%v)", data, err)
	}
	if ran, err := tryIndependentDatabaseBackup(ctx, cfg, atDue.Add(time.Hour)); ran || err != nil {
		t.Fatalf("same UTC slot ran twice: %v (%v)", ran, err)
	}
	requireMissing(t, scheduledBackup(cfg).StateFile)
	requireMissing(t, scheduledBackup(cfg).StateFile+".run.lock")
}

func TestIndependentDatabaseBackupDisabledAndRejectsSymlink(t *testing.T) {
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	cfg := databaseBackupFixture(t, "[database_backups]\nenabled = false\n")
	schedule, _, _ := independentDatabaseBackup(cfg)
	if ran, err := tryIndependentDatabaseBackup(t.Context(), cfg, now); ran || err != nil {
		t.Fatalf("disabled schedule ran: %v (%v)", ran, err)
	}
	requireMissing(t, schedule.Policy.StorageRoot)
	requireMissing(t, schedule.StateFile)
	requireMissing(t, schedule.StateFile+".run.lock")
	status, err := independentDatabaseBackupStatus(cfg.configuration)(t.Context())
	if err != nil || status.Enabled || status.NextRunAt != nil {
		t.Fatalf("disabled status: %+v (%v)", status, err)
	}

	enabled := databaseBackupFixture(t, "")
	schedule, _, _ = independentDatabaseBackup(enabled)
	target := t.TempDir()
	if err := os.Symlink(target, schedule.Policy.StorageRoot); err != nil {
		t.Fatal(err)
	}
	if ran, err := tryIndependentDatabaseBackup(t.Context(), enabled, now); !ran || err == nil {
		t.Fatalf("automatic backups accepted a symlink: %v (%v)", ran, err)
	}
	if status, err := schedule.Status(now); err != nil || status.Result != "failed" {
		t.Fatalf("directory rejection must appear in the schedule status: %+v (%v)", status, err)
	}
	if ran, err := tryIndependentDatabaseBackup(t.Context(), enabled, now.Add(time.Minute)); ran || err != nil {
		t.Fatalf("directory error was retried in the same UTC slot: %v (%v)", ran, err)
	}
	if entries, err := os.ReadDir(target); err != nil || len(entries) > 0 {
		t.Fatalf("backup altered symlink target: %+v (%v)", entries, err)
	}
}

func TestIndependentDatabaseBackupCalendarAndCompression(t *testing.T) {
	cfg := databaseBackupFixture(t, "[database_backups]\nfrequency = \"weekly\"\nweekday = \"monday\"\nfull_compression = \"xz\"\nfull_compression_level = \"fast\"\n")
	ctx := t.Context()
	online, err := store.Open(ctx, cfg.databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer online.Close()
	monday := time.Date(2026, 12, 7, 2, 0, 0, 0, time.UTC)
	schedule, _, err := independentDatabaseBackup(cfg)
	if err != nil || schedule.Policy.Frequency != "weekly" || schedule.Policy.Weekday != "monday" ||
		schedule.CreateOptions.CompressionFormat != backup.XZ || schedule.CreateOptions.CompressionLevel != backup.CompressionFast {
		t.Fatalf("unexpected independent settings: %+v (%v)", schedule, err)
	}
	if ran, err := tryIndependentDatabaseBackup(ctx, cfg, monday.AddDate(0, 0, -1)); ran || err != nil {
		t.Fatalf("weekly schedule ran on Sunday: %v (%v)", ran, err)
	}
	if ran, err := tryIndependentDatabaseBackup(ctx, cfg, monday); !ran || err != nil {
		t.Fatalf("weekly schedule missed Monday: %v (%v)", ran, err)
	}
	status, err := schedule.Status(monday)
	if err != nil || status.Result != "verified" || !strings.HasSuffix(status.Archive, ".tar.xz") ||
		status.NextRunAt == nil || !status.NextRunAt.Equal(monday.AddDate(0, 0, 7)) {
		t.Fatalf("unexpected weekly status: %+v (%v)", status, err)
	}
	if manifest, err := backup.Verify(ctx, filepath.Join(schedule.Policy.StorageRoot, status.Archive)); err != nil ||
		manifest.Scope != backup.ScopeDatabase || len(manifest.Roots) != 0 {
		t.Fatalf("unexpected compressed backup: %+v (%v)", manifest, err)
	}

	monthly := databaseBackupFixture(t, "[database_backups]\nfrequency = \"monthly\"\nmonth_day = 31\n")
	schedule, _, err = independentDatabaseBackup(monthly)
	now := time.Date(2027, 2, 28, 2, 0, 0, 0, time.UTC)
	if due, err := schedule.Due(now, backup.ScopeDatabase); !due || err != nil {
		t.Fatalf("monthly day 31 did not clamp to February 28: %v (%v)", due, err)
	}
}

func TestIndependentDatabaseBackupRetentionLeavesOtherArchives(t *testing.T) {
	cfg := databaseBackupFixture(t, "")
	ctx := t.Context()
	online, err := store.Open(ctx, cfg.databaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer online.Close()
	schedule, _, err := independentDatabaseBackup(cfg)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 2, 0, 0, 0, time.UTC)
	var first string
	for i := range 8 {
		if ran, err := tryIndependentDatabaseBackup(ctx, cfg, now.AddDate(0, 0, i)); !ran || err != nil {
			t.Fatalf("day %d skipped: %v (%v)", i, ran, err)
		}
		if i == 0 {
			status, err := schedule.Status(now)
			if err != nil {
				t.Fatal(err)
			}
			first = filepath.Join(schedule.Policy.StorageRoot, status.Archive)
			for _, name := range []string{"versionlab-database-20261208T020000Z.tar.gz", "versionlab-sql-database-20251101T020000Z.tar.gz"} {
				// Matching legacy or independent filenames alone must not grant
				// ownership to automatic retention.
				if err := os.WriteFile(filepath.Join(schedule.Policy.StorageRoot, name), []byte("other schedule or manual"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	requireMissing(t, first)
	if files, err := os.ReadDir(schedule.Policy.StorageRoot); err != nil || len(files) != 9 {
		t.Fatalf("expected seven retained snapshots and both unrelated archives: %+v (%v)", files, err)
	}
}

func TestIndependentDatabaseBackupRejectsRepositoryOverlap(t *testing.T) {
	mount := t.TempDir()
	cfg := databaseBackupFixture(t, "[database_backups]\nstorage_root = "+strconv.Quote(mount)+"\n")
	cfg.repoRoot = filepath.Join(mount, "repositories")
	if err := os.Mkdir(cfg.repoRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 8, 3, 0, 0, 0, time.UTC)
	ran, err := tryIndependentDatabaseBackup(t.Context(), cfg, now)
	if !ran || err == nil || !strings.Contains(err.Error(), "overlap") {
		t.Fatalf("overlapping backup destination was not rejected: %v (%v)", ran, err)
	}
}
