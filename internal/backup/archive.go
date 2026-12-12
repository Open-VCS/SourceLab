package backup

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/store"
)

// Root names one configured storage tree and where restore should put it.
type Root struct {
	Kind string
	Path string
}

// CreateOptions describes a backup run. Roots are the configured repository
// and Lore data directories. OutputPath is the archive to create.
type CreateOptions struct {
	CompressionFormat CompressionFormat
	CompressionLevel  CompressionLevel
	Scope             Scope
	DatabaseURL       string
	Roots             []Root
	PackageRoot       string // private package store; the staging and lock directories are never archived
	PackageS3         packageblob.S3Config
	OutputPath        string
	SourceLabVersion  string
	LoreVersion       string
	Overwrite         bool
	DryRun            bool
	Runner            CommandRunner
}

// RestoreOptions describes a restore run. Restore always verifies the archive
// before changing anything.
type RestoreOptions struct {
	DatabaseOnly bool
	ArchivePath  string
	DatabaseURL  string
	Roots        []Root
	PackageRoot  string
	PackageS3    packageblob.S3Config
	Confirm      bool
	Overwrite    bool
	DryRun       bool
	Runner       CommandRunner
}

// CommandRunner is the small command boundary used for logical database
// dumps. It is injectable so tests do not need pg_dump or mysqldump installed.
type CommandRunner interface {
	LookPath(name string) (string, error)
	Run(ctx context.Context, name string, args, env []string, stdin io.Reader, stdout, stderr io.Writer) error
}

type execRunner struct{}

func (execRunner) LookPath(name string) (string, error) { return exec.LookPath(name) }

func (execRunner) Run(ctx context.Context, name string, args, env []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = append(os.Environ(), env...)
	cmd.Stdin = stdin
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	return cmd.Run()
}

// Check cancellation inside large single-file copies, not just at entry
// boundaries. This keeps the scheduled worker responsive during shutdown.
type contextReader struct {
	context.Context
	io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.Err(); err != nil {
		return 0, err
	}
	return r.Reader.Read(p)
}

type preparedRoot struct {
	kind   string
	abs    string
	exists bool
}

