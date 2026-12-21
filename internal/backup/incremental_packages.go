package backup

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/packageblob"
	"github.com/Open-VCS/SourceLab/internal/store"
)

const packageIncrementalVersion = 2

func checkIncrementalPackageInputs(ctx context.Context, opts CreateOptions, scope Scope) error {
	if opts.PackageS3.Enabled() {
		return errors.New("backup: S3 packages require a full tar archive; restic incremental package backups are not supported")
	}
	if strings.TrimSpace(opts.PackageRoot) != "" {
		if scope != ScopeFull {
			return errors.New("backup: filesystem packages require a full-scope incremental backup; use the independent database tar backup for database-only snapshots")
		}
		return nil
	}
	objects, err := snapshotPackageObjects(ctx, opts.DatabaseURL)
	if err != nil {
		return err
	}
	if len(objects) != 0 {
		return errors.New("backup: filesystem package references require the configured package store")
	}
	return nil
}

func validIncrementalAbsolutePath(value string) bool {
	return filepath.IsAbs(value) && filepath.Clean(value) == value && value != "/" && !strings.ContainsAny(value, "\\\x00\r\n")
}

// Restic's tar entries use slash-separated paths regardless of the verifier's host OS.
func validIncrementalArchivePath(value string) bool {
	return path.IsAbs(value) && path.Clean(value) == value && value != "/" && !strings.ContainsAny(value, "\\\x00\r\n")
}

func (m incrementalSnapshot) validatePackageSnapshot() error {
	if m.FormatVersion != packageIncrementalVersion || m.Scope != ScopeFull || m.SourceLabVersion == "" || m.LoreVersion == "" ||
		m.DatabaseBytes <= 0 || !sha256Pattern.MatchString(m.DatabaseSHA256) ||
		!validIncrementalAbsolutePath(m.StageRoot) || !strings.HasSuffix(m.StageRoot, ".restic-stage") ||
		!validIncrementalAbsolutePath(m.PackageObjectsRoot) || filepath.Base(m.PackageObjectsRoot) != "objects" ||
		m.DatabaseFile == "" || m.DatabaseFile == "." || m.DatabaseFile == ".." || strings.ContainsAny(m.DatabaseFile, "/\\\x00\r\n") ||
		m.DatabaseFile == "manifest.json" || m.DatabaseFile == stageMarker || len(m.Roots) != 2 || len(m.PackageObjects) > 30000 {
		return errors.New("backup: invalid filesystem package incremental manifest")
	}
	switch m.DatabaseBackend {
	case BackendSQLite, BackendPostgres, BackendMySQL:
	default:
		return errors.New("backup: unsupported incremental database backend")
	}
	roots := []string{m.StageRoot, filepath.Dir(m.PackageObjectsRoot), m.Roots["repositories"], m.Roots["lore_data"]}
	for i, root := range roots {
		if !validIncrementalAbsolutePath(root) {
			return errors.New("backup: invalid incremental storage root")
		}
		for _, prior := range roots[:i] {
			if pathWithin(root, prior) || pathWithin(prior, root) {
				return errors.New("backup: overlapping incremental storage roots")
			}
		}
	}
	for i, obj := range m.PackageObjects {
		if obj.Backend != "" || !obj.valid() || obj.Size > 1<<30 || (i > 0 && m.PackageObjects[i-1].ID >= obj.ID) {
			return errors.New("backup: invalid incremental package object reference")
		}
	}
	return nil
}

func startIncrementalPackages(ctx context.Context, opts CreateOptions, scope Scope, stage, dest, password string) (*packageblob.Store, []PackageObject, func(), error) {
	noop := func() {}
	if err := checkIncrementalPackageInputs(ctx, opts, scope); err != nil {
		return nil, nil, noop, err
	}
	if opts.PackageRoot == "" {
		return nil, nil, noop, nil
	}
	_, dbPath, err := store.DatabaseLocation(opts.DatabaseURL)
	if err != nil {
		return nil, nil, noop, err
	}
	paths := []string{stage, dest, password, dbPath}
	for _, root := range opts.Roots {
		paths = append(paths, root.Path)
	}
	if err := checkPackageStoreOverlap(opts.PackageRoot, paths...); err != nil {
		return nil, nil, noop, err
	}
	blobs, err := packageblob.Open(opts.PackageRoot)
	if err != nil {
		return nil, nil, noop, err
	}
	unlock, err := blobs.Acquire(ctx, true)
	if err != nil {
		return nil, nil, noop, errors.Join(err, blobs.Close())
	}
	release := func() {
		unlock()
		_ = blobs.Close()
	}
	objects, err := snapshotPackageObjects(ctx, opts.DatabaseURL)
	if err != nil {
		release()
		return nil, nil, noop, err
	}
	if hasS3PackageObjects(objects) {
		release()
		return nil, nil, noop, errors.New("backup: S3 packages require a full tar archive and configured S3 package storage")
	}
	for _, object := range objects {
		f, err := blobs.OpenVerified(ctx, object.ID, object.Size, object.SHA256)
		if err != nil {
			release()
			return nil, nil, noop, fmt.Errorf("backup: package object verification: %w", err)
		}
		if err := f.Close(); err != nil {
			release()
			return nil, nil, noop, err
		}
	}
	return blobs, objects, release, nil
}

