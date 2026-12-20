package repoapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"gorm.io/gorm"
)

func (s *Server) listCIPoolDAGJobs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, allowed := s.loadAdminRepository(w, r)
	if !allowed {
		return
	}
	id := r.PathValue("run_id")
	if !isUUID(id) || !s.validStatusRepository(repo) {
		fail(w, r, http.StatusNotFound, "pipeline jobs not found")
		return
	}
	db := statusDB(s.orm, r.Context())
	var row struct {
		cijob.DAGRun
		RootRole     string
		RootActor    string
		RootFinished int64
	}
	err := db.Model(&cijob.DAGRun{}).Select("ci_pipeline_dag_runs.*, p.dag_role AS root_role, p.actor_id AS root_actor, p.finished AS root_finished").
		Joins("JOIN ci_pool_runs p ON p.id=ci_pipeline_dag_runs.id AND p.repository_id=ci_pipeline_dag_runs.repository_id AND p.native_id=ci_pipeline_dag_runs.native_id").
		Where("ci_pipeline_dag_runs.id=? AND ci_pipeline_dag_runs.repository_id=? AND ci_pipeline_dag_runs.native_id=? AND p.dag_role IN ?",
			id, repo.ID, *repo.LoreRepositoryID, []string{ciDAGRoot, ciDAGApprovalRoot, ciCacheRoot}).Take(&row).Error
	run := row.DAGRun
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "pipeline jobs not found")
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not read pipeline jobs")
		return
	}
	now := time.Now().Unix()
	jobs, err := run.JobStates(now)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not read pipeline jobs")
		return
	}
	type approvalContext struct {
		Branch      string `json:"branch_id"`
		Revision    string `json:"revision"`
		Plan        string `json:"plan_sha256"`
		QueuedByYou bool   `json:"queued_by_you"`
		CanApprove  bool   `json:"can_approve"`
	}
	var scope *approvalContext
	var receipts map[string]cijob.DAGApprovalReceipt
	targets := make(map[string]cijob.DeploymentTarget)
	if row.RootRole == ciDAGApprovalRoot {
		scope = &approvalContext{Branch: run.Branch, Revision: run.Revision, Plan: run.PlanSHA256, QueuedByYou: row.RootActor == actor,
			CanApprove: row.RootFinished == 0 && row.RootActor != "" && row.RootActor != actor && !s.ciRunnerClaimsPaused()}
		if receipts, err = run.ActiveApprovalReceipts(now); err != nil {
			fail(w, r, http.StatusServiceUnavailable, "could not read job approval status")
			return
		}
		if row.RootFinished == 0 {
			var rows []cijob.DeploymentTarget
			err := db.Where("repository_id=? AND native_id=? AND branch=?", repo.ID, run.NativeID, run.Branch).
				Limit(cijob.MaxDeploymentTargets).Find(&rows).Error
			if err != nil {
				fail(w, r, http.StatusServiceUnavailable, "could not read deployment targets")
				return
			}
			for _, row := range rows {
				targets[row.Job] = row
			}
		}
	}
	type targetStatus struct {
		Name                 string `json:"name"`
		Frozen               bool   `json:"frozen"`
		PriorApprovalInvalid bool   `json:"prior_approval_invalid,omitempty"`
	}
	type jobView struct {
		cijob.DAGJobState
		Approval *cijob.DAGApprovalReceipt `json:"approval,omitempty"`
		Target   *targetStatus             `json:"deployment_target,omitempty"`
		Log      bool                      `json:"log_available,omitempty"`
		Artifact bool                      `json:"artifact_available,omitempty"`
		LiveLog  bool                      `json:"live_log_available,omitempty"`
	}
	var outputs []struct{ DAGJob, Kind string }
	err = db.Table("ci_job_outputs AS o").Select("j.dag_job,o.kind").
		Joins("JOIN ci_pool_runs j ON j.id=o.job_id AND j.lease=o.lease AND j.repository_id=o.repository_id").
		Joins("JOIN ci_shared_pool_runners w ON w.id=j.runner_id").
		Where("j.repository_id=? AND j.dag_parent=? AND j.dag_role=? AND j.dag_output_capability=? AND o.expires_at>? AND w.revoked_at=0 AND w.expires_at>?", repo.ID, id, ciDAGJob, ciDAGOutputCapability, now, now).
		Where("((o.kind<>? AND j.finished>0 AND j.state IN ?) OR (o.kind=? AND j.finished=0 AND j.state=? AND j.lease_until>?))", ciDAGLiveLogKind, []string{"success", "failure"}, ciDAGLiveLogKind, "running", now).
		Where("(o.kind<>? OR "+ciDAGNoRepositoryVariablesSQL+")", ciDAGLiveLogKind, repo.ID).
		Where("NOT EXISTS (SELECT 1 FROM ci_pool_runs n WHERE n.dag_parent=j.dag_parent AND n.repository_id=j.repository_id AND n.dag_job=j.dag_job AND (n.created>j.created OR (n.created=j.created AND n.id>j.id)))").
		Scan(&outputs).Error
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not read job output metadata")
		return
	}
	flags := make(map[string]map[string]bool)
	for _, output := range outputs {
		if flags[output.DAGJob] == nil {
			flags[output.DAGJob] = make(map[string]bool)
		}
		flags[output.DAGJob][output.Kind] = true
	}
	view := make([]jobView, 0, len(jobs))
	for _, job := range jobs {
		entry := jobView{DAGJobState: job, Log: flags[job.Name]["log"], Artifact: flags[job.Name]["artifact"], LiveLog: job.State == "running" && flags[job.Name][ciDAGLiveLogKind]}
		var target *cijob.DeploymentTarget
		if row, ok := targets[job.Name]; ok && job.RequiresApproval && (job.State == "queued" || job.State == "awaiting_approval" || job.State == "running") {
			target = &row
			entry.Target = &targetStatus{Name: row.Name, Frozen: row.Frozen}
		}
		if receipt, ok := receipts[job.Name]; ok {
			switch {
			case target.PermitsApproval(receipt.Target):
				entry.Approval = &receipt
			default:
				if entry.Target != nil {
					entry.Target.PriorApprovalInvalid = true
				}
				if entry.State == "queued" {
					entry.State = "awaiting_approval"
				}
			}
		}
		view = append(view, entry)
	}
	writeJSON(w, http.StatusOK, struct {
		ID              string           `json:"id"`
		Jobs            []jobView        `json:"jobs"`
		ApprovalContext *approvalContext `json:"approval_context,omitempty"`
	}{id, view, scope})
}
