package repoapi

import (
	"errors"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"gorm.io/gorm"
)

func ciPoolRetryable(run cijob.PoolRun) bool {
	return run.DAGRole != ciDAGApprovalRoot && run.Finished > 0 && (run.State == "failure" || run.State == "cancelled")
}

func ciPoolRetryConflict() error {
	return &apiError{http.StatusConflict, "only failed or cancelled pipelines can be retried"}
}

func ciPoolRetryError(err error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &apiError{http.StatusNotFound, "pipeline not found"}
	}
	return err
}

func (s *Server) retryCIPoolRun(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "a manual pipeline requires an active managed Lore repository")
		return
	}
	id := r.PathValue("run_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "pipeline not found")
		return
	}
	var original cijob.PoolRun
	if err := statusDB(s.orm, r.Context()).Where("id=? AND repository_id=? AND native_id=? AND dag_role NOT IN ?", id, repo.ID, *repo.LoreRepositoryID, []string{ciDAGJob, ciCacheJob}).Take(&original).Error; err != nil {
		statusMutationError(w, r, ciPoolRetryError(err), "could not read the pipeline to retry")
		return
	}
	if !ciPoolRetryable(original) {
		statusMutationError(w, r, ciPoolRetryConflict(), "could not retry the pipeline")
		return
	}
	// Copy only immutable admission inputs. Never copy the previous caller,
	// grant, protected-variable decision, runner assignment or lease.
	s.queueCIPoolRun(w, r, repo, actor, cijob.PoolRun{
		Branch: original.Branch, Revision: original.Revision,
		Executor: original.Executor, OS: original.OS, Arch: original.Arch,
		RequiredTags: original.RequiredTags, RetryOf: original.ID, DAGRole: original.DAGRole,
	})
}
