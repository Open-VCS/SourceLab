package repoapi

import (
	"context"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
)

// SQL expects the repository to be named delete_repository and the owning team o.
const mergeSourceBranchRetention = `(delete_repository.retain_merge_source_branch OR COALESCE(o.retain_merge_source_branch, FALSE))`

const mergeSourceRetentionMessage = "This repository’s merge policy keeps the source branch."

func (s *Server) mergeDeleteBranchArgs(requested bool, actor string) []any {
	return []any{requested, instanceconfig.RetainMergeSourceBranch(s.configuration), actor}
}

func (s *Server) retainMergeSourceBranch(ctx context.Context, repoID string) (bool, error) {
	if instanceconfig.RetainMergeSourceBranch(s.configuration) {
		return true, nil
	}
	var retain bool
	err := s.orm.WithContext(ctx).Raw(`SELECT `+mergeSourceBranchRetention+` FROM repositories delete_repository
		LEFT JOIN projects p ON p.id=delete_repository.project_id
		LEFT JOIN teams o ON o.id=p.team_id WHERE delete_repository.id=?`, repoID).Row().Scan(&retain)
	return retain, err
}

func (s *Server) checkMergeSourceRetention(ctx context.Context, repoID string) *apiError {
	if retain, err := s.retainMergeSourceBranch(ctx, repoID); err != nil {
		return &apiError{status: http.StatusServiceUnavailable, message: "unable to verify the source branch retention policy"}
	} else if retain {
		return &apiError{status: http.StatusForbidden, message: mergeSourceRetentionMessage}
	}
	return nil
}

func (s *Server) checkMergeSourceDeletion(ctx context.Context, actor string, repo *repository) *apiError {
	allowed, err := s.canArchiveBranch(ctx, actor, repo)
	if err != nil {
		return &apiError{status: http.StatusInternalServerError, message: "unable to check repository permissions"}
	}
	if !allowed {
		return &apiError{status: http.StatusForbidden, message: "deleting the source branch requires an active native repository and repository administration permission"}
	}
	return s.checkMergeSourceRetention(ctx, repo.ID)
}
