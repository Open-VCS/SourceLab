package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Open-VCS/SourceLab/internal/mirrorbridge"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/mirrorpolicy"
	"github.com/Open-VCS/SourceLab/internal/pullversion"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	slstore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"path/filepath"
	"strings"
)

type localMirrorReviews struct{ localMirrorEndpoint }

var _ mirrorjob.Reviews = localMirrorReviews{}

func mirrorIdentity(kind, key string) uuid.UUID {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte("sourcelab:mirror:"+kind+":"+key))
}

func (m localMirrorReviews) Find(ctx context.Context, key string) (mirrorjob.Review, error) {
	if !fullMergeHash(key, 64) {
		return mirrorjob.Review{}, errors.New("invalid mirror conflict identifier")
	}
	id := mirrorIdentity("review", key).String()
	var rows []struct{ ID, PeerRevision string }
	result := m.server.orm.WithContext(ctx).Raw(`SELECT r.pull_id AS id,r.peer_revision
		FROM mirror_resolution_reviews r JOIN pull_requests p ON p.id=r.pull_id
		WHERE r.pull_id=? AND p.repository_id=? AND p.target_branch_id=?`, id, m.repositoryID, m.branch).Scan(&rows)
	if result.Error != nil {
		return mirrorjob.Review{}, result.Error
	}
	if len(rows) != 1 {
		return mirrorjob.Review{}, nil
	}
	return mirrorjob.Review{ID: rows[0].ID, PeerRevision: rows[0].PeerRevision}, nil
}

func (m localMirrorReviews) MergedRevision(ctx context.Context, id string) (string, error) {
	var row struct{ Revision string }
	r := m.server.orm.WithContext(ctx).Raw(`SELECT COALESCE(p.merged_revision,'') AS revision
		FROM mirror_resolution_reviews r JOIN pull_requests p ON p.id=r.pull_id
		WHERE r.pull_id=? AND p.repository_id=? AND p.target_branch_id=? AND p.state='merged'`, id, m.repositoryID, m.branch).Scan(&row)
	if r.Error != nil {
		return "", r.Error
	}
	if !fullMergeHash(row.Revision, 64) {
		return "", nil
	}
	return row.Revision, nil
}

func (m localMirrorReviews) CanCreate(ctx context.Context) (bool, error) {
	repo, _, _, err := m.access(ctx, true)
	return err == nil && repo.PullsEnabled, err
}

func (m localMirrorReviews) SettleNative(ctx context.Context, id, localRevision string, match, allowNativeMerge bool) (bool, error) {
	_, base, token, err := m.access(ctx, true)
	if err != nil {
		return false, err
	}
	pull, found, err := m.server.readMergePull(ctx, m.repositoryID, id)
	if err != nil || !found || pull.TargetBranchID != m.branch {
		return false, err
	}
	owned, err := m.server.isMirrorResolution(ctx, id)
	if err != nil || !owned {
		return false, err
	}
	if match && (pull.State == "closed" || pull.State == "merged") {
		return true, nil // recover after closing but before saving the job
	}
	if pull.State != "open" || pull.MergeRevision != "" {
		return false, nil
	}
	next, merged := "closed", ""
	var mergedAt any
	if !match {
		if !allowNativeMerge || !m.nativeMergeAt(ctx, base, token, pull, localRevision) {
			return false, nil
		}
		next, merged = "merged", localRevision
		mergedAt = nowTimestamp()
	}
	tip, err := m.server.mirrorBranchTip(ctx, base, token, m.branch)
	if err != nil || tip != localRevision {
		return false, err
	}
	// Don't overwrite a concurrent website merge, refresh, or close.
	result := m.server.orm.WithContext(ctx).Exec(`UPDATE pull_requests SET state=?, merged_revision=?, merged_at=?, updated_at=?
		WHERE id=? AND repository_id=? AND target_branch_id=? AND state='open' AND head_revision=?
		AND COALESCE(merge_revision,'')=''
		AND EXISTS (SELECT 1 FROM mirror_resolution_reviews mr WHERE mr.pull_id=pull_requests.id)
		AND `+mergeRepoPermission, next, merged, mergedAt, nowTimestamp(), id, m.repositoryID, m.branch, pull.HeadRevision, m.actor)
	return result.RowsAffected == 1, result.Error
}

