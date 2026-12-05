package loremigrate

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMigrateFlatLayout(t *testing.T) {
	ctx := context.Background()
	source := syntheticFlatRoot(t)
	sourceRepository := filepath.Join(source, flatStorageID)
	before, err := digestTree(ctx, sourceRepository)
	if err != nil {
		t.Fatalf("digest source: %v", err)
	}

	parent := t.TempDir()
	destination := filepath.Join(parent, "go-repos")
	metadata := &Metadata{
		Ledger:          []string{"m20260721_000001_create_app_metadata"},
		AppMetadataKeys: []string{"instance"},
		SchemaVersions:  []string{"1"},
		Repositories: []ExpectedRepository{{
			ID:                "repo-1",
			StorageID:         flatStorageID,
			LoreRepositoryID:  flatRepoID,
			ProvisioningState: "active",
		}},
	}

	result, err := Migrate(ctx, Options{
		Source:      source,
		Destination: destination,
		Expected:    metadata.Repositories,
		Metadata:    metadata,
	})
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}

	if result.Layout != LayoutFlat {
		t.Errorf("layout = %q, want %q", result.Layout, LayoutFlat)
	}
	if len(result.Repositories) != 1 {
		t.Fatalf("migrated repositories = %d, want 1", len(result.Repositories))
	}
	if result.Repositories[0].Digest != before {
		t.Errorf("migrated digest = %q, want %q", result.Repositories[0].Digest, before)
	}

	copiedID, err := readRepositoryID(filepath.Join(destination, flatStorageID, ".lore"))
	if err != nil {
		t.Fatalf("read copied id: %v", err)
	}
	if copiedID != flatRepoID {
		t.Errorf("copied id = %q, want %q", copiedID, flatRepoID)
	}

	after, err := digestTree(ctx, sourceRepository)
	if err != nil {
		t.Fatalf("digest source after: %v", err)
	}
	if after != before {
		t.Error("migration modified the source repository")
	}

	if result.ManifestPath == "" {
		t.Fatal("manifest path is empty")
	}
	data, err := os.ReadFile(result.ManifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatalf("decode manifest: %v", err)
	}
	if manifest.SchemaVersion != 1 {
		t.Errorf("manifest schema version = %d, want 1", manifest.SchemaVersion)
	}
	if manifest.Layout != LayoutFlat {
		t.Errorf("manifest layout = %q, want %q", manifest.Layout, LayoutFlat)
	}
	if len(manifest.Repositories) != 1 ||
		manifest.Repositories[0].RepositoryID != flatRepoID {
		t.Errorf("manifest repositories = %+v", manifest.Repositories)
	}
	if manifest.Metadata.RepositoryCount != 1 {
		t.Errorf("manifest repository count = %d, want 1", manifest.Metadata.RepositoryCount)
	}

	assertNoStagingLeftovers(t, parent, filepath.Base(destination))
}

func TestMigrateNestedLayout(t *testing.T) {
	ctx := context.Background()
	source := syntheticNestedRoot(t)

	destination := filepath.Join(t.TempDir(), "go-repos")
	result, err := Migrate(ctx, Options{
		Source:      source,
		Destination: destination,
		Expected: []ExpectedRepository{{
			ID:                "repo-1",
			StorageID:         syntheticNestedStorageID,
			LoreRepositoryID:  syntheticNestedRepoID,
			ProvisioningState: "active",
		}},
	})
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if result.Layout != LayoutNested {
		t.Errorf("layout = %q, want %q", result.Layout, LayoutNested)
	}
	if _, err := os.Stat(filepath.Join(destination, syntheticNestedStorageID, ".lore", "immutable")); err != nil {
		t.Errorf("nested repository was not copied flat: %v", err)
	}
	if _, err := os.Stat(filepath.Join(destination, "repos")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("destination unexpectedly contains nested repos/ directory")
	}
}

func TestMigrateAllRepositoriesWithoutExpectedRows(t *testing.T) {
	source := syntheticFlatRoot(t)
	destination := filepath.Join(t.TempDir(), "go-repos")

	result, err := Migrate(context.Background(), Options{Source: source, Destination: destination})
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if len(result.Repositories) != 1 || result.Repositories[0].StorageID != flatStorageID {
		t.Fatalf("repositories = %+v", result.Repositories)
	}
}

func TestMigrateRefusesExistingDestination(t *testing.T) {
	source := syntheticFlatRoot(t)
	destination := t.TempDir()

	_, err := Migrate(context.Background(), Options{Source: source, Destination: destination})
	if !errors.Is(err, ErrDestinationExists) {
		t.Fatalf("Migrate error = %v, want ErrDestinationExists", err)
	}
}

