package repoapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/pullcommits"
)

const (
	pullCommitProbeLimit    = 2048
	pullCommitVerifyTimeout = 12 * time.Second
)

type verifiedPullCommitCount struct {
	verified bool
	count    int64
}

// verifyPullCommitPolicy runs outside a database write transaction. Admissions
// call permit again inside the write before changing any pull request pins.
func (s *Server) verifyPullCommitPolicy(ctx context.Context, workspace, token string, repo *repository, base, head string) (verifiedPullCommitCount, error) {
	limit := s.configuration.PullMaxCommits()
	if limit == 0 {
		return verifiedPullCommitCount{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, pullCommitVerifyTimeout)
	defer cancel()
	if !fullMergeHash(base, 64) || !fullMergeHash(head, 64) || repo == nil || repo.LoreRepositoryID == nil || !fullMergeHash(*repo.LoreRepositoryID, 32) {
		return verifiedPullCommitCount{}, pullCommitPolicyError(pullcommits.ErrUnverified)
	}
	base, head = strings.ToLower(base), strings.ToLower(head)
	number, err := pullcommits.Count(ctx, base, head, limit, pullCommitProbeLimit, func(ctx context.Context, revision string) ([]string, error) {
		events, err := s.mergeLore(ctx, workspace, "", true, "revision", "info", revision)
		if err == nil {
			if metadata, valid := parseCommitDetail(events, *repo.LoreRepositoryID, revision); valid {
				return metadata.Parents, nil
			}
		}
		if ctx.Err() != nil || s.remote == "" {
			return nil, pullcommits.ErrUnverified
		}
		events, err = s.mergeLore(ctx, workspace, token, false, "--remote", "revision", "info", revision)
		if err == nil {
			if metadata, valid := parseCommitDetail(events, *repo.LoreRepositoryID, revision); valid {
				return metadata.Parents, nil
			}
		}
		return nil, pullcommits.ErrUnverified
	})
	if err != nil {
		return verifiedPullCommitCount{}, pullCommitPolicyError(err)
	}
	return verifiedPullCommitCount{verified: true, count: number}, nil
}

func (s *Server) verifyNewPullCommits(ctx context.Context, repo *repository, user string, source, target *pullBranch) (verifiedPullCommitCount, error) {
	enabled := s.configuration.PullMaxCommits() > 0
	var workspace, token string
	if enabled {
		var err error
		workspace, err = s.repositoryWorkspace(ctx, repo)
		if err != nil {
			return verifiedPullCommitCount{}, pullCommitPolicyError(pullcommits.ErrUnverified)
		}
		if s.remote != "" {
			ctxWithBudget, cancel := context.WithTimeout(ctx, pullCommitVerifyTimeout)
			defer cancel()
			ctx = ctxWithBudget
			token, err = s.accessToken(ctx, user)
			if err != nil {
				return verifiedPullCommitCount{}, pullCommitPolicyError(pullcommits.ErrUnverified)
			}
			// Use branch-specific remote observations for admission instead of
			// depending on a list response that may predate a recent push.
			sourceTip, sourceErr := s.actualMergeBranch(ctx, workspace, token, source.ID)
			targetTip, targetErr := s.actualMergeBranch(ctx, workspace, token, target.ID)
			if sourceErr != nil || targetErr != nil {
				return verifiedPullCommitCount{}, &apiError{http.StatusConflict, "Could not verify both native branch tips. Retry before opening this pull request."}
			}
			source.Latest, target.Latest = sourceTip, targetTip
		}
	}
	if strings.EqualFold(source.Latest, target.Latest) {
		return verifiedPullCommitCount{}, &apiError{http.StatusUnprocessableEntity, "pick two available Lore branches with different revisions"}
	}
	if !enabled {
		return verifiedPullCommitCount{}, nil
	}
	return s.verifyPullCommitPolicy(ctx, workspace, token, repo, target.Latest, source.Latest)
}

func (count verifiedPullCommitCount) permit(limit int64) error {
	if limit == 0 {
		return nil
	}
	if !count.verified {
		return &apiError{http.StatusConflict, "The instance commit limit changed during this operation. Retry to verify the pull request's Lore history."}
	}
	if count.count > limit {
		return pullCommitPolicyError(&pullcommits.LimitError{Limit: limit})
	}
	return nil
}

func pullCommitPolicyError(err error) *apiError {
	var limit *pullcommits.LimitError
	if errors.As(err, &limit) {
		return &apiError{http.StatusConflict, limit.Error()}
	}
	return &apiError{http.StatusConflict, "VersionLab could not verify this comparison’s complete Lore ancestry within its safety budget. Try a smaller comparison or ask an instance administrator to adjust the commit-limit policy. No pull request pins were changed."}
}