// Create writes a backup archive atomically. On success it returns the manifest
// that was embedded in the archive. With DryRun, no file is written and the
// returned manifest is a plan (it has no entries).
func Create(ctx context.Context, opts CreateOptions) (*Manifest, error) {
	if strings.TrimSpace(opts.OutputPath) == "" {
		return nil, errors.New("backup: output path is required")
	}
	format, level, err := archiveCompression(opts.OutputPath, opts.CompressionFormat, opts.CompressionLevel)
	if err != nil {
		return nil, err
	}
	runner := opts.Runner
	if runner == nil {
		runner = execRunner{}
	}
	rootsToArchive := opts.Roots
	var blobs *packageblob.Store
	unlockPackages := func() {}
	if opts.PackageRoot != "" {
		paths := make([]string, 0, len(opts.Roots))
		for _, root := range opts.Roots {
			paths = append(paths, root.Path)
		}
		if err := checkPackageStoreOverlap(opts.PackageRoot, paths...); err != nil {
			return nil, err
		}
		// Lock source publication, tombstoning, and GC across the DB snapshot
		// and the subsequent package reads; files would otherwise be lost in
		// the interval between capturing metadata and walking the package root.
		if !opts.DryRun {
			blobs, err = packageblob.Open(opts.PackageRoot)
			if err != nil {
				return nil, fmt.Errorf("backup: open filesystem package store: %w", err)
			}
			unlock, err := blobs.Acquire(ctx, true)
			if err != nil {
				return nil, fmt.Errorf("backup: lock filesystem packages: %w", err)
			}
			unlockPackages = unlock
			defer unlockPackages()
		}
		if opts.Scope != ScopeDatabase {
			objectsPath := filepath.Join(opts.PackageRoot, "objects")
			if blobs != nil {
				objectsPath = blobs.ObjectsPath()
			}
			// Write package objects before walking other potentially huge
			// trees, so the package writer lock is held only as long as needed.
			rootsToArchive = append([]Root{{Kind: RootKindPackageObjects, Path: objectsPath}}, opts.Roots...)
		}
	}
	roots, notes, err := prepareRoots(rootsToArchive)
	if err != nil {
		return nil, err
	}
	outAbs, err := filepath.Abs(opts.OutputPath)
	if err != nil {
		return nil, fmt.Errorf("backup: resolve output path: %w", err)
	}
	if opts.PackageRoot != "" {
		parent, err := filepath.EvalSymlinks(filepath.Dir(outAbs))
		if err != nil {
			return nil, fmt.Errorf("backup: cannot resolve output parent: %w", err)
		}
		if pathWithin(filepath.Join(parent, filepath.Base(outAbs)), opts.PackageRoot) {
			return nil, errors.New("backup: output is inside the filesystem package store")
		}
	}
	for _, root := range roots {
		if pathWithin(outAbs, root.abs) {
			return nil, fmt.Errorf("backup: output %q is inside storage root %q; choose a path outside repository and Lore data directories", outAbs, root.abs)
		}
	}
	if info, err := os.Stat(outAbs); err == nil {
		if info.IsDir() {
			return nil, fmt.Errorf("backup: output %q is a directory", outAbs)
		}
		if !opts.Overwrite {
			return nil, fmt.Errorf("backup: output %q already exists (pass --overwrite to replace it)", outAbs)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("backup: inspect output path: %w", err)
	}
	parent := filepath.Dir(outAbs)
	if info, err := os.Stat(parent); err != nil {
		return nil, fmt.Errorf("backup: output directory %q: %w", parent, err)
	} else if !info.IsDir() {
		return nil, fmt.Errorf("backup: output parent %q is not a directory", parent)
	}

	dialect, dbPath, err := store.DatabaseLocation(opts.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("backup: database configuration: %w", err)
	}
	if dialect == store.DialectSQLite {
		if dbPath == "" {
			return nil, errors.New("backup: SQLite backups require a file-backed database, not :memory:")
		}
		dbAbs, err := filepath.Abs(dbPath)
		if err != nil {
			return nil, fmt.Errorf("backup: resolve SQLite database path: %w", err)
		}
		if opts.PackageRoot != "" {
			if err := checkPackageStoreOverlap(opts.PackageRoot, dbAbs); err != nil {
				return nil, err
			}
		}
		if dbAbs == outAbs {
			return nil, fmt.Errorf("backup: output %q would overwrite the SQLite database", outAbs)
		}
		for _, root := range roots {
			if pathWithin(dbAbs, root.abs) {
				return nil, fmt.Errorf("backup: SQLite database %q is inside storage root %q; configure distinct paths", dbAbs, root.abs)
			}
		}
		if info, err := os.Stat(dbPath); err != nil {
			return nil, fmt.Errorf("backup: SQLite database %q: %w", dbPath, err)
		} else if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("backup: SQLite database %q is not a regular file", dbPath)
		}
	}

	manifest := &Manifest{
		FormatVersion:    FormatVersion,
		CreatedAt:        time.Now().UTC(),
		SourceLabVersion: opts.SourceLabVersion,
		LoreVersion:      opts.LoreVersion,
		Database: DatabaseManifest{
			Backend: string(dialect),
			Method:  databaseMethod(dialect),
		},
		Notes: notes,
	}
	if opts.Scope != "" {
		manifest.Scope, manifest.FormatVersion = opts.Scope, ScopedFormatVersion
		switch opts.Scope {
		case ScopeDatabase:
			if len(roots) != 0 {
				return nil, errors.New("backup: database-only scope cannot archive storage roots")
			}
		case ScopeFull:
			if len(roots) < 2 || len(roots) > 3 ||
				!slices.ContainsFunc(roots, func(r preparedRoot) bool { return r.kind == RootKindRepositories && r.exists }) ||
				!slices.ContainsFunc(roots, func(r preparedRoot) bool { return r.kind == RootKindLoreData && r.exists }) {
				return nil, errors.New("backup: full scope requires both repository and Lore storage directories")
			}
		default:
			return nil, errors.New("backup: unknown archive scope")
		}
	}
	objects, err := snapshotPackageObjects(ctx, opts.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if len(objects) > 0 && opts.PackageRoot == "" {
		return nil, errors.New("backup: filesystem package references require the configured package store")
	}
	var remote *packageblob.S3Store
	if hasS3PackageObjects(objects) {
		remote, err = packageblob.NewS3(opts.PackageS3)
		if err != nil || remote == nil {
			return nil, errors.New("backup: S3 package references require the configured bucket and prefix")
		}
	}
	if (opts.PackageRoot != "" && opts.Scope != ScopeDatabase) || len(objects) != 0 {
		manifest.FormatVersion = PackageFormatVersion
		manifest.PackageObjects = objects
		if remote != nil {
			manifest.FormatVersion = ObjectPackageFormatVersion
		}
	}
	if opts.Scope == ScopeDatabase && len(objects) > 0 {
		manifest.Notes = append(manifest.Notes, "Database-only backup contains external package references, not payloads. Restore with the matching filesystem volume or recovered S3 objects (external SQL requires a dedicated empty database), or use a paired full backup.")
	}
	for _, root := range roots {
		if !root.exists {
			continue
		}
		prefix, err := archivePrefixForKind(root.kind)
		if err != nil {
			return nil, err
		}
		manifest.Roots = append(manifest.Roots, RootManifest{
			Kind: root.kind,
			Path: prefix,
		})
	}

	if opts.DryRun {
		if err := checkDumpTool(dialect, runner); err != nil {
			return nil, err
		}
		return manifest, nil
	}

	tempDir, err := os.MkdirTemp("", "sourcelab-backup-*")
	if err != nil {
		return nil, fmt.Errorf("backup: create temporary directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(tempDir) }()

	dbArtifact, err := dumpDatabaseWithPackages(ctx, dialect, opts.DatabaseURL, tempDir, runner, len(objects) != 0)
	if err != nil {
		return nil, err
	}
	manifest.Database = dbArtifact
	if dialect == store.DialectSQLite {
		if err := checkSQLitePackageSnapshot(ctx, dbArtifact.Path, objects); err != nil {
			return nil, err
		}
	}

	if opts.Scope == ScopeDatabase {
		unlockPackages()
	}
	tmpFile, err := os.CreateTemp(parent, "."+filepath.Base(outAbs)+".tmp-*")
	if err != nil {
		return nil, fmt.Errorf("backup: create temporary archive: %w", err)
	}
	tmpName := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpName)
	}()

	compressed, err := compressionWriter(tmpFile, format, level)
	if err != nil {
		return nil, fmt.Errorf("backup: start compression: %w", err)
	}
	tw := tar.NewWriter(compressed)
	writer := &archiveWriter{tw: tw, manifest: manifest}

	dbEntry, err := writer.addFile(ctx, "database/"+filepath.Base(dbArtifact.Path), dbArtifact.Path, 0o600)
	if err != nil {
		return nil, err
	}
	manifest.Database.Path = dbEntry.Path
	manifest.Entries = append(manifest.Entries, dbEntry)

	for _, root := range roots {
		if !root.exists {
			continue
		}
		prefix, err := archivePrefixForKind(root.kind)
		if err != nil {
			return nil, err
		}
		index := -1
		for i := range manifest.Roots {
			if manifest.Roots[i].Kind == root.kind {
				index = i
				break
			}
		}
		if index < 0 {
			return nil, fmt.Errorf("backup: internal root manifest missing for %q", root.kind)
		}
		var files int
		var bytes int64
		if root.kind == RootKindPackageObjects {
			files, bytes, err = writer.addPackageObjects(ctx, blobs, remote, objects)
			unlockPackages()
		} else {
			files, bytes, err = writer.addTree(ctx, root.abs, prefix)
		}
		if err != nil {
			return nil, err
		}
		manifest.Roots[index].Files = files
		manifest.Roots[index].Bytes = bytes
	}

	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	payload, err := marshalManifest(manifest)
	if err != nil {
		return nil, err
	}
	if len(payload) > maxManifestBytes {
		return nil, errors.New("backup: archive manifest exceeds the supported size limit")
	}
	header := &tar.Header{
		Name:     ManifestName,
		Mode:     0o600,
		Size:     int64(len(payload)),
		ModTime:  manifest.CreatedAt,
		Typeflag: tar.TypeReg,
		Format:   tar.FormatPAX,
	}
	if err := tw.WriteHeader(header); err != nil {
		return nil, fmt.Errorf("backup: write manifest header: %w", err)
	}
	if _, err := tw.Write(payload); err != nil {
		return nil, fmt.Errorf("backup: write manifest: %w", err)
	}
	if err := tw.Close(); err != nil {
		return nil, fmt.Errorf("backup: finish archive: %w", err)
	}
	if err := compressed.Close(); err != nil {
		return nil, fmt.Errorf("backup: finish compression: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		return nil, fmt.Errorf("backup: flush archive: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return nil, fmt.Errorf("backup: close archive: %w", err)
	}
	if !opts.Overwrite {
		if _, err := os.Stat(outAbs); err == nil {
			return nil, fmt.Errorf("backup: output %q appeared while the backup was running", outAbs)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("backup: inspect output: %w", err)
		}
	}
	if err := os.Chmod(tmpName, 0o600); err != nil {
		return nil, fmt.Errorf("backup: secure archive permissions: %w", err)
	}
	if err := os.Rename(tmpName, outAbs); err != nil {
		return nil, fmt.Errorf("backup: publish archive: %w", err)
	}
	return manifest, nil
}

// Verify reads an archive end to end, validates the manifest, and compares
// every stored checksum. It is safe to run against an untrusted archive.
func Verify(ctx context.Context, archivePath string) (*Manifest, error) {
	file, err := os.Open(archivePath)
	if err != nil {
		return nil, fmt.Errorf("backup: open archive: %w", err)
	}
	defer func() { _ = file.Close() }()

	compressed, err := compressionReader(contextReader{ctx, file})
	if err != nil {
		return nil, fmt.Errorf("backup: read archive header: %w", err)
	}
	defer func() { _ = compressed.Close() }()
	tr := tar.NewReader(compressed)

	observed := make(map[string]observedEntry)
	var manifest *Manifest
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("backup: read archive entry: %w", err)
		}
		clean, err := SanitizeArchivePath(header.Name)
		if err != nil {
			return nil, fmt.Errorf("backup: unsafe archive path %q: %w", header.Name, err)
		}
		if clean == ManifestName {
			if manifest != nil {
				return nil, errors.New("backup: archive contains more than one manifest")
			}
			if header.Size < 0 || header.Size > maxManifestBytes {
				return nil, fmt.Errorf("backup: manifest size %d is unreasonable", header.Size)
			}
			data, err := io.ReadAll(tr)
			if err != nil {
				return nil, fmt.Errorf("backup: read manifest: %w", err)
			}
			if int64(len(data)) != header.Size {
				return nil, errors.New("backup: truncated manifest")
			}
			manifest, err = unmarshalManifest(data)
			if err != nil {
				return nil, err
			}
			continue
		}
		if _, duplicate := observed[clean]; duplicate {
			return nil, fmt.Errorf("backup: duplicate archive entry %q", clean)
		}
		entry, err := observeEntry(tr, header)
		if err != nil {
			return nil, fmt.Errorf("backup: entry %q: %w", clean, err)
		}
		observed[clean] = entry
	}
	if err := finishCompressedArchive(compressed); err != nil {
		return nil, err
	}
	if manifest == nil {
		return nil, errors.New("backup: archive has no manifest")
	}
	if err := manifest.Validate(); err != nil {
		return nil, err
	}
	if len(observed) != len(manifest.Entries) {
		return nil, fmt.Errorf("backup: archive has %d entries but the manifest lists %d", len(observed), len(manifest.Entries))
	}
	for _, want := range manifest.Entries {
		got, ok := observed[want.Path]
		if !ok {
			return nil, fmt.Errorf("backup: manifest entry %q is missing from the archive", want.Path)
		}
		if err := compareEntry(want, got); err != nil {
			return nil, err
		}
	}
	if _, ok := observed[manifest.Database.Path]; !ok {
		return nil, fmt.Errorf("backup: database artifact %q is missing", manifest.Database.Path)
	}
	return manifest, nil
}

