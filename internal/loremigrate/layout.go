package loremigrate

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// Layout identifies the on-disk shape of a Rust-era Lore data root.
type Layout string

const (
	// LayoutEmpty means the root exists but holds no Lore repositories.
	LayoutEmpty Layout = "empty"
	// LayoutFlat is <root>/<storage-uuid>/.lore, written by the CLI adapter.
	LayoutFlat Layout = "flat"
	// LayoutNested is <root>/repos/<storage-uuid>/.lore, written by the
	// in-process lore-lib adapter. Its shared stores live under
	// <root>/immutable and <root>/mutable.
	LayoutNested Layout = "nested"
	// LayoutMixed holds repositories in both the flat and nested shapes.
	LayoutMixed Layout = "mixed"
)

// Repository describes one repository directory found in a legacy data root.
type Repository struct {
	// StorageID is the directory name, a dashed UUID. SourceLab never derives
	// physical paths from user-controlled names, so this value is safe to use
	// as a destination directory name after validation.
	StorageID string
	// RepositoryID is the 32-character lowercase hexadecimal Lore id read from
	// .lore/id, or empty when the id file is missing or malformed.
	RepositoryID string
	// RelativePath is the repository directory relative to the data root.
	RelativePath string
	// RemoteURL is the remote_url value from .lore/config.toml, when present.
	RemoteURL string
	// Standalone reports whether the repository has its own immutable and
	// mutable stores. A nested repository without them keeps its content in
	// the shared stores and cannot be copied on its own.
	Standalone bool
}

// Inventory is a read-only description of a legacy Lore data root.
type Inventory struct {
	Root         string
	Layout       Layout
	Repositories []Repository
	// ImmutableStore and MutableStore name the shared store directories when
	// the nested in-process layout is present, even if they are empty.
	ImmutableStore string
	MutableStore   string
	// Warnings records structural surprises such as an unreadable id file.
	// They do not, by themselves, make a repository unavailable.
	Warnings []string
}

// Inspect reads root without modifying it and reports the legacy layout.
func Inspect(root string) (Inventory, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return Inventory{}, fmt.Errorf("loremigrate: resolve data root: %w", err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return Inventory{}, fmt.Errorf("loremigrate: inspect data root: %w", err)
	}
	if !info.IsDir() {
		return Inventory{}, fmt.Errorf("loremigrate: data root %q is not a directory", absolute)
	}
	if isDirectory(filepath.Join(absolute, ".lore")) {
		return Inventory{}, fmt.Errorf(
			"loremigrate: %q is a Lore repository, not a repository data root", absolute)
	}

	inventory := Inventory{Root: absolute}

	flatDirs, err := repositoryDirs(absolute)
	if err != nil {
		return Inventory{}, err
	}

	var nestedDirs []string
	reposDir := filepath.Join(absolute, "repos")
	if isDirectory(reposDir) {
		nestedDirs, err = repositoryDirs(reposDir)
		if err != nil {
			return Inventory{}, err
		}
	}

	switch {
	case len(flatDirs) > 0 && len(nestedDirs) > 0:
		inventory.Layout = LayoutMixed
		inventory.Warnings = append(inventory.Warnings,
			"data root contains both flat and nested repository layouts; migration is ambiguous")
	case len(nestedDirs) > 0:
		inventory.Layout = LayoutNested
	case len(flatDirs) > 0:
		inventory.Layout = LayoutFlat
	default:
		inventory.Layout = LayoutEmpty
	}

	for _, dir := range flatDirs {
		repository := readRepository(absolute, dir)
		inventory.Warnings = append(inventory.Warnings, repository.warnings...)
		inventory.Repositories = append(inventory.Repositories, repository.Repository)
	}
	for _, dir := range nestedDirs {
		repository := readRepository(absolute, dir)
		inventory.Warnings = append(inventory.Warnings, repository.warnings...)
		inventory.Repositories = append(inventory.Repositories, repository.Repository)
	}

	if len(inventory.Repositories) > 0 {
		sort.Slice(inventory.Repositories, func(i, j int) bool {
			return inventory.Repositories[i].RelativePath < inventory.Repositories[j].RelativePath
		})
	}

	if isDirectory(filepath.Join(absolute, "immutable", "immutable", "index")) {
		inventory.ImmutableStore = filepath.Join(absolute, "immutable")
	}
	if isDirectory(filepath.Join(absolute, "mutable", "mutable", "index")) {
		inventory.MutableStore = filepath.Join(absolute, "mutable")
	}
	if inventory.Layout == LayoutNested &&
		(inventory.ImmutableStore != "" || inventory.MutableStore != "") {
		inventory.Warnings = append(inventory.Warnings,
			"nested layout also has shared stores; migration copies each repository's own "+
				"stores and leaves the shared stores untouched")
	}

	return inventory, nil
}

