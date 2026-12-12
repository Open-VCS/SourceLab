package backup

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/packageblob"
	"github.com/Open-VCS/VersionLab/internal/store"
)

// ExtractedIncrementalOptions restores a single package-aware full Restic
// snapshot previously extracted and verified in an operator-owned directory.
// No Restic command or network connection is initiated during import.
type ExtractedIncrementalOptions struct {
	ExtractionRoot string
	ManifestPath   string // relative to ExtractionRoot, not to a source host
	RestoreOptions
}

func extractedItem(root, original string, directory bool) (string, error) {
	if !filepath.IsAbs(original) || filepath.Clean(original) != original || filepath.Dir(original) == original {
		return "", errors.New("backup: invalid absolute path recorded in incremental manifest")
	}
	return extractedRelative(root, strings.TrimPrefix(filepath.ToSlash(original), "/"), directory)
}

func extractedRelative(root, relative string, directory bool) (string, error) {
	if relative == "" || filepath.ToSlash(relative) != relative || strings.HasSuffix(relative, "/") {
		return "", errors.New("backup: invalid extracted snapshot path")
	}
	target, err := safeJoin(root, relative)
	if err != nil {
		return "", err
	}
	if err := ensureNoSymlinkParents(root, relative); err != nil {
		return "", err
	}
	info, err := os.Lstat(target)
	if err != nil {
		return "", err
	}
	if directory && !info.IsDir() || !directory && !info.Mode().IsRegular() {
		return "", errors.New("backup: extracted snapshot path is not the expected directory or file")
	}
	return target, nil
}

func incrementalManifestFromExtraction(root, relative string) (incrementalSnapshot, error) {
	var meta incrementalSnapshot
	target, err := extractedRelative(root, relative, false)
	if err != nil {
		return meta, err
	}
	input, err := os.Open(target)
	if err != nil {
		return meta, err
	}
	defer input.Close()
	raw, err := io.ReadAll(io.LimitReader(input, maxManifestBytes+1))
	if err != nil {
		return meta, err
	}
	if len(raw) > maxManifestBytes {
		return meta, errors.New("backup: extracted incremental manifest exceeds limits")
	}
	if err := readArchivedVersion(raw, &meta, &meta.VersionLabVersion); err != nil {
		return meta, fmt.Errorf("backup: invalid extracted incremental manifest: %w", err)
	}
	if err := meta.validatePackageSnapshot(); err != nil {
		return meta, err
	}
	expected := strings.TrimPrefix(filepath.ToSlash(filepath.Join(meta.StageRoot, ManifestName)), "/")
	if expected != relative {
		return meta, errors.New("backup: selected manifest does not match its recorded snapshot path")
	}
	return meta, nil
}

func verifyExtractedBytes(ctx context.Context, name string, size int64, digest string) error {
	input, err := os.Open(name)
	if err != nil {
		return err
	}
	defer input.Close()
	fi, err := input.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != size {
		return errors.New("backup: invalid extracted file type or size")
	}
	hash, n, err := hashReader(contextReader{ctx, input})
	if err != nil {
		return err
	}
	if n != size || hash != digest {
		return errors.New("backup: extracted file checksum does not match snapshot manifest")
	}
	return nil
}

func checkExtractedTree(ctx context.Context, root string) error {
	return filepath.WalkDir(root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if entry.IsDir() || entry.Type().IsRegular() {
			return nil
		}
		if entry.Type()&os.ModeSymlink == 0 {
			return errors.New("backup: extracted storage tree contains a special file")
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		target, err := os.Readlink(name)
		if err != nil {
			return err
		}
		return validateSymlinkTarget(filepath.ToSlash(rel), target)
	})
}