type observedEntry struct {
	typ        string
	size       int64
	mode       int64
	sha256     string
	linkTarget string
}

func observeEntry(r io.Reader, header *tar.Header) (observedEntry, error) {
	switch header.Typeflag {
	case tar.TypeReg, tar.TypeRegA:
		sha, n, err := hashReader(r)
		if err != nil {
			return observedEntry{}, err
		}
		if n != header.Size {
			return observedEntry{}, fmt.Errorf("stored %d bytes, header declared %d", n, header.Size)
		}
		return observedEntry{typ: EntryFile, size: n, mode: header.Mode, sha256: sha}, nil
	case tar.TypeDir:
		return observedEntry{typ: EntryDir, mode: header.Mode}, nil
	case tar.TypeSymlink:
		sha := HashBytes([]byte(header.Linkname))
		return observedEntry{
			typ:        EntrySymlink,
			size:       int64(len(header.Linkname)),
			mode:       header.Mode,
			sha256:     sha,
			linkTarget: header.Linkname,
		}, nil
	default:
		return observedEntry{}, fmt.Errorf("unsupported tar entry type %q", header.Typeflag)
	}
}

func compareEntry(want EntryManifest, got observedEntry) error {
	if want.Type != got.typ {
		return fmt.Errorf("backup: entry %q type is %s, manifest says %s", want.Path, got.typ, want.Type)
	}
	if want.Size != got.size {
		return fmt.Errorf("backup: entry %q size is %d, manifest says %d", want.Path, got.size, want.Size)
	}
	if want.Mode != got.mode {
		return fmt.Errorf("backup: entry %q mode is %o, manifest says %o", want.Path, got.mode, want.Mode)
	}
	if want.SHA256 != got.sha256 {
		return fmt.Errorf("backup: entry %q checksum mismatch", want.Path)
	}
	if want.LinkTarget != got.linkTarget {
		return fmt.Errorf("backup: entry %q link target mismatch", want.Path)
	}
	return nil
}

