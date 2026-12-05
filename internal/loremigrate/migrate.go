package loremigrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var (
	// ErrUnsupportedLayout means the source is not a flat or nested Lore data
	// root, or a selected repository is not self-contained.
	ErrUnsupportedLayout = errors.New("loremigrate: unsupported legacy Lore layout")
	// ErrDestinationExists means the destination already exists. Migration
	// never overwrites existing repository data.
	ErrDestinationExists = errors.New("loremigrate: destination already exists")
	// ErrMetadataMismatch means application rows and physical repositories do
	// not describe the same repository set.
	ErrMetadataMismatch = errors.New("loremigrate: application metadata does not match physical repositories")
)

// Options configures a Lore data migration.
type Options struct {
	// Source is the Rust-era data root: either the flat repository root or
	// the in-process root that contains repos/, immutable/ and mutable/.
	Source string
	// Destination must not exist. Repositories are written as
	// <Destination>/<storage-uuid>/.lore, the layout the Go backend uses.
	Destination string
	// Expected optionally limits migration to the repositories recorded in
	// application metadata. When empty, every discovered repository is copied.
	Expected []ExpectedRepository
	// Metadata, when set, is summarised in the manifest without values. It is
	// never written to the database.
	Metadata *Metadata
}

// Result reports a completed migration.
type Result struct {
	Layout       Layout
	Repositories []MigratedRepository
	ManifestPath string
}

// MigratedRepository describes one repository copied by Migrate.
type MigratedRepository struct {
	StorageID    string
	RepositoryID string
	RemoteURL    string
	SourcePath   string
	Digest       string
}

// Manifest is the JSON record written into the destination. It contains no
// application metadata values, only names and Ledger versions.
type Manifest struct {
	SchemaVersion int                  `json:"schema_version"`
	GeneratedAt   string               `json:"generated_at"`
	Source        string               `json:"source"`
	Destination   string               `json:"destination"`
	Layout        Layout               `json:"layout"`
	Repositories  []ManifestRepository `json:"repositories"`
	Metadata      ManifestMetadata     `json:"application_metadata"`
}

// ManifestRepository records one copied repository and its verified digest.
type ManifestRepository struct {
	StorageID    string `json:"storage_id"`
	RepositoryID string `json:"repository_id"`
	RemoteURL    string `json:"remote_url,omitempty"`
	SourcePath   string `json:"source_path"`
	Digest       string `json:"sha256"`
}

// ManifestMetadata records the application metadata that accompanies the
// copied repositories. Values are deliberately excluded.
type ManifestMetadata struct {
	Ledger          []string `json:"ledger"`
	AppMetadataKeys []string `json:"app_metadata_keys"`
	SchemaVersions  []string `json:"schema_versions"`
	RepositoryCount int      `json:"repository_count"`
}