func TestMigrateRefusesDestinationInsideSource(t *testing.T) {
	source := syntheticFlatRoot(t)
	destination := filepath.Join(source, "new-root")

	_, err := Migrate(context.Background(), Options{Source: source, Destination: destination})
	if err == nil || !strings.Contains(err.Error(), "outside") {
		t.Fatalf("Migrate error = %v, want outside-source refusal", err)
	}
	if _, statErr := os.Stat(destination); !errors.Is(statErr, os.ErrNotExist) {
		t.Error("destination was created despite refusal")
	}
}

func TestMigrateRefusesNonStandaloneRepository(t *testing.T) {
	source := t.TempDir()
	repository := filepath.Join(source, flatStorageID)
	loreDir := filepath.Join(repository, ".lore")
	if err := os.MkdirAll(loreDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(loreDir, "id"), make([]byte, 16), 0o600); err != nil {
		t.Fatal(err)
	}

	inventory, err := Inspect(source)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if len(inventory.Repositories) != 1 || inventory.Repositories[0].Standalone {
		t.Fatalf("repository should be discovered as non-standalone: %+v", inventory.Repositories)
	}

	_, err = Migrate(context.Background(), Options{
		Source:      source,
		Destination: filepath.Join(t.TempDir(), "go-repos"),
	})
	if !errors.Is(err, ErrUnsupportedLayout) {
		t.Fatalf("Migrate error = %v, want ErrUnsupportedLayout", err)
	}
}

func TestMigrateMissingExpectedRepository(t *testing.T) {
	source := syntheticFlatRoot(t)

	_, err := Migrate(context.Background(), Options{
		Source:      source,
		Destination: filepath.Join(t.TempDir(), "go-repos"),
		Expected: []ExpectedRepository{{
			ID:        "missing",
			StorageID: "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee",
		}},
	})
	if !errors.Is(err, ErrMetadataMismatch) {
		t.Fatalf("Migrate error = %v, want ErrMetadataMismatch", err)
	}
}

func TestMigrateRefusesSymlinkInRepository(t *testing.T) {
	source := syntheticFlatRoot(t)
	link := filepath.Join(source, flatStorageID, "linked")
	if err := os.Symlink("target", link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	_, err := Migrate(context.Background(), Options{
		Source:      source,
		Destination: filepath.Join(t.TempDir(), "go-repos"),
	})
	if err == nil || !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("Migrate error = %v, want symbolic-link refusal", err)
	}
}

// TestMigrateRealRustDataRootWhenPresent exercises the checked-out Rust-era
// fixture under .data/lore. It is skipped in clean checkouts, where that
// ignored directory does not exist.
func TestMigrateRealRustDataRootWhenPresent(t *testing.T) {
	source, _ := requireRealData(t)

	inventory, err := Inspect(source)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if inventory.Layout != LayoutNested {
		t.Fatalf("layout = %q, want %q", inventory.Layout, LayoutNested)
	}
	if len(inventory.Repositories) < 6 {
		t.Fatalf("repositories = %d, want at least 6", len(inventory.Repositories))
	}

	destination := filepath.Join(t.TempDir(), "go-repos")
	result, err := Migrate(context.Background(), Options{
		Source:      source,
		Destination: destination,
	})
	if err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	if len(result.Repositories) != len(inventory.Repositories) {
		t.Fatalf("migrated %d repositories, want %d",
			len(result.Repositories), len(inventory.Repositories))
	}
	for _, repository := range result.Repositories {
		id, err := readRepositoryID(filepath.Join(destination, repository.StorageID, ".lore"))
		if err != nil {
			t.Fatalf("read copied %s: %v", repository.StorageID, err)
		}
		if id != repository.RepositoryID {
			t.Errorf("copied %s id = %q, want %q", repository.StorageID, id, repository.RepositoryID)
		}
	}
}

// TestCheckRealApplicationMetadataWhenPresent reads the checked-out SQLite
// database read-only and confirms its rows agree with .data/lore.
func TestCheckRealApplicationMetadataWhenPresent(t *testing.T) {
	source, databasePath := requireRealData(t)

	db, err := sql.Open("sqlite", "file:"+databasePath+"?mode=ro")
	if err != nil {
		t.Fatalf("open real database: %v", err)
	}
	defer db.Close()

	metadata, err := ReadMetadata(context.Background(), db)
	if err != nil {
		t.Fatalf("ReadMetadata: %v", err)
	}
	inventory, err := Inspect(source)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}

	report := Check(inventory, metadata)
	if !report.Supported {
		t.Fatalf("real application metadata is not supported by repository data: %+v", report.Issues)
	}
	if report.ExpectedCount == 0 {
		t.Fatal("real database has no repository rows")
	}
}

func assertNoStagingLeftovers(t *testing.T, parent, base string) {
	t.Helper()
	entries, err := os.ReadDir(parent)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "."+base+".partial-") {
			t.Errorf("staging directory left behind: %s", entry.Name())
		}
	}
}
