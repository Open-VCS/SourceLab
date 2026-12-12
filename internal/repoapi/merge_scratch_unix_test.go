//go:build linux || darwin || freebsd || openbsd || netbsd || dragonfly

package repoapi

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Open-VCS/VersionLab/internal/processlease"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

func TestQueuedMergeScratchCleanupSkipsOrphanedNativeChild(t *testing.T) {
	db, err := store.Open(t.Context(), "sqlite:"+filepath.Join(t.TempDir(), "scratch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = store.Migrate(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{root: t.TempDir(), orm: orm}
	live, abandoned := s.queuedWorkspace(uuid.NewString()), s.queuedWorkspace(uuid.NewString())
	legacy := filepath.Join(s.mergeRoot(false), "prepare-legacy")
	for _, p := range []string{live, abandoned, legacy} {
		if err = os.MkdirAll(p, 0700); err != nil {
			t.Fatal(err)
		}
	}
	lock, err := tryMergeScratchLock(live)
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command("sleep", "30")
	processlease.Attach(processlease.WithFile(t.Context(), lock), child)
	if err = child.Start(); err != nil {
		lock.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	})
	// Model abrupt worker exit while the official native subprocess still
	// holds its inherited file description, despite no database lease.
	_ = lock.Close()
	s.cleanupMergeScratch(t.Context(), time.Now())
	if _, err = os.Stat(live); err != nil {
		t.Fatal("removed a live child checkout")
	}
	if _, err = os.Stat(abandoned); !os.IsNotExist(err) {
		t.Fatal("abandoned checkout was not reclaimed")
	}
	if _, err = os.Stat(legacy); err != nil {
		t.Fatal("legacy scratch was modified")
	}
	_ = child.Process.Kill()
	_ = child.Wait()
	s.cleanupMergeScratch(t.Context(), time.Now())
	if _, err = os.Stat(live); !os.IsNotExist(err) {
		t.Fatal("checkout kept after final lease descriptor closed")
	}
}