// Migrate copies a Rust-era Lore data root into a new destination without
// touching the source. It writes to a sibling staging directory, verifies the
// SHA-256 digest of every copied repository against the source, writes a
// manifest, and only then renames the staging directory into place.
func Migrate(ctx context.Context, options Options) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	inventory, err := Inspect(options.Source)
	if err != nil {
		return Result{}, err
	}
	if inventory.Layout != LayoutFlat && inventory.Layout != LayoutNested {
		return Result{}, fmt.Errorf("%w: %s", ErrUnsupportedLayout, inventory.Layout)
	}

	selected, err := selectRepositories(inventory, options.Expected, true)
	if err != nil {
		return Result{}, err
	}
	if len(selected) == 0 {
		return Result{}, fmt.Errorf("%w: no repositories to migrate", ErrMetadataMismatch)
	}

	source, destination, err := resolvePaths(options.Source, options.Destination)
	if err != nil {
		return Result{}, err
	}
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return Result{}, fmt.Errorf("loremigrate: create destination parent: %w", err)
	}

	staging, err := os.MkdirTemp(parent, "."+filepath.Base(destination)+".partial-")
	if err != nil {
		return Result{}, fmt.Errorf("loremigrate: create staging directory: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_ = os.RemoveAll(staging)
		}
	}()

	result := Result{Layout: inventory.Layout}
	manifest := Manifest{
		SchemaVersion: 1,
		GeneratedAt:   time.Now().UTC().Format(time.RFC3339),
		Source:        source,
		Destination:   destination,
		Layout:        inventory.Layout,
	}
	if options.Metadata != nil {
		manifest.Metadata = ManifestMetadata{
			Ledger:          append([]string(nil), options.Metadata.Ledger...),
			AppMetadataKeys: append([]string(nil), options.Metadata.AppMetadataKeys...),
			SchemaVersions:  append([]string(nil), options.Metadata.SchemaVersions...),
			RepositoryCount: len(options.Metadata.Repositories),
		}
	}

	for _, repository := range selected {
		if err := ctx.Err(); err != nil {
			return Result{}, err
		}

		sourceRepository := filepath.Join(source, filepath.FromSlash(repository.RelativePath))
		destinationRepository := filepath.Join(staging, repository.StorageID)

		sourceDigest, err := digestTree(ctx, sourceRepository)
		if err != nil {
			return Result{}, fmt.Errorf("loremigrate: digest %s: %w", repository.RelativePath, err)
		}
		if err := copyTree(ctx, sourceRepository, destinationRepository); err != nil {
			return Result{}, fmt.Errorf("loremigrate: copy %s: %w", repository.RelativePath, err)
		}

		copiedID, err := readRepositoryID(filepath.Join(destinationRepository, ".lore"))
		if err != nil {
			return Result{}, fmt.Errorf("loremigrate: verify copied repository %s: %w",
				repository.StorageID, err)
		}
		if copiedID != repository.RepositoryID {
			return Result{}, fmt.Errorf("loremigrate: copied repository %s has id %s, want %s",
				repository.StorageID, copiedID, repository.RepositoryID)
		}
		destinationDigest, err := digestTree(ctx, destinationRepository)
		if err != nil {
			return Result{}, fmt.Errorf("loremigrate: digest copied %s: %w", repository.StorageID, err)
		}
		if destinationDigest != sourceDigest {
			return Result{}, fmt.Errorf("loremigrate: copied repository %s does not match source",
				repository.StorageID)
		}

		migrated := MigratedRepository{
			StorageID:    repository.StorageID,
			RepositoryID: repository.RepositoryID,
			RemoteURL:    repository.RemoteURL,
			SourcePath:   repository.RelativePath,
			Digest:       sourceDigest,
		}
		result.Repositories = append(result.Repositories, migrated)
		manifest.Repositories = append(manifest.Repositories, ManifestRepository{
			StorageID:    repository.StorageID,
			RepositoryID: repository.RepositoryID,
			RemoteURL:    repository.RemoteURL,
			SourcePath:   repository.RelativePath,
			Digest:       sourceDigest,
		})
	}

	manifestPath := filepath.Join(staging, "lore-migration.json")
	if err := writeManifest(manifestPath, manifest); err != nil {
		return Result{}, err
	}
	_ = os.Chmod(staging, 0o755)

	if _, err := os.Lstat(destination); err == nil {
		return Result{}, fmt.Errorf("%w: %s", ErrDestinationExists, destination)
	} else if !errors.Is(err, os.ErrNotExist) {
		return Result{}, fmt.Errorf("loremigrate: inspect destination: %w", err)
	}
	if err := os.Rename(staging, destination); err != nil {
		return Result{}, fmt.Errorf("loremigrate: commit destination: %w", err)
	}
	committed = true
	syncDirectory(parent)

	result.ManifestPath = filepath.Join(destination, filepath.Base(manifestPath))
	return result, nil
}

func selectRepositories(inventory Inventory, expected []ExpectedRepository, requireStandalone bool) ([]Repository, error) {
	if len(expected) == 0 {
		for _, repository := range inventory.Repositories {
			if err := validateMigratable(repository, requireStandalone); err != nil {
				return nil, err
			}
		}
		return inventory.Repositories, nil
	}

	physical := make(map[string]Repository, len(inventory.Repositories))
	for _, repository := range inventory.Repositories {
		physical[strings.ToLower(repository.StorageID)] = repository
	}

	selected := make([]Repository, 0, len(expected))
	seen := make(map[string]struct{}, len(expected))
	var missing []string
	for _, wanted := range expected {
		key := strings.ToLower(strings.TrimSpace(wanted.StorageID))
		if key == "" {
			return nil, fmt.Errorf("%w: repository %s has an empty storage_id",
				ErrMetadataMismatch, wanted.ID)
		}
		if _, ok := seen[key]; ok {
			return nil, fmt.Errorf("%w: storage id %s is recorded more than once",
				ErrMetadataMismatch, wanted.StorageID)
		}
		seen[key] = struct{}{}

		repository, ok := physical[key]
		if !ok {
			missing = append(missing, wanted.StorageID)
			continue
		}
		recorded := NormalizeRepositoryID(wanted.LoreRepositoryID)
		switch {
		case recorded == "" && wanted.ProvisioningState == "active":
			return nil, fmt.Errorf("%w: active repository %s has no lore_repository_id",
				ErrMetadataMismatch, wanted.ID)
		case recorded != "" && !validRepositoryID(recorded):
			return nil, fmt.Errorf("%w: repository %s has malformed lore_repository_id %q",
				ErrMetadataMismatch, wanted.ID, wanted.LoreRepositoryID)
		case recorded != "" && recorded != NormalizeRepositoryID(repository.RepositoryID):
			return nil, fmt.Errorf("%w: repository %s records Lore id %s but %s contains %s",
				ErrMetadataMismatch, wanted.ID, recorded, repository.RelativePath, repository.RepositoryID)
		}
		if err := validateMigratable(repository, requireStandalone); err != nil {
			return nil, err
		}
		selected = append(selected, repository)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%w: missing storage ids: %s",
			ErrMetadataMismatch, strings.Join(missing, ", "))
	}
	return selected, nil
}

