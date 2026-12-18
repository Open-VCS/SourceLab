package repoapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"gorm.io/gorm"
)

// approveCIPoolDAGDecision uses the queueing identity from the locked
// parent, never from the HTTP request. Like revocation, it is called only
// after authorization in the repository audit transaction.
func approveCIPoolDAGDecision(ctx context.Context, tx *gorm.DB, parent cijob.PoolRun, job, actor string, pin cijob.DAGApprovalPin, now, expires int64) (string, error) {
	if !currentCIPoolDAGApprovalParent(parent, pin) {
		return "", cijob.ErrDAGApproval
	}
	return cijob.ApproveDAGJob(ctx, tx, parent.RepositoryID, parent.ID, job, actor, parent.ActorID, pin, now, expires)
}

// revokeCIPoolDAGDecision runs inside the repository audit transaction. The
// caller has checked current repository administration authority and locked
// the parent. A missing attempt rolls back the graph change rather than
// leaving its separate dispatch lease active.
func revokeCIPoolDAGDecision(ctx context.Context, tx *gorm.DB, parent cijob.PoolRun, job, approvalID string, pin cijob.DAGApprovalPin, now int64) error {
	if !currentCIPoolDAGApprovalParent(parent, pin) {
		return cijob.ErrDAGApproval
	}
	lease, err := cijob.RevokeDAGJobApproval(ctx, tx, parent.RepositoryID, parent.ID, job, approvalID, pin)
	if err != nil {
		return err
	}
	if lease != "" {
		result := tx.WithContext(ctx).Model(&cijob.PoolRun{}).
			Where("repository_id=? AND native_id=? AND branch=? AND revision=?", parent.RepositoryID, pin.NativeID, pin.Branch, pin.Revision).
			Where("dag_role=? AND dag_parent=? AND dag_job=? AND dag_digest=? AND lease=? AND finished=0 AND state=?", ciDAGJob, parent.ID, job, pin.PlanSHA256, lease, "running").
			Updates(map[string]any{"state": "cancelled", "finished": now, "lease": "", "lease_until": 0, "grant_id": ""})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return cijob.ErrDAGChanged
		}
	}
	return syncCIPoolDAGState(tx, parent, now)
}

func currentCIPoolDAGApprovalParent(parent cijob.PoolRun, pin cijob.DAGApprovalPin) bool {
	return parent.DAGRole == ciDAGApprovalRoot && parent.Finished == 0 &&
		(parent.State == "queued" || parent.State == "running") &&
		parent.NativeID == pin.NativeID && parent.Branch == pin.Branch && parent.Revision == pin.Revision &&
		(parent.DAGDigest == "" || parent.DAGDigest == pin.PlanSHA256)
}

// approvedCIPoolAttemptAuthority rechecks the persisted child and exact
// graph lease. The actor is resolved from the live parent, never from the
// approval receipt or the child row. Network verification of the protected
// native tip must be performed by the caller outside the SQL transaction.
func (s *Server) approvedCIPoolAttemptAuthority(ctx context.Context, tx *gorm.DB, worker cijob.SharedPoolRunner, child cijob.PoolRun, now int64, lockTarget bool) (*repository, string, cijob.DAGAttemptAuthority, error) {
	var none cijob.DAGAttemptAuthority
	if !child.DAGApprovalProtocol || child.DAGRole != ciDAGJob || child.Finished != 0 || child.State != "running" ||
		child.ActorID != "" || child.DAGOutputCapability != "" || child.VariableProtocol != 0 ||
		child.Lease == "" || child.LeaseUntil <= now || child.GrantID != "" || child.RunnerID != worker.ID ||
		worker.Scope != ciSharedRepository || worker.Executor != "docker" || worker.OS != "linux" ||
		worker.RevokedAt != 0 || worker.ExpiresAt <= now {
		return nil, "", none, errStatusScope
	}
	var parent cijob.PoolRun
	if err := tx.WithContext(ctx).Where("id=? AND repository_id=? AND dag_role=?", child.DAGParent, child.RepositoryID, ciDAGApprovalRoot).Take(&parent).Error; err != nil {
		return nil, "", none, err
	}
	pin := cijob.DAGApprovalPin{NativeID: child.NativeID, Branch: child.Branch, Revision: child.Revision, PlanSHA256: child.DAGDigest}
	if !currentCIPoolDAGApprovalParent(parent, pin) {
		return nil, "", none, errStatusScope
	}
	repo, consent, err := s.ciSharedRunScope(ctx, tx, worker, parent, "", false)
	if err != nil {
		return nil, "", none, err
	}
	if consent != "" {
		return nil, "", none, errStatusScope
	}
	hasVariables, err := dagRepositoryHasVariables(tx.WithContext(ctx), parent.RepositoryID)
	if err != nil {
		return nil, "", none, err
	}
	if hasVariables {
		return nil, "", none, errStatusScope
	}
	var graph cijob.DAGRun
	if err := tx.WithContext(ctx).Where("id=? AND repository_id=?", parent.ID, parent.RepositoryID).Take(&graph).Error; err != nil {
		return nil, "", none, err
	}
	proof, ok := graph.FindApprovedDAGAttempt(pin, child.DAGJob, worker.ID, child.Lease, child.DAGApprovalID, now)
	if !ok || proof.Approver == parent.ActorID {
		return nil, "", none, errStatusScope
	}
	if proof.Approver != "" {
		target, err := cijob.FindDeploymentTarget(ctx, tx, parent.RepositoryID, pin, child.DAGJob, lockTarget)
		if err != nil {
			return nil, "", none, err
		}
		if !target.PermitsApproval(proof.Target) {
			return nil, "", none, errStatusScope
		}
		if err := s.ciPoolScope(ctx, tx, parent.RepositoryID, parent.NativeID, proof.Approver, false); err != nil {
			return nil, "", none, err
		}
	}
	proof.Until = min(proof.Until, child.LeaseUntil, worker.ExpiresAt)
	return repo, parent.ActorID, proof, nil
}