// A native merge is evidence only when the current target is that merge,
// not when an older merge might have been reverted. Accept a contributor's
// resolution commits only if their merge parent descends from the PR pin.
func (m localMirrorReviews) nativeMergeAt(ctx context.Context, base, token string, pull mergePullRecord, tip string) bool {
	if !fullMergeHash(pull.HeadRevision, 64) || !fullMergeHash(tip, 64) {
		return false
	}
	events, err := m.server.runMirrorLore(ctx, base, token, false, "--remote", "history", "--revision", m.branch+"@"+tip, "--only-branch", "1")
	if err != nil {
		return false
	}
	for _, ev := range events {
		if ev.TagName != "revisionHistoryEntry" {
			continue
		}
		var row struct {
			Revision string
			Parent   [2]string
		}
		if json.Unmarshal(ev.Data, &row) != nil || row.Revision != tip || !fullMergeHash(row.Parent[1], 64) {
			return false
		}
		if row.Parent[1] == pull.HeadRevision {
			return true
		}
		source, err := m.server.runMirrorLore(ctx, base, token, false, "--remote", "history", "--revision",
			pull.SourceBranchID+"@"+row.Parent[1], "--only-branch", "100")
		return err == nil && mirrorDescends(source, row.Parent[1], pull.HeadRevision)
	}
	return false
}

