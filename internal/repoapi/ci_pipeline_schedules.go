package repoapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ciScheduleLeaseSeconds = 45

type ciPipelineScheduleView struct {
	Branch          string `json:"branch_id"`
	IntervalMinutes int    `json:"interval_minutes"`
	Parallel        bool   `json:"parallel,omitempty"`
	Cache           bool   `json:"cache,omitempty"`
	Paused          bool   `json:"paused"`
	InstancePaused  bool   `json:"instance_paused"`
	NextAt          int64  `json:"next_at"`
	LastAt          int64  `json:"last_at"`
	LastRun         string `json:"last_run_id,omitempty"`
	LastResult      string `json:"last_result,omitempty"`
}

func (s *Server) writeCIPipelineSchedule(w http.ResponseWriter, row cijob.PipelineSchedule) {
	writeJSON(w, http.StatusOK, ciPipelineScheduleView{
		Branch: row.Branch, IntervalMinutes: row.IntervalMinutes, Parallel: row.Parallel, Cache: row.Cache,
		Paused: row.Paused, InstancePaused: s.ciRunnerClaimsPaused(), NextAt: row.NextAt,
		LastAt: row.LastAt, LastRun: row.LastRun, LastResult: row.LastResult,
	})
}

func (s *Server) registerCIPipelineSchedule(mux *http.ServeMux) {
	const route = "/api/v1/repos/{repo_id}/ci-pipeline-schedule"
	mux.HandleFunc("GET "+route, s.readCIPipelineSchedule)
	mux.HandleFunc("PUT "+route, s.saveCIPipelineSchedule)
	mux.HandleFunc("PATCH "+route, s.setCIPipelineSchedulePaused)
	mux.HandleFunc("DELETE "+route, s.removeCIPipelineSchedule)
}

func (s *Server) readCIPipelineSchedule(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "schedules require an active managed Lore repository")
		return
	}
	var schedule cijob.PipelineSchedule
	err := statusDB(s.orm, r.Context()).Where("repository_id=? AND native_id=?", repo.ID, *repo.LoreRepositoryID).Take(&schedule).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "could not read pipeline schedule")
		return
	}
	s.writeCIPipelineSchedule(w, schedule)
}

