// Package backup implements VersionLab's operator-facing backup and restore
// format.
//
// An archive is a gzip-compressed tar stream. It contains a logical or
// file-level snapshot of the application database, the configured repository
// storage roots, and a manifest describing versions, the database backend,
// every archived path, and a SHA-256 checksum for every included file. The
// manifest is written last so the archive can be produced in one streaming
// pass; verify and restore read the whole stream before reporting success.
package backup

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"strings"
	"time"
)

// FormatVersion is the on-disk manifest format. A reader must reject archives
// whose format version it does not understand rather than guessing.
const FormatVersion = 1
const ScopedFormatVersion = 2
const PackageFormatVersion = 3
const ObjectPackageFormatVersion = 4

const maxManifestBytes = 10 << 20

type Scope string

const (
	ScopeDatabase Scope = "database"
	ScopeFull     Scope = "full"
)

// Root kinds describe where an archived tree came from and where restore puts
// it. The values are stable because they appear in the manifest.
const (
	RootKindRepositories   = "repositories"
	RootKindLoreData       = "lore_data"
	RootKindPackageObjects = "package_objects"
)

// Archive prefixes are fixed so restore never uses an absolute source path
// from the archive.
const (
	ArchiveDatabase       = "database"
	ArchiveRepositories   = "repositories"
	ArchiveLoreData       = "lore-data"
	ArchivePackageObjects = "package-objects"
	ManifestName          = "manifest.json"
)

// Database backends recorded in the manifest. MariaDB is reported as mysql
// because VersionLab reaches both through the MySQL driver and logical dump
// format.
const (
	BackendSQLite   = "sqlite"
	BackendPostgres = "postgres"
	BackendMySQL    = "mysql"
)

// Entry types recorded in the manifest.
const (
	EntryFile    = "file"
	EntryDir     = "dir"
	EntrySymlink = "symlink"
)

// Manifest is the machine-readable description of a VersionLab backup.
type Manifest struct {
	FormatVersion     int              `json:"format_version"`
	Scope             Scope            `json:"scope,omitempty"`
	CreatedAt         time.Time        `json:"created_at"`
	VersionLabVersion string           `json:"versionlab_version"`
	LoreVersion       string           `json:"lore_version"`
	Database          DatabaseManifest `json:"database"`
	Roots             []RootManifest   `json:"roots"`
	Entries           []EntryManifest  `json:"entries"`
	PackageObjects    []PackageObject  `json:"package_objects,omitempty"`
	Notes             []string         `json:"notes,omitempty"`
}

// DatabaseManifest records how the database was captured. Path is always an
// archive-relative path.
type DatabaseManifest struct {
	Backend string `json:"backend"`
	Method  string `json:"method"`
	Path    string `json:"path"`
}

// RootManifest summarises one archived storage tree.
type RootManifest struct {
	Kind  string `json:"kind"`
	Path  string `json:"path"`
	Files int    `json:"files"`
	Bytes int64  `json:"bytes"`
}

// EntryManifest describes one archived filesystem entry. SHA256 is the hex
// digest of regular file content or of a symlink target string.
type EntryManifest struct {
	Path       string `json:"path"`
	Type       string `json:"type"`
	Size       int64  `json:"size"`
	Mode       int64  `json:"mode"`
	SHA256     string `json:"sha256,omitempty"`
	LinkTarget string `json:"link_target,omitempty"`
}

