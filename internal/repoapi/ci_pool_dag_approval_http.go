package repoapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"gorm.io/gorm"
)

const ciDAGDecisionLifetime = 5 * time.Minute

// Register only with the complete approval-aware admission and worker flows.
// An older dispatch implementation must not expose deploy approval controls.
func (s *Server) registerCIPoolDAGApprovals(mux *http.ServeMux) {
	const endpoint = "/api/v1/repos/{repo_id}/ci-pipelines/{run_id}/jobs/{job_name}/approval"
	mux.HandleFunc("PUT "+endpoint, s.changeCIPoolDAGApproval)
	mux.HandleFunc("DELETE "+endpoint+"/{approval_id}", s.changeCIPoolDAGApproval)
}

type ciDAGDecisionInput struct {
	Branch string `json:"branch_id"`
	Head   string `json:"revision"`
	Plan   string `json:"plan_sha256"`
}

func (s *Server) changeCIPoolDAGApproval(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "deployment approvals require an active managed Lore repository")
		return
	}
	runID, job, decisionID := r.PathValue("run_id"), r.PathValue("job_name"), r.PathValue("approval_id")
	revoke := r.Method == http.MethodDelete
	if !isUUID(runID) || job == "" || !validStatusText(job, 32) || revoke && !isUUID(decisionID) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid pipeline job or approval")
		return
	}
	var in ciDAGDecisionInput
	if !revoke {
		if !decodeStatusRequest(w, r, &in) {
			return
		}
		if !fullMergeHash(in.Branch, 32) || !fullMergeHash(in.Head, 64) || !fullMergeHash(in.Plan, 64) {
			fail(w, r, http.StatusUnprocessableEntity, "provide the displayed branch, revision and pipeline digest")
			return
		}
	}
	var pin cijob.DAGApprovalPin
	if !revoke {
		if s.ciRunnerClaimsPaused() {
			fail(w, r, http.StatusConflict, "runner claims are paused")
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
		pin = cijob.DAGApprovalPin{NativeID: *repo.LoreRepositoryID, Branch: in.Branch, Revision: in.Head, PlanSHA256: in.Plan}
		db := statusDB(s.orm, ctx)
		var parent cijob.PoolRun
		if err := db.Where("id=? AND repository_id=?", runID, repo.ID).Take(&parent).Error; err != nil {
			writeCIPoolDecisionError(w, r, err)
			return
		}
		if !currentCIPoolDAGApprovalParent(parent, pin) || parent.ActorID == actor {
			writeCIPoolDecisionError(w, r, cijob.ErrDAGApproval)
			return
		}
		if err := s.ciPoolScope(ctx, db, repo.ID, pin.NativeID, actor, false); err != nil {
			writeCIPoolDecisionError(w, r, ciPoolAdminError(err))
			return
		}
		if err := s.ciPoolScope(ctx, db, repo.ID, pin.NativeID, parent.ActorID, false); err != nil {
			writeCIPoolDecisionError(w, r, ciPoolAdminError(err))
			return
		}
		verified, err := s.verifyProtectedCIBranchTip(ctx, repo, actor, pin.Branch, pin.Revision)
		if err != nil {
			fail(w, r, http.StatusServiceUnavailable, "could not verify current native branch protection")
			return
		}
		if !verified {
			fail(w, r, http.StatusConflict, "approval requires the current protected Lore branch revision")
			return
		}
		r = r.WithContext(ctx)
	}
	s.commitCIPoolDAGApproval(w, r, repo.ID, actor, runID, job, decisionID, pin, revoke)
}

func (s *Server) commitCIPoolDAGApproval(w http.ResponseWriter, r *http.Request, repo, actor, runID, job, decisionID string, pin cijob.DAGApprovalPin, revoke bool) {
	ctx := r.Context()
	action := "approve_ci_pipeline_job"
	if revoke {
		action = "revoke_ci_pipeline_job_approval"
	}
	var expires int64
	err := s.auditMutation(ctx, actor, repo, action, func(tx *Server) error {
		parent, err := lockCIPoolDAG(tx.orm, repo, runID)
		if err != nil {
			return err
		}
		if err := s.ciPoolScope(ctx, tx.orm, repo, parent.NativeID, actor, false); err != nil {
			return ciPoolAdminError(err)
		}
		now := time.Now()
		if revoke {
			var graph cijob.DAGRun
			if err := tx.orm.Where("id=? AND repository_id=?", runID, repo).Take(&graph).Error; err != nil {
				return err
			}
			pin = cijob.DAGApprovalPin{NativeID: graph.NativeID, Branch: graph.Branch, Revision: graph.Revision, PlanSHA256: graph.PlanSHA256}
			return revokeCIPoolDAGDecision(ctx, tx.orm, parent, job, decisionID, pin, now.Unix())
		}
		if s.ciRunnerClaimsPaused() {
			return &apiError{http.StatusConflict, "runner claims are paused"}
		}
		if err := s.ciPoolScope(ctx, tx.orm, repo, pin.NativeID, parent.ActorID, false); err != nil {
			return ciPoolAdminError(err)
		}
		expires = now.Add(ciDAGDecisionLifetime).Unix()
		decisionID, err = approveCIPoolDAGDecision(ctx, tx.orm, parent, job, actor, pin, now.Unix(), expires)
		return err
	}, cijob.RepositoryAdmissionOptions(s.orm, true)...)
	if err != nil {
		writeCIPoolDecisionError(w, r, err)
		return
	}
	if revoke {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		ID        string `json:"approval_id"`
		ExpiresAt int64  `json:"expires_at"`
	}{decisionID, expires})
}

func writeCIPoolDecisionError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, cijob.ErrDeploymentTargetBusy):
		fail(w, r, http.StatusServiceUnavailable, "deployment target changed while being checked; retry with current state")
	case errors.Is(err, cijob.ErrDeploymentTargetFrozen):
		fail(w, r, http.StatusConflict, "deployment target is frozen")
	case errors.Is(err, gorm.ErrRecordNotFound):
		fail(w, r, http.StatusNotFound, "pipeline job not found")
	case errors.Is(err, cijob.ErrDAGApproval), errors.Is(err, cijob.ErrDAGChanged):
		fail(w, r, http.StatusConflict, "approval is no longer available or needs a different administrator")
	default:
		statusMutationError(w, r, err, "could not save the deployment approval")
	}
}
