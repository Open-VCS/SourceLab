package backup

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/store"
)

type Mode string

const (
	ModeFull        Mode = "full"
	ModeIncremental Mode = "incremental"
)

type incrementalSnapshot struct {
	FormatVersion      int               `json:"format_version"`
	SourceLabVersion   string            `json:"sourcelab_version"`
	LoreVersion        string            `json:"lore_version"`
	Scope              Scope             `json:"scope"`
	DatabaseFile       string            `json:"database_file"`
	DatabaseBackend    string            `json:"database_backend"`
	Roots              map[string]string `json:"storage_roots,omitempty"`
	StageRoot          string            `json:"stage_root,omitempty"`
	DatabaseSHA256     string            `json:"database_sha256,omitempty"`
	DatabaseBytes      int64             `json:"database_bytes,omitempty"`
	PackageObjectsRoot string            `json:"package_objects_root,omitempty"`
	PackageObjects     []PackageObject   `json:"package_objects,omitempty"`
}

func (s Schedule) incrementalSettings(dest string) (CommandRunner, []string, []string, error) {
	runner := s.CreateOptions.Runner
	if runner == nil {
		runner = execRunner{isolated: s.Policy.ResticB2Repository != ""}
	}
	if _, err := runner.LookPath("restic"); err != nil {
		return nil, nil, nil, errors.New("incremental backups require restic on PATH")
	}
	pass := s.Policy.ResticPasswordFile
	if !filepath.IsAbs(pass) || filepath.Clean(pass) != pass {
		return nil, nil, nil, errors.New("incremental backups require an operator-mounted restic password file")
	}
	info, err := os.Stat(pass)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return nil, nil, nil, errors.New("restic password file must exist with access restricted to its owner")
	}
	parent, err := filepath.Abs(filepath.Dir(s.StateFile))
	if err != nil {
		return nil, nil, nil, err
	}
	passReal, err := filepath.EvalSymlinks(pass)
	if err != nil {
		return nil, nil, nil, err
	}
	for _, root := range s.CreateOptions.Roots {
		source, err := filepath.EvalSymlinks(root.Path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, nil, nil, err
		}
		source, err = filepath.Abs(source)
		if err != nil {
			return nil, nil, nil, err
		}
		if pathWithin(parent, source) || pathWithin(passReal, source) {
			return nil, nil, nil, errors.New("backup state and restic password must be outside the archived repository and Lore roots")
		}
	}
	// Unset inherited password commands because they can execute programs.
	env := []string{"RESTIC_PASSWORD_FILE=" + pass, "RESTIC_PASSWORD=", "RESTIC_PASSWORD_COMMAND=", "RESTIC_REPOSITORY_FILE=", "RESTIC_REPOSITORY="}
	args := []string{"--no-cache", "--repo", dest}
	if s.Policy.ResticB2Repository != "" {
		remoteArgs, remoteEnv, err := s.b2ResticOptions(dest)
		if err != nil {
			return nil, nil, nil, err
		}
		args = append(args, remoteArgs...)
		env = append(env, remoteEnv...)
	}
	return runner, args, env, nil
}

func (s Schedule) incrementalPreflight(ctx context.Context, dest string) error {
	runner, args, env, err := s.incrementalSettings(dest)
	if err != nil {
		return err
	}
	if err := runner.Run(ctx, "restic", append(args, "cat", "config"), env, nil, io.Discard, io.Discard); err != nil {
		return errors.New("cannot open the initialized restic repository using the configured password file")
	}
	return nil
}

