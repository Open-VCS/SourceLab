package repoapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
)

type ciPipelinePlanJob struct {
	Name             string   `json:"name"`
	Stage            string   `json:"stage"`
	Needs            []string `json:"needs"`
	StepCount        int      `json:"step_count"`
	RequiresApproval bool     `json:"requires_approval,omitempty"`
	CacheEnabled     bool     `json:"cache_enabled,omitempty"`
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
	plan, err := s.readPinnedPipeline(ctx, repo, actor, rev)
	if err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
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
	jobs := make([]ciPipelinePlanJob, 0, len(plan.Plan.Jobs))
	for _, job := range plan.Plan.Jobs {
		jobs = append(jobs, ciPipelinePlanJob{
			Name: job.Name, Stage: job.Stage, Needs: append([]string{}, job.Needs...),
			StepCount: len(job.Steps), RequiresApproval: job.RequiresApproval, CacheEnabled: job.CacheKey != "",
		})
	}
	var approvalDigest string
	if plan.Plan.RequiresApproval() {
		approvalDigest = plan.Digest
	}
	writeJSON(w, http.StatusOK, struct {
		ApprovalPlanSHA256 string              `json:"approval_plan_sha256,omitempty"`
		Branch             string              `json:"branch_id"`
		Revision           string              `json:"revision"`
		Version            int                 `json:"version"`
		Jobs               []ciPipelinePlanJob `json:"jobs"`
	}{approvalDigest, branch, rev, plan.Plan.Version, jobs})
}

// pinnedPipeline is never sent to the browser or a worker. Digest binds
// both the graph and the exact commands to the same bounded native file.
type pinnedPipeline struct {
	Plan   pipeline.Plan
	Digest string
}

func (s *Server) readPinnedPipeline(ctx context.Context, repo *repository, actor, rev string) (pinnedPipeline, error) {
	workspace, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(workspace, repo) {
		return pinnedPipeline{}, &apiError{http.StatusServiceUnavailable, "pipeline workspace could not be verified"}
	}
	size, err := s.pinnedOwnTreeFileSize(ctx, workspace, actor, repo, pipeline.Filename, rev)
	if err != nil {
		problem := normalizeError(err)
		if problem.status == http.StatusNotFound {
			// A masked native lookup failure is not proof the pinned YAML is absent.
			// Do not allow this 404 to admit a legacy worker without checking the root.
			return pinnedPipeline{}, s.verifyPinnedPipelineMissing(ctx, workspace, actor, repo, rev)
		}
		return pinnedPipeline{}, &apiError{problem.status, problem.message}
	}
	if size > pipeline.MaxBytes {
		return pinnedPipeline{}, &apiError{http.StatusRequestEntityTooLarge, "repository pipeline exceeds the 32 KiB limit"}
	}
	temp, err := s.fetchFileTemp(ctx, workspace, actor, pipeline.Filename, rev)
	if err != nil {
		return pinnedPipeline{}, &apiError{http.StatusServiceUnavailable, "could not read the pinned pipeline definition"}
	}
	defer temp.cleanup()
	info, err := os.Lstat(temp.path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != size {
		return pinnedPipeline{}, &apiError{http.StatusServiceUnavailable, "pinned pipeline file could not be verified"}
	}
	f, err := os.Open(temp.path)
	if err != nil {
		return pinnedPipeline{}, &apiError{http.StatusServiceUnavailable, "could not open the pinned pipeline definition"}
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, pipeline.MaxBytes+1))
	if err != nil || int64(len(raw)) != size {
		return pinnedPipeline{}, &apiError{http.StatusServiceUnavailable, "could not read the complete pinned pipeline definition"}
	}
	return parsePinnedPipeline(raw)
}

// verifyPinnedPipelineMissing turns an ambiguous native miss into a verified
// absence or a temporary read failure. Present but unreadable is never absent.
func (s *Server) verifyPinnedPipelineMissing(ctx context.Context, workspace, actor string, repo *repository, rev string) error {
	unavailable := &apiError{http.StatusServiceUnavailable, "could not verify whether this revision contains a repository pipeline"}
	if repo.LoreRepositoryID == nil || !validLoreRepositoryID(*repo.LoreRepositoryID) || !fullMergeHash(rev, 64) {
		return unavailable
	}
	args := []string{"repository", "dump", "--revision", rev, "--max-depth=1"}
	events, err := s.runLoreLimited(ctx, workspace, actor, true, args...)
	if err != nil && s.remote != "" && ctx.Err() == nil {
		events, err = s.runLoreLimited(ctx, workspace, actor, false, args...)
	}
	return classifyPinnedPipelineMissing(events, *repo.LoreRepositoryID, rev, err)
}

