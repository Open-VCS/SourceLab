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