func (s *Server) saveCIPipelineSchedule(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "schedules require an active managed Lore repository")
		return
	}
	var in struct {
		Branch          string `json:"branch_id"`
		IntervalMinutes int    `json:"interval_minutes"`
		Parallel        *bool  `json:"parallel"`
		Cache           *bool  `json:"cache"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if !fullMergeHash(in.Branch, 32) || in.Branch != strings.ToLower(in.Branch) || !cijob.ValidPipelineInterval(in.IntervalMinutes) {
		fail(w, r, http.StatusUnprocessableEntity, "choose an exact native branch and an interval between 15 and 10080 minutes")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	if _, err := s.resolveScheduledRevision(ctx, repo, actor, in.Branch); err != nil {
		statusMutationError(w, r, err, "could not verify the protected native branch")
		return
	}
	row := cijob.PipelineSchedule{RepositoryID: repo.ID, NativeID: *repo.LoreRepositoryID, ActorID: actor, Branch: in.Branch, IntervalMinutes: in.IntervalMinutes, NextAt: time.Now().Unix() + int64(in.IntervalMinutes)*60}
	err := s.auditMutation(ctx, actor, repo.ID, "save_ci_pipeline_schedule", func(tx *Server) error {
		if err := s.ciPoolScope(ctx, tx.orm, repo.ID, row.NativeID, actor, false); err != nil {
			return ciPoolAdminError(err)
		}
		// Replacement invalidates any in-flight observation from before the
		// edit. Identical requests preserve the existing clock and result.
		var prior cijob.PipelineSchedule
		err := tx.orm.Where("repository_id=?", repo.ID).Take(&prior).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		existing := err == nil && prior.NativeID == row.NativeID
		if in.Parallel != nil {
			row.Parallel = *in.Parallel
		} else if existing {
			// Older clients only send the branch and interval. An edit with
			// that schema must not switch a saved parallel schedule to serial.
			row.Parallel = prior.Parallel
		}
		if in.Cache != nil {
			row.Cache = *in.Cache
		} else if existing && row.Parallel && prior.Branch == row.Branch {
			// Older clients can edit the interval without changing cache
			// authority. Neither serial mode nor a new branch inherits it.
			row.Cache = prior.Cache
		}
		if row.Cache && !row.Parallel {
			return &apiError{http.StatusUnprocessableEntity, "scheduled caches require parallel jobs"}
		}
		if row.Parallel && s.issueRunnerCheckoutToken == nil {
			return &apiError{http.StatusConflict, "scheduled parallel pipelines require shared Docker runners"}
		}
		if existing && prior.ActorID == actor && prior.Branch == row.Branch && prior.IntervalMinutes == row.IntervalMinutes && prior.Parallel == row.Parallel && prior.Cache == row.Cache {
			row = prior
			return errAuditNoChange
		}
		if row.Cache {
			present, err := dagRepositoryHasVariables(tx.orm, row.RepositoryID)
			if err != nil {
				return err
			}
			if present {
				return &apiError{http.StatusConflict, "pipeline caches cannot be used with managed CI/CD variables"}
			}
		}
		if existing {
			row.Paused = prior.Paused
			row.LastAt, row.LastRun, row.LastResult = prior.LastAt, prior.LastRun, prior.LastResult
		}
		return tx.orm.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "repository_id"}}, UpdateAll: true}).Create(&row).Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not save pipeline schedule")
		return
	}
	s.writeCIPipelineSchedule(w, row)
}

func (s *Server) setCIPipelineSchedulePaused(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "schedules require an active managed Lore repository")
		return
	}
	var in struct {
		Paused *bool `json:"paused"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if in.Paused == nil {
		fail(w, r, http.StatusUnprocessableEntity, "specify whether the schedule should be paused")
		return
	}
	paused := *in.Paused
	action := "resume_ci_pipeline_schedule"
	if paused {
		action = "pause_ci_pipeline_schedule"
	}
	ctx := r.Context()
	var row cijob.PipelineSchedule
	err := s.auditMutation(ctx, actor, repo.ID, action, func(tx *Server) error {
		nativeID := *repo.LoreRepositoryID
		if err := s.ciPoolScope(ctx, tx.orm, repo.ID, nativeID, actor, false); err != nil {
			return ciPoolAdminError(err)
		}
		target := func() *gorm.DB {
			return tx.orm.Where("repository_id=? AND native_id=?", repo.ID, nativeID)
		}
		if err := target().Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return &apiError{http.StatusNotFound, "no pipeline schedule exists for this repository"}
			}
			return err
		}
		if row.Paused == paused {
			return errAuditNoChange
		}
		if !paused && row.ActorID != actor {
			if err := s.ciPoolScope(ctx, tx.orm, repo.ID, nativeID, row.ActorID, false); err != nil {
				if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
					return &apiError{http.StatusConflict, "the schedule owner no longer has repository administration access; save the schedule under an active administrator before resuming"}
				}
				return err
			}
		}
		// Drop the pending lease so a worker that already fetched the plan
		// cannot queue or record an occurrence after the schedule is paused.
		changes := map[string]any{"paused": paused, "lease": "", "lease_until": int64(0)}
		if !paused {
			changes["next_at"] = time.Now().Unix() + int64(row.IntervalMinutes)*60
		}
		result := target().Model(&cijob.PipelineSchedule{}).Where("paused=?", row.Paused).Updates(changes)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{http.StatusConflict, "the pipeline schedule changed; refresh before retrying"}
		}
		return target().Take(&row).Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not change pipeline schedule pause state")
		return
	}
	s.writeCIPipelineSchedule(w, row)
}

