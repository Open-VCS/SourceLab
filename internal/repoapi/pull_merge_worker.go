package repoapi

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"github.com/Open-VCS/SourceLab/internal/processlease"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func (s *Server) runMergeQueue(ctx context.Context, warning func()) {
	lastWarning := time.Time{}
	nextCleanup := time.Time{}
	// Do not log SQL with private repository, actor, or revision identifiers.
	// Retain the authoritative live instance policy when using the restricted
	// worker view. A snapshot here would miss policy changes before publication.
	worker := Server{orm: s.orm.Session(&gorm.Session{Logger: logger.Discard}), lore: s.lore, tokens: s.tokens, root: s.root, remote: s.remote, configuration: s.configuration, mergeQueueWorker: s.mergeQueueWorker}
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		now := time.Now()
		if !now.Before(nextCleanup) {
			worker.cleanupMergeScratch(ctx, now)
			nextCleanup = now.Add(time.Minute)
		}
		if err := worker.runOneMergeJob(ctx, now); err != nil && ctx.Err() == nil && warning != nil && now.Sub(lastWarning) >= time.Minute {
			warning()
			lastWarning = now
		}
		timer.Reset(2 * time.Second)
	}
}

// Expired preparing work is stopped, not automatically restarted, because the
// old process may still be disposing of its native clone. Publishing is never
// reclaimed as preparing; a restarted server can only check its receipt.
func (s *Server) runOneMergeJob(ctx context.Context, now time.Time) error {
	db := s.orm.WithContext(ctx)
	var j mergejob.Job
	err := db.Where("state IN ? AND next_at <= ?", []string{"queued", "preparing", "publishing", mergeWaitingChecks}, now.Unix()).Order("CASE WHEN state='publishing' THEN 0 WHEN state='preparing' THEN 1 ELSE 2 END, next_at, requested_at, pull_id").Take(&j).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	select {
	case mergePreparation <- struct{}{}:
		defer func() { <-mergePreparation }()
	default:
		return nil
	}
	if j.State == mergeWaitingChecks {
		return s.advanceCheckWait(ctx, j, now)
	}
	if j.State == "preparing" {
		return s.stopMergeBeforePublish(ctx, j, "capacity")
	}
	lease := uuid.NewString()
	state := j.State
	if state == "queued" {
		state = "preparing"
	}
	result := db.Model(&mergejob.Job{}).Where("pull_id=? AND id=? AND lease=? AND state=? AND next_at<=?", j.PullID, j.ID, j.Lease, j.State, now.Unix()).
		Updates(map[string]any{"lease": lease, "state": state, "next_at": now.Add(queueMergeLease).Unix()})
	if result.Error != nil || result.RowsAffected != 1 {
		return result.Error
	}
	j.Lease = lease
	j.State = state
	work, cancel := context.WithTimeout(ctx, queueMergeTimeout)
	defer cancel()
	if j.State == "publishing" {
		return s.reconcileQueuedMerge(work, j)
	}
	return s.prepareQueuedMerge(work, j)
}

func (s *Server) queuedMergeResource(ctx context.Context, j mergejob.Job) (*repository, string, error) {
	repo, err := s.findRepository(ctx, j.RepositoryID)
	if err != nil || repo == nil || repo.LoreRepositoryID == nil || *repo.LoreRepositoryID != j.NativeID || !validLoreRemoteName(repo.LoreRemoteName) {
		return nil, "", errMergeJobConflict
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return nil, "", errMergeJobConflict
	}
	return repo, dir, nil
}

func (s *Server) stageToken(ctx context.Context, j mergejob.Job, write bool) (string, func(), error) {
	provider, ok := s.tokens.(mergeQueueTokens)
	if !ok {
		return "", nil, errMergeJobConflict
	}
	token, done, err := provider.LoreMergeStageToken(ctx, j.ActorID, j.RepositoryID, j.NativeID, write)
	if err != nil || token == "" || done == nil {
		return "", nil, errMergeJobConflict
	}
	return token, done, nil
}

