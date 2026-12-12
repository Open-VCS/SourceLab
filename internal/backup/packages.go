package backup

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Open-VCS/VersionLab/internal/packageblob"
	"github.com/Open-VCS/VersionLab/internal/store"
	"github.com/google/uuid"
)

// PackageObject is a live external payload reference in the database snapshot.
// The logical ID is the entire filename; no package name or raw host path is stored.
type PackageObject struct {
	ID      string `json:"id"`
	Size    int64  `json:"size"`
	SHA256  string `json:"sha256"`
	Backend string `json:"backend,omitempty"`
}

func (object PackageObject) valid() bool {
	id, err := uuid.Parse(object.ID)
	return err == nil && id != uuid.Nil && id.String() == object.ID && object.Size > 0 && (object.Backend == "" || object.Backend == "s3" && object.Size <= 1<<30) && sha256Pattern.MatchString(object.SHA256)
}

func hasS3PackageObjects(objects []PackageObject) bool {
	return slices.ContainsFunc(objects, func(object PackageObject) bool { return object.Backend == "s3" })
}

func openVerifiedPackageObject(ctx context.Context, blobs *packageblob.Store, remote *packageblob.S3Store, object PackageObject) (packageblob.VerifiedFile, error) {
	if object.Backend == "s3" {
		if remote == nil {
			return nil, errors.New("configure the matching S3 package bucket and prefix")
		}
		return remote.OpenVerified(ctx, blobs, object.ID, object.Size, object.SHA256)
	}
	return blobs.OpenVerified(ctx, object.ID, object.Size, object.SHA256)
}

// Check the entire package store, not just objects/: staging and the lock
// must also be outside other restored/archived roots and database files.
func checkPackageStoreOverlap(packageRoot string, paths ...string) error {
	physical := func(target string) (string, error) {
		abs, err := filepath.Abs(target)
		if err != nil {
			return "", err
		}
		var tail []string
		for {
			// Walk to the first existing ancestor for new restore destinations.
			resolved, err := filepath.EvalSymlinks(abs)
			if err == nil {
				parts := append([]string{resolved}, tail...)
				return filepath.Join(parts...), nil
			}
			if !errors.Is(err, os.ErrNotExist) || filepath.Dir(abs) == abs {
				return "", err
			}
			if _, err := os.Lstat(abs); !errors.Is(err, os.ErrNotExist) {
				return "", errors.New("backup: unresolved symlink or inaccessible storage path")
			}
			tail = append([]string{filepath.Base(abs)}, tail...)
			abs = filepath.Dir(abs)
		}
	}
	root, err := physical(packageRoot)
	if err != nil {
		return err
	}
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			continue
		}
		target, err := physical(p)
		if err != nil {
			return err
		}
		if pathWithin(root, target) || pathWithin(target, root) {
			return errors.New("backup: filesystem package store overlaps a repository, Lore, or database destination")
		}
	}
	return nil
}

func snapshotPackageObjects(ctx context.Context, databaseURL string) ([]PackageObject, error) {
	dialect, _, err := store.DatabaseLocation(databaseURL)
	if err != nil {
		return nil, err
	}
	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return nil, fmt.Errorf("backup: cannot inspect external package references: %w", err)
	}
	defer db.Close()
	return readPackageObjects(ctx, db, dialect)
}

func readPackageObjects(ctx context.Context, db *sql.DB, dialect store.Dialect) ([]PackageObject, error) {
	var query string
	switch dialect {
	case store.DialectSQLite:
		query = "SELECT COUNT(*) FROM pragma_table_info('repository_packages') WHERE name = 'storage_backend'"
	case store.DialectPostgres:
		query = "SELECT COUNT(*) FROM pg_attribute WHERE attrelid = to_regclass('repository_packages') AND attname = 'storage_backend' AND NOT attisdropped"
	case store.DialectMySQL:
		query = "SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = 'repository_packages' AND column_name = 'storage_backend'"
	}
	var count int
	if err := db.QueryRowContext(ctx, query).Scan(&count); err != nil {
		return nil, fmt.Errorf("backup: cannot inspect package storage schema: %w", err)
	}
	if count == 0 {
		// Archives and deployments before filesystem-backed packages have no references.
		return nil, nil
	}
	rows, err := db.QueryContext(ctx, "SELECT id, size_bytes, sha256, storage_backend FROM repository_packages WHERE storage_backend IN ('filesystem', 's3') AND removed_at IS NULL ORDER BY id")
	if err != nil {
		return nil, fmt.Errorf("backup: cannot read package references: %w", err)
	}
	defer rows.Close()
	var objects []PackageObject
	for rows.Next() {
		var object PackageObject
		if err := rows.Scan(&object.ID, &object.Size, &object.SHA256, &object.Backend); err != nil {
			return nil, err
		}
		if object.Backend == "filesystem" {
			// Preserve existing v3 manifests byte-for-byte in meaning.
			object.Backend = ""
		}
		if !object.valid() || len(objects) >= 30000 {
			return nil, errors.New("backup: invalid or excessive external package references")
		}
		objects = append(objects, object)
	}
	return objects, rows.Err()
}

