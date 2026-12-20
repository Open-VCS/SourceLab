package cijob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

const (
	maxDAGJobs     = 16
	maxDAGStages   = 8
	maxDAGAttempts = 3
)

var (
	ErrDAGLease   = errors.New("pipeline job lease is stale")
	ErrDAGChanged = errors.New("pipeline job state changed concurrently")
	errInvalidDAG = errors.New("invalid pipeline dependency graph")
	dagJobName    = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]{0,31}$`)
	dagNativeID   = regexp.MustCompile(`^[a-f0-9]{32}$`)
	dagRevision   = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

// DAGRun keeps the scheduling graph and its leases in one versioned row.
// A single compare-and-swap publishes each transition, including any jobs
// unblocked or skipped by a predecessor. Older PoolRun workers never read it.
type DAGRun struct {
	ID           string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID string `gorm:"type:varchar(36);not null;index"`
	NativeID     string `gorm:"type:varchar(32);not null"`
	Branch       string `gorm:"type:varchar(32);not null"`
	Revision     string `gorm:"type:varchar(64);not null"`
	PlanSHA256   string `gorm:"type:varchar(64);not null"`
	Generation   int64  `gorm:"not null"`
	JobsJSON     string `gorm:"type:text;not null" json:"-"`
}

func (DAGRun) TableName() string { return "ci_pipeline_dag_runs" }

// DAGJobSpec is scheduling metadata for a job in a validated immutable plan.
type DAGJobSpec struct {
	Name             string   `json:"name"`
	Stage            int      `json:"stage"`
	StageName        string   `json:"stage_name,omitempty"`
	Needs            []string `json:"needs,omitempty"`
	RequiresApproval bool     `json:"requires_approval,omitempty"`
	CacheKeyDigest   string   `json:"cache_key_digest,omitempty"`
}

type dagJob struct {
	DAGJobSpec
	State    string       `json:"state"`
	Worker   string       `json:"worker,omitempty"`
	Lease    string       `json:"lease,omitempty"`
	Until    int64        `json:"until,omitempty"`
	Attempts int          `json:"attempts,omitempty"`
	Approval *dagApproval `json:"approval,omitempty"`
}

// DAGAssignment binds one job and one attempt to the pipeline's source pin.
type DAGAssignment struct {
	Job            string
	Lease          string
	Until          int64
	NativeID       string
	Branch         string
	Revision       string
	PlanSHA256     string
	ApprovalID     string
	CacheKeyDigest string
}

// NewDAGRun validates and orders a graph independently of YAML or executor
// configuration. All earlier stages are barriers in addition to explicit needs.
func NewDAGRun(id, repository, nativeID, branch, revision, planSHA256 string, specs []DAGJobSpec) (DAGRun, error) {
	checkUUID := func(s string) bool {
		u, err := uuid.Parse(s)
		return err == nil && u.String() == s && u != uuid.Nil
	}
	if !checkUUID(id) || !checkUUID(repository) || !dagNativeID.MatchString(nativeID) ||
		!dagNativeID.MatchString(branch) || !dagRevision.MatchString(revision) || !dagRevision.MatchString(planSHA256) || len(specs) == 0 || len(specs) > maxDAGJobs {
		return DAGRun{}, errInvalidDAG
	}
	byName := make(map[string]DAGJobSpec, len(specs))
	for _, j := range specs {
		if _, duplicate := byName[j.Name]; duplicate || !dagJobName.MatchString(j.Name) || j.Stage < 0 || j.Stage >= maxDAGStages || j.StageName != "" && !dagJobName.MatchString(j.StageName) || j.CacheKeyDigest != "" && !dagRevision.MatchString(j.CacheKeyDigest) {
			return DAGRun{}, errInvalidDAG
		}
		byName[j.Name] = j
	}
	for _, j := range specs {
		seen := make(map[string]bool, len(specs))
		if len(j.Needs) >= len(specs) {
			return DAGRun{}, errInvalidDAG
		}
		for _, name := range j.Needs {
			target, found := byName[name]
			if !found || seen[name] || name == j.Name || target.Stage > j.Stage {
				return DAGRun{}, errInvalidDAG
			}
			seen[name] = true
		}
	}
	ordered := make([]dagJob, 0, len(specs))
	resolved := make(map[string]bool, len(specs))
	for stage := 0; len(ordered) < len(specs); stage++ {
		start := len(ordered)
		for {
			before := len(ordered)
			for _, j := range specs {
				if j.Stage == stage && !resolved[j.Name] && allDAGNeeds(j.Needs, func(name string) bool { return resolved[name] }) {
					ordered = append(ordered, dagJob{DAGJobSpec: j, State: "queued"})
					resolved[j.Name] = true
				}
			}
			if len(ordered) == before {
				break
			}
		}
		if len(ordered) == start || slices.ContainsFunc(specs, func(j DAGJobSpec) bool { return j.Stage == stage && !resolved[j.Name] }) {
			return DAGRun{}, errInvalidDAG
		}
	}
	raw, err := json.Marshal(ordered)
	if err != nil {
		return DAGRun{}, err
	}
	return DAGRun{ID: id, RepositoryID: repository, NativeID: nativeID, Branch: branch, Revision: revision, PlanSHA256: planSHA256, Generation: 1, JobsJSON: string(raw)}, nil
}

func allDAGNeeds(names []string, ready func(string) bool) bool {
	for _, name := range names {
		if !ready(name) {
			return false
		}
	}
	return true
}

// ClaimDAGJob claims a single ready job. The caller must already authorize
// the worker against the exact repository and pipeline pin. A conflicting
// update returns ErrDAGChanged; callers may poll again with fresh authority.
func ClaimDAGJob(ctx context.Context, db *gorm.DB, repository, runID, worker string, now, until int64) (DAGAssignment, error) {
	return claimDAGJob(ctx, db, repository, runID, worker, now, until, false)
}

// ClaimApprovedDAGJob is for a worker that negotiated the approval-aware
// protocol. It must not be called from a legacy scheduler entry point.
func ClaimApprovedDAGJob(ctx context.Context, db *gorm.DB, repository, runID, worker string, now, until int64) (DAGAssignment, error) {
	return claimDAGJob(ctx, db, repository, runID, worker, now, until, true)
}

func claimDAGJob(ctx context.Context, db *gorm.DB, repository, runID, worker string, now, until int64, gated bool) (DAGAssignment, error) {
	if worker == "" || len(worker) > 36 || until <= now {
		return DAGAssignment{}, ErrDAGLease
	}
	var result DAGAssignment
	err := updateDAG(ctx, db, repository, runID, func(run DAGRun, jobs []dagJob) (bool, error) {
		if slices.ContainsFunc(jobs, func(job dagJob) bool { return job.RequiresApproval }) != gated {
			return false, nil
		}
		changed := false
		active := false
		for i := range jobs {
			j := &jobs[i]
			if j.State != "running" {
				continue
			}
			if j.Until > now {
				active = active || j.Worker == worker
				continue
			}
			expireDAGAttempt(j)
			changed = true
		}
		changed = skipBlockedDAGJobs(jobs) || changed
		if active {
			return changed, nil
		}
		for i := range jobs {
			j := &jobs[i]
			if j.State != "queued" || !dagPredecessorsAre(j, jobs, func(state string) bool { return state == "passed" }, true) {
				continue
			}
			expiry, approvalID := until, ""
			if j.RequiresApproval {
				if j.Approval == nil || !j.Approval.live(now) {
					continue
				}
				pin := DAGApprovalPin{NativeID: run.NativeID, Branch: run.Branch, Revision: run.Revision, PlanSHA256: run.PlanSHA256}
				target, err := FindDeploymentTarget(ctx, db, repository, pin, j.Name, true)
				if err != nil {
					return false, err
				}
				if !target.PermitsApproval(j.Approval.Target) {
					continue
				}
				expiry, approvalID = min(expiry, j.Approval.ExpiresAt), j.Approval.ID
			}
			j.State, j.Worker, j.Lease, j.Until = "running", worker, uuid.NewString(), expiry
			j.Attempts++
			result = DAGAssignment{Job: j.Name, Lease: j.Lease, Until: j.Until, NativeID: run.NativeID, Branch: run.Branch, Revision: run.Revision, PlanSHA256: run.PlanSHA256, ApprovalID: approvalID, CacheKeyDigest: j.CacheKeyDigest}
			break
		}
		return changed || result.Lease != "", nil
	})
	if err != nil {
		return DAGAssignment{}, err
	}
	return result, nil
}

func expireDAGAttempt(j *dagJob) {
	j.State, j.Worker, j.Lease, j.Until, j.Approval = "queued", "", "", 0, nil
	if j.Attempts >= maxDAGAttempts {
		j.State = "failed"
	}
}

// FinishDAGJob accepts only the current worker and exact live lease. Repeated
// delivery of the same successful finish is safe.
func FinishDAGJob(ctx context.Context, db *gorm.DB, repository, runID, job, worker, lease, outcome string, now int64) error {
	if outcome != "passed" && outcome != "failed" {
		return ErrDAGLease
	}
	return updateDAG(ctx, db, repository, runID, func(_ DAGRun, jobs []dagJob) (bool, error) {
		for i := range jobs {
			j := &jobs[i]
			if j.Name != job || lease == "" || j.Lease != lease || j.Worker != worker {
				continue
			}
			if j.State == outcome {
				return false, nil
			}
			if j.State != "running" || j.Until <= now {
				break
			}
			j.State, j.Until = outcome, 0
			skipBlockedDAGJobs(jobs)
			return true, nil
		}
		return false, ErrDAGLease
	})
}

// RenewDAGJob extends the current job's live lease. An authenticated
// worker must never extend another worker's lease or resurrect an expired one.
func RenewDAGJob(ctx context.Context, db *gorm.DB, repository, runID, job, worker, lease string, now, until int64) error {
	if until <= now || lease == "" || worker == "" {
		return ErrDAGLease
	}
	return updateDAG(ctx, db, repository, runID, func(_ DAGRun, jobs []dagJob) (bool, error) {
		for i := range jobs {
			j := &jobs[i]
			if j.Name == job && j.Lease == lease && j.Worker == worker && j.State == "running" && j.Until > now {
				if j.RequiresApproval {
					if j.Approval == nil || !j.Approval.live(now) {
						return false, ErrDAGLease
					}
					until = min(until, j.Approval.ExpiresAt)
				}
				if until <= j.Until {
					return false, nil
				}
				j.Until = until
				return true, nil
			}
		}
		return false, ErrDAGLease
	})
}

// CancelDAGRun revokes every in-flight lease and prevents additional claims,
// retaining prior results. The caller checks current repository authority.
func CancelDAGRun(ctx context.Context, db *gorm.DB, repository, runID string) error {
	return updateDAG(ctx, db, repository, runID, func(_ DAGRun, jobs []dagJob) (bool, error) {
		changed := false
		for i := range jobs {
			j := &jobs[i]
			if j.State == "queued" || j.State == "running" {
				j.State, j.Lease, j.Worker, j.Until = "cancelled", "", "", 0
				j.Approval = nil
				changed = true
			}
		}
		return changed, nil
	})
}

func skipBlockedDAGJobs(jobs []dagJob) bool {
	changed := false
	for i := range jobs {
		j := &jobs[i]
		if j.State == "queued" && dagPredecessorsAre(j, jobs, func(state string) bool { return state == "failed" || state == "skipped" }, false) {
			j.State = "skipped"
			changed = true
		}
	}
	return changed
}

func dagPredecessorsAre(job *dagJob, jobs []dagJob, match func(string) bool, all bool) bool {
	for _, other := range jobs {
		if other.Stage < job.Stage || slices.Contains(job.Needs, other.Name) {
			if match(other.State) != all {
				return !all
			}
		}
	}
	return all
}

func updateDAG(ctx context.Context, db *gorm.DB, repository, runID string, change func(DAGRun, []dagJob) (bool, error)) error {
	db = db.WithContext(ctx)
	var run DAGRun
	if err := db.Where("id=? AND repository_id=?", runID, repository).Take(&run).Error; err != nil {
		return err
	}
	var jobs []dagJob
	if err := json.Unmarshal([]byte(run.JobsJSON), &jobs); err != nil || len(jobs) == 0 || len(jobs) > maxDAGJobs {
		return errors.New("could not read persisted pipeline jobs")
	}
	changed, err := change(run, jobs)
	if !changed || err != nil {
		return err
	}
	doc, err := json.Marshal(jobs)
	if err != nil {
		return err
	}
	if len(doc) > 32<<10 {
		return errInvalidDAG
	}
	write := db.Model(&DAGRun{}).Where("id=? AND repository_id=? AND generation=?", runID, repository, run.Generation).
		Updates(map[string]any{"jobs_json": string(doc), "generation": gorm.Expr("generation + 1")})
	if write.Error != nil {
		return fmt.Errorf("persist pipeline jobs: %w", write.Error)
	}
	if write.RowsAffected != 1 {
		return ErrDAGChanged
	}
	return nil
}

// ExecutionState projects one pipeline state without exposing leases or argv.
func (run DAGRun) ExecutionState(now int64) (string, error) {
	var jobs []dagJob
	if err := json.Unmarshal([]byte(run.JobsJSON), &jobs); err != nil || len(jobs) == 0 || len(jobs) > maxDAGJobs {
		return "", errors.New("could not read persisted pipeline jobs")
	}
	var active, waiting, failed, cancelled bool
	for _, job := range jobs {
		switch job.State {
		case "running":
			active = active || job.Until > now
			waiting = waiting || job.Until <= now
		case "queued":
			waiting = true
		case "failed", "skipped":
			failed = true
		case "cancelled":
			cancelled = true
		case "passed":
		default:
			return "", errors.New("invalid persisted pipeline job state")
		}
	}
	switch {
	case active:
		return "running", nil
	case waiting:
		return "queued", nil
	case cancelled:
		return "cancelled", nil
	case failed:
		return "failure", nil
	default:
		return "success", nil
	}
}

// DAGJobState is safe to return to an authorised repository observer. Internal
// assignments, worker identities, lease credentials and commands are absent.
type DAGJobState struct {
	DAGJobSpec
	State        string `json:"state"`
	Attempts     int    `json:"attempts"`
	CacheEnabled bool   `json:"cache_enabled,omitempty"`
}

// JobStates returns the ordered graph and observed state without mutating leases.
// An expired attempt can be retried and is therefore shown as queued until
// the dispatch loop decides it exhausted its retries.
func (run DAGRun) JobStates(now int64) ([]DAGJobState, error) {
	var jobs []dagJob
	if err := json.Unmarshal([]byte(run.JobsJSON), &jobs); err != nil || len(jobs) == 0 || len(jobs) > maxDAGJobs {
		return nil, errors.New("could not read persisted pipeline jobs")
	}
	result := make([]DAGJobState, 0, len(jobs))
	for _, job := range jobs {
		state := job.State
		switch state {
		case "running":
			if job.Until <= now {
				state = "queued"
				if job.RequiresApproval {
					state = "awaiting_approval"
					if job.Attempts >= maxDAGAttempts {
						state = "failed"
					}
				}
			}
		case "queued":
			if job.RequiresApproval && (job.Approval == nil || !job.Approval.live(now)) {
				state = "awaiting_approval"
			}
		case "passed", "failed", "skipped", "cancelled":
		default:
			return nil, errors.New("invalid persisted pipeline job state")
		}
		spec := job.DAGJobSpec
		view := DAGJobState{DAGJobSpec: spec, State: state, Attempts: job.Attempts, CacheEnabled: spec.CacheKeyDigest != ""}
		view.CacheKeyDigest = ""
		result = append(result, view)
	}
	return result, nil
}

// CurrentCacheLease matches a cached attempt against the durable graph, not
// just the HTTP assignment row. Callers must also verify live worker, parent,
// protected branch policy, exact native pin and repository permissions.
func (run DAGRun) CurrentCacheLease(name, worker, lease, keyDigest string, now int64) bool {
	if (keyDigest != "" && !dagRevision.MatchString(keyDigest)) || lease == "" || worker == "" {
		return false
	}
	var jobs []dagJob
	if err := json.Unmarshal([]byte(run.JobsJSON), &jobs); err != nil || len(jobs) == 0 || len(jobs) > maxDAGJobs {
		return false
	}
	for _, job := range jobs {
		if job.Name == name {
			return job.State == "running" && job.Worker == worker && job.Lease == lease &&
				job.CacheKeyDigest == keyDigest && job.Until > now
		}
	}
	return false
}