// Restore verifies the archive, refuses unsafe or conflicting state, and then
// installs the database and storage roots. Confirm must be true unless DryRun
// is set.
func Restore(ctx context.Context, opts RestoreOptions) (*Manifest, error) {
	if strings.TrimSpace(opts.ArchivePath) == "" {
		return nil, errors.New("backup: archive path is required")
	}
	manifest, err := Verify(ctx, opts.ArchivePath)
	if err != nil {
		return nil, err
	}
	separatePackageVolume := manifest.Scope == ScopeDatabase && len(manifest.PackageObjects) > 0
	hasS3 := hasS3PackageObjects(manifest.PackageObjects)
	var remote *packageblob.S3Store
	if hasS3 && !separatePackageVolume {
		if opts.PackageRoot == "" {
			return nil, errors.New("backup: configure the private package staging volume before restoring S3 packages")
		}
		remote, err = packageblob.NewS3(opts.PackageS3)
		if err != nil || remote == nil {
			return nil, errors.New("backup: configure the destination S3 package bucket and prefix")
		}
	}
	if separatePackageVolume {
		if !opts.DryRun && (!opts.Confirm || !opts.DatabaseOnly) {
			return nil, errors.New("backup: database-only restore requires --confirm and --database-only")
		}
		release, err := verifySeparatePackageVolume(ctx, opts, manifest)
		if err != nil {
			return nil, err
		}
		defer release() // no package mutation or cleanup until DB installation completes
	}
	if opts.DryRun {
		return manifest, nil
	}
	if manifest.Scope == ScopeDatabase && !opts.DatabaseOnly {
		return nil, errors.New("backup: this archive contains only the database; pass --database-only to confirm repositories will not be restored")
	}
	if opts.DatabaseOnly && manifest.Scope != ScopeDatabase {
		return nil, errors.New("backup: --database-only requires a database-only archive")
	}
	if !opts.Confirm {
		return nil, errors.New("backup: restore requires explicit confirmation")
	}
	runner := opts.Runner
	if runner == nil {
		runner = execRunner{}
	}
	dialect, dbPath, err := store.DatabaseLocation(opts.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("backup: database configuration: %w", err)
	}
	if manifest.Database.Backend != string(dialect) {
		return nil, fmt.Errorf(
			"backup: archive database backend is %s but this SourceLab is configured for %s",
			manifest.Database.Backend, dialect,
		)
	}
	restoreRoots := opts.Roots
	if opts.DatabaseOnly {
		restoreRoots = nil
	}
	roots, _, err := prepareRoots(restoreRoots)
	if err != nil {
		return nil, err
	}

	// Preflight all destinations before modifying anything.
	if dialect == store.DialectSQLite {
		if dbPath == "" {
			return nil, errors.New("backup: SQLite restore requires a file-backed database, not :memory:")
		}
		if info, err := os.Stat(dbPath); err == nil {
			if info.IsDir() {
				return nil, fmt.Errorf("backup: SQLite destination %q is a directory", dbPath)
			}
			if !opts.Overwrite {
				return nil, fmt.Errorf("backup: SQLite database %q already exists (pass --overwrite to replace it)", dbPath)
			}
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("backup: inspect SQLite database: %w", err)
		}
	} else if separatePackageVolume || hasS3 {
		if opts.Overwrite {
			return nil, errors.New("backup: external SQL package recovery requires a dedicated empty database; --overwrite is not allowed")
		}
		if err := checkEmptyPackageSQLTarget(ctx, opts.DatabaseURL, dialect); err != nil {
			return nil, err
		}
	} else {
		if err := checkSQLRestoreTarget(ctx, opts.DatabaseURL, opts.Overwrite); err != nil {
			return nil, err
		}
	}
	type rootInstall struct {
		src string
		dst string
	}
	var installs []rootInstall
	var blobs *packageblob.Store
	for _, root := range manifest.Roots {
		if root.Kind == RootKindPackageObjects {
			if opts.PackageRoot == "" {
				return nil, errors.New("backup: configure a private package store before restoring filesystem packages")
			}
			paths := make([]string, 0, len(restoreRoots)+1)
			for _, other := range restoreRoots {
				paths = append(paths, other.Path)
			}
			if dialect == store.DialectSQLite {
				paths = append(paths, dbPath)
			}
			if err := checkPackageStoreOverlap(opts.PackageRoot, paths...); err != nil {
				return nil, err
			}
			blobs, err = packageblob.Open(opts.PackageRoot)
			if err != nil {
				return nil, fmt.Errorf("backup: open destination package store: %w", err)
			}
			unlock, err := blobs.Acquire(ctx, true)
			if err != nil {
				return nil, fmt.Errorf("backup: lock destination package store: %w", err)
			}
			defer unlock()
			continue // package files are installed via the immutable blob backend
		}
		dst, ok := rootPath(roots, root.Kind)
		if !ok {
			return nil, fmt.Errorf("backup: archive contains %s data but no matching root is configured", root.Kind)
		}
		if err := checkRestoreDestination(dst, opts.Overwrite); err != nil {
			return nil, err
		}
		prefix, err := archivePrefixForKind(root.Kind)
		if err != nil {
			return nil, err
		}
		installs = append(installs, rootInstall{src: prefix, dst: dst})
	}

	staging, err := os.MkdirTemp("", "sourcelab-restore-*")
	if err != nil {
		return nil, fmt.Errorf("backup: create restore staging directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(staging) }()
	if err := extractArchive(ctx, opts.ArchivePath, staging); err != nil {
		return nil, err
	}
	if manifest.isPackageArchive() {
		if err := checkExtractedPackageDatabase(ctx, staging, manifest); err != nil {
			return nil, err
		}
	}
	if dialect == store.DialectSQLite {
		if err := checkSQLitePackageSnapshot(ctx, filepath.Join(staging, filepath.FromSlash(manifest.Database.Path)), manifest.PackageObjects); err != nil {
			return nil, err
		}
	}
	// Restore immutable package objects before exposing referencing DB rows.
	// An interrupted restore can reuse verified objects on its next attempt.
	if blobs != nil {
		if err := installPackageObjects(ctx, blobs, remote, staging, manifest.PackageObjects); err != nil {
			return nil, err
		}
	}

	switch dialect {
	case store.DialectSQLite:
		staged := filepath.Join(staging, filepath.FromSlash(manifest.Database.Path))
		aside, err := installSQLiteDatabase(staged, dbPath, opts.Overwrite)
		if err != nil {
			return nil, err
		}
		if aside != "" {
			manifest.Notes = append(manifest.Notes, "previous SQLite database moved to "+aside)
		}
	default:
		staged := filepath.Join(staging, filepath.FromSlash(manifest.Database.Path))
		if err := restoreLogicalDatabase(ctx, dialect, opts.DatabaseURL, staged, runner); err != nil {
			if separatePackageVolume || hasS3 {
				return nil, fmt.Errorf("backup: dedicated SQL recovery failed; discard or empty this fresh destination before retrying: %w", err)
			}
			return nil, err
		}
		if separatePackageVolume || hasS3 {
			imported, err := snapshotPackageObjects(ctx, opts.DatabaseURL)
			if err != nil || !slices.Equal(imported, manifest.PackageObjects) {
				return nil, errors.New("backup: imported package references do not match the archive; do not use this dedicated SQL database, discard it before retrying")
			}
		}
	}

	for _, install := range installs {
		if err := installTree(filepath.Join(staging, filepath.FromSlash(install.src)), install.dst, opts.Overwrite); err != nil {
			return nil, err
		}
	}
	return manifest, nil
}

type archiveWriter struct {
	tw       *tar.Writer
	manifest *Manifest
}

func (w *archiveWriter) addTree(ctx context.Context, root, prefix string) (files int, bytes int64, err error) {
	walkErr := filepath.WalkDir(root, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if current == root {
			return nil
		}
		relative, err := filepath.Rel(root, current)
		if err != nil {
			return err
		}
		name := path.Join(prefix, filepath.ToSlash(relative))
		info, err := entry.Info()
		if err != nil {
			return err
		}
		var manifestEntry EntryManifest
		switch {
		case entry.IsDir():
			manifestEntry, err = w.addDir(name, info)
		case info.Mode()&os.ModeSymlink != 0:
			var target string
			target, err = os.Readlink(current)
			if err == nil {
				manifestEntry, err = w.addSymlink(name, target, info)
			}
		case info.Mode().IsRegular():
			manifestEntry, err = w.addFile(ctx, name, current, info.Mode().Perm())
		default:
			err = fmt.Errorf("backup: unsupported file type at %q", current)
		}
		if err != nil {
			return err
		}
		w.manifest.Entries = append(w.manifest.Entries, manifestEntry)
		switch manifestEntry.Type {
		case EntryFile:
			files++
			bytes += manifestEntry.Size
		case EntrySymlink:
			files++
		}
		return nil
	})
	if walkErr != nil {
		return 0, 0, fmt.Errorf("backup: archive %q: %w", root, walkErr)
	}
	return files, bytes, nil
}

func (w *archiveWriter) addFile(ctx context.Context, name, source string, mode fs.FileMode) (EntryManifest, error) {
	file, err := os.Open(source)
	if err != nil {
		return EntryManifest{}, fmt.Errorf("backup: open %q: %w", source, err)
	}
	defer func() { _ = file.Close() }()
	return w.addOpenFile(ctx, name, file, mode)
}

func (w *archiveWriter) addOpenFile(ctx context.Context, name string, file packageblob.VerifiedFile, mode fs.FileMode) (EntryManifest, error) {
	info, err := file.Stat()
	if err != nil {
		return EntryManifest{}, fmt.Errorf("backup: stat %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return EntryManifest{}, fmt.Errorf("backup: %q is not a regular file", name)
	}
	header := &tar.Header{
		Name:     name,
		Mode:     int64(mode.Perm()),
		Size:     info.Size(),
		ModTime:  info.ModTime(),
		Typeflag: tar.TypeReg,
		Format:   tar.FormatPAX,
	}
	if err := w.tw.WriteHeader(header); err != nil {
		return EntryManifest{}, fmt.Errorf("backup: write header for %q: %w", name, err)
	}
	checksum, n, err := hashReader(io.TeeReader(contextReader{ctx, file}, w.tw))
	if err != nil {
		return EntryManifest{}, fmt.Errorf("backup: archive %q: %w", name, err)
	}
	if n != info.Size() {
		return EntryManifest{}, fmt.Errorf("backup: %q changed size while being archived", name)
	}
	return EntryManifest{
		Path:   name,
		Type:   EntryFile,
		Size:   n,
		Mode:   int64(mode.Perm()),
		SHA256: checksum,
	}, nil
}

func (w *archiveWriter) addDir(name string, info fs.FileInfo) (EntryManifest, error) {
	mode := int64(info.Mode().Perm())
	header := &tar.Header{
		Name:     strings.TrimSuffix(name, "/") + "/",
		Mode:     mode,
		Typeflag: tar.TypeDir,
		ModTime:  info.ModTime(),
		Format:   tar.FormatPAX,
	}
	if err := w.tw.WriteHeader(header); err != nil {
		return EntryManifest{}, fmt.Errorf("backup: write directory header for %q: %w", name, err)
	}
	return EntryManifest{Path: name, Type: EntryDir, Mode: mode}, nil
}

func (w *archiveWriter) addSymlink(name, target string, info fs.FileInfo) (EntryManifest, error) {
	mode := int64(info.Mode().Perm())
	header := &tar.Header{
		Name:     name,
		Mode:     mode,
		Typeflag: tar.TypeSymlink,
		Linkname: target,
		ModTime:  info.ModTime(),
		Format:   tar.FormatPAX,
	}
	if err := w.tw.WriteHeader(header); err != nil {
		return EntryManifest{}, fmt.Errorf("backup: write symlink header for %q: %w", name, err)
	}
	return EntryManifest{
		Path:       name,
		Type:       EntrySymlink,
		Size:       int64(len(target)),
		Mode:       mode,
		SHA256:     HashBytes([]byte(target)),
		LinkTarget: target,
	}, nil
}

func prepareRoots(roots []Root) ([]preparedRoot, []string, error) {
	var prepared []preparedRoot
	var notes []string
	seen := make(map[string]string)
	for _, root := range roots {
		if strings.TrimSpace(root.Path) == "" {
			continue
		}
		if _, err := archivePrefixForKind(root.Kind); err != nil {
			return nil, nil, err
		}
		abs, err := filepath.Abs(root.Path)
		if err != nil {
			return nil, nil, fmt.Errorf("backup: resolve %s root: %w", root.Kind, err)
		}
		if existingKind, ok := seen[abs]; ok {
			if existingKind != root.Kind {
				notes = append(notes, fmt.Sprintf("%s and %s roots share the path %s; archived once", existingKind, root.Kind, abs))
			}
			continue
		}
		for otherAbs := range seen {
			if pathWithin(abs, otherAbs) || pathWithin(otherAbs, abs) {
				return nil, nil, fmt.Errorf("backup: storage roots %q and %q overlap; configure distinct repository and Lore data directories", otherAbs, abs)
			}
		}
		seen[abs] = root.Kind
		rootExists := true
		if info, err := os.Stat(abs); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				rootExists = false
				notes = append(notes, fmt.Sprintf("%s root %s does not exist; archived as empty", root.Kind, abs))
			} else {
				return nil, nil, fmt.Errorf("backup: inspect %s root %q: %w", root.Kind, abs, err)
			}
		} else if !info.IsDir() {
			return nil, nil, fmt.Errorf("backup: %s root %q is not a directory", root.Kind, abs)
		}
		prepared = append(prepared, preparedRoot{kind: root.Kind, abs: abs, exists: rootExists})
	}
	return prepared, notes, nil
}

