package mirrorjob

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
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