func (m localMirrorReviews) Ensure(ctx context.Context, conflict mirrorjob.Conflict) (mirrorjob.Review, error) {
	if existing, err := m.Find(ctx, conflict.Key); err != nil || existing.ID != "" {
		return existing, err
	}
	repo, base, token, err := m.access(ctx, true)
	if err != nil {
		return mirrorjob.Review{}, err
	}
	if !repo.PullsEnabled {
		return mirrorjob.Review{}, errors.New("pull requests are disabled")
	}
	tip, err := m.server.mirrorBranchTip(ctx, base, token, m.branch)
	if err != nil || tip != conflict.Local.Revision {
		return mirrorjob.Review{}, errors.New("mirror resolution target moved")
	}
	id := mirrorIdentity("review", conflict.Key).String()
	branchID := strings.ReplaceAll(mirrorIdentity("branch", conflict.Key).String(), "-", "")
	name := "mirror-sync-" + conflict.Key[:12]
	ancestor, ancestorBranch := conflict.CommonLocal, m.branch
	if conflict.PreviousReviewID != "" {
		ancestor, ancestorBranch, err = m.followupAncestor(ctx, repo, base, token, conflict)
		if err != nil {
			return mirrorjob.Review{}, err
		}
	}
	description := "Both mirror branches changed since their last matching snapshot. Review this pull request to reconcile them before syncing again. Divergence does not necessarily mean the same files conflict."
	if conflict.Direction == mirrorpolicy.Pull {
		description = "The incoming mirror differs from the protected SourceLab branch. Review the incoming files and resolve any conflicts before merging. This pull-only mirror never writes back to the remote."
	}
	if ancestor == "" {
		ancestor = tip
		description = "There is no verified common snapshot. This pull request shows the incoming mirror tree against the entire local tree. Review all changes, including deletions, before resolving."
	}
	// Existing branch means a prior run may have stopped between publishing
	// it and inserting the PR. Reuse it only if its tree still matches.
	events, err := m.server.runMirrorLore(ctx, base, token, false, "--remote", "branch", "list")
	if err != nil {
		return mirrorjob.Review{}, errors.New("cannot enumerate mirror resolution branches")
	}
	targetInfo, err := m.server.runMirrorLore(ctx, base, token, false, "--remote", "branch", "info", m.branch)
	target, ok := branchFromInfo(targetInfo, m.branch)
	if err != nil || !ok || target.Revision != tip {
		return mirrorjob.Review{}, errors.New("mirror resolution target moved")
	}
	targetLabel := (pullBranch{Name: target.Name, Category: target.Category}).label()
	var candidate string
	var commitCount verifiedPullCommitCount
	for _, row := range pullBranches(events) {
		label := row.label()
		if (row.ID == branchID) != (label == name) {
			return mirrorjob.Review{}, errors.New("mirror resolution branch conflicts with an existing branch")
		}
	}
	if sourceInfo, err := m.server.runMirrorLore(ctx, base, token, false, "--remote", "branch", "info", branchID); err == nil {
		if row, ok := branchFromInfo(sourceInfo, branchID); ok {
			if (pullBranch{Name: row.Name, Category: row.Category}).label() != name {
				return mirrorjob.Review{}, errors.New("mirror resolution branch has unexpected name")
			}
			candidate = row.Revision
		}
	}
	if candidate != "" {
		dir, clean, err := m.pinnedClone(ctx, repo, token, branchID, candidate)
		if err != nil {
			return mirrorjob.Review{}, err
		}
		defer clean()
		got, err := mirrorbridge.LoreSnapshotTo(ctx, m.binary, dir, candidate, filepath.Dir(dir))
		if err != nil {
			return mirrorjob.Review{}, err
		}
		digest, err := got.Digest()
		if err != nil || digest != conflict.Peer.Snapshot {
			return mirrorjob.Review{}, errors.New("existing resolution branch has unexpected changes")
		}
		commitCount, err = m.server.verifyPullCommitPolicy(ctx, dir, token, repo, tip, candidate)
		if err != nil {
			return mirrorjob.Review{}, errors.Join(mirrorjob.ErrReviewCommitPolicy, err)
		}
	} else {
		dir, clean, err := m.pinnedClone(ctx, repo, token, ancestorBranch, ancestor)
		if err != nil {
			return mirrorjob.Review{}, err
		}
		defer clean()
		if _, err := m.server.mergeLore(ctx, dir, "", true, "branch", "create", "--id", branchID, name); err != nil {
			return mirrorjob.Review{}, errors.New("cannot create isolated mirror resolution branch")
		}
		events, err := m.server.mergeLore(ctx, dir, "", true, "branch", "list")
		if err != nil || !hasMergeBranch(events, branchID, ancestor) {
			return mirrorjob.Review{}, errors.New("mirror resolution branch was not based on the expected revision")
		}
		result, err := mirrorbridge.LoreCandidate(ctx, m.binary, dir, ancestor, conflict.Incoming)
		if err != nil || result.Digest != conflict.Peer.Snapshot {
			return mirrorjob.Review{}, errors.New("cannot prepare mirror resolution snapshot")
		}
		candidate = result.Revision
		commitCount, err = m.server.verifyPullCommitPolicy(ctx, dir, token, repo, tip, candidate)
		if err != nil {
			return mirrorjob.Review{}, errors.Join(mirrorjob.ErrReviewCommitPolicy, err)
		}
		if err := m.server.runMirrorTransfer(ctx, dir, token, "push", branchID); err != nil {
			return mirrorjob.Review{}, errors.New("cannot publish mirror resolution branch")
		}
	}
	published, err := m.server.mirrorBranchTip(ctx, base, token, branchID)
	if err != nil || published != candidate {
		return mirrorjob.Review{}, errors.New("cannot verify mirror resolution branch")
	}
	latest, err := m.server.mirrorBranchTip(ctx, base, token, m.branch)
	if err != nil || latest != tip {
		return mirrorjob.Review{}, errors.New("mirror resolution target moved")
	}
	now := nowTimestamp()
	err = m.server.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		number, err := slstore.ReserveRepositoryWorkNumber(tx, repo.ID, slstore.PullRequestNumber)
		if err != nil {
			return err
		}
		if err := m.server.admitPullCommitCount(tx, repo.ID, commitCount); err != nil {
			return err
		}
		r := tx.Exec(`INSERT INTO pull_requests
			(id, repository_id, work_number, author_id, title, description, state, source_branch, target_branch, created_at, updated_at, base_revision, head_revision, source_branch_id, target_branch_id)
			SELECT ?,r.id,?,?,'Review diverged mirror branches',?,'open',?,?,?,?,?,?,?,? FROM repositories r
			WHERE r.id=? AND r.archived=FALSE AND r.pulls_enabled=TRUE AND r.provisioning_state='active'
			AND `+repositoryacl.Canonical.SQL(repositoryacl.PushRepository, "r", "?")+``,
			id, number, m.actor, description, name, targetLabel, now, now, tip, candidate, branchID, m.branch, repo.ID, m.actor, m.actor, m.actor)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return errors.New("repository permissions or settings changed")
		}
		if err := pullversion.Start(tx, id, tip, candidate, now); err != nil {
			return err
		}
		return tx.Create(&mirrorjob.ResolutionRecord{PullID: id, PeerRevision: conflict.Peer.Revision}).Error
	})
	if err != nil {
		// In the unlikely event a concurrent retry won, reuse its committed PR.
		if existing, findErr := m.Find(ctx, conflict.Key); findErr == nil && existing.ID != "" {
			return existing, nil
		}
		var policy *apiError
		if errors.As(err, &policy) {
			return mirrorjob.Review{}, errors.Join(mirrorjob.ErrReviewCommitPolicy, policy)
		}
		return mirrorjob.Review{}, errors.New("cannot save mirror resolution PR")
	}
	return mirrorjob.Review{ID: id, PeerRevision: conflict.Peer.Revision}, nil
}
