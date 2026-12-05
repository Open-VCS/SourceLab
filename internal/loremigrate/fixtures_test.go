package loremigrate

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Synthetic repository ids used by tests that must not depend on local,
// gitignored fixtures. The values only need the shapes the package validates.
const (
	syntheticFlatStorageID   = "11111111-2222-4333-8444-555555555555"
	syntheticFlatRepoID      = "11111111222243338444555555555555"
	syntheticNestedStorageID = "66666666-7777-4888-9999-aaaaaaaaaaaa"
	syntheticNestedRepoID    = "66666666777748889999aaaaaaaaaaaa"
)

// Short names used by tests that only need a valid flat repository.
const (
	flatStorageID = syntheticFlatStorageID
	flatRepoID    = syntheticFlatRepoID
)

// writeSyntheticRepository creates a minimal but structurally valid Lore
// repository in a temporary test root. It deliberately does not read any
// checked-in or gitignored fixture.
func writeSyntheticRepository(
	t *testing.T,
	root, storageID, repositoryID, remoteURL string,
	standalone bool,
) string {
	t.Helper()

	if !validStorageID(storageID) {
		t.Fatalf("synthetic storage id %q is not a dashed UUID", storageID)
	}
	id, err := hex.DecodeString(repositoryID)
	if err != nil || len(id) != 16 {
		t.Fatalf("synthetic repository id %q is not 32 hex characters", repositoryID)
	}

	directory := filepath.Join(root, storageID)
	loreDir := filepath.Join(directory, ".lore")
	if err := os.MkdirAll(loreDir, 0o755); err != nil {
		t.Fatalf("create synthetic repository: %v", err)
	}
	if err := os.WriteFile(filepath.Join(loreDir, "id"), id, 0o600); err != nil {
		t.Fatalf("write synthetic .lore/id: %v", err)
	}
	instance := make([]byte, 16)
	copy(instance, id)
	instance[0]++
	if err := os.WriteFile(filepath.Join(loreDir, "instance"), instance, 0o600); err != nil {
		t.Fatalf("write synthetic .lore/instance: %v", err)
	}
	config := fmt.Sprintf("remote_url = %q\n", remoteURL)
	if err := os.WriteFile(filepath.Join(loreDir, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatalf("write synthetic .lore/config.toml: %v", err)
	}

	if standalone {
		for _, name := range []string{
			filepath.Join("immutable", "index"),
			filepath.Join("mutable", "index"),
		} {
			if err := os.MkdirAll(filepath.Join(loreDir, name), 0o755); err != nil {
				t.Fatalf("create synthetic store %s: %v", name, err)
			}
		}
		for _, name := range []string{
			filepath.Join("immutable", "lock"),
			filepath.Join("mutable", "lock"),
			filepath.Join("immutable", "index", ".keep"),
			filepath.Join("mutable", "index", ".keep"),
		} {
			if err := os.WriteFile(filepath.Join(loreDir, name), nil, 0o600); err != nil {
				t.Fatalf("write synthetic store file %s: %v", name, err)
			}
		}
	}

	return directory
}

// syntheticFlatRoot creates the Rust CLI layout in a temp directory:
// <root>/<storage-id>/.lore.
func syntheticFlatRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeSyntheticRepository(t, root, syntheticFlatStorageID, syntheticFlatRepoID, "", true)
	return root
}

// syntheticNestedRoot creates the Rust in-process layout in a temp directory:
// a repository under repos/ plus shared immutable and mutable stores.
func syntheticNestedRoot(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeSyntheticRepository(t, filepath.Join(root, "repos"),
		syntheticNestedStorageID, syntheticNestedRepoID, "lore://local/sourcelab", true)
	for _, name := range []string{
		filepath.Join("immutable", "immutable", "index"),
		filepath.Join("mutable", "mutable", "index"),
	} {
		directory := filepath.Join(root, name)
		if err := os.MkdirAll(directory, 0o755); err != nil {
			t.Fatalf("create synthetic shared store %s: %v", name, err)
		}
		if err := os.WriteFile(filepath.Join(directory, ".keep"), nil, 0o600); err != nil {
			t.Fatalf("write synthetic shared store marker %s: %v", name, err)
		}
	}
	return root
}

// requireRealData gates tests that read the checked-out, gitignored .data
// fixture. Set LOREMIGRATE_REAL_DATA=1 to opt in.
func requireRealData(t *testing.T) (loreRoot, databasePath string) {
	t.Helper()
	if os.Getenv("LOREMIGRATE_REAL_DATA") != "1" {
		t.Skip("set LOREMIGRATE_REAL_DATA=1 to run tests against .data")
	}
	loreRoot = filepath.Join("..", "..", ".data", "lore")
	databasePath = filepath.Join("..", "..", ".data", "sourcelab.db")
	if _, err := os.Stat(loreRoot); err != nil {
		t.Skipf("real Rust-era Lore data not present: %v", err)
	}
	if _, err := os.Stat(databasePath); err != nil {
		t.Skipf("real Rust-era database not present: %v", err)
	}
	return loreRoot, databasePath
}