func (s *Server) queuedNativePins(ctx context.Context, j mergejob.Job, dir string) bool {
	token, done, err := s.stageToken(ctx, j, false)
	if err != nil {
		return false
	}
	defer done()
	source, e := s.mergeBranchTip(ctx, dir, token, j.SourceID, s.runMirrorLore)
	target, f := s.mergeBranchTip(ctx, dir, token, j.TargetID, s.runMirrorLore)
	return e == nil && f == nil && strings.EqualFold(source, j.Head) && strings.EqualFold(target, j.Base)
}

func (s *Server) checkQueuedPolicies(ctx context.Context, j mergejob.Job) bool {
	var can bool
	err := s.orm.WithContext(ctx).Raw("SELECT EXISTS (SELECT 1 FROM pull_requests WHERE "+eligibleQueuedPull+
		" AND COALESCE(merge_revision,'')='' AND "+queuedLivePolicies+")", s.queuedPolicyArgs(j)...).Row().Scan(&can)
	return err == nil && can
}

func (s *Server) stopMergeBeforePublish(ctx context.Context, j mergejob.Job, reason string) error {
	// Route cancellation and admission both lock the pin first; the conditional
	// lease plus state update prevents clearing an admitted publication.
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	err := s.orm.WithContext(stop).Transaction(func(tx *gorm.DB) error {
		pin := tx.Exec("UPDATE pull_requests SET id=id WHERE id=? AND repository_id=?", j.PullID, j.RepositoryID)
		if pin.Error != nil {
			return pin.Error
		}
		return finishPrepublication(tx, j, "failed", reason)
	})
	if errors.Is(err, errMergeJobConflict) {
		return nil
	}
	return err
}

func (s *Server) prepareQueuedMerge(ctx context.Context, j mergejob.Job) error {
	pull, found, err := s.readMergePull(ctx, j.RepositoryID, j.PullID)
	if err != nil || !found || !exactQueuedPull(j, pull) || !s.checkQueuedPolicies(ctx, j) {
		return s.stopMergeBeforePublish(ctx, j, "changed")
	}
	repo, dir, err := s.queuedMergeResource(ctx, j)
	if err != nil || !s.queuedNativePins(ctx, j, dir) {
		return s.stopMergeBeforePublish(ctx, j, "changed")
	}
	ownerProof, ownerCheck := s.inspectQueuedCodeOwners(ctx, j, pull, dir)
	if ownerCheck.Status != checkPassed {
		return s.stopMergeBeforePublish(ctx, j, "changed")
	}

	jobRoot := s.queuedWorkspace(j.ID)
	if !mergeScratchAvailable || !isUUID(j.ID) {
		return s.stopMergeBeforePublish(ctx, j, "capacity")
	}
	if err := os.MkdirAll(jobRoot, 0700); err != nil {
		return s.stopMergeBeforePublish(ctx, j, "prepare")
	}
	lock, err := tryMergeScratchLock(jobRoot)
	if err != nil {
		return s.stopMergeBeforePublish(ctx, j, "prepare")
	}
	defer lock.Close()
	ctx = processlease.WithFile(ctx, lock)
	defer os.RemoveAll(jobRoot) // No read-back transition uses this clone.
	revision, prepared, err := s.preparePullMergeWithIssuer(ctx, dir, repo, pull, false, jobRoot, func(stage context.Context) (string, func(), error) {
		return s.stageToken(stage, j, false)
	})
	if err != nil {
		return s.stopMergeBeforePublish(ctx, j, queueMergeReason(err))
	}
	pull.MergeRevision = revision
	if !s.validPreparedMerge(ctx, prepared, repo, pull) || !s.queuedNativePins(ctx, j, dir) {
		return s.stopMergeBeforePublish(ctx, j, "changed")
	}
	token, done, err := s.stageToken(ctx, j, true)
	if err != nil {
		return s.stopMergeBeforePublish(ctx, j, "changed")
	}
	defer done()
	// Final admission is one DB transaction. The native push is initiated
	// immediately after commit with the separately fenced native credential.
	if err = s.admitQueuedPublish(ctx, j, revision, ownerProof); err != nil {
		// A commit error can conceal a committed transaction. Do not
		// attempt native publication; a committed receipt is read-back only.
		if errors.Is(err, errMergeJobConflict) {
			return s.stopMergeBeforePublish(ctx, j, "changed")
		}
		return err
	}
	j.State = "publishing"
	j.Revision = revision
	_ = s.runMirrorTransfer(ctx, prepared, token, "push", j.TargetID)
	done()
	// Child has exited. Even an indeterminate receipt needs only the managed
	// workspace for verification, never this full checkout.
	_ = os.RemoveAll(jobRoot)
	if ctx.Err() != nil {
		// The child has exited; release only its read-back lease. A hard
		// process death leaves the durable publishing lease to expire.
		c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		return s.orm.WithContext(c).Model(&mergejob.Job{}).
			Where("pull_id=? AND id=? AND lease=? AND state='publishing'", j.PullID, j.ID, j.Lease).
			Update("next_at", time.Now().Unix()).Error
	}
	return s.reconcileQueuedMerge(ctx, j)
}

