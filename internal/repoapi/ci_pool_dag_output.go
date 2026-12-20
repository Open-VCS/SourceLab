package repoapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ciDAGOutputCapability = "dag-attachments-v1"
const ciDAGLiveLogKind = "live-log"
const ciDAGLiveLogTTL = 30
const ciDAGLogOffsetHeader = "X-SourceLab-CI-Log-Offset"

// Both the job list and final live snapshot read use the current repository
// policy. Retained output from completed jobs does not use this restriction.
const ciDAGNoRepositoryVariablesSQL = "NOT EXISTS (SELECT 1 FROM ci_repository_variables WHERE repository_id=?)"

func dagOutputLimit(kind string) int64 {
	if kind == ciDAGLiveLogKind {
		return ciOutputLimit("log")
	}
	return ciOutputLimit(kind)
}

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
	limit := dagOutputLimit(kind)
	var position int64
	if kind == ciDAGLiveLogKind {
		var err error
		position, err = strconv.ParseInt(r.Header.Get(ciDAGLogOffsetHeader), 10, 64)
		if err != nil || position < 1 || position > 4<<20 || position < r.ContentLength {
			fail(w, r, http.StatusBadRequest, "invalid live log position")
			return
		}
	}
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
	bodyKind := kind
	if kind == ciDAGLiveLogKind {
		bodyKind = "log"
	}
	content, ok := readCIOutputBody(w, r, bodyKind, limit)
	if !ok {
		return
	}
	validate := func(tx *gorm.DB, now int64) (cijob.PoolRun, error) {
		// Lock current repository scope first, then the runner and parent.
		if _, _, err := s.checkStatusScope(ctx, tx, revisionstatus.Credential{RepositoryID: pre.RepositoryID, ActorID: pre.ActorID}, true); err != nil {
			return cijob.PoolRun{}, err
		}
		job, err := s.findDAGOutputAttempt(ctx, tx, runner, secret, id, lease, now, true)
		if err != nil {
			return cijob.PoolRun{}, err
		}
		if job.RepositoryID != pre.RepositoryID || job.DAGParent != pre.DAGParent {
			return cijob.PoolRun{}, errStatusScope
		}
		return job, nil
	}
	if kind == "artifact" && s.ciArtifactS3 != nil {
		err = s.publishDAGArtifact(ctx, db, content, validate)
	} else {
		err = db.Transaction(func(tx *gorm.DB) error {
			now := time.Now().Unix()
			job, err := validate(tx, now)
			if err != nil {
				return err
			}
			output := cijob.Output{JobID: job.ID, Kind: kind, RepositoryID: job.RepositoryID, Lease: lease, Position: position, Content: content}
			if kind == ciDAGLiveLogKind {
				return persistCILiveLog(tx, output, now)
			}
			return persistCIOutput(tx, output, now)
		})
	}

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
	if !isUUID(run) || len(name) == 0 || len(name) > 32 || dagOutputLimit(kind) == 0 || !s.validStatusRepository(repo) {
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
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "job output not found")
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "job output unavailable")
		return
	}
	now := time.Now().Unix()
	completed := job.Finished > 0 && (job.State == "success" || job.State == "failure")
	active := job.Finished == 0 && job.State == "running" && job.LeaseUntil > now
	if job.DAGOutputCapability != ciDAGOutputCapability || kind == ciDAGLiveLogKind && !active || kind != ciDAGLiveLogKind && !completed {
		fail(w, r, http.StatusNotFound, "job output not found")
		return
	}
	if kind == ciDAGLiveLogKind {
		present, err := dagRepositoryHasVariables(db, repo.ID)
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, "job output unavailable")
			return
		}
		if present {
			fail(w, r, http.StatusNotFound, "job output not found")
			return
		}
	}
	var worker cijob.SharedPoolRunner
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
	now = time.Now().Unix()
	var output cijob.Output
	q := db.Where("job_id=? AND kind=? AND repository_id=? AND lease=? AND expires_at>?", job.ID, kind, repo.ID, job.Lease, now)
	if kind == ciDAGLiveLogKind {
		// Recheck the active lease, worker and variable restriction at the
		// actual read, not just before looking up current repository scope.
		q = q.Where(`EXISTS (SELECT 1 FROM ci_pool_runs j JOIN ci_shared_pool_runners r ON r.id=j.runner_id
			WHERE j.id=ci_job_outputs.job_id AND j.repository_id=ci_job_outputs.repository_id
			AND j.lease=ci_job_outputs.lease AND j.finished=0 AND j.state='running' AND j.lease_until>?
			AND r.revoked_at=0 AND r.expires_at>?)`, now, now).
			Where(ciDAGNoRepositoryVariablesSQL, repo.ID)
	}
	err = q.Take(&output).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "job output not found")
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "job output unavailable")
		return
	}
	if output.ObjectID != "" {
		if err := s.readDAGArtifact(r.Context(), &output); err != nil {
			fail(w, r, http.StatusServiceUnavailable, "job output unavailable")
			return
		}
		// A slow object transfer must not preserve a revoked browser grant,
		// an expired output, or a cancelled/deleted/revoked worker relationship.
		verifiedRepo, _, ok := s.loadAdminRepository(w, r)
		if !ok {
			return
		}
		if verifiedRepo.ID != repo.ID || verifiedRepo.LoreRepositoryID == nil || *verifiedRepo.LoreRepositoryID != job.NativeID ||
			!s.authorizeDownloadedDAGArtifact(r.Context(), db, output, job, run, name) {
			fail(w, r, http.StatusNotFound, "job output not found")
			return
		}
	}
	writeCIOutput(w, output)
}

// Caller holds the exact repository/runner/parent lock used by immutable
// outputs. Only the newer snapshot replaces its own active row, and the
// budget counts both retained attachments and other live rows.
func persistCILiveLog(tx *gorm.DB, out cijob.Output, now int64) error {
	hash := sha256.Sum256(out.Content)
	out.Digest = hex.EncodeToString(hash[:])
	out.SizeBytes = int64(len(out.Content))
	out.ExpiresAt = now + ciDAGLiveLogTTL
	q := tx.Model(&cijob.Output{}).Where("job_id=? AND kind=? AND repository_id=? AND lease=?", out.JobID, out.Kind, out.RepositoryID, out.Lease)
	var existing cijob.Output
	err := q.Session(&gorm.Session{}).Select("position,expires_at").Take(&existing).Error
	if err == nil && out.Position <= existing.Position {
		return nil
	}
	if err == nil && existing.ExpiresAt-ciDAGLiveLogTTL+2 > now {
		return &apiError{http.StatusTooManyRequests, "live log snapshots are too frequent"}
	}
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	found := err == nil
	var used int64
	if err := tx.Model(&cijob.Output{}).Where("repository_id=? AND expires_at>? AND NOT(job_id=? AND kind=?)", out.RepositoryID, now, out.JobID, out.Kind).
		Select("COALESCE(SUM(size_bytes),0)").Scan(&used).Error; err != nil {
		return err
	}
	if out.SizeBytes+used > ciOutputRepositoryQuota {
		return &apiError{http.StatusRequestEntityTooLarge, "repository job output quota reached"}
	}
	if !found {
		return tx.Create(&out).Error
	}
	return q.Updates(map[string]any{
		"position": out.Position, "expires_at": out.ExpiresAt, "digest": out.Digest, "size_bytes": out.SizeBytes, "content": out.Content,
	}).Error
}