func (s *Server) removeCIPipelineSchedule(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	err := s.auditMutation(r.Context(), actor, repo.ID, "remove_ci_pipeline_schedule", func(tx *Server) error {
		result := tx.orm.Where("repository_id=?", repo.ID).Delete(&cijob.PipelineSchedule{})
		if result.Error == nil && result.RowsAffected == 0 {
			return errAuditNoChange
		}
		return result.Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not remove pipeline schedule")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) resolveScheduledRevision(ctx context.Context, repo *repository, actor, branch string) (string, error) {
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		return "", &apiError{http.StatusTooManyRequests, "Lore verification is busy"}
	}
	revision, err := s.ciNativeTip(ctx, repo, actor, branch)
	if err != nil || !fullMergeHash(revision, 64) || revision != strings.ToLower(revision) {
		return "", &apiError{http.StatusUnprocessableEntity, "could not verify an active native branch with a revision"}
	}
	protected, err := s.verifyProtectedCIBranchTip(ctx, repo, actor, branch, revision)
	if err != nil || !protected {
		return "", &apiError{http.StatusUnprocessableEntity, "choose a protected native branch with a verified current revision"}
	}
	return revision, nil
}

func (s *Server) scanCIPipelineSchedule(ctx context.Context, now int64) {
	if s.ciRunnerClaimsPaused() {
		return
	}
	db := statusDB(s.orm, ctx)
	var row cijob.PipelineSchedule
	if db.Where("paused=? AND next_at<=? AND lease_until<=?", false, now, now).Order("next_at,repository_id").Take(&row).Error != nil {
		return
	}
	lease := uuid.NewString()
	// A same-second edit can preserve next_at. Fence the exact observed
	// settings as well, before taking ownership of this occurrence.
	claim := db.Model(&cijob.PipelineSchedule{}).Where("repository_id=? AND paused=? AND next_at=? AND lease_until<=?", row.RepositoryID, false, row.NextAt, now).
		Where("native_id=? AND actor_id=? AND branch=? AND interval_minutes=? AND parallel=? AND cache_enabled=?",
			row.NativeID, row.ActorID, row.Branch, row.IntervalMinutes, row.Parallel, row.Cache).
		Updates(map[string]any{"lease": lease, "lease_until": now + ciScheduleLeaseSeconds})
	if claim.Error != nil || claim.RowsAffected != 1 {
		return
	}
	repo, _, err := s.checkStatusScope(ctx, db, revisionstatus.Credential{RepositoryID: row.RepositoryID, ActorID: row.ActorID}, false)
	if err != nil || repo == nil || *repo.LoreRepositoryID != row.NativeID {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			_ = db.Where("repository_id=? AND lease=?", row.RepositoryID, lease).Delete(&cijob.PipelineSchedule{}).Error
		} else if errors.Is(err, errStatusScope) || err == nil {
			s.advanceUnavailableSchedule(ctx, row, lease, now, "administrator_unavailable")
		}
		return
	}
	revision, err := s.resolveScheduledRevision(ctx, repo, row.ActorID, row.Branch)
	if err != nil {
		var problem *apiError
		if errors.As(err, &problem) && problem.status == http.StatusUnprocessableEntity {
			s.advanceUnavailableSchedule(ctx, row, lease, now, "branch_unavailable")
		}
		return
	}
	run := cijob.PoolRun{ID: uuid.NewString(), RepositoryID: row.RepositoryID, NativeID: row.NativeID, ActorID: row.ActorID, Branch: row.Branch, Revision: revision,
		State: "queued", Created: now, ProtectedVariablePin: true}
	graph, unavailable := s.prepareScheduledPipeline(ctx, repo, row, &run)
	if unavailable != "" {
		if unavailable != "retry" {
			s.advanceUnavailableSchedule(ctx, row, lease, now, unavailable)
		}
		return
	}
	_ = s.auditMutation(ctx, row.ActorID, row.RepositoryID, "evaluate_ci_pipeline_schedule", func(tx *Server) error {
		if s.ciRunnerClaimsPaused() {
			return errAuditNoChange
		}
		if err := s.ciPoolScope(ctx, tx.orm, row.RepositoryID, row.NativeID, row.ActorID, false); err != nil {
			return err
		}
		// Claim and queue are fenced by an atomic schedule update. Rollback
		// preserves the due occurrence if insertion or audit fails.
		moved := scheduleAdvance(tx.orm, row, lease, now, run.ID, "queued")
		if moved.Error != nil {
			return moved.Error
		}
		if moved.RowsAffected != 1 {
			return errAuditNoChange
		}
		if row.LastRun != "" {
			var running int64
			if err := tx.orm.Model(&cijob.PoolRun{}).Where("id=? AND repository_id=? AND finished=0", row.LastRun, row.RepositoryID).Count(&running).Error; err != nil {
				return err
			}
			if running != 0 {
				return tx.orm.Model(&cijob.PipelineSchedule{}).Where("repository_id=?", row.RepositoryID).
					Updates(map[string]any{"last_run": row.LastRun, "last_result": "already_queued"}).Error
			}
		}
		if row.Cache {
			// Variable edits share the repository lock taken by auditMutation.
			// Do not admit a graph that no cache worker may legally claim.
			present, err := dagRepositoryHasVariables(tx.orm, row.RepositoryID)
			if err != nil {
				return err
			}
			if present {
				return tx.orm.Model(&cijob.PipelineSchedule{}).Where("repository_id=?", row.RepositoryID).
					Updates(map[string]any{"last_run": row.LastRun, "last_result": "cache_variables"}).Error
			}
		}
		if err := makeCIPoolQueueRoom(tx.orm, run.RepositoryID, ""); err != nil {
			var problem *apiError
			if errors.As(err, &problem) && problem.status == http.StatusConflict {
				return tx.orm.Model(&cijob.PipelineSchedule{}).Where("repository_id=?", row.RepositoryID).
					Updates(map[string]any{"last_run": "", "last_result": "queue_full"}).Error
			}
			return err
		}
		return insertCIPoolRun(tx.orm, run, graph)
	})
}

