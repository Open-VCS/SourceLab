package brandmigration

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPreferExistingLegacyPath(t *testing.T) {
	dir := t.TempDir()
	legacy, current := filepath.Join(dir, "old"), filepath.Join(dir, "new")
	if got := PreferExistingLegacyPath(current, legacy); got != current {
		t.Fatalf("fresh path = %q; want %q", got, current)
	}
	if err := os.WriteFile(legacy, []byte("old state"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := PreferExistingLegacyPath(current, legacy); got != legacy {
		t.Fatalf("existing path = %q; want %q", got, legacy)
	}
	if err := os.WriteFile(current, []byte("new state"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := PreferExistingLegacyPath(current, legacy); got != current {
		t.Fatalf("canonical path = %q; want %q", got, current)
	}
}