func (s *Server) admitQueuedPublish(ctx context.Context, j mergejob.Job, revision string, evidence ...codeOwnerEvidence) error {
	var proof codeOwnerEvidence
	if len(evidence) != 0 {
		proof = evidence[0]
	}
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		frozenSQL := ""
		args := append([]any{revision}, s.queuedPolicyArgs(j)...)
		if j.WaitContexts != "" {
			// Lock the unchanged request before inspecting the frozen contexts and
			// verify them again at final admission, not only at promotion.
			pin := tx.Exec("UPDATE pull_requests SET id=id WHERE id=? AND repository_id=?", j.PullID, j.RepositoryID)
			if pin.Error != nil {
				return pin.Error
			}
			if !s.mergeQueueEnabled() {
				return errMergeJobConflict
			}
			outcome, err := s.waitCheckOutcome(tx, j)
			if err != nil {
				return err
			}
			if outcome != waitComplete {
				return errMergeJobConflict
			}
			names := frozenWaitContexts(j)
			frozenSQL = " AND (SELECT COUNT(*) FROM revision_status_reports report WHERE " + successfulRevisionReport +
				" AND report.status_context IN ?) = ?"
			args = append(args, names, len(names))
		}
		ownerSQL, ownerArgs := s.codeOwnerCondition(proof)
		args = append(args, ownerArgs...)
		args = append(args, j.ID, j.Lease, time.Now().Unix())
		pin := tx.Exec("UPDATE pull_requests SET merge_revision=? WHERE "+eligibleQueuedPull+" AND COALESCE(merge_revision,'')='' AND "+queuedLivePolicies+frozenSQL+" AND "+ownerSQL+
			" AND EXISTS (SELECT 1 FROM web_merge_jobs w WHERE w.pull_id=pull_requests.id AND w.id=? AND w.lease=? AND w.state='preparing' AND w.next_at>?)", args...)
		if pin.Error != nil {
			return pin.Error
		}
		if pin.RowsAffected != 1 {
			return errMergeJobConflict
		}
		receipt := tx.Model(&mergejob.Job{}).Where("pull_id=? AND id=? AND lease=? AND state='preparing'", j.PullID, j.ID, j.Lease).
			Updates(map[string]any{"state": "publishing", "revision": revision})
		if receipt.Error != nil {
			return receipt.Error
		}
		if receipt.RowsAffected != 1 {
			return errMergeJobConflict
		}
		return nil
	})
}

