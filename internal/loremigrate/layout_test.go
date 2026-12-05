package loremigrate

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInspectFlatLayout(t *testing.T) {
	inventory, err := Inspect(syntheticFlatRoot(t))
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}

	if inventory.Layout != LayoutFlat {
		t.Fatalf("layout = %q, want %q", inventory.Layout, LayoutFlat)
	}
	if len(inventory.Repositories) != 1 {
		t.Fatalf("repositories = %d, want 1", len(inventory.Repositories))
	}
	repository := inventory.Repositories[0]
	if repository.StorageID != flatStorageID {
		t.Errorf("storage id = %q, want %q", repository.StorageID, flatStorageID)
	}
	if repository.RepositoryID != flatRepoID {
		t.Errorf("repository id = %q, want %q", repository.RepositoryID, flatRepoID)
	}
	if !repository.Standalone {
		t.Error("synthetic flat repository has its own stores and should be standalone")
	}
	if repository.RemoteURL != "" {
		t.Errorf("remote url = %q, want empty", repository.RemoteURL)
	}
	if len(inventory.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", inventory.Warnings)
	}
}

func TestInspectNestedLayout(t *testing.T) {
	root := syntheticNestedRoot(t)
	inventory, err := Inspect(root)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}

	if inventory.Layout != LayoutNested {
		t.Fatalf("layout = %q, want %q", inventory.Layout, LayoutNested)
	}
	if len(inventory.Repositories) != 1 {
		t.Fatalf("repositories = %d, want 1", len(inventory.Repositories))
	}
	repository := inventory.Repositories[0]
	if repository.StorageID != syntheticNestedStorageID {
		t.Errorf("storage id = %q, want %q", repository.StorageID, syntheticNestedStorageID)
	}
	if repository.RepositoryID != syntheticNestedRepoID {
		t.Errorf("repository id = %q, want %q", repository.RepositoryID, syntheticNestedRepoID)
	}
	if !repository.Standalone {
		t.Error("synthetic nested repository has its own stores and should be standalone")
	}
	if repository.RemoteURL != "lore://local/sourcelab" {
		t.Errorf("remote url = %q, want lore://local/sourcelab", repository.RemoteURL)
	}
	if inventory.ImmutableStore != filepath.Join(root, "immutable") {
		t.Errorf("immutable store = %q, want %q", inventory.ImmutableStore, filepath.Join(root, "immutable"))
	}
	if inventory.MutableStore != filepath.Join(root, "mutable") {
		t.Errorf("mutable store = %q, want %q", inventory.MutableStore, filepath.Join(root, "mutable"))
	}
	if len(inventory.Warnings) == 0 {
		t.Error("nested layout with shared stores should warn that they are left untouched")
	}
}

func TestInspectEmptyRoot(t *testing.T) {
	inventory, err := Inspect(t.TempDir())
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if inventory.Layout != LayoutEmpty {
		t.Fatalf("layout = %q, want %q", inventory.Layout, LayoutEmpty)
	}
	if len(inventory.Repositories) != 0 {
		t.Fatalf("repositories = %d, want 0", len(inventory.Repositories))
	}
}

func TestInspectMixedLayoutWarns(t *testing.T) {
	root := t.TempDir()
	writeSyntheticRepository(t, root, syntheticFlatStorageID, syntheticFlatRepoID, "", true)
	writeSyntheticRepository(t, filepath.Join(root, "repos"),
		syntheticNestedStorageID, syntheticNestedRepoID, "", true)

	inventory, err := Inspect(root)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if inventory.Layout != LayoutMixed {
		t.Fatalf("layout = %q, want %q", inventory.Layout, LayoutMixed)
	}
	if len(inventory.Warnings) == 0 {
		t.Error("mixed layout should warn")
	}
}

func TestInspectRejectsRepositoryDirectory(t *testing.T) {
	repository := filepath.Join(syntheticFlatRoot(t), flatStorageID)
	if _, err := Inspect(repository); err == nil {
		t.Fatal("Inspect accepted a repository directory as a data root")
	}
}

func TestInspectRejectsNonDirectory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Inspect(path); err == nil {
		t.Fatal("Inspect accepted a regular file")
	}
}
