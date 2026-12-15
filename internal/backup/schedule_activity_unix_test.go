//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package backup

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScheduledBackupLockDistinguishesAnUnfinishedAttempt(t *testing.T) {
	s := scheduleFixture(t)
	if ran, err := s.Try(t.Context(), testSlot, ScopeDatabase); !ran || err != nil {
		t.Fatalf("seed a verified backup: %v / %v", ran, err)
	}
	earlier, err := s.journal()
	if err != nil || earlier.LastSuccessAt == nil || earlier.Archive == "" {
		t.Fatalf("invalid initial journal: %v", err)
	}
	next := testSlot.AddDate(0, 0, 1)
	// The on-disk state after a worker dies between reserving its slot and
	// recording the result must not be rewritten by a read-only status request.
	j := earlier
	j.LastAttemptAt, j.Slot, j.Result = &next, next.Format(time.DateOnly), "running"
	if err := s.save(j); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.StateFile)
	if err != nil {
		t.Fatal(err)
	}
	check := func(want BackupAttemptActivity) ScheduleStatus {
		t.Helper()
		got, err := s.Status(next)
		if err != nil || got.Result != "running" || got.AttemptActivity != want || got.Archive != earlier.Archive ||
			got.LastSuccessAt == nil || !got.LastSuccessAt.Equal(*earlier.LastSuccessAt) ||
			got.ArchivePresence != archiveMatchesRecord || got.NextRunAt == nil || !got.NextRunAt.Equal(next.AddDate(0, 0, 1).Truncate(time.Hour)) {
			t.Fatalf("expected truthful unfinished attempt: %+v / %v", got, err)
		}
		return got
	}
	path := s.StateFile + ".run.lock"
	unlock, err := Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	check(backupLockHeld)
	unlock()
	if got := check(backupNoRunner); !strings.Contains(got.Message, "No runner holds") {
		t.Fatalf("no actionable explanation: %s", got.Message)
	}
	// Do not create a new lock as a side effect of reading an older journal.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check(backupNoRunner)
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("status created a lock file")
	}
	// Unknown activity is not a negative observation. A symlinked lock is
	// invalid and must not be followed to inspect another path.
	if err := os.Symlink(filepath.Base(s.StateFile), path); err != nil {
		t.Fatal(err)
	}
	check(backupLockUnknown)
	current, err := os.ReadFile(s.StateFile)
	if err != nil || !bytes.Equal(current, raw) {
		t.Fatalf("status rewrote the journal: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if ran, err := s.Try(t.Context(), next.Add(time.Minute), ScopeDatabase); ran || err != nil {
		t.Fatalf("sampling unexpectedly replayed the consumed slot: %v / %v", ran, err)
	}
	if ran, err := s.Try(t.Context(), next.AddDate(0, 0, 1), ScopeDatabase); !ran || err != nil {
		t.Fatalf("next scheduled backup did not recover: %v / %v", ran, err)
	}
	got, err := s.Status(next.AddDate(0, 0, 1))
	if err != nil || got.Result != "verified" || got.AttemptActivity != "" || got.Archive == earlier.Archive {
		t.Fatalf("new verification did not supersede the interrupted attempt: %+v / %v", got, err)
	}
}
