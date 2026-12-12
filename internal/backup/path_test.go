package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSanitizeArchivePath(t *testing.T) {
	valid := []string{
		"manifest.json",
		"database/versionlab.db",
		"repositories/repo-id/objects/ab/cd",
		"lore-data/config.toml",
	}
	for _, name := range valid {
		if got, err := SanitizeArchivePath(name); err != nil || got != name {
			t.Errorf("SanitizeArchivePath(%q) = %q, %v", name, got, err)
		}
	}
	if got, err := SanitizeArchivePath("repositories/"); err != nil || got != "repositories" {
		t.Errorf("trailing slash = %q, %v", got, err)
	}

	invalid := []string{
		"",
		"/etc/passwd",
		"../escape",
		"repositories/../../escape",
		"./repositories/x",
		"repositories//x",
		"repositories\\x",
		".",
		"..",
		"a\x00b",
	}
	for _, name := range invalid {
		if _, err := SanitizeArchivePath(name); err == nil {
			t.Errorf("SanitizeArchivePath(%q) accepted, want error", name)
		}
	}
}

func TestSafeJoin(t *testing.T) {
	base := t.TempDir()
	got, err := safeJoin(base, "repositories/x")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(base, "repositories", "x")
	if got != want {
		t.Fatalf("safeJoin = %q, want %q", got, want)
	}
	if _, err := safeJoin(base, "../escape"); err == nil {
		t.Fatal("safeJoin accepted traversal")
	}
}

func TestValidateSymlinkTarget(t *testing.T) {
	valid := []struct {
		entry  string
		target string
	}{
		{"repositories/a/link", "target"},
		{"repositories/a/link", "sub/target"},
		{"repositories/link", "a/b"},
	}
	for _, test := range valid {
		if err := validateSymlinkTarget(test.entry, test.target); err != nil {
			t.Errorf("validateSymlinkTarget(%q, %q) = %v", test.entry, test.target, err)
		}
	}
	invalid := []struct {
		entry  string
		target string
	}{
		{"repositories/a/link", "/etc/passwd"},
		{"repositories/a/link", "../../escape"},
		{"repositories/link", "../escape"},
		{"repositories/link", ""},
		{"repositories/link", "a\\b"},
	}
	for _, test := range invalid {
		if err := validateSymlinkTarget(test.entry, test.target); err == nil {
			t.Errorf("validateSymlinkTarget(%q, %q) accepted, want error", test.entry, test.target)
		}
	}
}

func TestEnsureNoSymlinkParents(t *testing.T) {
	base := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(base, "repositories")); err != nil {
		t.Fatal(err)
	}
	err := ensureNoSymlinkParents(base, "repositories/x")
	if err == nil || !strings.Contains(err.Error(), "symlinked") {
		t.Fatalf("error = %v, want symlink rejection", err)
	}
}