var sha256Pattern = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Validate rejects structurally invalid manifests before any archive data is
// trusted. It does not read file content.
func (m *Manifest) Validate() error {
	if m == nil {
		return errors.New("backup: nil manifest")
	}
	switch {
	case m.FormatVersion == FormatVersion && m.Scope == "":
	case m.FormatVersion == ScopedFormatVersion && m.Scope == ScopeDatabase && len(m.Roots) == 0:
	case m.FormatVersion == ScopedFormatVersion && m.Scope == ScopeFull && len(m.Roots) == 2:
	case m.isPackageArchive() && m.Scope == ScopeDatabase && len(m.Roots) == 0 && len(m.PackageObjects) > 0:
	case m.isPackageArchive() && m.Scope == ScopeFull && len(m.Roots) == 3:
	case m.isPackageArchive() && m.Scope == "":
	default:
		return fmt.Errorf("backup: unsupported manifest format version %d or archive scope %q", m.FormatVersion, m.Scope)
	}
	if m.CreatedAt.IsZero() {
		return errors.New("backup: manifest created_at is missing")
	}
	if strings.TrimSpace(m.VersionLabVersion) == "" {
		return errors.New("backup: manifest versionlab_version is missing")
	}
	if strings.TrimSpace(m.LoreVersion) == "" {
		return errors.New("backup: manifest lore_version is missing")
	}
	switch m.Database.Backend {
	case BackendSQLite, BackendPostgres, BackendMySQL:
	default:
		return fmt.Errorf("backup: unsupported database backend %q", m.Database.Backend)
	}
	if strings.TrimSpace(m.Database.Method) == "" {
		return errors.New("backup: manifest database method is missing")
	}
	dbPath, err := SanitizeArchivePath(m.Database.Path)
	if err != nil {
		return fmt.Errorf("backup: manifest database path: %w", err)
	}
	if path.Dir(dbPath) != ArchiveDatabase {
		return fmt.Errorf("backup: database path %q must live under %s/", dbPath, ArchiveDatabase)
	}

	entries := make(map[string]EntryManifest, len(m.Entries))
	for i := range m.Entries {
		entry := &m.Entries[i]
		if err := entry.Validate(); err != nil {
			return fmt.Errorf("backup: manifest entry %q: %w", entry.Path, err)
		}
		if _, duplicate := entries[entry.Path]; duplicate {
			return fmt.Errorf("backup: duplicate manifest entry %q", entry.Path)
		}
		entries[entry.Path] = *entry
	}
	dbEntry, ok := entries[dbPath]
	if !ok {
		return fmt.Errorf("backup: database path %q has no manifest entry", dbPath)
	}
	if dbEntry.Type != EntryFile {
		return fmt.Errorf("backup: database path %q must be a regular file", dbPath)
	}

	roots := make(map[string]struct{}, len(m.Roots))
	for i := range m.Roots {
		root := &m.Roots[i]
		if root.Files < 0 || root.Bytes < 0 {
			return fmt.Errorf("backup: root %q has negative counts", root.Path)
		}
		wantPrefix, err := archivePrefixForKind(root.Kind)
		if err != nil {
			return err
		}
		clean, err := SanitizeArchivePath(root.Path)
		if err != nil {
			return fmt.Errorf("backup: root %q: %w", root.Path, err)
		}
		if clean != wantPrefix {
			return fmt.Errorf("backup: root path %q does not match kind %q", clean, root.Kind)
		}
		if _, duplicate := roots[clean]; duplicate {
			return fmt.Errorf("backup: duplicate root %q", clean)
		}
		roots[clean] = struct{}{}
	}
	if err := m.validatePackageObjects(entries, roots); err != nil {
		return err
	}
	allowed := map[string]struct{}{ArchiveDatabase: {}}
	for prefix := range roots {
		allowed[prefix] = struct{}{}
	}
	for _, entry := range m.Entries {
		top := entry.Path
		if i := strings.IndexByte(top, '/'); i >= 0 {
			top = top[:i]
		}
		if _, ok := allowed[top]; !ok {
			return fmt.Errorf("backup: manifest entry %q is outside the database and declared storage roots", entry.Path)
		}
	}
	return nil
}

func (m *Manifest) isPackageArchive() bool {
	return m.FormatVersion == PackageFormatVersion || m.FormatVersion == ObjectPackageFormatVersion
}