func validateMigratable(repository Repository) error {
	if !validStorageID(repository.StorageID) {
		return fmt.Errorf("%w: %s is not a dashed UUID storage id",
			ErrUnsupportedLayout, repository.RelativePath)
	}
	if !validRepositoryID(repository.RepositoryID) {
		return fmt.Errorf("%w: %s has no valid .lore/id",
			ErrUnsupportedLayout, repository.RelativePath)
	}
	if !repository.Standalone {
		return fmt.Errorf("%w: %s has no local immutable/mutable store; "+
			"its content may live in the legacy shared stores",
			ErrUnsupportedLayout, repository.RelativePath)
	}
	return nil
}

func resolvePaths(source, destination string) (string, string, error) {
	if strings.TrimSpace(destination) == "" {
		return "", "", fmt.Errorf("loremigrate: destination is required")
	}
	sourcePath, err := filepath.Abs(source)
	if err != nil {
		return "", "", fmt.Errorf("loremigrate: resolve source: %w", err)
	}
	destinationPath, err := filepath.Abs(destination)
	if err != nil {
		return "", "", fmt.Errorf("loremigrate: resolve destination: %w", err)
	}
	sourcePath = filepath.Clean(sourcePath)
	destinationPath = filepath.Clean(destinationPath)

	switch {
	case sourcePath == destinationPath:
		return "", "", fmt.Errorf("loremigrate: destination must differ from source")
	case within(sourcePath, destinationPath):
		return "", "", fmt.Errorf("loremigrate: destination must be outside the source root")
	case within(destinationPath, sourcePath):
		return "", "", fmt.Errorf("loremigrate: source must not be inside the destination")
	}

	if _, err := os.Lstat(destinationPath); err == nil {
		return "", "", fmt.Errorf("%w: %s", ErrDestinationExists, destinationPath)
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", fmt.Errorf("loremigrate: inspect destination: %w", err)
	}

	return sourcePath, destinationPath, nil
}

func within(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return relative != "." && relative != ".." &&
		!strings.HasPrefix(relative, ".."+string(os.PathSeparator))
}

func copyTree(ctx context.Context, source, destination string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(source)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("symbolic link %s is not supported in repository data", source)
	}

	if info.IsDir() {
		if err := os.MkdirAll(destination, info.Mode().Perm()|0o700); err != nil {
			return err
		}
		entries, err := os.ReadDir(source)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := copyTree(ctx, filepath.Join(source, entry.Name()),
				filepath.Join(destination, entry.Name())); err != nil {
				return err
			}
		}
		if err := os.Chmod(destination, info.Mode().Perm()); err != nil {
			return err
		}
		return os.Chtimes(destination, info.ModTime(), info.ModTime())
	}

	if !info.Mode().IsRegular() {
		return fmt.Errorf("unsupported file type %s at %s", info.Mode().Type(), source)
	}

	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()

	output, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL,
		info.Mode().Perm()|0o600)
	if err != nil {
		return err
	}
	buffer := make([]byte, 64*1024)
	_, copyErr := io.CopyBuffer(output, input, buffer)
	if copyErr == nil {
		copyErr = output.Sync()
	}
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Chmod(destination, info.Mode().Perm()); err != nil {
		return err
	}
	return os.Chtimes(destination, info.ModTime(), info.ModTime())
}

func digestTree(ctx context.Context, root string) (string, error) {
	hash := sha256.New()
	var buffer []byte
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relative = filepath.ToSlash(relative)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("symbolic link %s is not supported in repository data", path)
		}
		switch {
		case info.IsDir():
			fmt.Fprintf(hash, "d\x00%s\x00%o\n", relative, info.Mode().Perm())
		case info.Mode().IsRegular():
			fmt.Fprintf(hash, "f\x00%s\x00%o\x00%d\n", relative, info.Mode().Perm(), info.Size())
			file, err := os.Open(path)
			if err != nil {
				return err
			}
			if buffer == nil {
				buffer = make([]byte, 64*1024)
			}
			_, copyErr := io.CopyBuffer(hash, file, buffer)
			closeErr := file.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return fmt.Errorf("unsupported file type %s at %s", info.Mode().Type(), path)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func writeManifest(path string, manifest Manifest) error {
	data, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return fmt.Errorf("loremigrate: encode manifest: %w", err)
	}
	data = append(data, '\n')
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("loremigrate: create manifest: %w", err)
	}
	if _, err := file.Write(data); err != nil {
		_ = file.Close()
		return fmt.Errorf("loremigrate: write manifest: %w", err)
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return fmt.Errorf("loremigrate: sync manifest: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("loremigrate: close manifest: %w", err)
	}
	return nil
}

func syncDirectory(path string) {
	directory, err := os.Open(path)
	if err != nil {
		return
	}
	_ = directory.Sync()
	_ = directory.Close()
}
