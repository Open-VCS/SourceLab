package repoapi

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

var sourceArchiveChecks = make(chan struct{}, 4)

// VerifyMergedSourceArchive is the read-only UI preflight for the exact
// source pin. A valid result is not a replacement for the native archive
// endpoint's destructive-operation checks.
func (s *Server) VerifyMergedSourceArchive(ctx context.Context, actor, repositoryID, branchID, revision string) bool {
	if s.configuration.ReadOnlyMode() || s.lore == nil ||
		!fullMergeHash(branchID, 32) || !fullMergeHash(revision, 64) {
		return false
	}
	select {
	case sourceArchiveChecks <- struct{}{}:
		defer func() { <-sourceArchiveChecks }()
	default:
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	repo, err := s.findRepository(ctx, repositoryID)
	if err != nil || repo == nil || !repo.PullsEnabled {
		return false
	}
	if allowed, err := s.canArchiveBranch(ctx, actor, repo); err != nil || !allowed {
		return false
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return false
	}
	id := strings.ToLower(branchID)
	events, err := s.runLoreLimited(ctx, dir, actor, false, "--remote", "branch", "info", id)
	if err != nil || !verifiedLiveArchivePin(events, id, revision) {
		return false
	}
	_, failure := s.verifyArchivePolicy(ctx, dir, actor, *repo.LoreRepositoryID, id)
	return failure == nil
}

func verifiedLiveArchivePin(events []loreEvent, id, revision string) bool {
	tip, err := confirmedBranchTip(events, id)
	if err != nil || !strings.EqualFold(tip.Revision, revision) {
		return false
	}
	// The observation used by the archive UI must explicitly report the
	// branch as active (not merely omit the archived field).
	for _, event := range events {
		if event.TagName == "branchInfo" {
			var record struct{ Archived *bool }
			return json.Unmarshal(event.Data, &record) == nil && record.Archived != nil && !*record.Archived
		}
	}
	return false
}