func (m *Manifest) validatePackageObjects(entries map[string]EntryManifest, roots map[string]struct{}) error {
	_, hasRoot := roots[ArchivePackageObjects]
	if !m.isPackageArchive() {
		if hasRoot || len(m.PackageObjects) != 0 {
			return errors.New("backup: filesystem package metadata requires a package-aware manifest")
		}
		return nil
	}
	if hasS3PackageObjects(m.PackageObjects) != (m.FormatVersion == ObjectPackageFormatVersion) {
		return errors.New("backup: S3 package references require an object-storage manifest")
	}
	if m.Scope != ScopeDatabase && !hasRoot {
		return errors.New("backup: filesystem package archive has no package object root")
	}
	seen := make(map[string]bool, len(m.PackageObjects))
	var files int
	var bytes int64
	for _, object := range m.PackageObjects {
		if !object.valid() || seen[object.ID] {
			return errors.New("backup: invalid or duplicate filesystem package reference")
		}
		seen[object.ID] = true
		if m.Scope == ScopeDatabase {
			continue
		}
		entry, ok := entries[path.Join(ArchivePackageObjects, object.ID)]
		if !ok || entry.Type != EntryFile || entry.Mode != 0o600 || entry.Size != object.Size || entry.SHA256 != object.SHA256 {
			return fmt.Errorf("backup: filesystem package %s has no matching verified object", object.ID)
		}
		files++
		if object.Size > int64(^uint64(0)>>1)-bytes {
			return errors.New("backup: filesystem package size overflow")
		}
		bytes += object.Size
	}
	for name := range entries {
		if name == ArchivePackageObjects || strings.HasPrefix(name, ArchivePackageObjects+"/") {
			if !seen[strings.TrimPrefix(name, ArchivePackageObjects+"/")] {
				return fmt.Errorf("backup: unexpected filesystem package archive entry %q", name)
			}
		}
	}
	for _, root := range m.Roots {
		if root.Kind == RootKindPackageObjects && (root.Files != files || root.Bytes != bytes) {
			return errors.New("backup: filesystem package root summary does not match its objects")
		}
	}
	return nil
}

// Validate checks one manifest entry.
func (e EntryManifest) Validate() error {
	clean, err := SanitizeArchivePath(e.Path)
	if err != nil {
		return err
	}
	if clean != e.Path {
		return fmt.Errorf("path is not canonical (%q)", clean)
	}
	if e.Size < 0 {
		return errors.New("size is negative")
	}
	switch e.Type {
	case EntryFile:
		if !sha256Pattern.MatchString(e.SHA256) {
			return errors.New("file entry has no valid sha256")
		}
		if e.LinkTarget != "" {
			return errors.New("file entry has a link target")
		}
	case EntryDir:
		if e.Size != 0 || e.SHA256 != "" || e.LinkTarget != "" {
			return errors.New("directory entry has file fields set")
		}
	case EntrySymlink:
		if e.LinkTarget == "" {
			return errors.New("symlink entry has no target")
		}
		if strings.ContainsRune(e.LinkTarget, 0) {
			return errors.New("symlink target contains NUL")
		}
		if !sha256Pattern.MatchString(e.SHA256) {
			return errors.New("symlink entry has no valid sha256")
		}
	default:
		return fmt.Errorf("unsupported entry type %q", e.Type)
	}
	return nil
}

func archivePrefixForKind(kind string) (string, error) {
	switch kind {
	case RootKindRepositories:
		return ArchiveRepositories, nil
	case RootKindLoreData:
		return ArchiveLoreData, nil
	case RootKindPackageObjects:
		return ArchivePackageObjects, nil
	default:
		return "", fmt.Errorf("backup: unsupported root kind %q", kind)
	}
}

// HashBytes returns the lowercase hex SHA-256 of b.
func HashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func hashReader(r io.Reader) (string, int64, error) {
	h := sha256.New()
	n, err := io.Copy(h, r)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func marshalManifest(m *Manifest) ([]byte, error) {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("backup: encode manifest: %w", err)
	}
	return append(data, '\n'), nil
}

func unmarshalManifest(data []byte) (*Manifest, error) {
	var manifest Manifest
	if err := readArchivedVersion(data, &manifest, &manifest.VersionLabVersion); err != nil {
		return nil, fmt.Errorf("backup: decode manifest: %w", err)
	}
	return &manifest, nil
}
