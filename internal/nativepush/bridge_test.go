package nativepush

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const repoID = "123456789abcdef0123456789abcdef0"
const branchID = "abcdef0123456789abcdef0123456789"

func TestPrivateBoundedPostPush(t *testing.T) {
	got := make(chan hint, 4)
	r, err := Listen(t.Context(), func(_ context.Context, repo, branch string) { got <- hint{repo, branch} })
	if errors.Is(err, ErrUnsupported) {
		t.Skip("private native hook FIFO not supported on this OS")
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	if runtime.GOOS != "windows" {
		for path, want := range map[string]os.FileMode{filepath.Dir(r.Path): 0700, r.Path: 0600} {
			st, err := os.Stat(path)
			if err != nil || st.Mode().Perm() != want {
				t.Fatalf("unexpected IPC mode: %v %v", st, err)
			}
		}
	}
	bad := []string{strings.Repeat("x", frameSize), repoID + branchID + "extra", repoID, strings.ToUpper(repoID) + branchID}
	for _, frame := range bad {
		if err := writeFrame(r.Path, []byte(frame+"\n")); err != nil {
			t.Fatal(err)
		}
	}
	if Send([]string{r.Path, repoID, "{branch}"}) == nil {
		t.Fatal("accepted noncanonical ID")
	}
	select {
	case <-got:
		t.Fatal("malformed frame dispatched")
	case <-time.After(2 * coalesce):
	}
	for range 5 {
		if err := Send([]string{r.Path, repoID, branchID}); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case e := <-got:
		if e != (hint{repoID, branchID}) {
			t.Fatal(e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no valid notification")
	}
	select {
	case <-got:
		t.Fatal("duplicate callback for a burst")
	case <-time.After(2 * coalesce):
	}
}

func TestHelperRejectsUnexpectedDestinations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ordinary")
	if err := os.WriteFile(path, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := Send([]string{path, repoID, branchID}); err == nil {
		t.Fatal("accepted non-FIFO")
	}
	b, err := os.ReadFile(path)
	if err != nil || string(b) != "keep" {
		t.Fatal("file changed", err)
	}
	if runtime.GOOS != "linux" {
		return
	}
	r, err := Listen(t.Context(), func(context.Context, string, string) {})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(r.Path, link); err != nil {
		t.Fatal(err)
	}
	if Send([]string{link, repoID, branchID}) == nil {
		t.Fatal("followed symlink")
	}
	if err := os.Chmod(r.Path, 0644); err != nil {
		t.Fatal(err)
	}
	if Send([]string{r.Path, repoID, branchID}) == nil {
		t.Fatal("accepted unsafe FIFO mode")
	}
}

func TestClosedPipeDoesNotRetryOrPersist(t *testing.T) {
	r, err := Listen(t.Context(), func(context.Context, string, string) {})
	if errors.Is(err, ErrUnsupported) {
		t.Skip("private native hook FIFO not supported on this OS")
	}
	if err != nil {
		t.Fatal(err)
	}
	r.Close()
	if _, err := os.Stat(filepath.Dir(r.Path)); !os.IsNotExist(err) {
		t.Fatal("private directory not removed")
	}
	if Send([]string{r.Path, repoID, branchID}) == nil {
		t.Fatal("sent to missing receiver")
	}
}

func TestFullPipeDropsPromptly(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("Linux FIFO")
	}
	path := filepath.Join(t.TempDir(), "notify")
	file, err := openPipe(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	done := make(chan bool, 1)
	go func() {
		for range 100000 {
			if Send([]string{path, repoID, branchID}) != nil {
				done <- true
				return
			}
		}
		done <- false
	}()
	select {
	case dropped := <-done:
		if !dropped {
			t.Fatal("overload was not bounded")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("local notifier stalled waiting on an overloaded reader")
	}
}
