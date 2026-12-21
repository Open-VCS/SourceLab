package repoapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const ciOutputCapability = "attachments-v1"
const ciOutputLeaseHeader = "X-SourceLab-CI-Lease"
const ciOutputTTL = 7 * 86400
const ciOutputRepositoryQuota = 32 << 20

var ciOutputSlots = make(chan struct{}, 4)

func ciOutputLimit(kind string) int64 {
	switch kind {
	case "log":
		return 64 << 10
	case "artifact":
		return 4 << 20
	}
	return 0
}

func (s *Server) ciUploadJobOutput(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	runnerID, secret, ok := ciBearer(r.Header.Get("Authorization"))
	jobID, lease, kind := r.PathValue("job_id"), r.Header.Get(ciOutputLeaseHeader), r.PathValue("kind")
	if !ok {
		fail(w, r, 401, "valid runner credential required")
		return
	}
	limit := ciOutputLimit(kind)
	if !isUUID(jobID) || !isUUID(lease) || limit == 0 {
		fail(w, r, 404, "job output not found")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	db := statusDB(s.orm, ctx)
	var runner cijob.Runner
	var job cijob.Job
	err := ciOutputRunner(db, runnerID, secret, time.Now().Unix(), &runner, false)
	if errors.Is(err, errStatusScope) {
		fail(w, r, 401, "valid runner credential required")
		return
	}
	if err != nil {
		fail(w, r, 503, "job outputs temporarily unavailable")
		return
	}
	win := runner.PipelineProtocol == ciWindowsPipeline
	if !matchesWindowsProtocol(r, runner.PipelineProtocol) || !matchesWindowsOutput(r, runner) || (win && runner.PipelineOutput != ciWindowsOutput) {
		fail(w, r, 409, "dedicated output capability did not match registration")
		return
	}
	// Refuse stale relationships and invalid leases before reading a body.
	if _, err = s.ciScope(ctx, db, runner, false); err != nil {
		fail(w, r, 403, "runner no longer has access")
		return
	}
	err = ciOutputJob(db, runner.ID, jobID, lease, time.Now().Unix(), &job)
	if err != nil {
		statusMutationError(w, r, err, "job outputs temporarily unavailable")
		return
	}
	if win && (!exactCIHeader(r, ciRevisionHeader, job.Revision) || !exactCIHeader(r, ciPlanHeader, job.PipelineDigest) || job.State != "running") {
		fail(w, r, 409, "output is not bound to the exact running Windows job")
		return
	}
	select {
	case ciOutputSlots <- struct{}{}:
		defer func() { <-ciOutputSlots }()
	default:
		fail(w, r, 429, "job output transfer busy; retry later")
		return
	}
	content, ok := readCIOutputBody(w, r, kind, limit)
	if !ok {
		return
	}
	if win {
		if kind == "artifact" && !validWindowsArtifact(content) {
			fail(w, r, 422, "Windows artifact must be a nonempty canonical USTAR archive")
			return
		}
		checked, eligible, checkErr := s.checkWindowsAttempt(ctx, db, runner, "output", jobID, lease, time.Now().Unix())
		if checkErr != nil {
			statusMutationError(w, r, checkErr, "could not verify Windows output admission")
			return
		}
		if !eligible || checked.Revision != job.Revision || checked.PipelineDigest != job.PipelineDigest || checked.State != "running" {
			fail(w, r, 409, "protected branch or active lease changed")
			return
		}
	}
	now := time.Now().Unix()
	err = db.Transaction(func(tx *gorm.DB) error {
		if _, err := s.ciScope(ctx, tx, runner, true); err != nil {
			return err
		}
		now = time.Now().Unix()
		if err := ciOutputRunner(tx, runnerID, secret, now, &runner, true); err != nil {
			return err
		}
		if err := ciOutputJob(tx, runner.ID, jobID, lease, now, &job); err != nil {
			return err
		}
		out := cijob.Output{JobID: job.ID, Kind: kind, RepositoryID: runner.RepositoryID, Lease: lease, Content: content}
		if win {
			allowed, e := s.windowsQueueActorAuthorized(ctx, tx, runner, job)
			if e != nil {
				return e
			}
			if !allowed || !matchesWindowsOutput(r, runner) || job.State != "running" || !exactCIHeader(r, ciRevisionHeader, job.Revision) || !exactCIHeader(r, ciPlanHeader, job.PipelineDigest) {
				return errStatusScope
			}
			if len(content) == 0 {
				return &apiError{422, "Windows output must contain nonempty content"}
			}
			out.SourceRevision, out.PlanDigest = job.Revision, job.PipelineDigest
		}
		return persistCIOutput(tx, out, now)
	})
	if errors.Is(err, errStatusScope) {
		fail(w, r, 403, "runner no longer has access")
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "job outputs temporarily unavailable")
		return
	}
	w.WriteHeader(204)
}