func rootPath(roots []preparedRoot, kind string) (string, bool) {
	for _, root := range roots {
		if root.kind == kind {
			return root.abs, true
		}
	}
	return "", false
}

// pathWithin reports whether child is inside parent (or equal to it).
func pathWithin(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func databaseMethod(dialect store.Dialect) string {
	switch dialect {
	case store.DialectPostgres:
		return "pg_dump"
	case store.DialectMySQL:
		return "mysqldump"
	default:
		return "sqlite-vacuum-into"
	}
}

func checkDumpTool(dialect store.Dialect, runner CommandRunner) error {
	switch dialect {
	case store.DialectPostgres:
		if _, err := runner.LookPath("pg_dump"); err != nil {
			return fmt.Errorf("backup: PostgreSQL backups require pg_dump on PATH: %w", err)
		}
	case store.DialectMySQL:
		if _, err := lookPathAny(runner, "mysqldump", "mariadb-dump"); err != nil {
			return fmt.Errorf("backup: MySQL/MariaDB backups require mysqldump or mariadb-dump on PATH: %w", err)
		}
	}
	return nil
}

func lookPathAny(runner CommandRunner, names ...string) (string, error) {
	var lastErr error
	for _, name := range names {
		resolved, err := runner.LookPath(name)
		if err == nil {
			return resolved, nil
		}
		lastErr = err
	}
	return "", lastErr
}

func dumpDatabaseWithPackages(ctx context.Context, dialect store.Dialect, databaseURL, dir string, runner CommandRunner, packageRefs bool) (DatabaseManifest, error) {
	switch dialect {
	case store.DialectSQLite:
		return dumpSQLite(ctx, databaseURL, dir)
	case store.DialectPostgres:
		return dumpPostgres(ctx, databaseURL, dir, runner)
	case store.DialectMySQL:
		return dumpMySQL(ctx, databaseURL, dir, runner, packageRefs)
	default:
		return DatabaseManifest{}, fmt.Errorf("backup: unsupported database backend %q", dialect)
	}
}

func dumpSQLite(ctx context.Context, databaseURL, dir string) (DatabaseManifest, error) {
	_, dbPath, err := store.DatabaseLocation(databaseURL)
	if err != nil {
		return DatabaseManifest{}, err
	}
	if dbPath == "" {
		return DatabaseManifest{}, errors.New("backup: SQLite backups require a file-backed database")
	}
	artifact := filepath.Join(dir, "sourcelab.db")
	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: open SQLite database: %w", err)
	}
	escaped := strings.ReplaceAll(artifact, "'", "''")
	_, execErr := db.ExecContext(ctx, "VACUUM INTO '"+escaped+"'")
	closeErr := db.Close()
	if execErr != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: snapshot SQLite database: %w", execErr)
	}
	if closeErr != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: close SQLite database: %w", closeErr)
	}
	if err := os.Chmod(artifact, 0o600); err != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: secure SQLite snapshot: %w", err)
	}
	return DatabaseManifest{Backend: BackendSQLite, Method: "sqlite-vacuum-into", Path: artifact}, nil
}

