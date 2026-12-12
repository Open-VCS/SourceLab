//go:build linux

package packageblob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sys/unix"
)

func openFixture(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "packages"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

type repeatBytes struct{}

func (repeatBytes) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0x39
	}
	return len(p), nil
}

func publish(t *testing.T, s *Store, st *Staged, id string) error {
	t.Helper()
	release, err := s.Acquire(t.Context(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	return s.Publish(st, id)
}

func TestPackageLargeStreamAndBoundedAllocations(t *testing.T) {
	const size = 129 << 20
	s := openFixture(t)
	h := sha256.New()
	if _, err := io.CopyN(h, repeatBytes{}, size); err != nil {
		t.Fatal(err)
	}
	want := hex.EncodeToString(h.Sum(nil))
	runtime.GC()
	var start, end runtime.MemStats
	runtime.ReadMemStats(&start)
	st, err := s.Stage(t.Context(), io.LimitReader(repeatBytes{}, size), size)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if st.Size != size || st.SHA256 != want {
		t.Fatalf("staging: %d %s", st.Size, st.SHA256)
	}
	id := uuid.NewString()
	if err := publish(t, s, st, id); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := s.OpenVerified(t.Context(), id, size, want)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if n, err := io.Copy(io.Discard, f); err != nil || n != size {
		t.Fatalf("read %d bytes: %v", n, err)
	}
	runtime.ReadMemStats(&end)
	if allocated := end.TotalAlloc - start.TotalAlloc; allocated > 8<<20 {
		t.Fatalf("allocated %d bytes while streaming %d", allocated, size)
	} else {
		t.Logf("streamed and verified %d bytes (heap allocations %d bytes; SHA-256 %s)", size, allocated, want)
	}
}

func TestPackageStorageBoundsCancelAndNoOverwrite(t *testing.T) {
	s := openFixture(t)
	if _, err := s.Stage(t.Context(), strings.NewReader("12345"), 4); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("limit: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.Stage(ctx, strings.NewReader("1234"), 4); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	attempt := func() *Staged {
		t.Helper()
		st, err := s.Stage(t.Context(), strings.NewReader("1234"), 4)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = st.Close() })
		return st
	}
	if files, err := os.ReadDir(filepath.Join(s.root, stagingDir)); err != nil || len(files) != 0 {
		t.Fatalf("failed staging left data: %v %v", files, err)
	}
	st := attempt()
	id := uuid.NewString()
	if err := publish(t, s, st, id); err != nil {
		t.Fatal(err)
	}
	if err := publish(t, s, attempt(), id); !errors.Is(err, ErrExists) {
		t.Fatalf("overwrite: %v", err)
	}
	if _, err := s.OpenVerified(t.Context(), id, 5, st.SHA256); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("bad size: %v", err)
	}
	if err := os.WriteFile(filepath.Join(s.ObjectsPath(), id), []byte("bad!"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenVerified(t.Context(), id, 4, st.SHA256); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("bad hash: %v", err)
	}
}

