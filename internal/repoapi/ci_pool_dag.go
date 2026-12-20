package repoapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ciDAGProtocol     = "dag-v1"
	ciDAGRoot         = cijob.PoolDAGRootRole
	ciDAGApprovalRoot = cijob.PoolDAGApprovalRootRole
	ciDAGJob          = cijob.PoolDAGAttemptRole
)

func (s *Server) claimCIPoolDAG(ctx context.Context, tx *gorm.DB, worker cijob.SharedPoolRunner, now int64, variableProtocol int, outputs string) (cijob.PoolRun, error) {
	return s.claimCIPoolDAGMode(ctx, tx, worker, now, variableProtocol, outputs, false, "")
}

func (s *Server) claimApprovedCIPoolDAG(ctx context.Context, tx *gorm.DB, worker cijob.SharedPoolRunner, now int64) (cijob.PoolRun, error) {
	if worker.Scope != ciSharedRepository || worker.Executor != "docker" || worker.OS != "linux" {
		return cijob.PoolRun{}, nil
	}
	return s.claimCIPoolDAGMode(ctx, tx, worker, now, 0, "", true, "")
}

func isCIPoolDAGJob(role string) bool { return role == ciDAGJob || role == ciCacheJob }

func ciDAGAttemptRole(parent string) string {
	if parent == ciCacheRoot {
		return ciCacheJob
	}
	return ciDAGJob
}

func (s *Server) claimCIPoolDAGMode(ctx context.Context, tx *gorm.DB, worker cijob.SharedPoolRunner, now int64, variableProtocol int, outputs string, gated bool, cacheImage string) (cijob.PoolRun, error) {
	// Initial support is deliberately bound to a registered shared Docker
	// runner for this exact repository; legacy, team and instance scheduling
	// retain their current behavior.
	var assignments int64
	if err := tx.Model(&cijob.PoolRun{}).Where("runner_id=? AND finished=0 AND lease_until>?", worker.ID, now).Count(&assignments).Error; err != nil || assignments != 0 {
		return cijob.PoolRun{}, err
	}
	role := ciDAGRoot
	if gated {
		role = ciDAGApprovalRoot
	}
	var runs []cijob.PoolRun
	if cacheImage != "" {
		role, variableProtocol, outputs = ciCacheRoot, 0, ""
	}
	candidates := tx.Where("repository_id=? AND native_id=? AND dag_role=? AND finished=0", worker.ScopeID, worker.NativeID, role)
	if variableProtocol != ciVariableProtocol {
		candidates = candidates.Where(ciWithoutManagedVariables)
	}
	if err := candidates.Order("created,id").Limit(ciPoolMaxRuns).Find(&runs).Error; err != nil {
		return cijob.PoolRun{}, err
	}
	if len(runs) > 0 {
		available, err := cijob.RepositoryHasCapacity(tx, worker.ScopeID, now)
		if err != nil || !available || s.ciRunnerClaimsPaused() {
			return cijob.PoolRun{}, err
		}
	}
	for _, candidate := range runs {
		parent, err := lockCIPoolDAG(tx, candidate.RepositoryID, candidate.ID)
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (parent.Finished != 0 || parent.DAGRole != role) {
			continue
		}
		if err != nil {
			return cijob.PoolRun{}, err
		}
		if _, _, err := s.ciSharedRunScope(ctx, tx, worker, parent, "", false); err != nil {
			if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			return cijob.PoolRun{}, err
		}
		claim := cijob.ClaimDAGJob
		if gated || role == ciCacheRoot {
			hasVariables, err := dagRepositoryHasVariables(tx, parent.RepositoryID)
			if err != nil {
				return cijob.PoolRun{}, err
			}
			if hasVariables {
				continue
			}
		}
		if gated {
			claim = cijob.ClaimApprovedDAGJob
		}
		lease, err := claim(ctx, tx, parent.RepositoryID, parent.ID, worker.ID, now, min(now+ciLeaseSeconds, worker.ExpiresAt))
		if err != nil {
			return cijob.PoolRun{}, err
		}
		if err := syncCIPoolDAGState(tx, parent, now); err != nil {
			return cijob.PoolRun{}, err
		}
		if lease.Lease == "" {
			continue
		}
		if lease.NativeID != parent.NativeID || lease.Branch != parent.Branch || lease.Revision != parent.Revision {
			return cijob.PoolRun{}, errStatusScope
		}
		attempt := cijob.PoolRun{
			ID: uuid.NewString(), RepositoryID: parent.RepositoryID, NativeID: parent.NativeID,
			Branch: parent.Branch, Revision: parent.Revision, ActorID: parent.ActorID,
			RunnerID: worker.ID, Lease: lease.Lease, LeaseUntil: lease.Until, State: "running",
			DAGRole: ciDAGAttemptRole(role), DAGParent: parent.ID, DAGJob: lease.Job, DAGDigest: lease.PlanSHA256,
			ProtectedVariablePin: parent.ProtectedVariablePin, VariableProtocol: variableProtocol,
			Executor: parent.Executor, OS: parent.OS, Arch: parent.Arch, RequiredTags: parent.RequiredTags,
			Attempts: 1, Created: now,
		}
		if gated {
			// Legacy checkout looks up an actor directly from the row. Never
			// leave one there for jobs that require the new authority check.
			attempt.ActorID = ""
			attempt.DAGApprovalProtocol = true
			attempt.DAGApprovalID = lease.ApprovalID
		}
		if role == ciCacheRoot {
			attempt.ActorID = "" // Do not allow the older checkout path to admit this job.
			attempt.DAGCacheKey, attempt.DAGCacheImage, attempt.DAGCacheProtected = lease.CacheKeyDigest, cacheImage, parent.DAGCacheProtected
		}
		if !gated && outputs == ciDAGOutputCapability {
			present, err := dagRepositoryHasVariables(tx, attempt.RepositoryID)
			if err != nil {
				return cijob.PoolRun{}, err
			}
			if !present {
				attempt.DAGOutputCapability = outputs
			}
		}
		if err := tx.Create(&attempt).Error; err != nil {
			return cijob.PoolRun{}, err
		}
		return attempt, nil
	}
	return cijob.PoolRun{}, nil
}