// PostgreSQL libpq accepts the connection URI as --dbname, but passing
// passwords in that URI exposes them in the child process arguments.
func postgresCommandConnection(databaseURL string) (string, []string, error) {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return "", nil, errors.New("backup: invalid PostgreSQL connection URL")
	}
	query, err := url.ParseQuery(parsed.RawQuery)
	if err != nil {
		return "", nil, errors.New("backup: invalid PostgreSQL connection parameters")
	}
	pass, hasPassword := "", false
	if parsed.User != nil {
		pass, hasPassword = parsed.User.Password()
		parsed.User = url.User(parsed.User.Username())
	}
	if values, ok := query["password"]; ok {
		pass, hasPassword = values[len(values)-1], true
		query.Del("password")
	}
	if _, ok := query["sslpassword"]; ok {
		return "", nil, errors.New("backup: provide a PostgreSQL sslpassword via a protected libpq service file, not the URL")
	}
	parsed.RawQuery = query.Encode()
	var env []string
	if hasPassword {
		env = []string{"PGPASSWORD=" + pass}
	}
	return parsed.String(), env, nil
}

func dumpPostgres(ctx context.Context, databaseURL, dir string, runner CommandRunner) (DatabaseManifest, error) {
	if _, err := runner.LookPath("pg_dump"); err != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: PostgreSQL backups require pg_dump on PATH: %w", err)
	}
	dsn, env, err := postgresCommandConnection(databaseURL)
	if err != nil {
		return DatabaseManifest{}, err
	}
	artifact := filepath.Join(dir, "postgres.sql")
	file, err := os.OpenFile(artifact, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: create PostgreSQL dump: %w", err)
	}
	var stderr bytes.Buffer
	args := []string{
		"--format=plain",
		"--no-owner",
		"--no-privileges",
		"--no-password",
		"--dbname=" + dsn,
	}
	runErr := runner.Run(ctx, "pg_dump", args, env, nil, file, &stderr)
	closeErr := file.Close()
	if runErr != nil {
		return DatabaseManifest{}, commandError("pg_dump", runErr, &stderr)
	}
	if closeErr != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: close PostgreSQL dump: %w", closeErr)
	}
	return DatabaseManifest{Backend: BackendPostgres, Method: "pg_dump", Path: artifact}, nil
}

func dumpMySQL(ctx context.Context, databaseURL, dir string, runner CommandRunner, packageRefs bool) (DatabaseManifest, error) {
	tool, err := lookPathAny(runner, "mysqldump", "mariadb-dump")
	if err != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: MySQL/MariaDB backups require mysqldump or mariadb-dump on PATH: %w", err)
	}
	spec, err := mysqlConnectionSpec(databaseURL)
	if err != nil {
		return DatabaseManifest{}, err
	}
	var gtidArgs []string
	if packageRefs {
		// Oracle's default (AUTO) can emit statements which change global
		// GTID state on import. Package recovery must target only its own
		// database. MariaDB clients do not implement this Oracle flag.
		var version bytes.Buffer
		if err := runner.Run(ctx, tool, []string{"--version"}, nil, nil, &version, io.Discard); err != nil {
			return DatabaseManifest{}, fmt.Errorf("backup: determine MySQL dump client: %w", err)
		}
		if !strings.Contains(strings.ToLower(version.String()), "mariadb") {
			gtidArgs = []string{"--set-gtid-purged=OFF"}
		}
	}
	artifact := filepath.Join(dir, "mysql.sql")
	file, err := os.OpenFile(artifact, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: create MySQL dump: %w", err)
	}
	var stderr bytes.Buffer
	args := append(spec.args(),
		"--single-transaction",
		"--skip-lock-tables",
		"--routines",
		"--triggers",
		"--no-tablespaces",
		"--hex-blob",
		"--max-allowed-packet=64M",
		"--default-character-set=utf8mb4",
	)
	args = append(args, gtidArgs...)
	args = append(args, spec.database)
	runErr := runner.Run(ctx, tool, args, spec.env(), nil, file, &stderr)
	closeErr := file.Close()
	if runErr != nil {
		return DatabaseManifest{}, commandError(filepath.Base(tool), runErr, &stderr)
	}
	if closeErr != nil {
		return DatabaseManifest{}, fmt.Errorf("backup: close MySQL dump: %w", closeErr)
	}
	return DatabaseManifest{Backend: BackendMySQL, Method: filepath.Base(tool), Path: artifact}, nil
}