// RestoreExtractedIncremental installs a paired database and package object
// set only after validation. Requires offline, clean destinations so a restart
// can never reinterpret a failed import as an existing installation.
func RestoreExtractedIncremental(ctx context.Context, opts ExtractedIncrementalOptions) (*Manifest, error) {
	root := opts.ExtractionRoot
	real, err := filepath.EvalSymlinks(root)
	if err != nil || real != root || !filepath.IsAbs(root) || filepath.Clean(root) != root {
		return nil, errors.New("backup: provide a canonical private Restic extraction directory")
	}
	info, err := os.Lstat(root)
	if err != nil || !info.IsDir() || info.Mode().Perm() != 0o700 {
		return nil, errors.New("backup: Restic extraction directory must be private (mode 0700)")
	}
	if opts.Overwrite || opts.DatabaseOnly || !opts.DryRun && !opts.Confirm {
		return nil, errors.New("backup: incremental restore needs clean destinations and explicit confirmation")
	}
	meta, err := incrementalManifestFromExtraction(root, opts.ManifestPath)
	if err != nil {
		return nil, err
	}
	dialect, dbDestination, err := store.DatabaseLocation(opts.DatabaseURL)
	if err != nil || string(dialect) != meta.DatabaseBackend {
		return nil, errors.New("backup: extracted snapshot and target database backends differ")
	}
	stagedDB, err := extractedItem(root, filepath.Join(meta.StageRoot, meta.DatabaseFile), false)
	if err != nil {
		return nil, err
	}
	if err := verifyExtractedBytes(ctx, stagedDB, meta.DatabaseBytes, meta.DatabaseSHA256); err != nil {
		return nil, fmt.Errorf("backup: verify extracted database: %w", err)
	}
	if dialect == store.DialectSQLite {
		if err := checkSQLitePackageSnapshot(ctx, stagedDB, meta.PackageObjects); err != nil {
			return nil, err
		}
	}
	if !filepath.IsAbs(opts.PackageRoot) || filepath.Clean(opts.PackageRoot) != opts.PackageRoot ||
		filepath.Dir(opts.PackageRoot) == opts.PackageRoot {
		return nil, errors.New("backup: configure the destination filesystem package store")
	}
	destinations, _, err := prepareRoots(append(append([]Root(nil), opts.Roots...),
		Root{Kind: RootKindPackageObjects, Path: filepath.Join(opts.PackageRoot, "objects")}))
	if err != nil || len(destinations) != 3 {
		return nil, errors.New("backup: configure distinct repository, Lore, and package storage destinations")
	}
	locations := []string{root, opts.PackageRoot}
	if dbDestination != "" {
		dbDestination, err = filepath.Abs(dbDestination)
		if err != nil {
			return nil, errors.New("backup: cannot resolve database destination")
		}
		locations = append(locations, dbDestination)
	}
	for _, destination := range opts.Roots {
		locations = append(locations, destination.Path)
	}
	for at, location := range locations {
		if err := checkPackageStoreOverlap(location, locations[:at]...); err != nil {
			return nil, errors.New("backup: database, storage, and extraction locations must be distinct on disk")
		}
	}

	type treeInstall struct{ source, destination string }
	var installs []treeInstall
	manifest := &Manifest{FormatVersion: PackageFormatVersion, Scope: ScopeFull, CreatedAt: time.Now().UTC(),
		VersionLabVersion: meta.VersionLabVersion, LoreVersion: meta.LoreVersion,
		Database:       DatabaseManifest{Backend: meta.DatabaseBackend, Method: databaseMethod(dialect), Path: meta.DatabaseFile},
		PackageObjects: meta.PackageObjects,
	}
	for _, kind := range []string{RootKindRepositories, RootKindLoreData} {
		source, err := extractedItem(root, meta.Roots[kind], true)
		if err != nil {
			return nil, fmt.Errorf("backup: %s tree is missing or unsafe: %w", kind, err)
		}
		destination, found := rootPath(destinations, kind)
		if !found || pathWithin(root, destination) || pathWithin(destination, root) {
			return nil, errors.New("backup: restore roots must be distinct from the extraction directory")
		}
		if err := checkRestoreDestination(destination, false); err != nil {
			return nil, err
		}
		if err := checkExtractedTree(ctx, source); err != nil {
			return nil, err
		}
		installs = append(installs, treeInstall{source, destination})
		archivePath, _ := archivePrefixForKind(kind)
		manifest.Roots = append(manifest.Roots, RootManifest{Kind: kind, Path: archivePath})
	}
	var size int64
	var files []string
	previous := ""
	for _, object := range meta.PackageObjects {
		if !object.valid() || previous >= object.ID || object.Size > 1<<30 {
			return nil, errors.New("backup: invalid incremental package object metadata")
		}
		previous = object.ID
		name, err := extractedItem(root, filepath.Join(meta.PackageObjectsRoot, object.ID), false)
		if err != nil {
			return nil, fmt.Errorf("backup: required extracted package is missing or unsafe: %w", err)
		}
		if err := verifyExtractedBytes(ctx, name, object.Size, object.SHA256); err != nil {
			return nil, fmt.Errorf("backup: verify extracted package %s: %w", object.ID, err)
		}
		size += object.Size
		files = append(files, name)
	}
	manifest.Roots = append(manifest.Roots, RootManifest{Kind: RootKindPackageObjects, Path: ArchivePackageObjects, Files: len(files), Bytes: size})
	if opts.DryRun {
		return manifest, nil
	}

	runner := opts.Runner
	if runner == nil {
		runner = execRunner{}
	}
	if dialect == store.DialectSQLite {
		if dbDestination == "" {
			return nil, errors.New("backup: a file-backed SQLite destination is required")
		}
		if _, err := os.Lstat(dbDestination); !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("backup: SQLite database destination must be empty")
		}
	} else if err := checkSQLRestoreTarget(ctx, opts.DatabaseURL, false); err != nil {
		return nil, err
	}
	blobs, err := packageblob.Open(opts.PackageRoot)
	if err != nil {
		return nil, err
	}
	defer blobs.Close()
	unlock, err := blobs.Acquire(ctx, true)
	if err != nil {
		return nil, err
	}
	defer unlock()
	if err := checkRestoreDestination(blobs.ObjectsPath(), false); err != nil {
		return nil, err
	}
	// Verify/expose each object before the referencing database can appear.
	for i, source := range files {
		data, err := os.Open(source)
		if err != nil {
			return nil, err
		}
		err = publishRestoredPackage(ctx, blobs, meta.PackageObjects[i], data)
		_ = data.Close()
		if err != nil {
			return nil, err
		}
	}
	for _, install := range installs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		// Keep the extraction on disk as a reusable verified recovery source.
		if err := copyTree(install.source, install.destination, false); err != nil {
			return nil, err
		}
	}
	if dialect == store.DialectSQLite {
		if _, err := installSQLiteDatabase(stagedDB, dbDestination, false); err != nil {
			return nil, err
		}
	} else if err := restoreLogicalDatabase(ctx, dialect, opts.DatabaseURL, stagedDB, runner); err != nil {
		return nil, err
	}
	return manifest, nil
}
