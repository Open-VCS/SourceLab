package repoapi

import (
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Open-VCS/sourcelab-runner/pipeline"
)

type ciPipelinePlanJob struct {
	Name      string   `json:"name"`
	Stage     string   `json:"stage"`
	Needs     []string `json:"needs"`
	StepCount int      `json:"step_count"`
}

// previewCIPipeline validates a repository YAML plan without queuing or executing it.
func (s *Server) previewCIPipeline(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "pipeline preview requires an active managed Lore repository")
		return
	}
	branch, rev := r.URL.Query().Get("branch"), r.URL.Query().Get("revision")
	if !fullMergeHash(branch, 32) || !fullMergeHash(rev, 64) || branch != strings.ToLower(branch) || rev != strings.ToLower(rev) {
		fail(w, r, http.StatusUnprocessableEntity, "choose an exact native branch and immutable revision")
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
	valid, err := s.verifyStatusRevision(ctx, repo, actor, branch, rev, false)
	if err != nil || !valid {
		fail(w, r, http.StatusUnprocessableEntity, "could not verify this revision on the active native branch")
		return
	}
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(workspace, repo) {
		fail(w, r, http.StatusServiceUnavailable, "pipeline workspace could not be verified")
		return
	}
	size, err := s.pinnedOwnTreeFileSize(ctx, workspace, actor, repo, pipeline.Filename, rev)
	if err != nil {
		problem := normalizeError(err)
		if problem.status == http.StatusNotFound {
			problem.message = "no repository YAML pipeline could be found at this revision"
		}
		fail(w, r, problem.status, problem.message)
		return
	}
	if size > pipeline.MaxBytes {
		fail(w, r, http.StatusRequestEntityTooLarge, "repository pipeline exceeds the 32 KiB limit")
		return
	}
	temp, err := s.fetchFileTemp(ctx, workspace, actor, pipeline.Filename, rev)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not read the pinned pipeline definition")
		return
	}
	defer temp.cleanup()
	info, err := os.Lstat(temp.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		fail(w, r, http.StatusServiceUnavailable, "pinned pipeline file could not be verified")
		return
	}
	f, err := os.Open(temp.path)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not open the pinned pipeline definition")
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, pipeline.MaxBytes+1))
	if err != nil || int64(len(raw)) != size {
		fail(w, r, http.StatusServiceUnavailable, "could not read the complete pinned pipeline definition")
		return
	}
	// Check repository administration again after native I/O and before
	// returning any job metadata. The preview never returns args or values.
	liveRepo, _, ok := s.loadAdminRepository(w, r.WithContext(ctx))
	if !ok {
		return
	}
	if !s.validStatusRepository(liveRepo) || *liveRepo.LoreRepositoryID != *repo.LoreRepositoryID {
		fail(w, r, http.StatusNotFound, "pipeline repository is no longer available")
		return
	}
	plan, err := pipeline.Parse(raw)
	if err != nil {
		fail(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	jobs := make([]ciPipelinePlanJob, 0, len(plan.Jobs))
	for _, job := range plan.Jobs {
		jobs = append(jobs, ciPipelinePlanJob{job.Name, job.Stage, append([]string{}, job.Needs...), len(job.Steps)})
	}
	writeJSON(w, http.StatusOK, struct {
		Branch   string              `json:"branch_id"`
		Revision string              `json:"revision"`
		Version  int                 `json:"version"`
		Jobs     []ciPipelinePlanJob `json:"jobs"`
	}{branch, rev, plan.Version, jobs})
}
