package cijob

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// A deployment approval is an expiring, single-attempt decision, not a
// credential transferable to another job, revision, or pipeline.
const maxDAGApprovalSeconds = 15 * 60

var ErrDAGApproval = errors.New("pipeline approval is no longer available")

type DAGApprovalPin struct {
	NativeID   string
	Branch     string
	Revision   string
	PlanSHA256 string
}

func (p DAGApprovalPin) matches(run DAGRun) bool {
	return p.NativeID == run.NativeID && p.Branch == run.Branch && p.Revision == run.Revision && p.PlanSHA256 == run.PlanSHA256
}

type dagApproval struct {
	ID        string                 `json:"id"`
	Actor     string                 `json:"actor"`
	ExpiresAt int64                  `json:"expires_at"`
	Target    *DeploymentTargetStamp `json:"target,omitempty"`
}

func approvalUUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

func (a dagApproval) live(now int64) bool {
	return a.ExpiresAt > now && approvalUUID(a.ID) && approvalUUID(a.Actor) && a.Target.valid()
}

// ApproveDAGJob records the already-authorized approver in the pinned graph.
// An expired attempt can accept a new grant without waiting for a polling worker.
func ApproveDAGJob(ctx context.Context, db *gorm.DB, repository, runID, job, actor, queuedBy string, pin DAGApprovalPin, now, expires int64) (string, error) {
	if !approvalUUID(actor) || !approvalUUID(queuedBy) || actor == queuedBy || expires <= now || expires-now > maxDAGApprovalSeconds {
		return "", ErrDAGApproval
	}
	id := uuid.NewString()
	err := updateDAG(ctx, db, repository, runID, func(run DAGRun, jobs []dagJob) (bool, error) {
		if !pin.matches(run) {
			return false, ErrDAGApproval
		}
		for i := range jobs {
			j := &jobs[i]
			if j.Name != job || !j.RequiresApproval {
				continue
			}
			if j.State == "running" && j.Until <= now && j.Attempts < maxDAGAttempts {
				expireDAGAttempt(j)
			}
			if j.State != "queued" {
				break
			}
			target, err := FindDeploymentTarget(ctx, db, repository, pin, job, true)
			if err != nil {
				return false, err
			}
			if target != nil && target.Frozen {
				return false, ErrDeploymentTargetFrozen
			}
			if j.Approval != nil && j.Approval.live(now) && target.PermitsApproval(j.Approval.Target) {
				break
			}
			j.Approval = &dagApproval{ID: id, Actor: actor, ExpiresAt: expires, Target: target.approvalStamp()}
			return true, nil
		}
		return false, ErrDAGApproval
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

// RevokeDAGJobApproval invalidates only the displayed decision and returns
// its prior attempt lease, if one exists. The caller must fence the matching
// dispatch row in the same transaction before a checkout can be issued.
func RevokeDAGJobApproval(ctx context.Context, db *gorm.DB, repository, runID, job, approvalID string, pin DAGApprovalPin) (string, error) {
	if !approvalUUID(approvalID) {
		return "", ErrDAGApproval
	}
	var lease string
	err := updateDAG(ctx, db, repository, runID, func(run DAGRun, jobs []dagJob) (bool, error) {
		if !pin.matches(run) {
			return false, ErrDAGApproval
		}
		for i := range jobs {
			j := &jobs[i]
			if j.Name != job || !j.RequiresApproval || j.Approval == nil || j.Approval.ID != approvalID {
				continue
			}
			if j.State != "queued" && j.State != "running" {
				break
			}
			lease = j.Lease
			j.State, j.Worker, j.Lease, j.Until, j.Approval = "queued", "", "", 0, nil
			if j.Attempts >= maxDAGAttempts {
				j.State = "failed"
				skipBlockedDAGJobs(jobs)
			}
			return true, nil
		}
		return false, ErrDAGApproval
	})
	if err != nil {
		return "", err
	}
	return lease, nil
}

// DAGAttemptAuthority describes the live exact leased attempt. An empty
// approver denotes a preparatory job from an approval-aware graph.
type DAGAttemptAuthority struct {
	Approver          string
	Until             int64
	ApprovalExpiresAt int64
	Target            *DeploymentTargetStamp
}

func (run DAGRun) FindApprovedDAGAttempt(pin DAGApprovalPin, job, worker, lease, approvalID string, now int64) (DAGAttemptAuthority, bool) {
	if !pin.matches(run) || worker == "" || lease == "" || approvalID != "" && !approvalUUID(approvalID) {
		return DAGAttemptAuthority{}, false
	}
	var jobs []dagJob
	if json.Unmarshal([]byte(run.JobsJSON), &jobs) != nil || len(jobs) == 0 || len(jobs) > maxDAGJobs {
		return DAGAttemptAuthority{}, false
	}
	var gatedGraph bool
	var result DAGAttemptAuthority
	for _, j := range jobs {
		gatedGraph = gatedGraph || j.RequiresApproval
		if j.Name != job || j.State != "running" || j.Worker != worker || j.Lease != lease || j.Until <= now {
			continue
		}
		if j.RequiresApproval {
			if j.Approval == nil || !j.Approval.live(now) || j.Approval.ID != approvalID {
				return DAGAttemptAuthority{}, false
			}
			result = DAGAttemptAuthority{Approver: j.Approval.Actor, Until: min(j.Until, j.Approval.ExpiresAt), ApprovalExpiresAt: j.Approval.ExpiresAt, Target: j.Approval.Target}
		} else if approvalID == "" && j.Approval == nil {
			result = DAGAttemptAuthority{Until: j.Until}
		}
	}
	if !gatedGraph || result.Until <= now {
		return DAGAttemptAuthority{}, false
	}
	return result, true
}

// FindDAGApproval returns only the current decision bound to the exact live
// attempt; the caller rechecks approver and repository authority separately.
func (run DAGRun) FindDAGApproval(pin DAGApprovalPin, job, worker, lease, approvalID string, now int64) (actor string, ok bool) {
	attempt, ok := run.FindApprovedDAGAttempt(pin, job, worker, lease, approvalID, now)
	return attempt.Approver, ok && attempt.Approver != ""
}

// DAGApprovalReceipt is a display handle for an existing decision, not a
// worker credential. Callers only expose it to repository administrators.
type DAGApprovalReceipt struct {
	ID        string                 `json:"id"`
	ExpiresAt int64                  `json:"expires_at"`
	Target    *DeploymentTargetStamp `json:"-"`
}

func (run DAGRun) ActiveApprovalReceipts(now int64) (map[string]DAGApprovalReceipt, error) {
	var jobs []dagJob
	if json.Unmarshal([]byte(run.JobsJSON), &jobs) != nil || len(jobs) == 0 || len(jobs) > maxDAGJobs {
		return nil, errors.New("could not read persisted pipeline jobs")
	}
	receipts := make(map[string]DAGApprovalReceipt)
	for _, job := range jobs {
		if job.RequiresApproval && (job.State == "queued" || job.State == "running" && job.Until > now) &&
			job.Approval != nil && job.Approval.live(now) {
			receipts[job.Name] = DAGApprovalReceipt{ID: job.Approval.ID, ExpiresAt: job.Approval.ExpiresAt, Target: job.Approval.Target}
		}
	}
	return receipts, nil
}
