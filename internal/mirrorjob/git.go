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
	return gitEndpoint{remote: remote, workspace: dir}, cleanup, nil
}

func (g gitEndpoint) Read(ctx context.Context) (*mirrorbridge.Snapshot, error) {
	snapshot, err := g.remote.Read(ctx, g.workspace)
	if errors.Is(err, mirrorbridge.ErrGitBranchMissing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &snapshot, nil
}

func (g gitEndpoint) Publish(ctx context.Context, expected string, source mirrorbridge.Snapshot) (string, error) {
	// Runner previously read the pinned parent into this job's bare workspace.
	result, err := mirrorbridge.GitCandidate(ctx, g.workspace, expected, source)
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
	if err := g.remote.Publish(ctx, g.workspace, expected, result.Revision); err != nil {
		return "", err
	}
	return result.Revision, nil
}
