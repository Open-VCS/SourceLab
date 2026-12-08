package repoapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
)

// localMirrorEndpoint never uses the shared browse workspace for a write. The
// actor is an explicitly configured principal, not a remotely supplied ID.
type localMirrorEndpoint struct {
	server                                         *Server
	repositoryID, branch, actor, binary, workspace string
}

var _ mirrorjob.Endpoint = localMirrorEndpoint{}

func (e localMirrorEndpoint) access(ctx context.Context, write bool) (*repository, string, string, error) {
	if e.actor == "" || e.server.remote == "" || !fullMergeHash(e.branch, 32) || !filepath.IsAbs(e.binary) {
		return nil, "", "", errors.New("local mirror endpoint is not configured")
	}
	s := e.server
	repo, err := s.findRepository(ctx, e.repositoryID)
	if err != nil || repo == nil || !repo.isUserVisible() || (write && repo.Archived) {
		return nil, "", "", errors.New("local mirror repository unavailable")
	}
	permission := permViewRepository
	if write {
		permission = permPushRepository
	}
	if allowed, err := s.hasRepositoryPermission(ctx, repo, e.actor, permission); err != nil || !allowed {
		return nil, "", "", errors.New("local mirror access denied")
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil {
		return nil, "", "", errors.New("local mirror repository storage unavailable")
	}
	token, err := s.accessToken(ctx, e.actor)
	if err != nil {
		return nil, "", "", errors.New("local mirror credential unavailable")
	}
	return repo, dir, token, nil
}

func (e localMirrorEndpoint) pinnedClone(ctx context.Context, repo *repository, token, branch, revision string) (string, func(), error) {
	return e.pinnedCloneMode(ctx, repo, token, branch, revision, false)
}

func (e localMirrorEndpoint) pinnedCloneMode(ctx context.Context, repo *repository, token, branch, revision string, bare bool) (string, func(), error) {
	if !fullMergeHash(revision, 64) {
		return "", nil, errors.New("local mirror requires a pinned Lore revision")
	}
	s := e.server
	parent := e.workspace
	if parent == "" {
		parent = filepath.Join(s.root, ".sourcelab-mirrors")
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", nil, errors.New("cannot open private mirror workspace")
	}
	scratch, err := os.MkdirTemp(parent, "sync-")
	if err != nil {
		return "", nil, errors.New("cannot open private mirror workspace")
	}
	cleanup := func() { _ = os.RemoveAll(scratch) }
	dir := filepath.Join(scratch, "checkout")
	args := []string{"--cache", "clone", "--revision", branch + "@" + revision, s.remoteURL(repo), dir}
	if bare {
		args = append(args, "--bare")
	}
	if err := s.runMirrorTransfer(ctx, scratch, token, args...); err != nil || !mergeCloneMatches(dir, repo) {
		cleanup()
		return "", nil, mirrorjob.ErrLocalCheckoutFailed
	}
	return dir, cleanup, nil
}

func (e localMirrorEndpoint) Read(ctx context.Context) (*mirrorbridge.Snapshot, error) {
	repo, base, token, err := e.access(ctx, false)
	if err != nil {
		return nil, err
	}
	tip, err := e.server.mirrorBranchTip(ctx, base, token, e.branch)
	if err != nil {
		// Missing/configured wrong branch, denied requests, and unreachable
		// remotes must not be conflated. This endpoint requires an existing
		// Lore branch; it never auto-creates or recreates the mirror target.
		return nil, mirrorjob.ErrLocalTipUnavailable
	}
	snap, err := e.pinnedRead(ctx, repo, tip)
	if err != nil {
		return nil, err
	}
	return &snap, nil
}

func (e localMirrorEndpoint) pinnedRead(ctx context.Context, repo *repository, pin string) (mirrorbridge.Snapshot, error) {
	if !filepath.IsAbs(e.workspace) {
		return mirrorbridge.Snapshot{}, errors.New("local mirror has no job-private snapshot spool")
	}
	cli, ok := e.server.lore.(interface {
		MirrorReadEnvironment(string, string) []string
	})
	if !ok {
		return mirrorbridge.Snapshot{}, errors.New("native mirror streaming reads unavailable")
	}
	token, err := e.server.accessToken(ctx, e.actor)
	if err != nil {
		return mirrorbridge.Snapshot{}, errors.New("local mirror credential unavailable")
	}
	dir, cleanup, err := e.pinnedCloneMode(ctx, repo, token, e.branch, pin, true)
	if err != nil {
		return mirrorbridge.Snapshot{}, err
	}
	defer cleanup()
	// Read the verified pin's regular files to generated private names.
	// No repository-controlled path is checked out until after validation.
	environment := localMirrorEnvironment(time.Now, func(ctx context.Context) (string, error) {
		return e.server.accessToken(ctx, e.actor)
	}, func(token string) []string {
		return cli.MirrorReadEnvironment(filepath.Dir(dir), token)
	})
	snapshot, err := mirrorbridge.ReadRemoteLoreSnapshotWithEnvironment(ctx, e.binary, dir, pin, e.workspace, environment)
	if err != nil {
		return mirrorbridge.Snapshot{}, errors.Join(mirrorjob.ErrLocalSnapshotFailed, err)
	}
	return snapshot, nil
}

// The server's managed credentials expire in two minutes. Refresh at half
// that lifetime before starting another native child; a large tree can take
// much longer than one token lifetime to stream from its pinned revision.
func localMirrorEnvironment(now func() time.Time, access func(context.Context) (string, error), build func(string) []string) func(context.Context) ([]string, error) {
	var renewAt time.Time
	var env []string
	return func(ctx context.Context) ([]string, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		at := now()
		if !at.Before(renewAt) {
			token, err := access(ctx)
			if err != nil {
				return nil, errors.New("local mirror credential unavailable")
			}
			env = build(token)
			renewAt = at.Add(time.Minute)
		}
		return env, nil
	}
}

func (e localMirrorEndpoint) Publish(ctx context.Context, expected string, source mirrorbridge.Snapshot) (string, error) {
	if !fullMergeHash(expected, 64) {
		return "", errors.New("local mirror requires an existing destination branch")
	}
	repo, base, token, err := e.access(ctx, true)
	if err != nil {
		return "", err
	}
	tip, err := e.server.mirrorBranchTip(ctx, base, token, e.branch)
	if err != nil || tip != expected {
		return "", errors.New("local mirror destination moved")
	}
	old, err := e.pinnedRead(ctx, repo, expected)
	if err != nil {
		return "", err
	}
	token, err = e.server.accessToken(ctx, e.actor)
	if err != nil {
		return "", errors.New("local mirror credential unavailable")
	}
	dir, cleanup, err := e.pinnedClone(ctx, repo, token, e.branch, expected)
	if err != nil {
		return "", err
	}
	defer cleanup()
	rows, err := e.server.mergeLore(ctx, dir, "", true, "branch", "list")
	if err != nil || !hasMergeBranch(rows, e.branch, expected) {
		return "", errors.New("local mirror checkout does not match the destination")
	}
	candidate, err := mirrorbridge.LoreCandidateFromSnapshot(ctx, e.binary, dir, expected, source, old, nil)
	if err != nil {
		return "", err
	}
	token, err = e.server.accessToken(ctx, e.actor)
	if err != nil {
		return "", errors.New("local mirror credential unavailable")
	}
	tip, err = e.server.mirrorBranchTip(ctx, base, token, e.branch)
	if err != nil || tip != expected {
		return "", errors.New("local mirror destination moved")
	}
	if candidate.Changed {
		// Stock Lore rejects an unforced stale push, including a concurrent
		// writer after the preflight above, and enforces branch policy.
		if err := e.server.runMirrorTransfer(ctx, dir, token, "push", e.branch); err != nil {
			return "", errors.New("local mirror push was rejected")
		}
	}
	token, err = e.server.accessToken(ctx, e.actor)
	if err != nil {
		return "", errors.New("local mirror credential unavailable")
	}
	tip, err = e.server.mirrorBranchTip(ctx, base, token, e.branch)
	if err != nil || tip != candidate.Revision {
		return "", errors.New("local mirror publication could not be verified")
	}
	return tip, nil
}

func (s *Server) runMirrorTransfer(ctx context.Context, dir, token string, args ...string) error {
	cli, ok := s.lore.(interface {
		RunMirrorTransfer(context.Context, string, string, ...string) error
	})
	if !ok {
		return errors.New("native mirror transfers unavailable")
	}
	if err := cli.RunMirrorTransfer(ctx, dir, token, append([]string{"--json", "--no-block"}, args...)...); err != nil {
		return errors.New("native mirror transfer failed")
	}
	return nil
}

func (s *Server) runMirrorLore(ctx context.Context, dir, token string, offline bool, args ...string) ([]loreEvent, error) {
	if offline || token == "" {
		return s.mergeLore(ctx, dir, "", offline, args...)
	}
	cli, ok := s.lore.(interface {
		RunWithAccessToken(context.Context, string, string, ...string) (string, error)
	})
	if !ok {
		return nil, errors.New("private mirror credentials unavailable")
	}
	// A Code/Branches refresh can briefly hold the shared native workspace.
	// Let the CLI wait within its context deadline instead of dropping a sync
	// immediately for an ordinary concurrent read.
	raw, err := cli.RunWithAccessToken(ctx, dir, token, append([]string{"--json"}, args...)...)
	if err != nil {
		return nil, errors.New("native mirror operation failed")
	}
	return parseLoreEvents(raw), nil
}

func (s *Server) mirrorBranchTip(ctx context.Context, dir, token, id string) (string, error) {
	rows, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "info", id)
	if row, ok := branchFromInfo(rows, id); err == nil && ok {
		return row.Revision, nil
	}
	return "", errors.New("native mirror branch unavailable")
}