func checkSQLRestoreTarget(ctx context.Context, databaseURL string, overwrite bool) error {
	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("backup: connect to target database (create it first): %w", err)
	}
	defer func() { _ = db.Close() }()
	dialect, ok := store.DialectOf(db)
	if !ok {
		return errors.New("backup: target database engine is not supported")
	}
	present, err := store.ExistingRestoreTables(ctx, db, dialect)
	if err != nil {
		return fmt.Errorf("backup: inspect target database: %w", err)
	}
	if len(present) > 0 && !overwrite {
		shown := present
		if len(shown) > 5 {
			shown = shown[:5]
		}
		suffix := ""
		if len(present) > len(shown) {
			suffix = fmt.Sprintf(", and %d more", len(present)-len(shown))
		}
		return fmt.Errorf("backup: target database already contains %d SourceLab tables (%s%s) (pass --overwrite to restore into it)", len(present), strings.Join(shown, ", "), suffix)
	}
	return nil
}

func restoreLogicalDatabase(ctx context.Context, dialect store.Dialect, databaseURL, dumpPath string, runner CommandRunner) error {
	switch dialect {
	case store.DialectPostgres:
		if _, err := runner.LookPath("psql"); err != nil {
			return fmt.Errorf("backup: PostgreSQL restores require psql on PATH: %w", err)
		}
		dsn, env, err := postgresCommandConnection(databaseURL)
		if err != nil {
			return err
		}
		file, err := os.Open(dumpPath)
		if err != nil {
			return fmt.Errorf("backup: open PostgreSQL dump: %w", err)
		}
		defer func() { _ = file.Close() }()
		var stderr bytes.Buffer
		args := []string{
			"--no-password",
			"--set=ON_ERROR_STOP=1",
			"--single-transaction",
			"--dbname=" + dsn,
		}
		if err := runner.Run(ctx, "psql", args, env, file, io.Discard, &stderr); err != nil {
			return commandError("psql", err, &stderr)
		}
		return nil
	case store.DialectMySQL:
		tool, err := lookPathAny(runner, "mysql", "mariadb")
		if err != nil {
			return fmt.Errorf("backup: MySQL/MariaDB restores require mysql or mariadb on PATH: %w", err)
		}
		spec, err := mysqlConnectionSpec(databaseURL)
		if err != nil {
			return err
		}
		file, err := os.Open(dumpPath)
		if err != nil {
			return fmt.Errorf("backup: open MySQL dump: %w", err)
		}
		defer func() { _ = file.Close() }()
		var stderr bytes.Buffer
		args := append(spec.args(), "--default-character-set=utf8mb4", "--max-allowed-packet=64M", "--database="+spec.database)
		if err := runner.Run(ctx, tool, args, spec.env(), file, io.Discard, &stderr); err != nil {
			return commandError(filepath.Base(tool), err, &stderr)
		}
		return nil
	default:
		return fmt.Errorf("backup: unsupported database backend %q", dialect)
	}
}

func commandError(name string, err error, stderr *bytes.Buffer) error {
	message := strings.TrimSpace(stderr.String())
	if message == "" {
		return fmt.Errorf("backup: %s failed: %w", name, err)
	}
	return fmt.Errorf("backup: %s failed: %w: %s", name, err, message)
}

type mysqlSpec struct {
	host     string
	port     string
	user     string
	password string
	database string
}

func mysqlConnectionSpec(databaseURL string) (mysqlSpec, error) {
	parsed, err := url.Parse(databaseURL)
	if err != nil {
		return mysqlSpec{}, fmt.Errorf("backup: parse MySQL URL: %w", err)
	}
	spec := mysqlSpec{
		host:     parsed.Hostname(),
		port:     parsed.Port(),
		database: strings.TrimPrefix(parsed.Path, "/"),
	}
	if spec.host == "" {
		spec.host = "127.0.0.1"
	}
	if spec.port == "" {
		spec.port = "3306"
	}
	if spec.database == "" {
		return mysqlSpec{}, errors.New("backup: MySQL URL has no database name")
	}
	if parsed.User != nil {
		spec.user = parsed.User.Username()
		spec.password, _ = parsed.User.Password()
	}
	return spec, nil
}

func (s mysqlSpec) args() []string {
	args := []string{"--host=" + s.host, "--port=" + s.port}
	if s.user != "" {
		args = append(args, "--user="+s.user)
	}
	return args
}

func (s mysqlSpec) env() []string {
	if s.password == "" {
		return nil
	}
	return []string{"MYSQL_PWD=" + s.password}
}

func checkRestoreDestination(destination string, overwrite bool) error {
	info, err := os.Lstat(destination)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("backup: inspect restore destination %q: %w", destination, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("backup: restore destination %q is a symlink", destination)
	}
	if !info.IsDir() {
		return fmt.Errorf("backup: restore destination %q is not a directory", destination)
	}
	entries, err := os.ReadDir(destination)
	if err != nil {
		return fmt.Errorf("backup: read restore destination %q: %w", destination, err)
	}
	if len(entries) > 0 && !overwrite {
		return fmt.Errorf("backup: restore destination %q is not empty (pass --overwrite to merge into it)", destination)
	}
	return nil
}

