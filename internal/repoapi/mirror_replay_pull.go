package repoapi

import (
	"context"
	"errors"

	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
)

func (e localMirrorEndpoint) replayPullPipeline(remote mirrorjob.Endpoint, guard func(context.Context) error) *mirrorjob.ReplayPipeline {
	// These values refer only to this leased job's disposable checkout. On
	// failure a later worker confirms the durable exact receipt before replaying.
	var workspace, prepared string
	return &mirrorjob.ReplayPipeline{
		Range: func(ctx context.Context, base, tip string) ([]mirrorjob.ReplayRevision, error) {
			if err := guard(ctx); err != nil {
				return nil, err
			}
			return mirrorjob.ReadGitReplayRange(ctx, remote, base, tip)
		},
		Prepare: func(ctx context.Context, expected string, commits []mirrorjob.ReplayRevision) (string, string, error) {
			if len(commits) == 0 || !fullMergeHash(expected, 64) {
				return "", "", mirrorjob.ErrReplayAncestry
			}
			if err := guard(ctx); err != nil {
				return "", "", err
			}
			repo, base, token, err := e.access(ctx, true)
			if err != nil {
				return "", "", err
			}
			if tip, err := e.server.mirrorBranchTip(ctx, base, token, e.branch); err != nil || tip != expected {
				return "", "", errors.New("native Lore destination moved before preparing replay")
			}
			parent, _, err := e.pinnedReadWithCleanup(ctx, repo, expected)
			if err != nil {
				return "", "", err
			}
			// The parent's verified byte store may be reused by the next
			// offline verification. Keep it for the leased workspace lifetime.
			dir, _, err := e.pinnedClone(ctx, repo, token, e.branch, expected)
			if err != nil {
				return "", "", err
			}
			rows, err := e.server.mergeLore(ctx, dir, "", true, "branch", "list")
			if err != nil || !hasMergeBranch(rows, e.branch, expected) {
				return "", "", errors.New("replay checkout does not match the Lore destination")
			}
			var digest string
			for _, commit := range commits {
				if err := guard(ctx); err != nil {
					return "", "", err
				}
				src, cleanup, err := mirrorjob.ReadGitReplaySnapshot(ctx, remote, commit.ID)
				if err != nil {
					return "", "", err
				}
				if src.Revision != commit.ID {
					cleanup()
					return "", "", mirrorjob.ErrReplayAncestry
				}
				result, verified, err := mirrorbridge.LoreReplayCandidate(ctx, e.binary, dir, parent.Revision, src, parent, commit.Message, e.workspace)
				cleanup()
				if err != nil {
					return "", "", err
				}
				parent, digest = verified, result.Digest
			}
			workspace, prepared = dir, parent.Revision
			return parent.Revision, digest, nil
		},
		Publish: func(ctx context.Context, expected, candidate string, _ int) error {
			if err := guard(ctx); err != nil {
				return err
			}
			if workspace == "" || prepared != candidate {
				return errors.New("missing verified Lore replay checkout")
			}
			_, base, token, err := e.access(ctx, true)
			if err != nil {
				return err
			}
			if tip, err := e.server.mirrorBranchTip(ctx, base, token, e.branch); err != nil || tip != expected {
				return errors.New("native Lore destination moved before publishing replay")
			}
			if err := guard(ctx); err != nil {
				return err
			}
			// Official unforced push publishes the verified multi-commit chain
			// in one operation, rejecting a stale or protected branch. Never
			// fetch/sync the local candidate or force the update.
			return e.server.runMirrorTransfer(ctx, workspace, token, "push", e.branch)
		},
	}
}
