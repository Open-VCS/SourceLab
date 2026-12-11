package persistfile

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplacePreservesOldInodeAndSetsModeBeforePublication(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.key")
	if err := os.WriteFile(path, []byte("old"), 0o400); err != nil {
		t.Fatal(err)
	}
	old, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if err := Replace(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 3)
	if _, err := old.Read(data); err != nil || string(data) != "old" {
		t.Fatalf("previous inode was changed: %q, %v", data, err)
	}
	now, err := os.ReadFile(path)
	if err != nil || string(now) != "new" {
		t.Fatalf("replacement content: %q, %v", now, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("replacement permissions: %v, %v", info, err)
	}
}
