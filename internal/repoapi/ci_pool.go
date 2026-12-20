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
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	CIPoolWorkerPath  = "/api/v1/ci/pool-worker-job"
	ciPoolTokenPrefix = "sl_pool_runner_"
	ciPoolMaxRunners  = 32
	ciPoolMaxRuns     = 128
	ciPoolMaxAttempts = 3
)

// ciPoolRunnerView is the HTTP representation of a repository-scoped runner.
// It is deliberately separate from cijob.PoolRunner so that persistence
// changes cannot alter the wire contract.
type ciPoolRunnerView struct {
	ID           string `json:"id"`
	RepositoryID string `json:"repository_id"`
	NativeID     string `json:"native_repository_id"`
	Name         string `json:"name"`
	ExpiresAt    int64  `json:"expires_at"`
}

func ciPoolRunnerFrom(worker cijob.PoolRunner) ciPoolRunnerView {
	return ciPoolRunnerView{
		ID: worker.ID, RepositoryID: worker.RepositoryID, NativeID: worker.NativeID,
		Name: worker.Name, ExpiresAt: worker.ExpiresAt,
	}
}

type ciPoolRunnerRegistrationView struct {
	ciPoolRunnerView
	Token string `json:"token"`
}

// ciPoolRunView is the HTTP representation of a manual pipeline run.
type ciPoolRunView struct {
	Cache            bool   `json:"cache,omitempty"`
	Parallel         bool   `json:"parallel,omitempty"`
	ApprovalRequired bool   `json:"approval_required,omitempty"`
	ID               string `json:"id"`
	RepositoryID     string `json:"repository_id"`
	Branch           string `json:"branch_id"`
	Revision         string `json:"revision"`
	RunnerID         string `json:"runner_id,omitempty"`
	Attempts         int    `json:"attempts"`
	State            string `json:"state"`
	Created          int64  `json:"created_at"`
	Finished         int64  `json:"finished_at"`
	Executor         string `json:"executor,omitempty"`
	RetryOf          string `json:"retry_of,omitempty"`
	AdmissionHold    string `json:"admission_hold,omitempty"`
}

func ciPoolRunFrom(run cijob.PoolRun) ciPoolRunView {
	return ciPoolRunView{
		ID: run.ID, RepositoryID: run.RepositoryID, Branch: run.Branch,
		Revision: run.Revision, RunnerID: run.RunnerID, Attempts: run.Attempts,
		State: run.State, Created: run.Created, Finished: run.Finished,
		Executor: run.Executor, RetryOf: run.RetryOf, Parallel: cijob.IsPoolDAGRoot(run.DAGRole), Cache: run.DAGRole == ciCacheRoot,
		AdmissionHold:    serialApprovalHold(run, time.Now().Unix()),
		ApprovalRequired: run.DAGRole == ciDAGApprovalRoot,
	}
}

func (s *Server) registerCIPool(mux *http.ServeMux) {
	mux.HandleFunc("POST "+CIPoolWorkerPath, s.dispatchCIPoolWorker)
	mux.HandleFunc("PUT "+CIPoolWorkerPath+"/{job_id}/output/{kind}", s.ciUploadDAGOutput)
	mux.HandleFunc("GET "+CIPoolWorkerPath+"/{job_id}/cache", s.ciPipelineCache)
	mux.HandleFunc("PUT "+CIPoolWorkerPath+"/{job_id}/cache", s.ciPipelineCache)
	if s.issueRunnerCheckoutToken != nil {
		s.registerCISharedAdministration(mux)
		s.registerCIVariables(mux)
		s.registerCIPoolDAGApprovals(mux)
		s.registerDeploymentTargets(mux)
	}
	const runner = "/api/v1/repos/{repo_id}/ci-pool-runners"
	mux.HandleFunc("GET "+runner, s.listCIPoolRunners)
	mux.HandleFunc("POST "+runner, s.registerCIPoolRunner)
	mux.HandleFunc("DELETE "+runner+"/{runner_id}", s.revokeCIPoolRunner)
	const run = "/api/v1/repos/{repo_id}/ci-pipelines"
	mux.HandleFunc("GET "+run, s.listCIPoolRuns)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/ci-pipeline-history", s.listCIPoolRunHistory)
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/ci-pipeline-plan", s.previewCIPipeline)
	mux.HandleFunc("POST "+run, s.createCIPoolRun)
	mux.HandleFunc("POST "+run+"/{run_id}/cancel", s.cancelCIPoolRun)
	mux.HandleFunc("POST "+run+"/{run_id}/retry", s.retryCIPoolRun)
	mux.HandleFunc("GET "+run+"/{run_id}/jobs", s.listCIPoolDAGJobs)
	mux.HandleFunc("GET "+run+"/{run_id}/jobs/{job_name}/output/{kind}", s.ciReadDAGOutput)
}

