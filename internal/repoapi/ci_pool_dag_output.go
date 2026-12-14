package repoapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ciDAGOutputCapability = "dag-attachments-v1"

func dagRepositoryHasVariables(db *gorm.DB, repo string) (bool, error) {
	var count int64
	err := db.Model(&civariable.Record{}).Where("repository_id=?", repo).Count(&count).Error
	return count > 0, err
}

func (s *Server) findDAGOutputAttempt(ctx context.Context, db *gorm.DB, runnerID, secret, id, lease string, now int64, lock bool) (cijob.PoolRun, error) {
	var runner cijob.SharedPoolRunner
	q := db
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := q.Where("id=? AND revoked_at=0 AND expires_at>?", runnerID, now).Take(&runner).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !revisionstatus.Matches(secret, runner.Digest) {
		return cijob.PoolRun{}, errStatusScope
	}
	if err != nil {
		return cijob.PoolRun{}, err
	}
	var job cijob.PoolRun
	if err := db.Where("id=? AND runner_id=? AND lease=? AND state='running' AND finished=0 AND lease_until>? AND dag_role=? AND dag_output_capability=?", id, runner.ID, lease, now, ciDAGJob, ciDAGOutputCapability).Take(&job).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return cijob.PoolRun{}, &apiError{http.StatusConflict, "job output lease no longer valid"}
		}
		return cijob.PoolRun{}, err
	}
	if runner.Scope != ciSharedRepository || runner.Executor != "docker" || runner.OS != "linux" {
		return cijob.PoolRun{}, errStatusScope
	}
	if _, _, err := s.ciSharedRunScope(ctx, db, runner, job, "", false); err != nil {
		return cijob.PoolRun{}, err
	}
	if lock {
		parent, err := lockCIPoolDAG(db, job.RepositoryID, job.DAGParent)
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && parent.Finished != 0 {
			return cijob.PoolRun{}, &apiError{http.StatusConflict, "job output lease no longer valid"}
		}
		if err != nil {
			return cijob.PoolRun{}, err
		}
	}
	present, err := dagRepositoryHasVariables(db, job.RepositoryID)
	if err != nil {
		return cijob.PoolRun{}, err
	}
	if present {
		return cijob.PoolRun{}, &apiError{http.StatusConflict, "managed outputs require a pipeline job without CI/CD variables"}
	}
	return job, nil
}

func (s *Server) ciUploadDAGOutput(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	header := r.Header.Get("Authorization")
	if !strings.HasPrefix(header, "Bearer "+ciSharedRunnerPrefix) {
		fail(w, r, http.StatusUnauthorized, "valid shared runner credential required")
		return
	}
	runner, secret, ok := revisionstatus.ParseBearer(strings.Replace(header, ciSharedRunnerPrefix, "sl_status_", 1))
	if !ok {
		fail(w, r, http.StatusUnauthorized, "valid shared runner credential required")
		return
	}
	id, lease, kind := r.PathValue("job_id"), r.Header.Get(ciOutputLeaseHeader), r.PathValue("kind")
	limit := ciOutputLimit(kind)
	if !isUUID(id) || !isUUID(lease) || limit == 0 {
		fail(w, r, http.StatusNotFound, "job output not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	db := statusDB(s.orm, ctx)
	pre, err := s.findDAGOutputAttempt(ctx, db, runner, secret, id, lease, time.Now().Unix(), false)
	if errors.Is(err, errStatusScope) {
		fail(w, r, http.StatusUnauthorized, "valid shared runner credential required")
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "job output unavailable")
		return
	}
	select {
	case ciOutputSlots <- struct{}{}:
		defer func() { <-ciOutputSlots }()
	default:
		fail(w, r, http.StatusTooManyRequests, "job output transfer busy; retry later")
		return
	}
	content, ok := readCIOutputBody(w, r, kind, limit)
	if !ok {
		return
	}
	err = db.Transaction(func(tx *gorm.DB) error {
		// Same repository lock as legacy output uploads serializes the quota
		// across concurrent workers and both output endpoints.
		if _, _, err := s.checkStatusScope(ctx, tx, revisionstatus.Credential{RepositoryID: pre.RepositoryID, ActorID: pre.ActorID}, true); err != nil {
			return err
		}
		now := time.Now().Unix()
		job, err := s.findDAGOutputAttempt(ctx, tx, runner, secret, id, lease, now, true)
		if err != nil {
			return err
		}
		if job.RepositoryID != pre.RepositoryID || job.DAGParent != pre.DAGParent {
			return errStatusScope
		}
		return persistCIOutput(tx, cijob.Output{JobID: job.ID, Kind: kind, RepositoryID: job.RepositoryID, Lease: lease, Content: content}, now)
	})
	if errors.Is(err, errStatusScope) {
		fail(w, r, http.StatusUnauthorized, "valid shared runner credential required")
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "job output unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) ciReadDAGOutput(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	run, name, kind := r.PathValue("run_id"), r.PathValue("job_name"), r.PathValue("kind")
	if !isUUID(run) || len(name) == 0 || len(name) > 32 || ciOutputLimit(kind) == 0 || !s.validStatusRepository(repo) {
		fail(w, r, http.StatusNotFound, "job output not found")
		return
	}
	select {
	case ciOutputSlots <- struct{}{}:
		defer func() { <-ciOutputSlots }()
	default:
		fail(w, r, http.StatusTooManyRequests, "job output transfer busy; retry later")
		return
	}
	db := statusDB(s.orm, r.Context())
	var job cijob.PoolRun
	err := db.Where("repository_id=? AND native_id=? AND dag_role=? AND dag_parent=? AND dag_job=?", repo.ID, *repo.LoreRepositoryID, ciDAGJob, run, name).
		Where("EXISTS (SELECT 1 FROM ci_pool_runs p WHERE p.id=ci_pool_runs.dag_parent AND p.repository_id=ci_pool_runs.repository_id AND p.dag_role=?)", ciDAGRoot).
		Order("created DESC,id DESC").Take(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (job.Finished == 0 || job.State != "success" && job.State != "failure" || job.DAGOutputCapability != ciDAGOutputCapability) {
		fail(w, r, http.StatusNotFound, "job output not found")
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "job output unavailable")
		return
	}
	var worker cijob.SharedPoolRunner
	now := time.Now().Unix()
	if err := db.Where("id=? AND revoked_at=0 AND expires_at>?", job.RunnerID, now).Take(&worker).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(w, r, http.StatusNotFound, "job output not found")
		} else {
			fail(w, r, http.StatusServiceUnavailable, "job output unavailable")
		}
		return
	}
	if _, _, err := s.ciSharedRunScope(r.Context(), db, worker, job, "", false); err != nil {
		if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
			fail(w, r, http.StatusNotFound, "job output not found")
		} else {
			fail(w, r, http.StatusServiceUnavailable, "job output unavailable")
		}
		return
	}
	var output cijob.Output
	err = db.Where("job_id=? AND kind=? AND repository_id=? AND lease=? AND expires_at>?", job.ID, kind, repo.ID, job.Lease, now).Take(&output).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "job output not found")
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "job output unavailable")
		return
	}
	writeCIOutput(w, output)
}
