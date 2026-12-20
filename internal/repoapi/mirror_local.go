package repoapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
)

type mirrorReadEnvironmentProvider interface {
	MirrorReadEnvironment(string, string) []string
}

// localMirrorEndpoint never uses the shared browse workspace for a write. The
// actor is an explicitly configured principal, not a remotely supplied ID.
type localMirrorEndpoint struct {
	server                                         *Server
	beforePublish                                  func(context.Context) error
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
	snapshot, _, err := e.pinnedReadWithCleanup(ctx, repo, pin)
	return snapshot, err
}

func (e localMirrorEndpoint) pinnedReadWithCleanup(ctx context.Context, repo *repository, pin string) (mirrorbridge.Snapshot, func(), error) {
	if !filepath.IsAbs(e.workspace) {
		return mirrorbridge.Snapshot{}, nil, errors.New("local mirror has no job-private snapshot spool")
	}
	cli, ok := e.server.lore.(mirrorReadEnvironmentProvider)
	if !ok {
		return mirrorbridge.Snapshot{}, nil, errors.New("native mirror streaming reads unavailable")
	}
	token, err := e.server.accessToken(ctx, e.actor)
	if err != nil {
		return mirrorbridge.Snapshot{}, nil, errors.New("local mirror credential unavailable")
	}
	bare, removeBare, err := e.pinnedCloneMode(ctx, repo, token, e.branch, pin, true)
	if err != nil {
		return mirrorbridge.Snapshot{}, nil, err
	}
	defer removeBare()
	// Inspect the complete, exact manifest before asking Lore to materialize
	// any repository-controlled path in a private checkout.
	token, err = e.server.accessToken(ctx, e.actor)
	if err != nil {
		return mirrorbridge.Snapshot{}, nil, errors.New("local mirror credential unavailable")
	}
	plan, err := mirrorbridge.PlanRemoteLoreCheckout(ctx, e.binary, bare, pin, cli.MirrorReadEnvironment(filepath.Dir(bare), token))
	if err != nil {
		return mirrorbridge.Snapshot{}, nil, errors.Join(mirrorjob.ErrLocalManifestFailed, err)
	}
	token, err = e.server.accessToken(ctx, e.actor)
	if err != nil {
		return mirrorbridge.Snapshot{}, nil, errors.New("local mirror credential unavailable")
	}
	dir, cleanup, err := e.pinnedClone(ctx, repo, token, e.branch, pin)
	if err != nil {
		return mirrorbridge.Snapshot{}, nil, err
	}
	snapshot, err := plan.Read(ctx, e.binary, dir, e.branch, cli.MirrorReadEnvironment(filepath.Dir(dir), ""))
	if err != nil {
		cleanup()
		return mirrorbridge.Snapshot{}, nil, errors.Join(mirrorjob.ErrLocalSnapshotFailed, err)
	}
	// The snapshot points into this job-owned checkout. Release the checkout
	// with the job workspace, after any digest and publication reads.
	return snapshot, cleanup, nil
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
	if err != nil {
		return "", mirrorjob.ErrLocalTipUnavailable
	}
	if tip != expected {
		return "", mirrorjob.ErrLocalTargetMoved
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
		return "", errors.Join(mirrorjob.ErrLocalCandidateFailed, mirrorbridge.ErrLoreCandidatePinned)
	}
	cli, ok := e.server.lore.(mirrorReadEnvironmentProvider)
	if !ok {
		return "", errors.New("native mirror staging environment unavailable")
	}
	token, err = e.server.accessToken(ctx, e.actor)
	if err != nil {
		return "", errors.New("local mirror credential unavailable")
	}
	scratch := filepath.Dir(dir)
	candidate, err := mirrorbridge.LoreCandidateFromSnapshot(ctx, e.binary, dir, expected, source, old, mirrorbridge.LoreCandidateEnvironment{
		Local: cli.MirrorReadEnvironment(scratch, ""), StageRead: cli.MirrorReadEnvironment(scratch, token),
	})
	if err != nil {
		return "", errors.Join(mirrorjob.ErrLocalCandidateFailed, err)
	}
	token, err = e.server.accessToken(ctx, e.actor)
	if err != nil {
		return "", errors.New("local mirror credential unavailable")
	}
	tip, err = e.server.mirrorBranchTip(ctx, base, token, e.branch)
	if err != nil {
		return "", mirrorjob.ErrLocalTipUnavailable
	}
	if tip != expected {
		return "", mirrorjob.ErrLocalTargetMoved
	}
	var pushErr error
	if candidate.Changed {
		if e.beforePublish != nil {
			if err := e.beforePublish(ctx); err != nil {
				return "", err
			}
		}
		// Stock Lore rejects an unforced stale push, including a concurrent
		// writer after the preflight above, and enforces branch policy.
		pushErr = e.server.runMirrorTransfer(ctx, dir, token, "push", e.branch)
	}
	// A push may have reached Lore even if the client lost its response.
	// Accept only an independently verified exact candidate; never retry a
	// publication or treat a different tip as successful in this call.
	token, err = e.server.accessToken(ctx, e.actor)
	if err == nil {
		tip, err = e.server.mirrorBranchTip(ctx, base, token, e.branch)
		if err == nil && tip == candidate.Revision {
			return tip, nil
		}
	}
	if pushErr != nil {
		return "", mirrorjob.ErrLocalPushUnconfirmed
	}
	return "", mirrorjob.ErrLocalPublishUnverified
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