func incrementalPackageList(stage string, paths []string, m incrementalSnapshot) (string, error) {
	f, err := os.CreateTemp(filepath.Dir(stage), ".sourcelab-restic-packages-*")
	if err != nil {
		return "", err
	}
	filename := f.Name()
	succeeded := false
	defer func() {
		if !succeeded {
			_ = f.Close()
			_ = os.Remove(filename)
		}
	}()
	write := func(p string) error {
		if !validIncrementalAbsolutePath(p) {
			return errors.New("backup: invalid restic input path")
		}
		_, err := io.WriteString(f, p+"\x00")
		return err
	}
	for _, p := range paths {
		if err := write(p); err != nil {
			return "", err
		}
	}
	for _, object := range m.PackageObjects {
		if err := write(filepath.Join(m.PackageObjectsRoot, object.ID)); err != nil {
			return "", err
		}
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	succeeded = true
	return filename, nil
}

func verifyIncrementalPackageTar(r io.Reader, m incrementalSnapshot, manifest []byte) error {
	type expected struct {
		size int64
		sum  string
	}
	want := map[string]expected{
		path.Join(m.StageRoot, "manifest.json"): {int64(len(manifest)), HashBytes(manifest)},
		path.Join(m.StageRoot, stageMarker):     {0, HashBytes(nil)},
		path.Join(m.StageRoot, m.DatabaseFile):  {m.DatabaseBytes, m.DatabaseSHA256},
	}
	for _, obj := range m.PackageObjects {
		want[path.Join(m.PackageObjectsRoot, obj.ID)] = expected{obj.Size, obj.SHA256}
	}
	tr := tar.NewReader(r)
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		name := strings.TrimSuffix(header.Name, "/")
		if name == "." || name == "" {
			continue
		}
		value := "/" + strings.TrimPrefix(name, "/")
		if !validIncrementalArchivePath(value) {
			return errors.New("backup: invalid restic tar entry")
		}
		target, ok := want[value]
		if !ok {
			root := value == m.StageRoot || value == m.PackageObjectsRoot
			insideRoot := strings.HasPrefix(value, m.StageRoot+"/") || strings.HasPrefix(value, m.PackageObjectsRoot+"/")
			if insideRoot || (root && header.Typeflag != tar.TypeDir) {
				return errors.New("backup: unexpected or duplicate file in restic package snapshot")
			}
			continue
		}
		if header.Typeflag != tar.TypeReg || header.Size != target.size {
			return errors.New("backup: wrong file type or size in restic package snapshot")
		}
		sum, n, err := hashReader(tr)
		if err != nil {
			return err
		}
		if n != target.size || sum != target.sum {
			return errors.New("backup: checksum mismatch in restic package snapshot")
		}
		delete(want, value)
	}
	if len(want) != 0 {
		return errors.New("backup: missing files in restic package snapshot")
	}
	_, err := io.Copy(io.Discard, r)
	return err
}

func readBackIncrementalPackages(ctx context.Context, runner CommandRunner, args, env []string, id string, m incrementalSnapshot, manifest []byte) error {
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := runner.Run(ctx, "restic", append(args, "dump", id, "/"), env, nil, writer, io.Discard)
		_ = writer.CloseWithError(err)
		done <- err
	}()
	verifyErr := verifyIncrementalPackageTar(reader, m, manifest)
	_ = reader.CloseWithError(verifyErr)
	childErr := <-done
	return errors.Join(verifyErr, childErr)
}
