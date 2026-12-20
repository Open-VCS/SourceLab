package instanceconfig

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestBackupRootDefaultsBeforeReadingTOML(t *testing.T) {
	opts := Options{ReadOnly: true, Getenv: func(string) (string, bool) { return "", false }}
	dir := t.TempDir()
	path := filepath.Join(dir, "sourcelab.toml")
	m, err := Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	want := "/backups"
	if runtime.GOOS == "windows" {
		want = filepath.Join(dir, "backups")
	}
	if got := m.Value("backups.storage_root"); got != want {
		t.Fatalf("backup default = %v, want %q", got, want)
	}
	override := filepath.Join(dir, "operator-selected")
	if err := os.WriteFile(path, []byte(fmt.Sprintf("[backups]\nstorage_root = %q\n", override)), 0600); err != nil {
		t.Fatal(err)
	}
	m, err = Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	if got := m.Value("backups.storage_root"); got != override {
		t.Fatalf("backup root override = %v", got)
	}
	for _, root := range []string{"relative", filepath.VolumeName(dir) + string(filepath.Separator)} {
		if err := os.WriteFile(path, []byte(fmt.Sprintf("[backups]\nstorage_root = %q\n", root)), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path, opts); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid root %q was not rejected: %v", root, err)
		}
	}
}