func lockCIPoolDAG(tx *gorm.DB, repository, id string) (cijob.PoolRun, error) {
	var parent cijob.PoolRun
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND repository_id=? AND dag_role IN ?", id, repository, []string{ciDAGRoot, ciDAGApprovalRoot, ciCacheRoot}).Take(&parent).Error
	return parent, err
}

func syncCIPoolDAGState(tx *gorm.DB, parent cijob.PoolRun, now int64) error {
	var graph cijob.DAGRun
	if err := tx.Where("id=? AND repository_id=?", parent.ID, parent.RepositoryID).Take(&graph).Error; err != nil {
		return err
	}
	state, err := graph.ExecutionState(now)
	if err != nil {
		return err
	}
	if state == parent.State {
		return nil
	}
	next := map[string]any{"state": state}
	if state == "success" || state == "failure" || state == "cancelled" {
		next["finished"] = now
	}
	return tx.Model(&cijob.PoolRun{}).Where("id=? AND repository_id=? AND finished=0", parent.ID, parent.RepositoryID).Updates(next).Error
}

func mutateCIPoolDAGAttempt(ctx context.Context, tx *gorm.DB, run cijob.PoolRun, action, result string, now, until int64) error {
	parent, err := lockCIPoolDAG(tx, run.RepositoryID, run.DAGParent)
	stale := &apiError{http.StatusConflict, "job lease no longer valid"}
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (parent.Finished != 0 || parent.DAGRole == ciDAGApprovalRoot || ciDAGAttemptRole(parent.DAGRole) != run.DAGRole) {
		return stale
	}
	if err != nil {
		return err
	}
	return mutateLockedCIPoolDAGAttempt(ctx, tx, parent, run, action, result, now, until)
}
func mutateLockedCIPoolDAGAttempt(ctx context.Context, tx *gorm.DB, parent, run cijob.PoolRun, action, result string, now, until int64) error {
	stale := &apiError{http.StatusConflict, "job lease no longer valid"}
	var transitionErr error
	switch action {
	case "heartbeat":
		transitionErr = cijob.RenewDAGJob(ctx, tx, run.RepositoryID, parent.ID, run.DAGJob, run.RunnerID, run.Lease, now, until)
	case "finish":
		outcome := "failed"
		if result == "success" {
			outcome = "passed"
		}
		transitionErr = cijob.FinishDAGJob(ctx, tx, run.RepositoryID, parent.ID, run.DAGJob, run.RunnerID, run.Lease, outcome, now)
		if transitionErr == nil {
			transitionErr = tx.Where("repository_id=? AND job_id=? AND kind=? AND lease=?", run.RepositoryID, run.ID, ciDAGLiveLogKind, run.Lease).Delete(&cijob.Output{}).Error
		}
	default:
		return stale
	}
	if errors.Is(transitionErr, cijob.ErrDAGLease) || errors.Is(transitionErr, cijob.ErrDAGChanged) {
		return stale
	}
	if transitionErr != nil {
		return transitionErr
	}
	return syncCIPoolDAGState(tx, parent, now)
}

func cancelCIPoolDAG(tx *gorm.DB, parent cijob.PoolRun) error {
	active := tx.Model(&cijob.PoolRun{}).Select("id").Where("repository_id=? AND dag_parent=? AND dag_role=? AND finished=0", parent.RepositoryID, parent.ID, ciDAGAttemptRole(parent.DAGRole))
	if err := deleteCIOutputForJobs(tx, active); err != nil {
		return err
	}

	if err := cijob.CancelDAGRun(tx.Statement.Context, tx, parent.RepositoryID, parent.ID); err != nil {
		return err
	}
	return tx.Model(&cijob.PoolRun{}).Where("repository_id=? AND dag_parent=? AND dag_role=? AND finished=0", parent.RepositoryID, parent.ID, ciDAGAttemptRole(parent.DAGRole)).
		Updates(map[string]any{"state": "cancelled", "finished": parent.Finished, "lease": "", "lease_until": int64(0)}).Error
}

func deleteCIPoolRun(tx *gorm.DB, row cijob.PoolRun) error {
	if cijob.IsPoolDAGRoot(row.DAGRole) {
		children := tx.Model(&cijob.PoolRun{}).Select("id").Where("repository_id=? AND dag_parent=? AND dag_role=?", row.RepositoryID, row.ID, ciDAGAttemptRole(row.DAGRole))
		if err := deleteCIOutputForJobs(tx, children); err != nil {
			return err
		}

		if err := tx.Where("repository_id=? AND dag_parent=? AND dag_role=?", row.RepositoryID, row.ID, ciDAGAttemptRole(row.DAGRole)).Delete(&cijob.PoolRun{}).Error; err != nil {
			return err
		}
		if err := tx.Where("repository_id=? AND id=?", row.RepositoryID, row.ID).Delete(&cijob.DAGRun{}).Error; err != nil {
			return err
		}
	}
	return tx.Delete(&row).Error
}
