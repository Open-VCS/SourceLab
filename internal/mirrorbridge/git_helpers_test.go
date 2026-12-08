package mirrorbridge

import (
	"context"
	"errors"
	"os"
)

// The original compact fixtures compare inline bytes; production always
// keeps the spooled snapshot supplied by GitSnapshotWithLFS.
func GitSnapshot(ctx context.Context, dir, revision string) (Snapshot, error) {
	spool, err := os.MkdirTemp("", "git-fixture-")
	if err != nil {
		return Snapshot{}, err
	}
	defer os.RemoveAll(spool)
	s, err := GitSnapshotWithLFS(ctx, dir, revision, spool, nil)
	if err != nil {
		return Snapshot{}, err
	}
	for i, f := range s.Files {
		data, err := os.ReadFile(f.DiskPath)
		if err != nil {
			return Snapshot{}, err
		}
		s.Files[i] = File{Path: f.Path, Executable: f.Executable, Data: data}
	}
	return s, nil
}

func GitCandidate(ctx context.Context, dir, parent string, source Snapshot) (Result, error) {
	candidate, uploads, err := GitCandidateWithLFS(ctx, dir, parent, source)
	if len(uploads) > 0 {
		return Result{}, errors.New("test fixture does not stage remote LFS uploads")
	}
	return candidate, err
}

func (r GitHTTPSRemote) Read(ctx context.Context, dir string) (Snapshot, error) {
	tip, _, err := r.fetchPin(ctx, dir)
	if err != nil {
		return Snapshot{}, err
	}
	return GitSnapshot(ctx, dir, tip)
}
