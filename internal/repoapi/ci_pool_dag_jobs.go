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
	repo, _, allowed := s.loadAdminRepository(w, r)
	if !allowed {
		return
	}
	id := r.PathValue("run_id")
	if !isUUID(id) || !s.validStatusRepository(repo) {
		fail(w, r, http.StatusNotFound, "pipeline jobs not found")
		return
	}
	db := statusDB(s.orm, r.Context())
	var run cijob.DAGRun
	err := db.Where("id=? AND repository_id=? AND native_id=?", id, repo.ID, *repo.LoreRepositoryID).
		Where("EXISTS (SELECT 1 FROM ci_pool_runs p WHERE p.id=ci_pipeline_dag_runs.id AND p.repository_id=ci_pipeline_dag_runs.repository_id AND p.native_id=ci_pipeline_dag_runs.native_id AND p.dag_role=?)", ciDAGRoot).Take(&run).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "pipeline jobs not found")
		return
	}
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not read pipeline jobs")
		return
	}
	jobs, err := run.JobStates(time.Now().Unix())
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not read pipeline jobs")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		ID   string              `json:"id"`
		Jobs []cijob.DAGJobState `json:"jobs"`
	}{id, jobs})
}