func classifyPinnedPipelineMissing(events []loreEvent, nativeID, rev string, readErr error) error {
	if readErr != nil {
		return &apiError{http.StatusServiceUnavailable, "could not verify whether this revision contains a repository pipeline"}
	}
	_, present, err := pinnedRootOwnFile(events, nativeID, rev, pipeline.Filename, pipeline.MaxBytes)
	if err != nil || present {
		return &apiError{http.StatusServiceUnavailable, "could not verify whether this revision contains a repository pipeline"}
	}
	return &apiError{http.StatusNotFound, "no repository YAML pipeline could be found at this revision"}
}

func parsePinnedPipeline(raw []byte) (pinnedPipeline, error) {
	plan, err := pipeline.Parse(raw)
	if err != nil {
		return pinnedPipeline{}, &apiError{http.StatusUnprocessableEntity, err.Error()}
	}
	sum := sha256.Sum256(raw)
	return pinnedPipeline{Plan: plan, Digest: hex.EncodeToString(sum[:])}, nil
}

var (
	errCIPipelineApprovalRequired = &apiError{http.StatusUnprocessableEntity, "this pipeline requires deployment approvals"}
	errCIPipelineCacheRequired    = &apiError{http.StatusUnprocessableEntity, "this version 3 pipeline requires job caches: preview the pipeline plan, select parallel jobs, then run it with a cache-enabled repository Docker runner"}
)

func (s *Server) checkSerialPipelineApproval(ctx context.Context, repo *repository, actor, revision string) error {
	return serialPipelineApproval(s.readPinnedPipeline(ctx, repo, actor, revision))
}

func serialPipelineApproval(plan pinnedPipeline, err error) error {
	if err != nil {
		var problem *apiError
		if errors.As(err, &problem) && problem.status == http.StatusNotFound {
			// Only readPinnedPipeline's independently verified absence can
			// admit an ordinary trusted command without a repository plan.
			return nil
		}
		return err
	}
	if plan.Plan.Version == pipeline.CachePlanVersion {
		return errCIPipelineCacheRequired
	}
	if plan.Plan.RequiresApproval() {
		return errCIPipelineApprovalRequired
	}
	return nil
}

// newDAGRun derives persisted metadata exclusively from the validated
// pinned file. Version 1 is not migrated to isolated execution.
func (p pinnedPipeline) newDAGRun(id, repository, nativeID, branch, revision string) (cijob.DAGRun, error) {
	if p.Plan.RequiresApproval() {
		return cijob.DAGRun{}, errCIPipelineApprovalRequired
	}
	return p.dagGraph(id, repository, nativeID, branch, revision)
}

func (p pinnedPipeline) dagGraph(id, repository, nativeID, branch, revision string) (cijob.DAGRun, error) {
	if p.Plan.Version == pipeline.CachePlanVersion {
		return cijob.DAGRun{}, errCIPipelineCacheRequired
	}
	if p.Plan.Version != 2 {
		return cijob.DAGRun{}, &apiError{http.StatusUnprocessableEntity, "parallel execution requires a version 2 pipeline"}
	}
	return p.persistDAGSpecs(id, repository, nativeID, branch, revision)
}

// newCacheDAGRun is separate from old version 2 admission. Cache graphs
// require an explicit, independently negotiated runner role.
func (p pinnedPipeline) newCacheDAGRun(id, repository, nativeID, branch, revision string) (cijob.DAGRun, error) {
	if p.Plan.RequiresApproval() {
		return cijob.DAGRun{}, errCIPipelineApprovalRequired
	}
	if p.Plan.Version != pipeline.CachePlanVersion {
		return cijob.DAGRun{}, &apiError{http.StatusUnprocessableEntity, "pipeline caches require a version 3 pipeline"}
	}
	return p.persistDAGSpecs(id, repository, nativeID, branch, revision)
}

func (p pinnedPipeline) persistDAGSpecs(id, repository, nativeID, branch, revision string) (cijob.DAGRun, error) {
	stageByName := make(map[string]int)
	specs := make([]cijob.DAGJobSpec, 0, len(p.Plan.Jobs))
	for _, job := range p.Plan.Jobs {
		stage, found := stageByName[job.Stage]
		if !found {
			stage = len(stageByName)
			stageByName[job.Stage] = stage
		}
		specs = append(specs, cijob.DAGJobSpec{Name: job.Name, Stage: stage, StageName: job.Stage, Needs: job.Needs, RequiresApproval: job.RequiresApproval, CacheKeyDigest: pipeline.CacheKeyDigest(job.CacheKey)})
	}
	return cijob.NewDAGRun(id, repository, nativeID, branch, revision, p.Digest, specs)
}
