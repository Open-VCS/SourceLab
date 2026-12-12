package repoapi

import (
	"context"
	"strings"

	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
	"gorm.io/gorm"
)

// Called only by ordinary PR operations that obtain pins using the managed
// native repository. The caller commits the event and the mutation together.
// Synthetic/local-only branch listings and mirror automation do not emit.
func (s *Server) nativePullHooks(ctx context.Context, repo *repository) bool {
	if s.hooks == nil || s.remote == "" || !validLoreRemoteName(repo.LoreRemoteName) {
		return false
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	return err == nil && mergeCloneMatches(workspace, repo)
}

func (s *Server) enqueuePullWebhook(tx *gorm.DB, repo *repository, event string, p repositoryhook.Pull) error {
	if !fullMergeHash(p.SourceBranchID, 32) || !fullMergeHash(p.TargetBranchID, 32) ||
		!fullMergeHash(p.SourceRevision, 64) || !fullMergeHash(p.TargetRevision, 64) ||
		(p.PreviousSourceRevision != "" && !fullMergeHash(p.PreviousSourceRevision, 64)) {
		return nil
	}
	p.SourceBranchID = strings.ToLower(p.SourceBranchID)
	p.TargetBranchID = strings.ToLower(p.TargetBranchID)
	p.SourceRevision = strings.ToLower(p.SourceRevision)
	p.TargetRevision = strings.ToLower(p.TargetRevision)
	p.PreviousSourceRevision = strings.ToLower(p.PreviousSourceRevision)
	return s.hooks.Enqueue(tx, repositoryhook.Payload{Event: event, RepositoryID: repo.ID, RepositorySlug: repo.Slug, Pull: &p}, "")
}
