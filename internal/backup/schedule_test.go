package backup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func scheduleFixture(t *testing.T) Schedule {
	t.Helper()
	root := t.TempDir()
	for _, folder := range []string{"backups", "repos", "lore"} {
		if err := os.Mkdir(filepath.Join(root, folder), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	o := CreateOptions{DatabaseURL: "sqlite://" + filepath.Join(root, "db.sqlite"), Roots: []Root{{RootKindRepositories, filepath.Join(root, "repos")}, {RootKindLoreData, filepath.Join(root, "lore")}}, SourceLabVersion: "test", LoreVersion: "0.15.0"}
	db, err := store.Open(context.Background(), o.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE example (name TEXT NOT NULL); INSERT INTO example VALUES ('first');`); err != nil {
		t.Fatal(err)
	}
	return Schedule{
		Policy:    Policy{Enabled: true, Scope: ScopeDatabase, Mode: ModeFull, DailyUTC: "02:00", StorageRoot: filepath.Join(root, "backups"), Destination: "."},
		StateFile: filepath.Join(root, "schedule.json"), CreateOptions: o,
	}
}

var testSlot = time.Date(2026, 12, 8, 2, 7, 0, 0, time.UTC)

func TestScheduleDatabaseBackupRunsOnceAndRequiresExplicitPartialRestore(t *testing.T) {
	ctx := context.Background()
	s := scheduleFixture(t)
	if due, err := s.Due(testSlot.Add(-time.Hour), ScopeDatabase); due || err != nil {
		t.Fatalf("ran early: %v %v", due, err)
	}
	if due, err := s.Due(testSlot, ScopeFull); due || err != nil {
		t.Fatalf("wrong runner may claim: %v %v", due, err)
	}
	ran, err := s.Try(ctx, testSlot, ScopeDatabase)
	if !ran || err != nil {
		t.Fatalf("first backup: %v %v", ran, err)
	}
	b, err := s.Status(testSlot)
	if err != nil || b.Result != "verified" || b.LastSuccessAt == nil || b.Runner != "online" || b.Mode != ModeFull || b.NextRunAt == nil ||
		b.NextRunAt.Format(time.RFC3339) != "2026-12-09T02:00:00Z" {
		t.Fatalf("schedule state: %+v %v", b, err)
	}
	path := filepath.Join(s.Policy.StorageRoot, b.Archive)
	manifest, err := Verify(ctx, path)
	if err != nil || manifest.Scope != ScopeDatabase || len(manifest.Roots) != 0 || manifest.FormatVersion != ScopedFormatVersion {
		t.Fatalf("wrong archive: %+v %v", manifest, err)
	}
	fi, err := os.Stat(path)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("unsafe archive mode: %+v %v", fi, err)
	}
	ran, err = s.Try(ctx, testSlot.Add(time.Minute), ScopeDatabase)
	if ran || err != nil {
		t.Fatalf("duplicate daily backup: %v %v", ran, err)
	}
	target := filepath.Join(t.TempDir(), "restored.db")
	restore := RestoreOptions{ArchivePath: path, DatabaseURL: "sqlite://" + target, Confirm: true}
	if _, err := Restore(ctx, restore); err == nil || !strings.Contains(err.Error(), "--database-only") {
		t.Fatalf("didn't require scope acknowledgement: %v", err)
	}
	restore.DatabaseOnly = true
	if _, err := Restore(ctx, restore); err != nil {
		t.Fatal(err)
	}
	assertBackupDB(t, target, "first")
}

func TestScheduledFullArchivePresenceDistinguishesHistoryFromCurrentCopy(t *testing.T) {
	s := scheduleFixture(t)
	check := func(want ArchivePresence) ScheduleStatus {
		t.Helper()
		status, err := s.Status(testSlot)
		if err != nil || status.ArchivePresence != want {
			t.Fatalf("presence = %q; want %q: %v", status.ArchivePresence, want, err)
		}
		wire, err := json.Marshal(status)
		if err != nil || strings.Contains(string(wire), s.Policy.StorageRoot) {
			t.Fatalf("status exposed the storage root or failed to encode: %v", err)
		}
		return status
	}
	check("")
	if ran, err := s.Try(context.Background(), testSlot, ScopeDatabase); !ran || err != nil {
		t.Fatalf("create and verify backup: %v %v", ran, err)
	}
	verified := check(archiveMatchesRecord)
	path := filepath.Join(s.Policy.StorageRoot, verified.Archive)

	s.Policy.Destination = "different"
	check(archiveNotChecked)
	s.Policy.Destination = "."
	s.Policy.Mode = ModeIncremental
	check("")
	s.Policy.Mode = ModeFull

	if err := os.Chmod(s.Policy.StorageRoot, 0o720); err != nil {
		t.Fatal(err)
	}
	check(archiveUnavailable)
	if err := os.Chmod(s.Policy.StorageRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path, path+".moved"); err != nil {
		t.Fatal(err)
	}
	missing := check(archiveMissing)
	if missing.Result != "verified" || missing.LastSuccessAt == nil || !missing.LastSuccessAt.Equal(*verified.LastSuccessAt) || missing.Archive != verified.Archive {
		t.Fatalf("lost recorded verification history: %+v", missing)
	}
	if err := os.Symlink(path+".moved", path); err != nil {
		t.Fatal(err)
	}
	check(archiveChanged)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".moved", path); err != nil {
		t.Fatal(err)
	}
	check(archiveMatchesRecord)

	j, err := s.journal()
	if err != nil {
		t.Fatal(err)
	}
	j.FullArchives = nil // Older journal without the archive observation.
	if err := s.save(j); err != nil {
		t.Fatal(err)
	}
	check(archiveNotChecked)
}

func TestStatusUsesLatestVerificationWhenArchiveNameIsReused(t *testing.T) {
	s := scheduleFixture(t)
	ctx := context.Background()
	run := func(at time.Time) ScheduleStatus {
		t.Helper()
		if ran, err := s.Try(ctx, at, ScopeDatabase); !ran || err != nil {
			t.Fatalf("backup at %s: ran=%v err=%v", at, ran, err)
		}
		status, err := s.Status(at)
		if err != nil {
			t.Fatal(err)
		}
		return status
	}

	first := run(testSlot)
	path := filepath.Join(s.Policy.StorageRoot, first.Archive)
	retained := filepath.Join(s.Policy.StorageRoot, "operator-retained.tar.gz")
	if err := os.Rename(path, retained); err != nil {
		t.Fatal(err)
	}
	other := run(testSlot.AddDate(0, 0, 1))
	// Make the new archive's metadata unambiguously different even on a
	// filesystem with coarse mtimes. Do not edit the scheduler's journal.
	db, err := store.Open(ctx, s.CreateOptions.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("INSERT INTO example VALUES (randomblob(65536))")
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("update database: %v; close: %v", err, closeErr)
	}

	// The clock returns to an earlier slot. Its filename is free, and Try
	// creates and verifies a new archive at the original path.
	current := run(testSlot)
	if current.Archive != first.Archive || current.Result != "verified" || current.ArchivePresence != archiveMatchesRecord {
		t.Fatalf("newly verified archive %q: result=%q presence=%q", current.Archive, current.Result, current.ArchivePresence)
	}
	for _, name := range []string{path, retained, filepath.Join(s.Policy.StorageRoot, other.Archive)} {
		if _, err := Verify(ctx, name); err != nil {
			t.Fatalf("verify %s: %v", filepath.Base(name), err)
		}
	}
	// Even a valid older backup is not the copy that was just verified.
	if err := os.Rename(path, path+".latest"); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(retained, path); err != nil {
		t.Fatal(err)
	}
	replaced, err := s.Status(testSlot)
	if err != nil || replaced.ArchivePresence != archiveChanged || replaced.Result != "verified" {
		t.Fatalf("replaced archive: result=%q presence=%q err=%v", replaced.Result, replaced.ArchivePresence, err)
	}

}

func TestFullScheduleOnlyRunsOfflineAndChecksDestination(t *testing.T) {
	ctx := context.Background()
	s := scheduleFixture(t)
	s.Policy.Scope = ScopeFull
	if ran, err := s.Try(ctx, testSlot, ScopeDatabase); ran || err != nil {
		t.Fatalf("server accepted full backup: %v %v", ran, err)
	}
	link := filepath.Join(s.Policy.StorageRoot, "link")
	if err := os.Symlink(s.CreateOptions.Roots[0].Path, link); err != nil {
		t.Fatal(err)
	}
	s.Policy.Destination = "link"
	if err := s.Preflight(ctx, ScopeFull); err == nil {
		t.Fatal("symlink destination accepted")
	}
	s.Policy.Destination = ".."
	if err := s.Preflight(ctx, ScopeFull); err == nil {
		t.Fatal("traversal destination accepted")
	}
	s.Policy.Destination = "."
	s.Policy.StorageRoot = s.CreateOptions.Roots[0].Path
	if err := s.Preflight(ctx, ScopeFull); err == nil {
		t.Fatal("overlap accepted")
	}
	s.Policy.StorageRoot = filepath.Dir(s.StateFile) + "/backups"
	if err := s.Preflight(ctx, ScopeFull); err != nil {
		t.Fatal(err)
	}
	if ran, err := s.Try(ctx, testSlot, ScopeFull); !ran || err != nil {
		t.Fatalf("offline full backup: %v %v", ran, err)
	}
	b, err := s.Status(testSlot)
	if err != nil || b.Result != "verified" || b.Runner != "offline_host" {
		t.Fatalf("full backup status: %+v %v", b, err)
	}
	m, err := Verify(ctx, filepath.Join(s.Policy.StorageRoot, b.Archive))
	if err != nil || m.Scope != ScopeFull || len(m.Roots) != 2 {
		t.Fatalf("full archive: %+v %v", m, err)
	}
	if err := os.Remove(s.CreateOptions.Roots[1].Path); err != nil {
		t.Fatal(err)
	}
	if ran, err := s.Try(ctx, testSlot.AddDate(0, 0, 1), ScopeFull); !ran || err == nil {
		t.Fatalf("missing Lore root treated as a successful full backup: %v %v", ran, err)
	}
	failed, err := s.Status(testSlot)
	if err != nil || failed.Result != "failed" || failed.Archive != b.Archive || failed.LastSuccessAt == nil || strings.Contains(failed.Message, s.CreateOptions.Roots[1].Path) {
		t.Fatalf("failed backup status lost the previous good archive or leaked paths: %+v %v", failed, err)
	}
}

func assertBackupDB(t *testing.T, path, want string) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var got string
	if err := db.QueryRow("SELECT name FROM example").Scan(&got); err != nil || got != want {
		t.Fatalf("restored database: %q, want %q: %v", got, want, err)
	}
}

func TestResticIncrementalBackupDeduplicatesAndRestoresBothSnapshots(t *testing.T) {
	if _, err := exec.LookPath("restic"); err != nil {
		t.Skip("install stock restic to exercise real incremental snapshots")
	}
	ctx := context.Background()
	s := scheduleFixture(t)
	s.Policy.Scope = ScopeFull
	s.Policy.Mode = ModeIncremental
	s.Policy.FullKeep = 1 // Must never limit the number of incremental snapshots.
	pass := filepath.Join(t.TempDir(), "restic-password")
	if err := os.WriteFile(pass, []byte("isolated recovery test password\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s.Policy.ResticPasswordFile = pass
	repoCLI := func(args ...string) []byte {
		t.Helper()
		cmd := exec.Command("restic", append([]string{"--no-cache", "--repo", s.Policy.StorageRoot}, args...)...)
		cmd.Env = append(os.Environ(), "RESTIC_PASSWORD_FILE="+pass, "RESTIC_PASSWORD_COMMAND=", "RESTIC_PASSWORD=")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("restic %v: %v\n%s", args, err, out)
		}
		return out
	}
	repoCLI("init")
	if err := s.Preflight(ctx, ScopeFull); err != nil {
		t.Fatal(err)
	}
	const stableSize = 2 << 20
	stable := make([]byte, stableSize)
	if _, err := rand.Read(stable); err != nil {
		t.Fatal(err)
	}
	lorePath := filepath.Join(s.CreateOptions.Roots[1].Path, "immutable")
	if err := os.WriteFile(lorePath, stable, 0o600); err != nil {
		t.Fatal(err)
	}
	repoPath := filepath.Join(s.CreateOptions.Roots[0].Path, "README")
	for i, word := range []string{"first", "second"} {
		if err := os.WriteFile(repoPath, []byte(word), 0o600); err != nil {
			t.Fatal(err)
		}
		db, err := store.Open(ctx, s.CreateOptions.DatabaseURL)
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec("UPDATE example SET name=?", word)
		db.Close()
		if err != nil {
			t.Fatal(err)
		}
		now := testSlot.AddDate(0, 0, i)
		if ran, err := s.Try(ctx, now, ScopeFull); !ran || err != nil {
			t.Fatalf("snapshot %d: %v %v", i, ran, err)
		}
		b, err := s.Status(now)
		if err != nil || b.Mode != ModeIncremental || b.Result != "verified" || !validSnapshotID(b.Archive) {
			t.Fatalf("snapshot status: %+v %v", b, err)
		}
		target := t.TempDir()
		repoCLI("restore", b.Archive, "--target", target, "--verify")
		read := func(path string) []byte {
			t.Helper()
			data, err := os.ReadFile(filepath.Join(target, path))
			if err != nil {
				t.Fatal(err)
			}
			return data
		}
		if string(read(repoPath)) != word || len(read(lorePath)) != stableSize {
			t.Fatal("point-in-time repository/Lore restore failed")
		}
		assertBackupDB(t, filepath.Join(target, s.StateFile+".restic-stage", "sourcelab.db"), word)
		if _, err := os.Stat(s.StateFile + ".restic-stage"); !os.IsNotExist(err) {
			t.Fatal("plaintext staged database left behind")
		}
	}
	var snapshots []struct{ ID string }
	if err := json.Unmarshal(repoCLI("snapshots", "--json"), &snapshots); err != nil || len(snapshots) != 2 {
		t.Fatalf("full archive retention affected incremental snapshots: %v (%v)", snapshots, err)
	}
	out := repoCLI("stats", "--mode", "raw-data", "--json")
	var size struct {
		Total int64 `json:"total_size"`
	}
	if err := json.Unmarshal(out, &size); err != nil || size.Total < stableSize || size.Total > 3<<20 {
		t.Fatalf("same 2 MiB object was not deduplicated across snapshots: %s (%v)", out, err)
	}
}

func TestPostgresBackupConnectionKeepsPasswordsOutOfChildArguments(t *testing.T) {
	dsn, env, err := postgresCommandConnection("postgres://dbuser:secret@db/forge?sslmode=require&password=override")
	if err != nil || dsn != "postgres://dbuser@db/forge?sslmode=require" || len(env) != 1 || env[0] != "PGPASSWORD=override" {
		t.Fatalf("incorrect connection sanitization (err=%v)", err)
	}
	if _, _, err := postgresCommandConnection("postgres://dbuser@db/forge?sslpassword=secret"); err == nil || strings.Contains(err.Error(), "=secret") {
		t.Fatalf("sslpassword query should require safer service file: %v", err)
	}
}

func TestScheduledFullRetentionPreservesRecoveryPoints(t *testing.T) {
	for _, scope := range []Scope{ScopeDatabase, ScopeFull} {
		t.Run(string(scope), func(t *testing.T) {
			ctx := context.Background()
			s := scheduleFixture(t)
			s.Policy.Scope = scope
			name := func(day int) string {
				return "sourcelab-" + string(scope) + "-" + testSlot.AddDate(0, 0, day).Format("20060102T150405Z") + ".tar.gz"
			}
			mustRun := func(day int) {
				t.Helper()
				if ran, err := s.Try(ctx, testSlot.AddDate(0, 0, day), scope); !ran || err != nil {
					t.Fatalf("backup day %d: %v %v", day, ran, err)
				}
			}
			// Existing lookalike/manual archives are not owned.
			unmanaged := filepath.Join(s.Policy.StorageRoot, name(-1))
			if err := os.WriteFile(unmanaged, []byte("manual operator file"), 0o600); err != nil {
				t.Fatal(err)
			}
			mustRun(0)
			mustRun(1)
			s.Policy.FullKeep = 2
			// Simulate a scheduled failure before verification: collision prevents creation.
			conflict := filepath.Join(s.Policy.StorageRoot, name(2))
			if err := os.WriteFile(conflict, []byte("leave me alone"), 0o600); err != nil {
				t.Fatal(err)
			}
			if ran, err := s.Try(ctx, testSlot.AddDate(0, 0, 2), scope); !ran || err == nil {
				t.Fatalf("expected failed backup, got %v %v", ran, err)
			}
			for _, day := range []int{0, 1} {
				if _, err := Verify(ctx, filepath.Join(s.Policy.StorageRoot, name(day))); err != nil {
					t.Fatalf("failed backup harmed day %d: %v", day, err)
				}
			}
			mustRun(3)
			if _, err := os.Lstat(filepath.Join(s.Policy.StorageRoot, name(0))); !os.IsNotExist(err) {
				t.Fatalf("oldest verified archive was not removed: %v", err)
			}
			for _, day := range []int{1, 3} {
				if manifest, err := Verify(ctx, filepath.Join(s.Policy.StorageRoot, name(day))); err != nil || manifest.Scope != scope {
					t.Fatalf("kept archive %d did not verify: %v", day, err)
				}
			}
			for path, want := range map[string]string{unmanaged: "manual operator file", conflict: "leave me alone"} {
				if got, err := os.ReadFile(path); err != nil || string(got) != want {
					t.Fatalf("unmanaged file was changed: %q %v", got, err)
				}
			}
		})
	}
}

func TestScheduleWeeklyAndMonthlyUTC(t *testing.T) {
	t.Run("weekly same-day catch-up and restart", func(t *testing.T) {
		s := scheduleFixture(t)
		s.Policy.Frequency, s.Policy.Weekday = "weekly", "monday"
		monday := time.Date(2026, 12, 7, 3, 30, 0, 0, time.UTC)
		for _, now := range []time.Time{monday.Add(-24 * time.Hour), monday.Add(-2 * time.Hour), monday.Add(24 * time.Hour)} {
			if due, err := s.Due(now, ScopeDatabase); err != nil || due {
				t.Fatalf("weekly backup unexpectedly due at %s: %v %v", now, due, err)
			}
		}
		if ran, err := s.Try(context.Background(), monday, ScopeDatabase); err != nil || !ran {
			t.Fatalf("same-date catch-up did not run: %v %v", ran, err)
		}
		if ran, err := s.Try(context.Background(), monday.Add(time.Hour), ScopeDatabase); err != nil || ran {
			t.Fatalf("weekly backup re-ran in same slot: %v %v", ran, err)
		}
		if got, err := s.Status(monday); err != nil || got.NextRunAt == nil || got.NextRunAt.Format(time.RFC3339) != "2026-12-14T02:00:00Z" {
			t.Fatalf("wrong next weekly date: %v %v", got.NextRunAt, err)
		}
	})
	t.Run("short months, leap date, and year change", func(t *testing.T) {
		s := scheduleFixture(t)
		s.Policy.Frequency, s.Policy.MonthDay = "monthly", 31
		for _, tc := range []struct{ now, next string }{
			{"2027-02-19T12:00:00Z", "2027-02-28T02:00:00Z"},
			{"2028-02-27T12:00:00Z", "2028-02-29T02:00:00Z"},
			{"2028-03-01T12:00:00Z", "2028-03-31T02:00:00Z"},
			{"2028-04-30T23:00:00+02:00", "2028-04-30T02:00:00Z"},
		} {
			now, err := time.Parse(time.RFC3339, tc.now)
			if err != nil {
				t.Fatal(err)
			}
			got, err := s.Status(now)
			if err != nil || got.NextRunAt == nil || got.NextRunAt.Format(time.RFC3339) != tc.next {
				t.Fatalf("at %s, next run %v, want %s (%v)", tc.now, got.NextRunAt, tc.next, err)
			}
		}
		december := time.Date(2027, 12, 31, 3, 30, 0, 0, time.UTC)
		if ran, err := s.Try(context.Background(), december, ScopeDatabase); err != nil || !ran {
			t.Fatalf("December backup: %v %v", ran, err)
		}
		if got, err := s.Status(december); err != nil || got.NextRunAt == nil || got.NextRunAt.Format(time.RFC3339) != "2028-01-31T02:00:00Z" {
			t.Fatalf("next monthly year transition: %v %v", got.NextRunAt, err)
		}
	})
}

func TestScheduledRetentionAcrossCompressionFormats(t *testing.T) {
	s := scheduleFixture(t)
	s.Policy.FullKeep = 1
	ctx := context.Background()
	var previous string
	for day, format := range []CompressionFormat{Gzip, XZ} {
		s.CreateOptions.CompressionFormat = format
		s.CreateOptions.CompressionLevel = CompressionFast
		now := testSlot.AddDate(0, 0, day)
		if ran, err := s.Try(ctx, now, ScopeDatabase); err != nil || !ran {
			t.Fatalf("%s schedule: %v %v", format, ran, err)
		}
		status, err := s.Status(now)
		if err != nil || status.Result != "verified" || !strings.HasSuffix(status.Archive, format.Extension()) {
			t.Fatalf("wrong status for %s: %+v %v", format, status, err)
		}
		path := filepath.Join(s.Policy.StorageRoot, status.Archive)
		if _, err := Verify(ctx, path); err != nil {
			t.Fatalf("verify %s: %v", format, err)
		}
		if previous != "" {
			if _, err := os.Stat(previous); !os.IsNotExist(err) {
				t.Fatalf("older .tar.gz not rotated on switch to XZ: %v", err)
			}
		}
		previous = path
	}
}

func TestSchedulesSharingMountUseDistinctArchiveNames(t *testing.T) {
	legacy := scheduleFixture(t)
	standalone := legacy
	standalone.ArchivePrefix = "sourcelab-sql"
	standalone.StateFile += ".standalone"
	standalone.Policy.FullKeep = 1
	now := testSlot
	ctx := context.Background()
	for _, s := range []Schedule{legacy, standalone} {
		if ran, err := s.Try(ctx, now, ScopeDatabase); !ran || err != nil {
			t.Fatalf("schedule sharing destination: %v %v", ran, err)
		}
	}
	legacyState, err := legacy.Status(now)
	if err != nil {
		t.Fatal(err)
	}
	standaloneState, err := standalone.Status(now)
	if err != nil || legacyState.Archive == standaloneState.Archive {
		t.Fatalf("archive names collide: %q, %q (%v)", legacyState.Archive, standaloneState.Archive, err)
	}
	if ran, err := standalone.Try(ctx, now.AddDate(0, 0, 1), ScopeDatabase); !ran || err != nil {
		t.Fatalf("standalone retention: %v %v", ran, err)
	}
	if _, err := Verify(ctx, filepath.Join(legacy.Policy.StorageRoot, legacyState.Archive)); err != nil {
		t.Fatalf("standalone backup harmed legacy archive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(standalone.Policy.StorageRoot, standaloneState.Archive)); !os.IsNotExist(err) {
		t.Fatalf("standalone older archive was not pruned: %v", err)
	}
}
