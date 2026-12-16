package repoapi

import (
	"context"
	"errors"

	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"github.com/Open-VCS/SourceLab/internal/pullversion"
	"gorm.io/gorm"
)

// followupAncestor identifies the original imported peer tree of a prior
// review, not the resolved Lore tree (which can contain Lore-only changes).
// Only reuse it when both native history and the snapshot receipt agree.
func (m localMirrorReviews) followupAncestor(ctx context.Context, repo *repository, base, token string, conflict mirrorjob.Conflict) (string, string, error) {
	head, branch, digest, err := m.verifyFollowupAncestor(ctx, repo, base, token, conflict.PreviousReviewID, conflict.Local.Revision)
	if err != nil || digest != conflict.PreviousPeerSnapshot {
		return "", "", errUnverifiedMirrorAncestor
	}
	return head, branch, nil
}

var errUnverifiedMirrorAncestor = errors.New("cannot verify the previous mirror review baseline")

func (m localMirrorReviews) verifyFollowupAncestor(ctx context.Context, repo *repository, base, token, previousReview, localRevision string) (string, string, string, error) {
	pull, found, err := m.server.readMergePull(ctx, m.repositoryID, previousReview)
	if err != nil || !found || pull.State != "merged" || pull.MergedRevision != localRevision || pull.TargetBranchID != m.branch {
		return "", "", "", errUnverifiedMirrorAncestor
	}
	owned, err := m.server.isMirrorResolution(ctx, pull.ID)
	if err != nil || !owned || !m.nativeMergeAt(ctx, base, token, pull, localRevision) {
		return "", "", "", errUnverifiedMirrorAncestor
	}
	var version pullversion.Version
	result := m.server.orm.WithContext(ctx).Where("pull_id = ? AND version_number = ? AND reason = ?", pull.ID, 1, pullversion.Opened).Take(&version)
	if result.Error != nil || !fullMergeHash(version.Head, 64) {
		return "", "", "", errUnverifiedMirrorAncestor
	}
	if version.Head != pull.HeadRevision {
		events, err := m.server.runMirrorLore(ctx, base, token, false, "--remote", "history", "--revision",
			pull.SourceBranchID+"@"+pull.HeadRevision, "--only-branch", "100")
		if err != nil || !mirrorDescends(events, pull.HeadRevision, version.Head) {
			return "", "", "", errUnverifiedMirrorAncestor
		}
	}
	origin := m.localMirrorEndpoint
	origin.branch = pull.SourceBranchID
	snapshot, cleanup, err := origin.pinnedReadWithCleanup(ctx, repo, version.Head)
	if err != nil {
		return "", "", "", errUnverifiedMirrorAncestor
	}
	defer cleanup()
	digest, err := snapshot.DigestContext(ctx)
	if err != nil {
		return "", "", "", errUnverifiedMirrorAncestor
	}
	return version.Head, pull.SourceBranchID, digest, nil
}

// replacementBaseline recognizes only a closed, unmerged resolution review
// belonging to this mapping. The new review uses the last common snapshot,
// except when an earlier verified merge supplied a more precise baseline.
func (m localMirrorReviews) replacementBaseline(ctx context.Context, job mirrorjob.Job, current string) (bool, string, string, error) {
	if job.Direction != mirrorpolicy.TwoWay || job.RepositoryID != m.repositoryID || job.LocalBranch != m.branch ||
		!fullMergeHash(job.IntentKey, 64) || mirrorIdentity("review", job.IntentKey).String() != job.ReviewID {
		return false, "", "", nil
	}
	closed, err := closedMirrorReview(ctx, m.server.orm, job)
	if err != nil || !closed {
		return false, "", "", err
	}
	if job.IntentPreviousReview != "" {
		// The previous merge receipt only proves this exact Lore tip.
		// After a later Lore push, use the last common verified snapshot,
		// as when a merged review is overtaken by a new Lore revision.
		if current != job.IntentLocal {
			return true, "", "", nil
		}
		return true, job.IntentPreviousReview, job.IntentPreviousPeerSnapshot, nil
	}
	previous, digest, err := m.recoverLegacyFollowupBaseline(ctx, job, current)
	return true, previous, digest, err
}

func closedMirrorReview(ctx context.Context, db *gorm.DB, job mirrorjob.Job) (bool, error) {
	var closed bool
	err := db.WithContext(ctx).Raw(`SELECT EXISTS (
		SELECT 1 FROM pull_requests p JOIN mirror_resolution_reviews r ON r.pull_id=p.id
		WHERE p.id=? AND p.repository_id=? AND p.target_branch_id=? AND p.state='closed'
		AND COALESCE(p.merged_revision,'')='' AND COALESCE(p.merge_revision,'')=''
		AND r.peer_revision=?
	)`, job.ReviewID, job.RepositoryID, job.LocalBranch, job.ReviewedPeerRevision).Row().Scan(&closed)
	return closed, err
}

// Some pre-existing follow-ups were created without recording their imported
// baseline. Recover it only when an exact prior native merge proves it.
func (m localMirrorReviews) recoverLegacyFollowupBaseline(ctx context.Context, job mirrorjob.Job, current string) (string, string, error) {
	if current == "" || current != job.IntentLocal {
		return "", "", nil
	}
	// Find a prior review with a receipt for exactly this merge. Its
	// deterministic original id must bind it to this mapping, not merely
	// another review of the same repository.
	var rows []struct{ ID, BaseRevision, PeerRevision string }
	result := m.server.orm.WithContext(ctx).Raw(`SELECT p.id,p.base_revision,r.peer_revision
		FROM pull_requests p JOIN mirror_resolution_reviews r ON r.pull_id=p.id
		WHERE p.repository_id=? AND p.target_branch_id=? AND p.state='merged'
		AND p.merged_revision=? LIMIT 2`, m.repositoryID, m.branch, current).Scan(&rows)
	if result.Error != nil || len(rows) != 1 {
		return "", "", result.Error
	}
	row := rows[0]
	key := mirrorjob.ReviewIntentKey(job.ID, job.CommonLocalRevision, row.BaseRevision, row.PeerRevision, "")
	if mirrorIdentity("review", key).String() != row.ID {
		return "", "", nil
	}
	repo, base, token, err := m.access(ctx, false)
	if err != nil {
		return "", "", err
	}
	// The opening comparison pin and previous peer revision were stored in
	// the same transaction only after the imported snapshot verified.
	// Recover its digest from that exact immutable snapshot for this intent.
	_, _, digest, err := m.verifyFollowupAncestor(ctx, repo, base, token, row.ID, current)
	if err != nil {
		return "", "", err
	}
	return row.ID, digest, nil
}