func checkSQLitePackageSnapshot(ctx context.Context, snapshot string, expected []PackageObject) error {
	// store.Open changes journal settings. Do not modify verified snapshot
	// bytes; VACUUM INTO created a standalone file without a WAL sidecar.
	if _, err := os.Stat(snapshot); err != nil {
		return err
	}
	dsn := url.URL{Scheme: "file", Path: filepath.ToSlash(snapshot), RawQuery: "mode=ro&immutable=1"}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return err
	}
	defer db.Close()
	observed, err := readPackageObjects(ctx, db, store.DialectSQLite)
	if err != nil {
		return err
	}
	if !slices.Equal(expected, observed) {
		return errors.New("backup: external package references in the SQLite snapshot do not match the archive")
	}
	return nil
}

func checkExtractedPackageDatabase(ctx context.Context, staging string, manifest *Manifest) error {
	name := filepath.Join(staging, filepath.FromSlash(manifest.Database.Path))
	info, err := os.Lstat(name)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("backup: extracted database snapshot is not a regular file")
	}
	file, err := os.Open(name)
	if err != nil {
		return err
	}
	defer file.Close()
	digest, size, err := hashReader(contextReader{ctx, file})
	if err != nil {
		return err
	}
	for _, entry := range manifest.Entries {
		if entry.Path == manifest.Database.Path && entry.SHA256 == digest && entry.Size == size {
			return nil
		}
	}
	return errors.New("backup: extracted database snapshot does not match the verified archive")
}

func (w *archiveWriter) addPackageObjects(ctx context.Context, blobs *packageblob.Store, remote *packageblob.S3Store, objects []PackageObject) (int, int64, error) {
	var size int64
	for _, object := range objects {
		file, err := openVerifiedPackageObject(ctx, blobs, remote, object)
		if err != nil {
			return 0, 0, fmt.Errorf("backup: package object %s is missing or failed integrity verification: %w", object.ID, err)
		}
		name := path.Join(ArchivePackageObjects, object.ID)
		entry, err := w.addOpenFile(ctx, name, file, 0o600)
		_ = file.Close()
		if err != nil {
			return 0, 0, err
		}
		if entry.SHA256 != object.SHA256 || entry.Size != object.Size {
			return 0, 0, fmt.Errorf("backup: package object %s changed during archiving", object.ID)
		}
		size += entry.Size
		w.manifest.Entries = append(w.manifest.Entries, entry)
	}
	return len(objects), size, nil
}

func installPackageObjects(ctx context.Context, blobs *packageblob.Store, remote *packageblob.S3Store, staging string, objects []PackageObject) error {
	for _, object := range objects {
		// Existing verified objects can be reused. Never replace an object that
		// was previously visible; use an empty package root to repair corruption.
		existing, err := openVerifiedPackageObject(ctx, blobs, remote, object)
		if err == nil {
			_ = existing.Close()
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("backup: package destination %s is not safe to reuse: %w", object.ID, err)
		}
		input, err := os.Open(filepath.Join(staging, ArchivePackageObjects, object.ID))
		if err != nil {
			return err
		}
		err = publishRestoredPackageTo(ctx, blobs, remote, object, input)
		_ = input.Close()
		if err != nil {
			return fmt.Errorf("backup: install package object %s: %w", object.ID, err)
		}
	}
	return nil
}

func publishRestoredPackage(ctx context.Context, blobs *packageblob.Store, object PackageObject, source io.Reader) error {
	return publishRestoredPackageTo(ctx, blobs, nil, object, source)
}

func publishRestoredPackageTo(ctx context.Context, blobs *packageblob.Store, remote *packageblob.S3Store, object PackageObject, source io.Reader) error {
	staged, err := blobs.Stage(ctx, source, object.Size)
	if err != nil {
		return err
	}
	defer staged.Close()
	if staged.Size != object.Size || staged.SHA256 != object.SHA256 {
		return errors.New("package bytes do not match the verified archive")
	}
	if object.Backend == "s3" {
		if remote == nil {
			return errors.New("configure the destination S3 package bucket and prefix")
		}
		return remote.Publish(ctx, staged, object.ID)
	}
	return blobs.Publish(staged, object.ID)
}

