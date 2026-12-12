package mirrorjob

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/Open-VCS/VersionLab/internal/mirrorbridge"
)

type gitEndpoint struct {
	remote    mirrorbridge.GitHTTPSRemote
	workspace string
	snapshot  *mirrorbridge.Snapshot
}

// OpenGitEndpoint opens a job-owned bare workspace. The caller must enforce
// the configured remote and workspace disk quota before opening it.
func OpenGitEndpoint(ctx context.Context, parent string, remote mirrorbridge.GitHTTPSRemote) (Endpoint, func(), error) {
	if !filepath.IsAbs(parent) {
		return nil, nil, errors.New("mirror scratch path must be absolute")
	}
	dir, err := os.MkdirTemp(parent, "git-")
	if err != nil {
		return nil, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	if err := mirrorbridge.InitGitWorkspace(ctx, dir); err != nil {
		cleanup()
		return nil, nil, err
	}
	return &gitEndpoint{remote: remote, workspace: dir}, cleanup, nil
}

func (g *gitEndpoint) Read(ctx context.Context) (*mirrorbridge.Snapshot, error) {
	if g.snapshot != nil {
		tip, err := g.remote.Tip(ctx, g.workspace)
		if err != nil {
			return nil, err
		}
		if tip == "" {
			return nil, nil
		}
		if tip == g.snapshot.Revision {
			return g.snapshot, nil
		}
	}
	folder, err := os.MkdirTemp(g.workspace, "spool-")
	if err != nil {
		return nil, err
	}
	snapshot, err := g.remote.ReadTo(ctx, g.workspace, folder)
	if errors.Is(err, mirrorbridge.ErrGitBranchMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g.snapshot = &snapshot
	return g.snapshot, nil
}

func (g *gitEndpoint) Publish(ctx context.Context, expected string, source mirrorbridge.Snapshot) (string, error) {
	// Runner previously read the pinned parent into this job's bare workspace.
	result, uploads, err := mirrorbridge.GitCandidateWithLFS(ctx, g.workspace, expected, source)
	if err != nil {
		return "", err
	}
	if !result.Changed {
		tip, err := g.remote.Tip(ctx, g.workspace)
		if err != nil || tip != expected || tip == "" {
			return "", mirrorbridge.ErrGitRemoteConflict
		}
		return tip, nil
	}
	if len(uploads) > 0 {
		tip, err := g.remote.Tip(ctx, g.workspace)
		if err != nil {
			return "", err
		}
		if tip != expected {
			return "", mirrorbridge.ErrGitRemoteConflict
		}
		if err := g.remote.UploadLFS(ctx, g.workspace, uploads); err != nil {
			return "", err
		}
	}
	if err := g.remote.Publish(ctx, g.workspace, expected, result.Revision); err != nil {
		return "", err
	}
	return result.Revision, nil
}

// PrepareReplay stages the complete Git chain and its LFS objects without
// advancing the destination ref. There is exactly one CAS for publication.
func PrepareReplay(ctx context.Context, endpoint Endpoint, expected string, revisions []ReplayRevision, read ReplaySnapshot, guard func(context.Context) error) (string, string, error) {
	g, ok := endpoint.(*gitEndpoint)
	if !ok || len(revisions) == 0 {
		return "", "", errors.New("Git history target unavailable")
	}
	parent, digest := expected, ""
	for _, revision := range revisions {
		if err := guard(ctx); err != nil {
			return "", "", err
		}
		snapshot, cleanup, err := read(ctx, revision.ID)
		if err != nil {
			return "", "", err
		}
		if snapshot.Revision != revision.ID {
			cleanup()
			return "", "", errors.New("replay snapshot does not match the pinned revision")
		}
		result, uploads, err := mirrorbridge.GitReplayCandidate(ctx, g.workspace, parent, snapshot, revision.Message)
		if err == nil && len(uploads) > 0 {
			if err = guard(ctx); err == nil {
				err = g.remote.UploadLFS(ctx, g.workspace, uploads)
			}
		}
		cleanup()
		if err != nil {
			return "", "", err
		}
		if !result.Changed || result.Revision == "" {
			return "", "", errors.New("invalid replay candidate")
		}
		parent, digest = result.Revision, result.Digest
	}
	return parent, digest, nil
}

func PublishReplay(ctx context.Context, endpoint Endpoint, expected, candidate string, count int) error {
	g, ok := endpoint.(*gitEndpoint)
	if !ok {
		return errors.New("Git history target unavailable")
	}
	return g.remote.PublishLinearReplay(ctx, g.workspace, expected, candidate, count)
}

// ReadGitReplayRange pins the Git source and deepens only to the accepted
// batch bound; the Git workspace stays private for the lifetime of the job.
func ReadGitReplayRange(ctx context.Context, endpoint Endpoint, base, tip string) ([]ReplayRevision, error) {
	g, ok := endpoint.(*gitEndpoint)
	if !ok {
		return nil, ErrReplayAncestry
	}
	got, err := g.remote.ReplayRange(ctx, g.workspace, base, tip)
	if errors.Is(err, mirrorbridge.ErrGitReplayRange) {
		return nil, ErrReplayAncestry
	}
	if err != nil {
		return nil, err
	}
	out := make([]ReplayRevision, 0, len(got))
	for _, revision := range got {
		out = append(out, ReplayRevision{ID: revision.ID, Message: revision.Message})
	}
	return out, nil
}

func ReadGitReplaySnapshot(ctx context.Context, endpoint Endpoint, revision string) (mirrorbridge.Snapshot, func(), error) {
	g, ok := endpoint.(*gitEndpoint)
	if !ok {
		return mirrorbridge.Snapshot{}, nil, ErrReplayAncestry
	}
	scratch, err := os.MkdirTemp(g.workspace, "replay-lfs-")
	if err != nil {
		return mirrorbridge.Snapshot{}, nil, err
	}
	cleanup := func() { _ = os.RemoveAll(scratch) }
	snapshot, err := g.remote.ReplaySnapshot(ctx, g.workspace, scratch, revision)
	if err != nil {
		cleanup()
		return mirrorbridge.Snapshot{}, nil, err
	}
	return snapshot, cleanup, nil
}