func (s Schedule) incremental(ctx context.Context, scope Scope, dest string) (string, error) {
	if s.CreateOptions.PackageRoot != "" && scope != ScopeFull {
		if err := checkIncrementalPackageInputs(ctx, s.CreateOptions, scope); err != nil {
			return "", err
		}
	}
	runner, args, env, err := s.incrementalSettings(dest)
	if err != nil {
		return "", err
	}
	dialect, _, err := store.DatabaseLocation(s.CreateOptions.DatabaseURL)
	if err != nil {
		return "", err
	}
	stage, err := filepath.Abs(s.StateFile + ".restic-stage")
	if err != nil {
		return "", err
	}
	localDest := dest
	if s.Policy.ResticB2Repository != "" {
		localDest = ""
	}
	blobs, objects, release, err := startIncrementalPackages(ctx, s.CreateOptions, scope, stage, localDest, s.Policy.ResticPasswordFile)
	if err != nil {
		return "", err
	}
	defer func() { release() }()
	// Fixed private staging path lets restic reuse and locate successive
	// uncompressed DB snapshots. Never repurpose an existing directory
	// unless it can be proven to be the prior controlled staging directory.
	if err := prepareIncrementalStage(stage); err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	dumpRunner := s.CreateOptions.Runner
	if dumpRunner == nil {
		dumpRunner = execRunner{}
	}
	db, err := dumpDatabaseWithPackages(ctx, dialect, s.CreateOptions.DatabaseURL, stage, dumpRunner, len(objects) != 0)
	if err != nil {
		return "", err
	}
	metadata := incrementalSnapshot{
		FormatVersion: 1, SourceLabVersion: s.CreateOptions.SourceLabVersion, LoreVersion: s.CreateOptions.LoreVersion,
		Scope: scope, DatabaseFile: filepath.Base(db.Path), DatabaseBackend: db.Backend,
	}
	src := []string{stage}
	if scope == ScopeFull {
		roots, _, err := prepareRoots(s.CreateOptions.Roots)
		if err != nil {
			return "", err
		}
		if len(roots) != 2 || !roots[0].exists || !roots[1].exists {
			return "", errors.New("full backup requires both Lore and workspace storage roots")
		}
		metadata.Roots = make(map[string]string, len(roots))
		for _, root := range roots {
			resolved, err := filepath.EvalSymlinks(root.abs)
			if err != nil || resolved != root.abs {
				return "", errors.New("incremental backup requires non-symlink storage roots")
			}
			metadata.Roots[root.kind] = root.abs
			src = append(src, root.abs)
		}
	}
	if blobs != nil {
		metadata.FormatVersion = packageIncrementalVersion
		metadata.StageRoot = stage
		metadata.PackageObjectsRoot = blobs.ObjectsPath()
		metadata.PackageObjects = objects
		if dialect == store.DialectSQLite {
			if err := checkSQLitePackageSnapshot(ctx, db.Path, objects); err != nil {
				return "", err
			}
		}
		f, err := os.Open(db.Path)
		if err != nil {
			return "", err
		}
		metadata.DatabaseSHA256, metadata.DatabaseBytes, err = hashReader(contextReader{ctx, f})
		if err := errors.Join(err, f.Close()); err != nil {
			return "", err
		}
		if err := metadata.validatePackageSnapshot(); err != nil {
			return "", err
		}
	}
	data, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return "", err
	}
	if len(data) > maxManifestBytes {
		return "", errors.New("backup: incremental manifest exceeds limit")
	}
	if err := os.WriteFile(filepath.Join(stage, "manifest.json"), data, 0o600); err != nil {
		return "", err
	}
	out := &resticSummary{}
	backupArgs := append(append([]string{}, args...), "backup", "--json", "--host", "sourcelab", "--tag", "sourcelab", "--tag", string(scope), "--group-by", "host,paths,tags")
	if blobs != nil {
		list, err := incrementalPackageList(stage, src, metadata)
		if err != nil {
			return "", err
		}
		defer os.Remove(list)
		backupArgs = append(backupArgs, "--files-from-raw", list)
	} else {
		backupArgs = append(backupArgs, "--")
		backupArgs = append(backupArgs, src...)
	}
	if err := runner.Run(ctx, "restic", backupArgs, env, nil, out, io.Discard); err != nil {
		return "", fmt.Errorf("restic backup did not complete: %w", err)
	}
	release()
	release = func() {}
	if !validSnapshotID(out.id) {
		return "", errors.New("restic did not return a valid snapshot ID")
	}
	// Restic checks authenticity while decoding uploaded blobs. Stream a full
	// read-back of this snapshot without writing a second plaintext copy.
	if blobs != nil {
		if err := readBackIncrementalPackages(ctx, runner, args, env, out.id, metadata, data); err != nil {
			return "", fmt.Errorf("restic package snapshot could not be fully read back: %w", err)
		}
		return out.id, nil
	}
	if err := runner.Run(ctx, "restic", append(args, "dump", out.id, "/"), env, nil, io.Discard, io.Discard); err != nil {
		return "", fmt.Errorf("restic snapshot could not be fully read back: %w", err)
	}
	return out.id, nil
}

const stageMarker = ".sourcelab-restic-stage"

func prepareIncrementalStage(stage string) error {
	if err := os.Mkdir(stage, 0o700); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		fi, err := os.Lstat(stage)
		if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
			return errors.New("unexpected restic staging directory")
		}
		marker, err := os.Lstat(filepath.Join(stage, stageMarker))
		if err != nil || !marker.Mode().IsRegular() || marker.Size() != 0 || marker.Mode().Perm() != 0o600 {
			return errors.New("missing restic staging marker")
		}
		// Recover a plaintext snapshot left by an interruption, under the
		// per-instance lock. RemoveAll does not follow symlinks.
		if err := os.RemoveAll(stage); err != nil {
			return err
		}
		if err := os.Mkdir(stage, 0o700); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(stage, stageMarker), nil, 0o600); err != nil {
		_ = os.Remove(stage)
		return err
	}
	return nil
}

type resticSummary struct {
	line []byte
	id   string
}

func (s *resticSummary) Write(p []byte) (int, error) {
	n := len(p)
	for len(p) > 0 {
		j := bytes.IndexByte(p, '\n')
		end := j
		if j < 0 {
			end = len(p)
		}
		if len(s.line)+end > 1<<20 {
			return 0, errors.New("oversized restic output line")
		}
		s.line = append(s.line, p[:end]...)
		if j < 0 {
			break
		}
		var summary struct {
			Type string `json:"message_type"`
			ID   string `json:"snapshot_id"`
		}
		if json.Unmarshal(s.line, &summary) == nil && summary.Type == "summary" {
			s.id = summary.ID
		}
		s.line = s.line[:0]
		p = p[end+1:]
	}
	return n, nil
}
func validSnapshotID(id string) bool {
	if len(id) != 64 || strings.Trim(id, "0") == "" {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}
