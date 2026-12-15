package repoapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ciCacheRoot = cijob.PoolCacheDAGRootRole
	ciCacheJob  = cijob.PoolCacheDAGAttemptRole
	ciCacheSHA  = "X-SourceLab-Cache-SHA256"
)

type ciCacheAttempt struct {
	job   cijob.PoolRun
	repo  *repository
	actor string
	scope cijob.PipelineCacheScope
}

// Independently match the shared repository registration, durable child and
// exact graph lease. Neither runner identity nor any namespace is taken from
// request parameters other than the bearer and the exact job and lease IDs.
func (s *Server) findCICacheAttempt(ctx context.Context, db *gorm.DB, runnerID, secret, id, lease string, now int64, locked bool) (ciCacheAttempt, error) {
	if s.configuration.ReadOnlyMode() {
		return ciCacheAttempt{}, errStatusScope
	}
	var worker cijob.SharedPoolRunner
	if err := db.Where("id=? AND revoked_at=0 AND expires_at>?", runnerID, now).Take(&worker).Error; err != nil {
		return ciCacheAttempt{}, err
	}
	if !revisionstatus.Matches(secret, worker.Digest) || worker.Scope != ciSharedRepository ||
		worker.Executor != "docker" || worker.OS != "linux" {
		return ciCacheAttempt{}, errStatusScope
	}
	var job cijob.PoolRun
	if err := db.Where("id=? AND runner_id=? AND lease=? AND state='running' AND finished=0 AND lease_until>? AND dag_role=?", id, worker.ID, lease, now, ciCacheJob).Take(&job).Error; err != nil {
		return ciCacheAttempt{}, err
	}
	if job.VariableProtocol != 0 || job.DAGOutputCapability != "" || job.GrantID != "" ||
		!fullMergeHash(job.DAGCacheKey, 64) || !fullMergeHash(job.DAGCacheImage, 64) {
		return ciCacheAttempt{}, errStatusScope
	}
	var parent cijob.PoolRun
	parents := db.Where("id=? AND repository_id=? AND dag_role=? AND finished=0", job.DAGParent, job.RepositoryID, ciCacheRoot)
	if locked {
		parents = parents.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	if err := parents.Take(&parent).Error; err != nil {
		return ciCacheAttempt{}, err
	}
	if parent.NativeID != job.NativeID || parent.Branch != job.Branch || parent.Revision != job.Revision ||
		parent.DAGCacheProtected != job.DAGCacheProtected {
		return ciCacheAttempt{}, errStatusScope
	}
	// Cache jobs use the parent administrator's current authority. An old
	// worker path cannot mint an ordinary checkout for an actor-less child.
	owned := job
	owned.ActorID = parent.ActorID
	repo, _, err := s.ciSharedRunScope(ctx, db, worker, owned, "", false)
	if err != nil {
		return ciCacheAttempt{}, err
	}
	var graph cijob.DAGRun
	if err := db.Where("id=? AND repository_id=?", parent.ID, job.RepositoryID).Take(&graph).Error; err != nil {
		return ciCacheAttempt{}, err
	}
	if graph.NativeID != job.NativeID || graph.Branch != job.Branch || graph.Revision != job.Revision ||
		graph.PlanSHA256 != job.DAGDigest ||
		!graph.CurrentCacheLease(job.DAGJob, worker.ID, job.Lease, job.DAGCacheKey, now) {
		return ciCacheAttempt{}, errStatusScope
	}
	hasVariables, err := dagRepositoryHasVariables(db, job.RepositoryID)
	if err != nil {
		return ciCacheAttempt{}, err
	}
	if hasVariables {
		return ciCacheAttempt{}, errStatusScope
	}
	// All fields have either been verified in the exact graph or derived from
	// registration. Include the named job and actual pinned build image so
	// different tools/architectures and sibling jobs cannot share an entry.
	key := sha256.Sum256([]byte(strings.Join([]string{
		job.DAGJob, job.DAGCacheKey, worker.OS, worker.Arch, worker.Executor, job.DAGCacheImage,
	}, "\x00")))
	return ciCacheAttempt{job: job, repo: repo, actor: parent.ActorID, scope: cijob.PipelineCacheScope{
		RepositoryID: job.RepositoryID, BranchID: job.Branch, Protected: job.DAGCacheProtected, Key: hex.EncodeToString(key[:]),
	}}, nil
}

func (s *Server) ciPipelineCache(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodPut {
		w.Header().Set("Allow", "GET, PUT")
		fail(w, r, http.StatusMethodNotAllowed, "unsupported job cache method")
		return
	}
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
	id, lease := r.PathValue("job_id"), r.Header.Get(ciOutputLeaseHeader)
	if !isUUID(id) || !isUUID(lease) {
		fail(w, r, http.StatusNotFound, "job cache not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	deadline, _ := ctx.Deadline()
	controller := http.NewResponseController(w)
	_ = controller.SetReadDeadline(deadline)
	_ = controller.SetWriteDeadline(deadline)
	defer func() {
		_ = controller.SetReadDeadline(time.Time{})
		_ = controller.SetWriteDeadline(time.Time{})
	}()
	db := statusDB(s.orm, ctx)
	verify := func(db *gorm.DB, locked bool) (ciCacheAttempt, error) {
		return s.findCICacheAttempt(ctx, db, runner, secret, id, lease, time.Now().Unix(), locked)
	}
	attempt, err := verify(db, false)
	if err != nil {
		writePipelineCacheError(w, r, err)
		return
	}
	select {
	case ciOutputSlots <- struct{}{}:
		defer func() { <-ciOutputSlots }()
	default:
		fail(w, r, http.StatusTooManyRequests, "job cache transfer busy; retry later")
		return
	}
	nativePin := func() error {
		select {
		case statusVerificationSlots <- struct{}{}:
			defer func() { <-statusVerificationSlots }()
		default:
			return &apiError{http.StatusTooManyRequests, "Lore verification is busy"}
		}
		protected, err := s.inspectCIBranchPin(ctx, attempt.repo, attempt.actor, attempt.job.Branch, attempt.job.Revision)
		if err != nil || protected == nil || *protected != attempt.scope.Protected {
			return errStatusScope
		}
		return nil
	}

	now := time.Now().Unix()
	if r.Method == http.MethodGet {
		if err := nativePin(); err != nil {
			writePipelineCacheError(w, r, err)
			return
		}
		data, err := cijob.LoadPipelineCache(ctx, db, attempt.scope, now)
		fresh, authErr := verify(db, false)
		if authErr != nil || fresh.scope != attempt.scope || fresh.job.DAGParent != attempt.job.DAGParent {
			writePipelineCacheError(w, r, errStatusScope)
			return
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if err != nil {
			writePipelineCacheError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set(ciCacheSHA, data.Digest)
		w.Header().Set("Content-Length", strconv.Itoa(len(data.Data)))
		_, _ = w.Write(data.Data)
		return
	}

	digest := r.Header.Get(ciCacheSHA)
	if r.Header.Get("Content-Type") != "application/octet-stream" || r.Header.Get("Content-Encoding") != "" ||
		!fullMergeHash(digest, 64) || r.ContentLength > cijob.MaxPipelineCacheBytes {
		fail(w, r, http.StatusBadRequest, "invalid job cache upload")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, cijob.MaxPipelineCacheBytes)
	data, err := io.ReadAll(r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			fail(w, r, http.StatusRequestEntityTooLarge, "job cache exceeds the transfer limit")
		} else {
			fail(w, r, http.StatusBadRequest, "could not read job cache upload")
		}
		return
	}
	if err := nativePin(); err != nil {
		writePipelineCacheError(w, r, err)
		return
	}
	err = cijob.SavePipelineCache(ctx, db, attempt.scope, data, digest, time.Now().Unix(), func(tx *gorm.DB) error {
		fresh, err := verify(tx, true)
		if err != nil {
			return err
		}
		if fresh.scope != attempt.scope || fresh.job.DAGParent != attempt.job.DAGParent {
			return errStatusScope
		}
		return nil
	})
	if err != nil {
		writePipelineCacheError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writePipelineCacheError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errStatusScope), errors.Is(err, gorm.ErrRecordNotFound):
		fail(w, r, http.StatusForbidden, "job cache lease no longer valid")
	case errors.Is(err, cijob.ErrPipelineCacheInvalid):
		fail(w, r, http.StatusBadRequest, "job cache integrity could not be verified")
	case errors.Is(err, cijob.ErrPipelineCacheFull):
		fail(w, r, http.StatusConflict, "repository job cache quota reached")
	default:
		statusMutationError(w, r, err, "job cache unavailable")
	}
}

// Reconstitute the audited parent actor for an active attempt. The stored
// child remains actor-less so that older server code denies native checkout.
func (s *Server) authorizeCacheLifecycle(db *gorm.DB, run *cijob.PoolRun, now int64) error {
	if s.configuration.ReadOnlyMode() || run.DAGRole != ciCacheJob || run.Finished != 0 || run.LeaseUntil <= now ||
		run.VariableProtocol != 0 || run.GrantID != "" || run.DAGOutputCapability != "" {
		return errStatusScope
	}
	parent, err := lockCIPoolDAG(db, run.RepositoryID, run.DAGParent)
	if err != nil {
		return err
	}
	if parent.DAGRole != ciCacheRoot || parent.Finished != 0 || parent.NativeID != run.NativeID ||
		parent.Branch != run.Branch || parent.Revision != run.Revision || parent.DAGCacheProtected != run.DAGCacheProtected {
		return errStatusScope
	}
	var graph cijob.DAGRun
	if err := db.Where("id=? AND repository_id=?", parent.ID, run.RepositoryID).Take(&graph).Error; err != nil {
		return err
	}
	if graph.NativeID != run.NativeID || graph.Branch != run.Branch || graph.Revision != run.Revision ||
		graph.PlanSHA256 != run.DAGDigest || !graph.CurrentCacheLease(run.DAGJob, run.RunnerID, run.Lease, run.DAGCacheKey, now) {
		return errStatusScope
	}
	present, err := dagRepositoryHasVariables(db, run.RepositoryID)
	if err != nil {
		return err
	}
	if present {
		return errStatusScope
	}
	run.ActorID = parent.ActorID
	return nil
}