func (s *Server) ciPoolScope(ctx context.Context, db *gorm.DB, repoID, nativeID, actor string, lock bool) error {
	repo, _, err := s.checkStatusScope(ctx, db, revisionstatus.Credential{RepositoryID: repoID, ActorID: actor}, lock)
	if err == nil && *repo.LoreRepositoryID != nativeID {
		return errStatusScope
	}
	return err
}

func ciPoolAdminError(err error) error {
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		return &apiError{http.StatusConflict, "active managed repository and administrator required"}
	}
	return err
}

func (s *Server) listCIPoolRunners(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	rows := make([]cijob.PoolRunner, 0)
	if err := statusDB(s.orm, r.Context()).Where("repository_id=? AND revoked_at=0 AND expires_at>?", repo.ID, time.Now().Unix()).
		Order("name,id").Limit(ciPoolMaxRunners).Find(&rows).Error; err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not list project runners")
		return
	}
	views := make([]ciPoolRunnerView, len(rows))
	for i, row := range rows {
		views[i] = ciPoolRunnerFrom(row)
	}
	writeJSON(w, http.StatusOK, views)
}

func (s *Server) registerCIPoolRunner(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "runner registration requires an active managed Lore repository")
		return
	}
	var in struct {
		Name string `json:"name"`
		Days int    `json:"expires_in_days"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || !validStatusText(in.Name, 80) || in.Days < 1 || in.Days > 365 {
		fail(w, r, http.StatusUnprocessableEntity, "choose a runner name and expiry between 1 and 365 days")
		return
	}
	id, secret, digest, err := revisionstatus.Issue()
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not issue a runner credential")
		return
	}
	now := time.Now().Unix()
	worker := cijob.PoolRunner{ID: id, RepositoryID: repo.ID, NativeID: *repo.LoreRepositoryID, ActorID: actor, Name: in.Name,
		Digest: digest, ExpiresAt: now + int64(in.Days)*86400}
	err = s.auditMutation(r.Context(), actor, repo.ID, "register_ci_pool_runner", func(tx *Server) error {
		if err := s.ciPoolScope(r.Context(), tx.orm, repo.ID, worker.NativeID, actor, false); err != nil {
			return ciPoolAdminError(err)
		}
		var count int64
		if err := tx.orm.Model(&cijob.PoolRunner{}).Where("repository_id=? AND revoked_at=0 AND expires_at>?", repo.ID, now).Count(&count).Error; err != nil {
			return err
		}
		if count >= ciPoolMaxRunners {
			return &apiError{http.StatusConflict, "maximum active project runner registrations reached"}
		}
		return tx.orm.Create(&worker).Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not register project runner")
		return
	}
	writeJSON(w, http.StatusCreated, ciPoolRunnerRegistrationView{
		ciPoolRunnerView: ciPoolRunnerFrom(worker),
		Token:            strings.Replace(secret, "sl_status_", ciPoolTokenPrefix, 1),
	})
}

func (s *Server) revokeCIPoolRunner(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	id := r.PathValue("runner_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "project runner not found")
		return
	}
	err := s.auditMutation(r.Context(), actor, repo.ID, "revoke_ci_pool_runner", func(tx *Server) error {
		result := tx.orm.Model(&cijob.PoolRunner{}).Where("id=? AND repository_id=? AND revoked_at=0", id, repo.ID).
			Update("revoked_at", time.Now().Unix())
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{http.StatusNotFound, "active project runner not found"}
		}
		// Only active attempts are released. Keep their immutable run and
		// completed history independent of the lifetime of one registration.
		return tx.orm.Model(&cijob.PoolRun{}).Where("repository_id=? AND runner_id=? AND finished=0", repo.ID, id).
			Updates(map[string]any{"state": "queued", "runner_id": "", "lease": "", "lease_until": 0}).Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not revoke project runner")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Cancel the queue entry and revoke its lease in the same transaction. A
// running worker stops when SourceLab rejects its next heartbeat; no late
// heartbeat, checkout or finish can revive this attempt.
func (s *Server) cancelCIPoolRun(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	id := r.PathValue("run_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "pipeline not found")
		return
	}
	var run cijob.PoolRun
	err := s.auditMutation(r.Context(), actor, repo.ID, "cancel_ci_pool_run", func(tx *Server) error {
		result := tx.orm.Model(&cijob.PoolRun{}).
			Where("id=? AND repository_id=? AND finished=0 AND dag_role NOT IN ? AND state IN ?", id, repo.ID, []string{ciDAGJob, ciCacheJob}, []string{"queued", "running"}).
			Updates(map[string]any{"state": "cancelled", "finished": time.Now().Unix(), "lease": "", "lease_until": 0})
		if result.Error != nil {
			return result.Error
		}
		if err := tx.orm.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND repository_id=? AND dag_role NOT IN ?", id, repo.ID, []string{ciDAGJob, ciCacheJob}).Take(&run).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return &apiError{http.StatusNotFound, "pipeline not found"}
			}
			return err
		}
		if result.RowsAffected == 1 {
			if cijob.IsPoolDAGRoot(run.DAGRole) {
				return cancelCIPoolDAG(tx.orm, run)
			}
			return nil
		}
		if run.State == "cancelled" && run.Finished != 0 {
			return errAuditNoChange
		}
		return &apiError{http.StatusConflict, "pipeline has already finished"}
	})
	if err != nil {
		statusMutationError(w, r, err, "could not cancel pipeline")
		return
	}
	writeJSON(w, http.StatusOK, ciPoolRunFrom(run))
}

type ciPoolQueueInput struct {
	Cache              bool     `json:"cache,omitempty"`
	Parallel           bool     `json:"parallel,omitempty"`
	ApprovalPlanSHA256 string   `json:"approval_plan_sha256,omitempty"`
	Branch             string   `json:"branch_id"`
	Revision           string   `json:"revision"`
	Tags               []string `json:"tags,omitempty"`
	Executor           string   `json:"executor,omitempty"`
}

func (s *Server) createCIPoolRun(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "a manual pipeline requires an active managed Lore repository")
		return
	}
	var in ciPoolQueueInput
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	tags, err := cijob.EncodeRunnerTags(in.Tags)
	if err != nil {
		fail(w, r, http.StatusUnprocessableEntity, "invalid pipeline tags")
		return
	}
	row := cijob.PoolRun{Branch: in.Branch, Revision: in.Revision, RequiredTags: tags, Executor: in.Executor}
	if in.Cache && !in.Parallel {
		fail(w, r, http.StatusUnprocessableEntity, "pipeline caches require named parallel jobs")
		return
	}
	if in.Cache {
		row.DAGRole = ciCacheRoot
	} else if in.Parallel {
		row.DAGRole = ciDAGRoot
	}
	if in.ApprovalPlanSHA256 != "" {
		if !in.Parallel || in.Cache || !fullMergeHash(in.ApprovalPlanSHA256, 64) || strings.ToLower(in.ApprovalPlanSHA256) != in.ApprovalPlanSHA256 {
			fail(w, r, http.StatusUnprocessableEntity, "deployment approvals require a previewed parallel pipeline")
			return
		}
		row.DAGRole, row.DAGDigest = ciDAGApprovalRoot, in.ApprovalPlanSHA256
	}
	s.queueCIPoolRun(w, r, repo, actor, row)
}

func (s *Server) queueCIPoolRun(w http.ResponseWriter, r *http.Request, repo *repository, actor string, row cijob.PoolRun) {
	if !fullMergeHash(row.Branch, 32) || !fullMergeHash(row.Revision, 64) || row.Branch != strings.ToLower(row.Branch) || row.Revision != strings.ToLower(row.Revision) {
		fail(w, r, http.StatusUnprocessableEntity, "choose an exact native branch and immutable revision")
		return
	}
	gated := row.DAGRole == ciDAGApprovalRoot
	if cijob.IsPoolDAGRoot(row.DAGRole) {
		if (row.Executor != "" && row.Executor != "docker") || s.issueRunnerCheckoutToken == nil {
			fail(w, r, http.StatusUnprocessableEntity, "parallel pipelines require shared Docker runners")
			return
		}
		row.Executor = "docker"
	}
	if !cijob.SupportsExecutorRequirement(row.Executor) {
		fail(w, r, http.StatusUnprocessableEntity, "choose Docker or Kubernetes, or leave the executor unfiltered")
		return
	}
	if row.Executor != "" && s.issueRunnerCheckoutToken == nil {
		fail(w, r, http.StatusUnprocessableEntity, "executor filters require the shared runner service")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		fail(w, r, http.StatusTooManyRequests, "Lore verification is busy")
		return
	}
	var err error
	if gated {
		var protected bool
		protected, err = s.verifyProtectedCIBranchTip(ctx, repo, actor, row.Branch, row.Revision)
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, "could not verify current native branch protection")
			return
		}
		if !protected {
			fail(w, r, http.StatusConflict, "deployment approvals require the current protected Lore branch revision")
			return
		}
	} else if valid, verifyErr := s.verifyStatusRevision(ctx, repo, actor, row.Branch, row.Revision, true); verifyErr != nil || !valid {
		fail(w, r, http.StatusUnprocessableEntity, "could not verify this revision on the active native branch")
		return
	}
	var counts struct{ Total, Protected int64 }
	if err := statusDB(s.orm, ctx).Model(&civariable.Record{}).Where("repository_id=?", repo.ID).
		Select("COUNT(*) AS total, COUNT(CASE WHEN protected=? THEN 1 END) AS protected", true).Scan(&counts).Error; err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not read CI/CD variable policy")
		return
	}
	if gated && counts.Total > 0 {
		fail(w, r, http.StatusConflict, "deployment approvals cannot run with managed CI/CD variables")
		return
	}
	if counts.Total > 0 && row.Executor == "kubernetes" {
		fail(w, r, http.StatusConflict, "CI/CD variables require a compatible shared Linux Docker runner")
		return
	}
	pinProtected := false
	if counts.Protected > 0 {
		pinProtected, err = s.verifyProtectedCIBranchTip(ctx, repo, actor, row.Branch, row.Revision)
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, "could not verify current native branch protection")
			return
		}
	}
	row.ID, row.RepositoryID, row.NativeID, row.ActorID = uuid.NewString(), repo.ID, *repo.LoreRepositoryID, actor
	row.State, row.Created, row.ProtectedVariablePin = "queued", time.Now().Unix(), pinProtected
	var graph cijob.DAGRun
	if cijob.IsPoolDAGRoot(row.DAGRole) {
		plan, readErr := s.readPinnedPipeline(ctx, repo, actor, row.Revision)
		if readErr != nil {
			problem := normalizeError(readErr)
			fail(w, r, problem.status, problem.message)
			return
		}
		if gated {
			if !plan.Plan.RequiresApproval() || plan.Digest != row.DAGDigest {
				fail(w, r, http.StatusConflict, "the previewed deployment plan no longer matches this revision")
				return
			}
			graph, readErr = plan.dagGraph(row.ID, row.RepositoryID, row.NativeID, row.Branch, row.Revision)
		} else if row.DAGRole == ciCacheRoot {
			if counts.Total != 0 {
				fail(w, r, http.StatusConflict, "pipeline caches cannot be used with managed CI/CD variables")
				return
			}
			protection, err := s.inspectCIBranchPin(ctx, repo, actor, row.Branch, row.Revision)
			if err != nil || protection == nil {
				fail(w, r, http.StatusConflict, "could not verify exact native branch protection for the cached pipeline")
				return
			}
			row.DAGCacheProtected = *protection
			graph, readErr = plan.newCacheDAGRun(row.ID, row.RepositoryID, row.NativeID, row.Branch, row.Revision)
		} else {
			graph, readErr = plan.newDAGRun(row.ID, row.RepositoryID, row.NativeID, row.Branch, row.Revision)
		}
		if readErr != nil {
			problem := normalizeError(readErr)
			fail(w, r, problem.status, problem.message)
			return
		}
	} else {
		if err := s.checkSerialPipelineApproval(ctx, repo, actor, row.Revision); err != nil {
			problem := normalizeError(err)
			fail(w, r, problem.status, problem.message)
			return
		}
		row.SerialApprovalPolicy = ciSerialApprovalPolicy
	}
	action := "queue_ci_pool_run"
	if gated {
		action = "queue_approval_ci_pool_run"
	}
	if row.RetryOf != "" {
		action = "retry_ci_pool_run"
	}
	status := http.StatusCreated
	err = s.auditMutation(ctx, actor, repo.ID, action, func(tx *Server) error {
		if err := s.ciPoolScope(ctx, tx.orm, repo.ID, row.NativeID, actor, false); err != nil {
			return ciPoolAdminError(err)
		}
		if gated {
			hasVariables, err := dagRepositoryHasVariables(tx.orm, row.RepositoryID)
			if err != nil {
				return err
			}
			if hasVariables {
				return &apiError{http.StatusConflict, "deployment approvals cannot run with managed CI/CD variables"}
			}
		}
		if row.RetryOf != "" {
			var original cijob.PoolRun
			if err := tx.orm.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND repository_id=? AND native_id=?", row.RetryOf, repo.ID, row.NativeID).Take(&original).Error; err != nil {
				return ciPoolRetryError(err)
			}
			if !ciPoolRetryable(original) {
				return ciPoolRetryConflict()
			}
			var active cijob.PoolRun
			err := tx.orm.Clauses(clause.Locking{Strength: "UPDATE"}).Where("repository_id=? AND native_id=? AND retry_of=? AND finished=0", repo.ID, row.NativeID, row.RetryOf).Take(&active).Error
			if err == nil {
				row, status = active, http.StatusOK
				return errAuditNoChange
			}
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}
		if err := makeCIPoolQueueRoom(tx.orm, row.RepositoryID, row.RetryOf); err != nil {
			return err
		}
		return insertCIPoolRun(tx.orm, row, graph)
	})
	if err != nil {
		statusMutationError(w, r, err, "could not queue manual pipeline")
		return
	}
	writeJSON(w, status, ciPoolRunFrom(row))
}

// insertCIPoolRun publishes the immutable graph and root in the same
// transaction as manual admission or the scheduled occurrence.
func insertCIPoolRun(tx *gorm.DB, row cijob.PoolRun, graph cijob.DAGRun) error {
	if graph.ID != "" {
		if err := tx.Create(&graph).Error; err != nil {
			return err
		}
	}
	return tx.Create(&row).Error
}

func makeCIPoolQueueRoom(db *gorm.DB, repository, retryOf string) error {
	var count int64
	if err := db.Model(&cijob.PoolRun{}).Where("repository_id=? AND dag_role NOT IN ?", repository, []string{ciDAGJob, ciCacheJob}).Count(&count).Error; err != nil {
		return err
	}
	for count >= ciPoolMaxRuns {
		var old cijob.PoolRun
		e := db.Where("repository_id=? AND finished>0 AND id<>? AND dag_role NOT IN ?", repository, retryOf, []string{ciDAGJob, ciCacheJob}).Order("finished,id").Take(&old).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return &apiError{http.StatusConflict, "manual pipeline queue is full"}
		}
		if e != nil {
			return e
		}
		if e = deleteCIPoolRun(db, old); e != nil {
			return e
		}
		count--
	}
	return nil
}

type ciPoolAction struct {
	Action string `json:"action"`
	ID     string `json:"id,omitempty"`
	Lease  string `json:"lease,omitempty"`
	Result string `json:"result,omitempty"`
}

func (in ciPoolAction) valid() bool {
	if in.Action == "claim" {
		return in.ID == "" && in.Lease == "" && in.Result == ""
	}
	if !isUUID(in.ID) || !isUUID(in.Lease) {
		return false
	}
	if in.Action == "heartbeat" {
		return in.Result == ""
	}
	return in.Action == "finish" && (in.Result == "success" || in.Result == "failure" || in.Result == "cancelled")
}

func ciPoolWorkerSecret(header string) (string, string, bool) {
	const prefix = "Bearer " + ciPoolTokenPrefix
	if !strings.HasPrefix(header, prefix) {
		return "", "", false
	}
	return revisionstatus.ParseBearer("Bearer sl_status_" + strings.TrimPrefix(header, prefix))
}

func (s *Server) ciPoolWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, secret, ok := ciPoolWorkerSecret(r.Header.Get("Authorization"))
	deny := func() { fail(w, r, http.StatusUnauthorized, "valid project runner credential required") }
	if !ok {
		deny()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	db := statusDB(s.orm, ctx)
	var worker cijob.PoolRunner
	now := time.Now().Unix()
	err := db.Where("id=? AND revoked_at=0 AND expires_at>?", id, now).Take(&worker).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !revisionstatus.Matches(secret, worker.Digest) {
		deny()
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "project runner queue unavailable")
		return
	}
	var in ciPoolAction
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if !in.valid() {
		fail(w, r, http.StatusUnprocessableEntity, "invalid job action")
		return
	}
	if in.Action == "claim" {
		s.prepareHistoricalSerialRuns(ctx, db, projectSerialPoolCandidates(db, worker, now), func(ctx context.Context, _ cijob.PoolRun) bool {
			return s.ciPoolScope(ctx, db.WithContext(ctx), worker.RepositoryID, worker.NativeID, worker.ActorID, false) == nil
		})
		// Quiet pollers need not hold an exclusive repository lock.
		var waiting int64
		if err := projectSerialPoolCandidates(db.Model(&cijob.PoolRun{}), worker, now).Where("serial_approval_policy=?", ciSerialApprovalPolicy).Count(&waiting).Error; err != nil {
			fail(w, r, http.StatusServiceUnavailable, "project runner queue unavailable")
			return
		}
		if waiting == 0 {
			if err := s.ciPoolScope(ctx, db, worker.RepositoryID, worker.NativeID, worker.ActorID, false); err != nil {
				deny()
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	var assigned cijob.PoolRun
	err = db.Transaction(func(tx *gorm.DB) error {
		if err := s.ciPoolScope(ctx, tx, worker.RepositoryID, worker.NativeID, worker.ActorID, true); err != nil {
			return err
		}
		now := time.Now().Unix()
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND revoked_at=0 AND expires_at>?", id, now).Take(&worker).Error; err != nil {
			return err
		}
		if !revisionstatus.Matches(secret, worker.Digest) {
			return errStatusScope
		}
		if in.Action == "claim" {
			if s.ciRunnerClaimsPaused() {
				return nil
			}
			var err error
			assigned, err = s.claimCIPoolRun(ctx, tx, worker, now)
			return err
		}
		return mutateCIPoolLease(tx, worker, in, now)
	}, cijob.RepositoryAdmissionOptions(db, in.Action == "claim")...)
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		deny()
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "project runner queue unavailable")
		return
	}
	if assigned.ID == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		ID         string `json:"id"`
		Lease      string `json:"lease"`
		Repository string `json:"repository_id"`
		Native     string `json:"native_repository_id"`
		Branch     string `json:"branch_id"`
		Revision   string `json:"revision"`
	}{assigned.ID, assigned.Lease, assigned.RepositoryID, assigned.NativeID, assigned.Branch, assigned.Revision})
}

func (s *Server) claimCIPoolRun(ctx context.Context, tx *gorm.DB, worker cijob.PoolRunner, now int64) (cijob.PoolRun, error) {
	available, err := cijob.RepositoryHasCapacity(tx, worker.RepositoryID, now)
	if err != nil || !available || s.ciRunnerClaimsPaused() {
		return cijob.PoolRun{}, err
	}
	if err := s.ciPoolScope(ctx, tx, worker.RepositoryID, worker.NativeID, worker.ActorID, false); err != nil {
		return cijob.PoolRun{}, err
	}
	var running int64
	if err := tx.Model(&cijob.PoolRun{}).Where("runner_id=? AND repository_id=? AND finished=0 AND lease_until>?", worker.ID, worker.RepositoryID, now).Count(&running).Error; err != nil || running != 0 {
		return cijob.PoolRun{}, err
	}
	for {
		var row cijob.PoolRun
		err := projectSerialPoolCandidates(tx, worker, now).Where("serial_approval_policy=?", ciSerialApprovalPolicy).
			Order("created,id").Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return cijob.PoolRun{}, nil
		}
		if err != nil {
			return cijob.PoolRun{}, err
		}
		q := tx.Model(&cijob.PoolRun{}).Where("id=? AND repository_id=? AND finished=0 AND lease_until<=? AND serial_approval_policy=?", row.ID, worker.RepositoryID, now, ciSerialApprovalPolicy)
		if row.Attempts >= ciPoolMaxAttempts {
			res := q.Updates(map[string]any{"state": "cancelled", "finished": now, "lease": "", "lease_until": 0})
			if res.Error != nil || res.RowsAffected != 1 {
				return cijob.PoolRun{}, res.Error
			}
			continue
		}
		row.RunnerID, row.State, row.Lease, row.LeaseUntil = worker.ID, "running", uuid.NewString(), min(now+ciLeaseSeconds, worker.ExpiresAt)
		res := q.Updates(map[string]any{"runner_id": row.RunnerID, "state": row.State, "lease": row.Lease, "lease_until": row.LeaseUntil, "attempts": row.Attempts + 1, "grant_id": "", "variable_protocol": 0})
		if res.Error != nil || res.RowsAffected != 1 {
			return cijob.PoolRun{}, res.Error
		}
		return row, nil
	}
}

func mutateCIPoolLease(tx *gorm.DB, worker cijob.PoolRunner, in ciPoolAction, now int64) error {
	stale := &apiError{http.StatusConflict, "job lease no longer valid"}
	filter := func(db *gorm.DB) *gorm.DB {
		return db.Where("id=? AND repository_id=? AND native_id=? AND runner_id=? AND lease=?", in.ID, worker.RepositoryID, worker.NativeID, worker.ID, in.Lease)
	}
	var row cijob.PoolRun
	err := filter(tx).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return stale
	}
	if err != nil {
		return err
	}
	if in.Action == "finish" && row.Finished != 0 && row.State == in.Result {
		return nil
	}
	if row.Finished != 0 || row.LeaseUntil <= now {
		return stale
	}
	q := filter(tx.Model(&cijob.PoolRun{})).Where("finished=0 AND lease_until>?", now)
	if in.Action == "heartbeat" {
		// MySQL may report no changed rows for two heartbeats in the same second.
		return q.Update("lease_until", min(now+ciLeaseSeconds, worker.ExpiresAt)).Error
	}
	result := q.Updates(map[string]any{"state": in.Result, "finished": now})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return stale
	}
	return nil
}