func verifySeparatePackageVolume(ctx context.Context, opts RestoreOptions, manifest *Manifest) (func(), error) {
	dialect, dbPath, err := store.DatabaseLocation(opts.DatabaseURL)
	if err != nil || manifest.Database.Backend != string(dialect) || (dialect == store.DialectSQLite && dbPath == "") {
		return nil, errors.New("backup: database-only archive and target database backend must match, with a file-backed SQLite target")
	}
	if dialect != store.DialectSQLite && opts.Overwrite {
		return nil, errors.New("backup: external SQL package recovery requires a dedicated empty database; --overwrite is not allowed")
	}
	if opts.PackageRoot == "" {
		return nil, errors.New("backup: configure the package staging volume and matching external storage, or restore a full archive instead")
	}
	if err := checkPackageStoreOverlap(opts.PackageRoot, opts.ArchivePath, dbPath); err != nil {
		return nil, err
	}
	open := packageblob.OpenExisting
	if !opts.DryRun && !slices.ContainsFunc(manifest.PackageObjects, func(object PackageObject) bool { return object.Backend == "" }) {
		// S3-only recovery does not require a previously initialized local
		// volume, but mixed recovery must reuse its existing local objects.
		open = packageblob.Open
	}
	blobs, err := open(opts.PackageRoot)
	if err != nil {
		return nil, fmt.Errorf("backup: open package staging volume: %w", err)
	}
	unlock, err := blobs.Acquire(ctx, true)
	if err != nil {
		return nil, errors.Join(err, blobs.Close())
	}
	release := func() {
		unlock()
		_ = blobs.Close()
	}
	var remote *packageblob.S3Store
	if hasS3PackageObjects(manifest.PackageObjects) {
		remote, err = packageblob.NewS3(opts.PackageS3)
		if err != nil || remote == nil {
			release()
			return nil, errors.New("backup: configure the separately recovered S3 package bucket and prefix")
		}
	}
	for _, object := range manifest.PackageObjects {
		file, err := openVerifiedPackageObject(ctx, blobs, remote, object)
		if err == nil {
			err = file.Close()
		}
		if err != nil {
			release()
			return nil, fmt.Errorf("backup: separately recovered package object %s is absent or invalid: %w", object.ID, err)
		}
	}
	return release, nil
}

// The database is a private staging destination until inventory validation
// succeeds. Never run an external SQL package import into an existing database.
func checkEmptyPackageSQLTarget(ctx context.Context, databaseURL string, dialect store.Dialect) error {
	db, err := store.Open(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("backup: connect to the dedicated empty SQL database: %w", err)
	}
	defer db.Close()
	var query string
	switch dialect {
	case store.DialectPostgres:
		query = `SELECT
			(SELECT COUNT(*) FROM pg_namespace WHERE left(nspname, 3) <> 'pg_' AND nspname NOT IN ('public','information_schema'))
			+ (SELECT COUNT(*) FROM pg_class c JOIN pg_namespace n ON n.oid = c.relnamespace WHERE n.nspname = 'public')
			+ (SELECT COUNT(*) FROM pg_proc p JOIN pg_namespace n ON n.oid = p.pronamespace WHERE n.nspname = 'public')
			+ (SELECT COUNT(*) FROM pg_type t JOIN pg_namespace n ON n.oid = t.typnamespace WHERE n.nspname = 'public')
			+ (SELECT COUNT(*) FROM pg_extension e JOIN pg_namespace n ON n.oid = e.extnamespace WHERE n.nspname = 'public')
			+ (SELECT COUNT(*) FROM pg_collation c JOIN pg_namespace n ON n.oid = c.collnamespace WHERE n.nspname = 'public')
			+ (SELECT COUNT(*) FROM pg_conversion c JOIN pg_namespace n ON n.oid = c.connamespace WHERE n.nspname = 'public')
			+ (SELECT COUNT(*) FROM pg_operator o JOIN pg_namespace n ON n.oid = o.oprnamespace WHERE n.nspname = 'public')
			+ (SELECT COUNT(*) FROM pg_largeobject_metadata)`
	case store.DialectMySQL:
		query = `SELECT
			(SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE())
			+ (SELECT COUNT(*) FROM information_schema.routines WHERE routine_schema = DATABASE())
			+ (SELECT COUNT(*) FROM information_schema.events WHERE event_schema = DATABASE())`
	default:
		return errors.New("backup: external SQL package recovery requires PostgreSQL, MySQL, or MariaDB")
	}
	var found int
	if err := db.QueryRowContext(ctx, query).Scan(&found); err != nil {
		return fmt.Errorf("backup: cannot verify the dedicated SQL restore database is empty: %w", err)
	}
	if found != 0 {
		return errors.New("backup: external SQL package recovery requires a dedicated empty database")
	}
	return nil
}
