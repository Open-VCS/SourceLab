package repoapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (s *Server) listCIJobs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	runnerID := r.PathValue("runner_id")
	if !isUUID(runnerID) {
		fail(w, r, 404, "active runner not found")
		return
	}
	db := statusDB(s.orm, r.Context())
	now := time.Now().Unix()
	rows := make([]cijob.Job, 0)
	var runner cijob.Runner
	err := db.Where("id=? AND repository_id=? AND revoked_at=0 AND expires_at>?", runnerID, repo.ID, now).Take(&runner).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, 404, "active runner not found")
		return
	}
	if err != nil || cijob.RunnerJobListing(db, now).Where("runner_id=?", runner.ID).Order("created DESC,id DESC").Limit(30).Find(&rows).Error != nil {
		fail(w, r, 503, "could not list jobs")
		return
	}
	type jobView struct {
		cijob.Job
		Log      bool `json:"log_available"`
		Artifact bool `json:"artifact_available"`
	}
	out := make([]jobView, len(rows))
	ids := make([]string, 0, len(rows))
	for i, j := range rows {
		out[i].Job = j
		if j.Finished > 0 && j.Lease != "" {
			ids = append(ids, j.ID)
		}
	}
	if len(ids) != 0 {
		var available []cijob.Output
		if err := db.Select("job_id", "lease", "kind", "source_revision", "plan_digest").Where("repository_id=? AND job_id IN ? AND expires_at>?", repo.ID, ids, now).Find(&available).Error; err != nil {
			fail(w, r, 503, "could not list job outputs")
			return
		}
		for _, entry := range available {
			for i := range out {
				if out[i].ID == entry.JobID && out[i].Lease == entry.Lease && ((runner.PipelineProtocol == "" && runner.PipelineOutput == "" && entry.PlanDigest == "") || (runner.PipelineProtocol == ciWindowsPipeline && runner.PipelineOutput == ciWindowsOutput && entry.PlanDigest == out[i].PipelineDigest && entry.SourceRevision == out[i].Revision && windowsOutputVisible(out[i].State, entry.Kind))) {
					if entry.Kind == "log" {
						out[i].Log = true
					} else if entry.Kind == "artifact" {
						out[i].Artifact = true
					}
				}
			}
		}
	}
	writeJSON(w, 200, out)
}

func (s *Server) mutateCIJob(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	runnerID, jobID, action := r.PathValue("runner_id"), r.PathValue("job_id"), r.PathValue("action")
	if !isUUID(runnerID) || !isUUID(jobID) || (action != "retry" && action != "cancel") {
		fail(w, r, 404, "job action not found")
		return
	}
	var checked cijob.Job
	if action == "retry" {
		var verifyErr error
		checked, verifyErr = s.checkWindowsRetry(r.Context(), repo, actor, runnerID, jobID)
		if verifyErr != nil {
			statusMutationError(w, r, verifyErr, "could not verify retry")
			return
		}
	}
	now := time.Now().Unix()
	err := s.auditMutation(r.Context(), actor, repo.ID, action+"_ci_job", func(t *Server) error {
		// Worker assignment and observation take the repository lock first.
		// Match their order and revalidate the actual acting administrator.
		tx := t.orm
		if _, _, err := s.checkStatusScope(r.Context(), tx, revisionstatus.Credential{RepositoryID: repo.ID, ActorID: actor}, true); err != nil {
			if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
				return &apiError{403, "repository administration required"}
			}
			return err
		}
		var runner cijob.Runner
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND repository_id=? AND revoked_at=0 AND expires_at>?", runnerID, repo.ID, now).Take(&runner).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &apiError{404, "active runner not found"}
		}
		if err != nil {
			return err
		}
		if _, err = s.ciScope(r.Context(), tx, runner, false); err != nil {
			if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
				return &apiError{409, "runner no longer has access to this repository"}
			}
			return err
		}
		var job cijob.Job
		err = tx.Where("id=? AND runner_id=?", jobID, runner.ID).Take(&job).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &apiError{404, "job not found"}
		}
		if err != nil {
			return err
		}
		q := tx.Model(&cijob.Job{}).Where("id=? AND runner_id=?", job.ID, runner.ID)
		var result *gorm.DB
		state := "cancelled"
		if action == "cancel" {
			result = q.Where("finished=0").Updates(map[string]any{"state": state, "finished": now, "lease": "", "lease_until": 0})
		} else {
			state = "pending"
			// Replace the run ID as well as its lease. An old runner receipt
			// cannot identify the new attempt or acknowledge another finish.
			updates := map[string]any{"id": uuid.NewString(), "state": "queued", "created": now, "finished": 0, "lease": "", "lease_until": 0, "attempts": 0}
			if runner.PipelineProtocol != "" {
				allowed, err := s.windowsQueueActorAuthorized(r.Context(), tx, runner, checked)
				if err != nil {
					return err
				}
				if !allowed || checked.ID != job.ID || checked.Revision != job.Revision || checked.PipelineDigest != job.PipelineDigest || checked.Branch != job.Branch {
					return &apiError{409, "Windows queue admission changed; refresh the list"}
				}
				updates["queued_by"] = actor
			}
			result = q.Where("finished>0 AND state IN ?", []string{"failure", "cancelled", "success"}).Updates(updates)
		}
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{409, "job state changed; refresh the list"}
		}
		if err := tx.Where("job_id=?", job.ID).Delete(&cijob.Output{}).Error; err != nil {
			return err
		}
		return ciReport(tx, runner, job, state, now)
	})
	if err != nil {
		statusMutationError(w, r, err, "could not update job")
		return
	}
	w.WriteHeader(204)
}