func ciOutputRunner(db *gorm.DB, id, secret string, now int64, out *cijob.Runner, lock bool) error {
	if lock {
		db = db.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	err := db.Where("id=? AND revoked_at=0 AND expires_at>?", id, now).Take(out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !revisionstatus.Matches(secret, out.Digest) {
		return errStatusScope
	}
	return err
}

func ciOutputJob(db *gorm.DB, runner, job, lease string, now int64, out *cijob.Job) error {
	err := db.Where("id=? AND runner_id=? AND lease=? AND finished=0 AND lease_until>?", job, runner, lease, now).Take(out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return &apiError{409, "job lease no longer valid"}
	}
	return err
}

func cleanCIOutputText(raw []byte) []byte {
	// Keep text readable, and strip terminal/C1 controls rather than
	// emulating them. Content is never rendered as markup.
	out := make([]byte, 0, len(raw))
	for _, r := range string(raw) {
		if r == '\n' || r == '\t' || (r >= 32 && r != 127 && (r < 128 || r > 159)) {
			out = utf8.AppendRune(out, r)
			if len(out) > int(ciOutputLimit("log")) {
				return out[:len(out)-utf8.RuneLen(r)]
			}
		}
	}
	return out
}

func (s *Server) ciReadJobOutput(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	runner, job, kind := r.PathValue("runner_id"), r.PathValue("job_id"), r.PathValue("kind")
	if !isUUID(runner) || !isUUID(job) || ciOutputLimit(kind) == 0 {
		fail(w, r, 404, "job output not found")
		return
	}
	select {
	case ciOutputSlots <- struct{}{}:
		defer func() { <-ciOutputSlots }()
	default:
		fail(w, r, 429, "job output transfer busy; retry later")
		return
	}
	db := statusDB(s.orm, r.Context())
	var out cijob.Output
	now := time.Now().Unix()
	err := db.Table("ci_job_outputs AS o").Select("o.*").
		Joins("JOIN ci_runner_jobs j ON j.id=o.job_id AND j.lease=o.lease JOIN ci_runners r ON r.id=j.runner_id AND r.repository_id=o.repository_id").
		Where("o.job_id=? AND o.kind=? AND o.repository_id=? AND o.expires_at>? AND j.finished>0 AND r.id=? AND r.revoked_at=0 AND r.expires_at>?", job, kind, repo.ID, now, runner, now).
		Where("((r.pipeline_protocol='' AND r.pipeline_output='' AND o.plan_digest='') OR (r.pipeline_protocol=? AND r.pipeline_output=? AND o.plan_digest=j.pipeline_digest AND o.source_revision=j.revision AND (j.state='success' OR (j.state='failure' AND o.kind='log'))))", ciWindowsPipeline, ciWindowsOutput).Take(&out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, 404, "job output not found")
		return
	}
	if err != nil {
		fail(w, r, 503, "job output temporarily unavailable")
		return
	}
	if out.PlanDigest != "" {
		sum := sha256.Sum256(out.Content)
		if int64(len(out.Content)) != out.SizeBytes || hex.EncodeToString(sum[:]) != out.Digest {
			fail(w, r, 503, "stored Windows output did not pass integrity verification")
			return
		}
		w.Header().Set("Content-Length", strconv.FormatInt(out.SizeBytes, 10))
		w.Header().Set(ciRevisionHeader, out.SourceRevision)
		w.Header().Set(ciPlanHeader, out.PlanDigest)
		w.Header().Set("X-SourceLab-CI-Content-SHA256", out.Digest)
	}
	writeCIOutput(w, out)
}

func readCIOutputBody(w http.ResponseWriter, r *http.Request, kind string, limit int64) ([]byte, bool) {
	if r.ContentLength < 1 || r.ContentLength > limit {
		fail(w, r, 413, "job output must fit its declared size limit")
		return nil, false
	}
	controller := http.NewResponseController(w)
	if controller.SetReadDeadline(time.Now().Add(15*time.Second)) == nil {
		defer func() { _ = controller.SetReadDeadline(time.Time{}) }()
	}
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
	if err != nil || int64(len(content)) != r.ContentLength {
		fail(w, r, 400, "incomplete job output")
		return nil, false
	}
	if kind == "log" {
		content = cleanCIOutputText(content)
	}
	return content, true
}

func persistCIOutput(tx *gorm.DB, row cijob.Output, now int64) error {
	hash := sha256.Sum256(row.Content)
	row.Digest = hex.EncodeToString(hash[:])
	row.SizeBytes = int64(len(row.Content))
	row.ExpiresAt = now + ciOutputTTL
	var existing cijob.Output
	err := tx.Select("digest", "lease", "repository_id", "source_revision", "plan_digest").Where("job_id=? AND kind=?", row.JobID, row.Kind).Take(&existing).Error
	if err == nil {
		if existing.Digest == row.Digest && existing.Lease == row.Lease && existing.RepositoryID == row.RepositoryID && existing.SourceRevision == row.SourceRevision && existing.PlanDigest == row.PlanDigest {
			return nil
		}
		return &apiError{409, "this lease already published different output"}
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	var used int64
	if err := tx.Model(&cijob.Output{}).Where("repository_id=? AND expires_at>?", row.RepositoryID, now).
		Select("COALESCE(SUM(size_bytes),0)").Scan(&used).Error; err != nil {
		return err
	}
	if int64(len(row.Content))+used > ciOutputRepositoryQuota {
		return &apiError{413, "repository job output quota reached"}
	}
	return tx.Create(&row).Error
}

func writeCIOutput(w http.ResponseWriter, out cijob.Output) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if out.Kind == "artifact" {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", `attachment; filename="sourcelab-job-artifacts.tar"`)
	} else {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	}
	controller := http.NewResponseController(w)
	if controller.SetWriteDeadline(time.Now().Add(15*time.Second)) == nil {
		defer func() { _ = controller.SetWriteDeadline(time.Time{}) }()
	}
	_, _ = w.Write(out.Content)
}

func deleteCIOutputForJobs(db *gorm.DB, jobs *gorm.DB) error {
	return db.Where("job_id IN (?)", jobs).Delete(&cijob.Output{}).Error
}

// Bound physical TTL cleanup even after a server was offline for a long time.
func (s *Server) retireCIOutput(ctx context.Context) {
	db := statusDB(s.orm, ctx)
	var expired []string
	now := time.Now().Unix()
	_, _ = cijob.ReapPipelineCache(ctx, db, now)
	if err := db.Model(&cijob.Output{}).Where("expires_at<=?", now).Order("expires_at").Limit(128).Pluck("job_id", &expired).Error; err == nil && len(expired) > 0 {
		_ = db.Where("job_id IN ? AND expires_at<=?", expired, now).Delete(&cijob.Output{}).Error
	}
	if s.ciArtifactS3 != nil {
		cleanup, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		s.retireDAGArtifacts(cleanup, db.WithContext(cleanup), now)
	}
}