func TestPackageStorageRejectsSymlinksAndSharedRoots(t *testing.T) {
	root := t.TempDir()
	shared := filepath.Join(root, "shared")
	if err := os.Mkdir(shared, 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(shared); err == nil {
		t.Fatal("opened nonprivate storage")
	}
	private := filepath.Join(root, "private")
	s, err := Open(private)
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(private, link); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{link, filepath.Join(link, "child")} {
		if _, err := Open(bad); err == nil {
			t.Fatalf("opened linked storage %q", bad)
		}
	}
	id := uuid.NewString()
	target := filepath.Join(root, "protected")
	if err := os.WriteFile(target, []byte("private"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(s.ObjectsPath(), id)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.OpenVerified(t.Context(), id, 7, strings.Repeat("a", 64)); err == nil {
		t.Fatal("opened linked object")
	}
	if err := s.Cleanup(t.Context(), func(context.Context, string) (bool, error) {
		t.Fatal("cleanup consulted metadata for a symlink")
		return false, nil
	}, time.Nanosecond, 10); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(target); err != nil || string(data) != "private" {
		t.Fatalf("linked target changed: %q %v", data, err)
	}
}

func TestPackageStorageBackupGuardAndProgressingCleanup(t *testing.T) {
	s := openFixture(t)
	other, err := Open(s.root)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	release, err := s.Acquire(t.Context(), true)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Millisecond)
	defer cancel()
	if _, err := other.Acquire(ctx, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("shared lock crossed backup guard: %v", err)
	}
	release()
	stage, err := s.Stage(t.Context(), strings.NewReader("a"), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer stage.Close()
	old := time.Now().Add(-time.Hour)
	activeStage := filepath.Join(s.root, stagingDir, stage.name)
	if err := os.Chtimes(activeStage, old, old); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(s.root, stagingDir, uuid.NewString())
	if err := os.WriteFile(stale, []byte("a"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	live := map[string]bool{}
	orphan := uuid.NewString()
	for i := 0; i < 24; i++ {
		id := uuid.NewString()
		if i == 21 {
			id = orphan
		} else {
			live[id] = true
		}
		name := filepath.Join(s.ObjectsPath(), id)
		if err := os.WriteFile(name, []byte("a"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(name, old, old); err != nil {
			t.Fatal(err)
		}
	}
	seen := map[string]bool{}
	for i := 0; i < 30; i++ {
		calls := 0
		if err := other.Cleanup(t.Context(), func(_ context.Context, id string) (bool, error) {
			calls++
			seen[id] = true
			return live[id], nil
		}, time.Minute, 2); err != nil {
			t.Fatal(err)
		}
		if calls > 2 {
			t.Fatalf("processed %d object entries in a batch of 2", calls)
		}
	}
	if len(seen) != 24 {
		t.Fatalf("cleanup failed to make bounded progress: %d/24", len(seen))
	}
	for _, name := range []string{stale, filepath.Join(s.ObjectsPath(), orphan)} {
		if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("did not clean %s: %v", name, err)
		}
	}
	if _, err := os.Stat(activeStage); err != nil {
		t.Fatalf("removed upload carrying an active lease: %v", err)
	}
	for id := range live {
		if _, err := os.Stat(filepath.Join(s.ObjectsPath(), id)); err != nil {
			t.Fatalf("removed referenced object: %v", err)
		}
	}
}

func TestPackageStagingKernelWriteFailure(t *testing.T) {
	const childRoot = "VERSIONLAB_BLOB_WRITE_FAILURE_TEST_ROOT"
	if root := os.Getenv(childRoot); root != "" {
		s, err := Open(root)
		if err != nil {
			t.Fatal(err)
		}
		signal.Ignore(unix.SIGXFSZ)
		var limit unix.Rlimit
		if err := unix.Getrlimit(unix.RLIMIT_FSIZE, &limit); err != nil {
			t.Fatal(err)
		}
		limit.Cur = 1024
		if err := unix.Setrlimit(unix.RLIMIT_FSIZE, &limit); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Stage(t.Context(), io.LimitReader(repeatBytes{}, 4096), 4096); !errors.Is(err, unix.EFBIG) {
			t.Fatalf("expected kernel write failure, got %v", err)
		}
		if entries, err := os.ReadDir(filepath.Join(root, stagingDir)); err != nil || len(entries) != 0 {
			t.Fatalf("failed write retained scratch contents: %v %v", entries, err)
		}
		if entries, err := os.ReadDir(s.ObjectsPath()); err != nil || len(entries) != 0 {
			t.Fatalf("failed write exposed finalized object: %v %v", entries, err)
		}
		return
	}
	s := openFixture(t)
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestPackageStagingKernelWriteFailure$")
	cmd.Env = append(os.Environ(), childRoot+"="+s.root)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("isolated write-failure fixture: %v\n%s", err, output)
	}
}
