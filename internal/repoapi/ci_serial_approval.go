package repoapi

import (
	"context"
	"errors"
	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"gorm.io/gorm"
	"time"
)

// Zero denotes a historical serial row with no pinned policy evidence.
const (
	// The previous policy only checked deployment approvals. It did not
	// establish that a version 3 cache plan is compatible with serial mode.
	ciSerialApprovalOnlyPolicy = 1
	ciSerialApprovalPolicy     = 2
	ciSerialCacheBlocked       = -2
	ciSerialApprovalBlocked    = -1
)

// A pre-upgrade lease may finish or check out normally until it expires.
// New claims always require current evidence, even when reclaiming old rows.
func permitsExistingSerialLease(policy int) bool {
	return policy == ciSerialApprovalPolicy || policy == ciSerialApprovalOnlyPolicy
}

// Keep the admission decision separate from run state: the administrator
// can still cancel a queued run through the existing lifecycle.
func serialApprovalHold(run cijob.PoolRun, now int64) string {
	if run.DAGRole != "" || run.Finished != 0 || run.LeaseUntil > now ||
		(run.State != "queued" && run.State != "running") || run.SerialApprovalPolicy == ciSerialApprovalPolicy {
		return ""
	}
	switch {
	case run.SerialApprovalPolicy == ciSerialCacheBlocked:
		return "cache_required"
	case run.SerialApprovalPolicy == ciSerialApprovalBlocked:
		return "approval_required"
	case run.ActorID == "":
		return "missing_queue_actor"
	default:
		return "verification_pending"
	}
}

func serialPoolCandidates(db *gorm.DB, now int64) *gorm.DB {
	return db.Where("finished=0 AND lease_until<=? AND dag_role='' AND state IN ?", now, []string{"queued", "running"})
}

func projectSerialPoolCandidates(db *gorm.DB, worker cijob.PoolRunner, now int64) *gorm.DB {
	return serialPoolCandidates(db, now).
		Where("repository_id=? AND native_id=? AND required_tags='' AND executor='' AND os='' AND arch=''", worker.RepositoryID, worker.NativeID).
		Where(ciWithoutManagedVariables)
}

func sharedSerialPoolCandidates(db *gorm.DB, worker cijob.SharedPoolRunner, now int64, variableProtocol int) *gorm.DB {
	query := serialPoolCandidates(db, now).Where("actor_id<>''")
	if variableProtocol != ciVariableProtocol {
		query = query.Where(ciWithoutManagedVariables)
	}
	if worker.Scope == ciSharedRepository {
		query = query.Where("repository_id=? AND native_id=?", worker.ScopeID, worker.NativeID)
	} else {
		query = query.Where("EXISTS (SELECT 1 FROM ci_pool_share_grants AS g WHERE g.repository_id=ci_pool_runs.repository_id AND g.native_id=ci_pool_runs.native_id AND g.scope=? AND g.scope_id=?)", worker.Scope, worker.ScopeID)
	}
	return query.Where("(executor='' OR executor=?) AND (os='' OR os=?) AND (arch='' OR arch=?)", worker.Executor, worker.OS, worker.Arch)
}

// Verification never runs under the claim transaction. Historical rows
// without an attributable administrator are not upgraded by a worker poll.
func (s *Server) prepareHistoricalSerialRuns(ctx context.Context, db *gorm.DB, candidates *gorm.DB, eligible func(context.Context, cijob.PoolRun) bool) {
	if s.ciRunnerClaimsPaused() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var pending []cijob.PoolRun
	if err := candidates.WithContext(ctx).Where("actor_id<>'' AND serial_approval_policy IN ?", []int{0, ciSerialApprovalOnlyPolicy}).
		Order("created,id").Limit(8).Find(&pending).Error; err != nil {
		return
	}
	for _, row := range pending {
		if ctx.Err() != nil {
			return
		}
		if !eligible(ctx, row) {
			continue
		}
		repo, err := s.historicalSerialRepository(ctx, db, row, false)
		if err != nil || repo == nil {
			continue
		}
		select {
		case statusVerificationSlots <- struct{}{}:
		default:
			return
		}
		err = s.checkSerialPipelineApproval(ctx, repo, row.ActorID, row.Revision)
		<-statusVerificationSlots
		decision := ciSerialApprovalPolicy
		if errors.Is(err, errCIPipelineApprovalRequired) {
			decision = ciSerialApprovalBlocked
		} else if errors.Is(err, errCIPipelineCacheRequired) {
			decision = ciSerialCacheBlocked
		} else if err != nil {
			continue
		}
		_ = db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if _, err := s.historicalSerialRepository(ctx, tx, row, true); err != nil {
				return err
			}
			_, err := saveCISerialApprovalEvidence(tx, row, time.Now().Unix(), decision)
			return err
		}, cijob.RepositoryAdmissionOptions(db, true)...)
	}
}

func (s *Server) historicalSerialRepository(ctx context.Context, db *gorm.DB, row cijob.PoolRun, lock bool) (*repository, error) {
	repo, _, err := s.checkStatusScope(ctx, db.WithContext(ctx), revisionstatus.Credential{RepositoryID: row.RepositoryID, ActorID: row.ActorID}, lock)
	if err == nil && *repo.LoreRepositoryID != row.NativeID {
		return nil, errStatusScope
	}
	return repo, err
}

// Caller must have verified the exact pinned plan without holding the queue
// transaction, then rechecked the actor's current repository authority in tx.
// A cancellation, replacement, lease, or other verifier can invalidate the
// historical snapshot while Lore is being read.
func saveCISerialApprovalEvidence(tx *gorm.DB, verified cijob.PoolRun, now int64, decision int) (bool, error) {
	if (decision != ciSerialApprovalPolicy && decision != ciSerialApprovalBlocked && decision != ciSerialCacheBlocked) || verified.ActorID == "" || verified.DAGRole != "" || (verified.SerialApprovalPolicy != 0 && verified.SerialApprovalPolicy != ciSerialApprovalOnlyPolicy) {
		return false, nil
	}
	result := tx.Model(&cijob.PoolRun{}).
		Where("id=? AND repository_id=? AND native_id=? AND branch=? AND revision=? AND actor_id=?",
			verified.ID, verified.RepositoryID, verified.NativeID, verified.Branch, verified.Revision, verified.ActorID).
		Where("state=? AND state IN ? AND finished=0 AND dag_role='' AND serial_approval_policy=?",
			verified.State, []string{"queued", "running"}, verified.SerialApprovalPolicy).
		Where("lease=? AND lease_until=? AND lease_until<=? AND attempts=?",
			verified.Lease, verified.LeaseUntil, now, verified.Attempts).
		Update("serial_approval_policy", decision)
	return result.RowsAffected == 1, result.Error
}