func (s *Server) reconcileQueuedMerge(ctx context.Context, j mergejob.Job) error {
	repo, dir, err := s.queuedMergeResource(ctx, j)
	if err != nil || !fullMergeHash(j.Revision, 64) {
		return s.markMergeIndeterminate(ctx, j)
	}
	token, done, err := s.stageToken(ctx, j, false)
	if err != nil {
		return s.markMergeIndeterminate(ctx, j)
	}
	tip, e := s.mergeBranchTip(ctx, dir, token, j.TargetID, s.runMirrorLore)
	verified := e == nil && (strings.EqualFold(tip, j.Revision) || (!strings.EqualFold(tip, j.Base) && s.remoteMergeHistory(ctx, dir, token, mergePullRecord{TargetBranchID: j.TargetID, MergeRevision: j.Revision}, s.runMirrorLore)))
	done()
	if !verified {
		return s.markMergeIndeterminate(ctx, j)
	}
	sourceBranchDeleted, sourceBranchDeleteError := false, ""
	if j.DeleteSourceBranch {
		sourceBranchDeleted, sourceBranchDeleteError = s.deleteMergedSourceBranch(ctx, j.ActorID, repo, mergePullRecord{
			SourceBranchID: j.SourceID, HeadRevision: j.Head,
		})
	}
	err = s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		now := nowTimestamp()
		pin := tx.Exec(`UPDATE pull_requests SET state='merged',merge_revision=NULL,merged_revision=?,merged_at=?,merged_by=?,updated_at=?
		WHERE id=? AND repository_id=? AND state='open' AND merge_revision=? AND head_revision=? AND base_revision=?
		AND source_branch_id=? AND target_branch_id=? AND EXISTS (SELECT 1 FROM web_merge_jobs w
		    WHERE w.pull_id=pull_requests.id AND w.id=? AND w.lease=? AND w.state='publishing' AND w.revision=?)`,
			j.Revision, now, j.ActorID, now, j.PullID, j.RepositoryID, j.Revision, j.Head, j.Base, j.SourceID, j.TargetID, j.ID, j.Lease, j.Revision)
		if pin.Error != nil {
			return pin.Error
		}
		if pin.RowsAffected != 1 {
			return errMergeJobConflict
		}
		return s.finishPublishing(tx, j, "merged", "", sourceBranchDeleted, sourceBranchDeleteError)
	})
	if errors.Is(err, errMergeJobConflict) {
		return s.markMergeIndeterminate(ctx, j)
	}
	return err
}

func (s *Server) markMergeIndeterminate(ctx context.Context, j mergejob.Job) error {
	if ctx.Err() != nil {
		return nil
	} // leave durable receipt available after restart
	return s.finishPublishing(s.orm.WithContext(ctx), j, "indeterminate", "unknown", false, "")
}

func (s *Server) finishPublishing(db *gorm.DB, j mergejob.Job, state, reason string, sourceBranchDeleted bool, sourceBranchDeleteError string) error {
	result := db.Model(&mergejob.Job{}).Where("pull_id=? AND id=? AND lease=? AND state='publishing' AND revision=?", j.PullID, j.ID, j.Lease, j.Revision).
		Updates(map[string]any{"state": state, "reason": reason, "next_at": int64(0), "lease": "",
			"source_branch_deleted": sourceBranchDeleted, "source_branch_delete_error": sourceBranchDeleteError})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errMergeJobConflict
	}
	return nil
}

func (s *Server) queuedWorkspace(jobID string) string {
	return filepath.Join(s.mergeRoot(false), "queue", jobID)
}

// A crashed process releases the advisory lock. Do not touch native
// repository content, legacy merge scratch, unknown names or live leases.
// Work is bounded even if an operator put unrelated files in this directory.
func (s *Server) cleanupMergeScratch(ctx context.Context, now time.Time) {
	if !mergeScratchAvailable {
		return
	}
	root := s.queuedWorkspace("")
	path, err := os.Open(root)
	if err != nil {
		return
	}
	entries, _ := path.ReadDir(128)
	_ = path.Close()
	for _, e := range entries {
		if ctx.Err() != nil {
			return
		}
		if !e.IsDir() || !isUUID(e.Name()) {
			continue
		}
		dir := s.queuedWorkspace(e.Name())
		lock, err := tryMergeScratchLock(dir)
		if err != nil {
			continue
		}
		// Check state after acquiring the same lock used by preparation.
		var job mergejob.Job
		err = s.orm.WithContext(ctx).Where("id=?", e.Name()).Take(&job).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && ((job.State != "queued" && job.State != "preparing" && job.State != "publishing") ||
			(job.State != "queued" && job.NextAt <= now.Unix()))) {
			_ = os.RemoveAll(dir)
		}
		_ = lock.Close()
	}
}