func extractArchive(ctx context.Context, archivePath, destination string) error {
	file, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("backup: open archive: %w", err)
	}
	defer func() { _ = file.Close() }()
	compressed, err := compressionReader(contextReader{ctx, file})
	if err != nil {
		return fmt.Errorf("backup: read archive header: %w", err)
	}
	defer func() { _ = compressed.Close() }()
	tr := tar.NewReader(compressed)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return finishCompressedArchive(compressed)
		}
		if err != nil {
			return fmt.Errorf("backup: read archive entry: %w", err)
		}
		clean, err := SanitizeArchivePath(header.Name)
		if err != nil {
			return fmt.Errorf("backup: unsafe archive path %q: %w", header.Name, err)
		}
		if clean == ManifestName {
			continue
		}
		target, err := safeJoin(destination, clean)
		if err != nil {
			return err
		}
		mode := fs.FileMode(header.Mode).Perm()
		switch header.Typeflag {
		case tar.TypeDir:
			if mode == 0 {
				mode = 0o755
			}
			if err := ensureNoSymlinkParents(destination, clean); err != nil {
				return err
			}
			if err := os.MkdirAll(target, mode); err != nil {
				return fmt.Errorf("backup: create directory %q: %w", clean, err)
			}
			if err := os.Chmod(target, mode); err != nil {
				return fmt.Errorf("backup: set directory mode %q: %w", clean, err)
			}
		case tar.TypeReg, tar.TypeRegA:
			if mode == 0 {
				mode = 0o644
			}
			if err := ensureNoSymlinkParents(destination, clean); err != nil {
				return err
			}
			if info, err := os.Lstat(target); err == nil && info.Mode()&os.ModeSymlink != 0 {
				return fmt.Errorf("backup: refusing to overwrite symlink %q", clean)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("backup: create parent for %q: %w", clean, err)
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
			if err != nil {
				return fmt.Errorf("backup: create %q: %w", clean, err)
			}
			written, copyErr := io.Copy(out, tr)
			closeErr := out.Close()
			if copyErr != nil {
				return fmt.Errorf("backup: extract %q: %w", clean, copyErr)
			}
			if written != header.Size {
				return fmt.Errorf("backup: extract %q: wrote %d of %d bytes", clean, written, header.Size)
			}
			if closeErr != nil {
				return fmt.Errorf("backup: close %q: %w", clean, closeErr)
			}
		case tar.TypeSymlink:
			if err := validateSymlinkTarget(clean, header.Linkname); err != nil {
				return err
			}
			if err := ensureNoSymlinkParents(destination, clean); err != nil {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("backup: create parent for %q: %w", clean, err)
			}
			if _, err := os.Lstat(target); err == nil {
				return fmt.Errorf("backup: refusing to replace existing path %q", clean)
			} else if !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("backup: inspect %q: %w", clean, err)
			}
			if err := os.Symlink(header.Linkname, target); err != nil {
				return fmt.Errorf("backup: create symlink %q: %w", clean, err)
			}
		default:
			return fmt.Errorf("backup: unsupported archive entry type %q for %q", header.Typeflag, clean)
		}
	}
}

func installSQLiteDatabase(source, destination string, overwrite bool) (string, error) {
	parent := filepath.Dir(destination)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fmt.Errorf("backup: create database directory: %w", err)
	}
	aside := ""
	if info, err := os.Stat(destination); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("backup: SQLite destination %q is a directory", destination)
		}
		if !overwrite {
			return "", fmt.Errorf("backup: SQLite database %q already exists", destination)
		}
		aside = destination + ".pre-restore-" + time.Now().UTC().Format("20060102T150405Z")
		if err := os.Rename(destination, aside); err != nil {
			return "", fmt.Errorf("backup: move existing database aside: %w", err)
		}
		for _, suffix := range []string{"-wal", "-shm"} {
			if err := os.Rename(destination+suffix, aside+suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", fmt.Errorf("backup: move existing database sidecar aside: %w", err)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("backup: inspect SQLite destination: %w", err)
	}

	tmp, err := os.CreateTemp(parent, ".sourcelab-restore-*.db")
	if err != nil {
		return aside, fmt.Errorf("backup: create database staging file: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
	}()
	src, err := os.Open(source)
	if err != nil {
		return aside, fmt.Errorf("backup: open staged database: %w", err)
	}
	defer func() { _ = src.Close() }()
	if _, err := io.Copy(tmp, src); err != nil {
		return aside, fmt.Errorf("backup: stage database: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		return aside, fmt.Errorf("backup: flush database: %w", err)
	}
	if err := tmp.Chmod(0o600); err != nil {
		return aside, fmt.Errorf("backup: secure database: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return aside, fmt.Errorf("backup: close database: %w", err)
	}
	if err := os.Rename(tmpName, destination); err != nil {
		return aside, fmt.Errorf("backup: install database: %w", err)
	}
	return aside, nil
}

func installTree(source, destination string, overwrite bool) error {
	if _, err := os.Stat(source); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return os.MkdirAll(destination, 0o755)
		}
		return fmt.Errorf("backup: inspect staged root %q: %w", source, err)
	}
	info, err := os.Lstat(destination)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
			return fmt.Errorf("backup: create root parent: %w", err)
		}
		if err := os.Rename(source, destination); err == nil {
			return nil
		}
	case err != nil:
		return fmt.Errorf("backup: inspect restore destination %q: %w", destination, err)
	case info.Mode()&os.ModeSymlink != 0:
		return fmt.Errorf("backup: restore destination %q is a symlink", destination)
	case !info.IsDir():
		return fmt.Errorf("backup: restore destination %q is not a directory", destination)
	default:
		entries, err := os.ReadDir(destination)
		if err != nil {
			return fmt.Errorf("backup: read restore destination %q: %w", destination, err)
		}
		if len(entries) == 0 && !overwrite {
			if err := os.Remove(destination); err == nil {
				if err := os.Rename(source, destination); err == nil {
					return nil
				}
			}
		}
		if len(entries) > 0 && !overwrite {
			return fmt.Errorf("backup: restore destination %q is not empty", destination)
		}
	}
	return copyTree(source, destination, overwrite)
}

func copyTree(source, destination string, overwrite bool) error {
	return filepath.WalkDir(source, func(current string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, err := filepath.Rel(source, current)
		if err != nil {
			return err
		}
		if relative == "." {
			return os.MkdirAll(destination, 0o755)
		}
		target := filepath.Join(destination, relative)
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.IsDir():
			if err := os.MkdirAll(target, info.Mode().Perm()); err != nil {
				return fmt.Errorf("backup: create %q: %w", target, err)
			}
			return nil
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(current)
			if err != nil {
				return err
			}
			if err := validateSymlinkTarget(filepath.ToSlash(relative), link); err != nil {
				return err
			}
			if existing, err := os.Lstat(target); err == nil {
				if existing.Mode()&os.ModeSymlink == 0 && !overwrite {
					return fmt.Errorf("backup: refusing to replace %q", target)
				}
				if err := os.Remove(target); err != nil {
					return fmt.Errorf("backup: replace %q: %w", target, err)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			return os.Symlink(link, target)
		case info.Mode().IsRegular():
			if existing, err := os.Lstat(target); err == nil {
				if existing.Mode()&os.ModeSymlink != 0 {
					return fmt.Errorf("backup: refusing to overwrite symlink %q", target)
				}
				if !overwrite {
					return fmt.Errorf("backup: refusing to overwrite %q", target)
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			in, err := os.Open(current)
			if err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, info.Mode().Perm())
			if err != nil {
				_ = in.Close()
				return fmt.Errorf("backup: create %q: %w", target, err)
			}
			_, copyErr := io.Copy(out, in)
			inErr := in.Close()
			outErr := out.Close()
			if copyErr != nil {
				return copyErr
			}
			if inErr != nil {
				return inErr
			}
			if outErr != nil {
				return outErr
			}
			return os.Chmod(target, info.Mode().Perm())
		default:
			return fmt.Errorf("backup: unsupported file type at %q", current)
		}
	})
}