// verifyApprovedCIPoolAttemptTip is a request preflight. Keep the native I/O
// outside the lease update transaction and re-read the exact decision in SQL
// afterwards. Lore does not offer a lock spanning these two systems.
func (s *Server) verifyApprovedCIPoolAttemptTip(ctx context.Context, db *gorm.DB, worker cijob.SharedPoolRunner, child cijob.PoolRun, now int64) error {
	repo, actor, _, err := s.approvedCIPoolAttemptAuthority(ctx, db, worker, child, now, false)
	if err != nil {
		return err
	}
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		return &apiError{http.StatusTooManyRequests, "Lore verification is busy"}
	}
	current, err := s.verifyProtectedCIBranchTip(ctx, repo, actor, child.Branch, child.Revision)
	if err != nil {
		return &apiError{http.StatusServiceUnavailable, "could not verify current native branch protection"}
	}
	if !current {
		return errStatusScope
	}
	return nil
}

// applyApprovedCIPoolLifecycle runs with the worker lock held, then takes
// the same parent lock as approval revocation. The prior native observation
// is usable only for the exact immutable attempt loaded in this transaction.
func (s *Server) applyApprovedCIPoolLifecycle(ctx context.Context, tx *gorm.DB, worker cijob.SharedPoolRunner, verified, run cijob.PoolRun, action ciPoolAction, now int64) (*repository, error) {
	stale := &apiError{http.StatusConflict, "job lease no longer valid"}
	if verified.ID != run.ID || verified.DAGParent != run.DAGParent || verified.DAGJob != run.DAGJob ||
		verified.DAGDigest != run.DAGDigest || verified.Branch != run.Branch || verified.Revision != run.Revision ||
		verified.DAGApprovalID != run.DAGApprovalID || verified.RepositoryID != run.RepositoryID ||
		verified.NativeID != run.NativeID || verified.Lease != run.Lease || verified.RunnerID != run.RunnerID {
		return nil, stale
	}
	parent, err := lockCIPoolDAG(tx, run.RepositoryID, run.DAGParent)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, stale
	}
	if err != nil {
		return nil, err
	}
	repo, _, proof, err := s.approvedCIPoolAttemptAuthority(ctx, tx, worker, run, now, true)
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, stale
	}
	if err != nil {
		return nil, err
	}
	var updates map[string]any
	var until int64
	switch action.Action {
	case "checkout":
		return repo, nil
	case "heartbeat":
		until = min(now+ciLeaseSeconds, worker.ExpiresAt)
		if proof.ApprovalExpiresAt != 0 {
			until = min(until, proof.ApprovalExpiresAt)
		}
		if until <= run.LeaseUntil {
			return nil, nil
		}
		updates = map[string]any{"lease_until": until}
	case "finish":
		updates = map[string]any{"state": action.Result, "finished": now}
	default:
		return nil, stale
	}
	if err := mutateLockedCIPoolDAGAttempt(ctx, tx, parent, run, action.Action, action.Result, now, until); err != nil {
		return nil, err
	}
	updated := tx.Model(&cijob.PoolRun{}).
		Where("id=? AND runner_id=? AND lease=? AND finished=0 AND lease_until>?", run.ID, worker.ID, run.Lease, now).Updates(updates)
	if updated.Error == nil && updated.RowsAffected != 1 {
		return nil, stale
	}
	return nil, updated.Error
}