type repositoryResult struct {
	Repository
	warnings []string
}

func readRepository(root, dir string) repositoryResult {
	result := repositoryResult{
		Repository: Repository{
			StorageID:    filepath.Base(dir),
			RelativePath: relativePath(root, dir),
		},
	}

	loreDir := filepath.Join(dir, ".lore")
	if !isDirectory(loreDir) {
		result.warnings = append(result.warnings,
			fmt.Sprintf("%s has no .lore directory", result.RelativePath))
		return result
	}

	id, err := readRepositoryID(loreDir)
	switch {
	case err != nil:
		result.warnings = append(result.warnings,
			fmt.Sprintf("%s has no readable .lore/id: %v", result.RelativePath, err))
	case !validRepositoryID(id):
		result.warnings = append(result.warnings,
			fmt.Sprintf("%s has malformed .lore/id %q", result.RelativePath, id))
	default:
		result.RepositoryID = id
	}

	result.RemoteURL = readRemoteURL(filepath.Join(loreDir, "config.toml"))
	result.Repository.Standalone =
		isDirectory(filepath.Join(loreDir, "immutable", "index")) &&
			isDirectory(filepath.Join(loreDir, "mutable", "index"))

	return result
}

// repositoryDirs returns child directories that contain a .lore directory.
func repositoryDirs(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("loremigrate: read %s: %w", root, err)
	}
	var dirs []string
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(root, entry.Name())
		if isDirectory(filepath.Join(dir, ".lore")) {
			dirs = append(dirs, dir)
		}
	}
	sort.Strings(dirs)
	return dirs, nil
}

func relativePath(root, path string) string {
	relative, err := filepath.Rel(root, path)
	if err != nil {
		return filepath.Base(path)
	}
	return filepath.ToSlash(relative)
}

func readRepositoryID(loreDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(loreDir, "id"))
	if err != nil {
		return "", err
	}
	if len(raw) != 16 {
		return "", fmt.Errorf("id file is %d bytes, want 16", len(raw))
	}
	return hex.EncodeToString(raw), nil
}

// readRemoteURL extracts the first remote_url assignment from a Lore
// .lore/config.toml. It deliberately does not parse arbitrary TOML: the file
// is only used for reporting, and the value is never turned into a path.
func readRemoteURL(path string) string {
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()

	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "remote_url") {
			continue
		}
		_, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		value = strings.TrimSpace(value)
		if unquoted, err := strconv.Unquote(value); err == nil {
			return unquoted
		}
		return strings.Trim(value, `"'`)
	}
	return ""
}

// validRepositoryID reports whether id is a 32-character hexadecimal Lore id.
func validRepositoryID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, char := range id {
		switch {
		case char >= '0' && char <= '9':
		case char >= 'a' && char <= 'f':
		case char >= 'A' && char <= 'F':
		default:
			return false
		}
	}
	return true
}

// NormalizeRepositoryID lowercases a Lore id and removes hyphens. Some Rust
// records stored the storage UUID in dashed form while Lore uses the compact
// 32-character form.
func NormalizeRepositoryID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	return strings.ReplaceAll(id, "-", "")
}

// validStorageID reports whether id is a dashed UUID suitable for a directory
// name. Repository directories are never derived from user input.
func validStorageID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, char := range id {
		switch i {
		case 8, 13, 18, 23:
			if char != '-' {
				return false
			}
		default:
			switch {
			case char >= '0' && char <= '9':
			case char >= 'a' && char <= 'f':
			case char >= 'A' && char <= 'F':
			default:
				return false
			}
		}
	}
	return true
}

func isDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