// A schedule must explicitly select the protocol for its pinned plan.
// Approval-required graphs are still manual only.
func (s *Server) prepareScheduledPipeline(ctx context.Context, repo *repository, schedule cijob.PipelineSchedule, run *cijob.PoolRun) (cijob.DAGRun, string) {
	if schedule.Cache && !schedule.Parallel {
		return cijob.DAGRun{}, "cache_required"
	}
	if schedule.Parallel && s.issueRunnerCheckoutToken == nil {
		return cijob.DAGRun{}, "runner_unavailable"
	}
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		return cijob.DAGRun{}, "retry"
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	plan, err := s.readPinnedPipeline(ctx, repo, run.ActorID, run.Revision)
	if err == nil && !schedule.Cache && plan.Plan.Version == pipeline.CachePlanVersion {
		return cijob.DAGRun{}, "cache_required"
	}
	if !schedule.Parallel {
		if err := serialPipelineApproval(plan, err); err != nil {
			if errors.Is(err, errCIPipelineApprovalRequired) {
				return cijob.DAGRun{}, "approval_required"
			}
			return cijob.DAGRun{}, "retry"
		}
		run.SerialApprovalPolicy = ciSerialApprovalPolicy
		return cijob.DAGRun{}, ""
	}
	build, role, incompatible := plan.newDAGRun, ciDAGRoot, "parallel_plan_incompatible"
	if schedule.Cache {
		build, role, incompatible = plan.newCacheDAGRun, ciCacheRoot, "cache_plan_incompatible"
	}
	if err != nil {
		var problem *apiError
		if errors.As(err, &problem) && (problem.status == http.StatusNotFound || problem.status == http.StatusUnprocessableEntity || problem.status == http.StatusRequestEntityTooLarge) {
			return cijob.DAGRun{}, incompatible
		}
		return cijob.DAGRun{}, "retry"
	}
	graph, err := build(run.ID, run.RepositoryID, run.NativeID, run.Branch, run.Revision)
	if errors.Is(err, errCIPipelineApprovalRequired) {
		return cijob.DAGRun{}, "approval_required"
	}
	if err != nil {
		return cijob.DAGRun{}, incompatible
	}
	if schedule.Cache {
		// The plan read can race a branch update. A scheduled cache must
		// never switch to the unprotected namespace or follow a moving tip.
		protected, err := s.verifyProtectedCIBranchTip(ctx, repo, run.ActorID, run.Branch, run.Revision)
		if err != nil || !protected {
			return cijob.DAGRun{}, "branch_unavailable"
		}
		run.DAGCacheProtected = true
	}
	run.Executor, run.DAGRole = "docker", role
	return graph, ""
}

func scheduleAdvance(db *gorm.DB, row cijob.PipelineSchedule, lease string, now int64, run, result string) *gorm.DB {
	return db.Model(&cijob.PipelineSchedule{}).Where("repository_id=? AND paused=? AND lease=? AND next_at=? AND lease_until>?", row.RepositoryID, false, lease, row.NextAt, now).
		Updates(map[string]any{"next_at": row.NextAfter(now), "lease": "", "lease_until": 0, "last_at": now, "last_run": run, "last_result": result})
}

func (s *Server) advanceUnavailableSchedule(ctx context.Context, row cijob.PipelineSchedule, lease string, now int64, result string) {
	_ = scheduleAdvance(statusDB(s.orm, ctx), row, lease, now, row.LastRun, result).Error
}
