package repoapi

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Dedicated Windows agents execute operator-defined actions, not arbitrary argv.
// This protocol is separate from shared pools and never an implicit upgrade.
const ciWindowsPipeline = "windows-dedicated-v1"
const ciWindowsHeader = "X-SourceLab-Windows-Pipeline"
const ciWindowsOutput = "windows-attachments-v1"
const ciWindowsOutputHeader = "X-SourceLab-Windows-Output"
const ciRevisionHeader = "X-SourceLab-CI-Revision"
const ciPlanHeader = "X-SourceLab-CI-Pipeline-Digest"

func exactCIHeader(r *http.Request, name, value string) bool {
	vs := r.Header.Values(name)
	return len(vs) == 1 && vs[0] == value
}
func matchesWindowsOutput(r *http.Request, runner cijob.Runner) bool {
	if runner.PipelineOutput == "" {
		return len(r.Header.Values(ciWindowsOutputHeader)) == 0
	}
	return runner.PipelineProtocol == ciWindowsPipeline && runner.PipelineOutput == ciWindowsOutput && exactCIHeader(r, ciWindowsOutputHeader, ciWindowsOutput)
}
func windowsOutputVisible(state, kind string) bool {
	return state == "success" || (state == "failure" && kind == "log")
}

var windowsActionName = regexp.MustCompile("^[a-z][a-z0-9_-]{0,31}$")

func matchesWindowsProtocol(r *http.Request, protocol string) bool {
	values := r.Header.Values(ciWindowsHeader)
	return (protocol == "" && len(values) == 0) || (protocol == ciWindowsPipeline && len(values) == 1 && values[0] == "1")
}

func validWindowsPlan(p pinnedPipeline) bool {
	if p.Plan.Version != 1 || len(p.Plan.Jobs) != 1 {
		return false
	}
	steps := p.Plan.Jobs[0].Steps
	if len(steps) < 1 || len(steps) > 16 {
		return false
	}
	for _, step := range steps {
		if len(step) != 1 || !windowsActionName.MatchString(step[0]) {
			return false
		}
	}
	return true
}

func windowsPin(s string, size int) bool { return fullMergeHash(s, size) && s == strings.ToLower(s) }

func (s *Server) queueWindowsPipeline(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	id := r.PathValue("runner_id")
	if !isUUID(id) || !s.validStatusRepository(repo) {
		fail(w, r, 404, "active dedicated Windows runner not found")
		return
	}
	var in struct {
		Branch   string `json:"branch_id"`
		Revision string `json:"revision"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if !windowsPin(in.Branch, 32) || !windowsPin(in.Revision, 64) {
		fail(w, r, 422, "choose an exact native branch and immutable revision")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	var row cijob.Runner
	find := func(db *gorm.DB) error {
		return db.Where("id=? AND repository_id=? AND native_id=? AND branch=? AND pipeline_protocol=? AND pull_requests=? AND revoked_at=0 AND expires_at>?", id, repo.ID, *repo.LoreRepositoryID, in.Branch, ciWindowsPipeline, false, time.Now().Unix()).Take(&row).Error
	}
	db := statusDB(s.orm, ctx)
	if err := find(db); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			fail(w, r, 404, "active dedicated Windows runner not found")
		} else {
			fail(w, r, 503, "CI queue unavailable")
		}
		return
	}
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		fail(w, r, 429, "Lore verification is busy")
		return
	}
	j := cijob.Job{Branch: in.Branch, Revision: in.Revision, QueuedBy: actor}
	// Check native protection first; do not read a plan an administrator did not authorize.
	eligible, err := s.verifyProtectedCIBranchTip(ctx, repo, actor, in.Branch, in.Revision)
	if err != nil {
		fail(w, r, 503, "could not verify protected Windows branch")
		return
	}
	if !eligible {
		fail(w, r, 409, "only the current protected branch revision can be queued")
		return
	}
	plan, err := s.readPinnedPipeline(ctx, repo, actor, in.Revision)
	if err != nil {
		problem := normalizeError(err)
		fail(w, r, problem.status, problem.message)
		return
	}
	if !validWindowsPlan(plan) {
		fail(w, r, 422, "Windows pipelines require 1 to 16 serial, single-name operator actions in a version 1 plan")
		return
	}
	// Reading a repository file is native I/O; the branch may have moved
	// while the immutable plan was fetched.
	eligible, err = s.verifyProtectedCIBranchTip(ctx, repo, actor, in.Branch, in.Revision)
	if err != nil {
		fail(w, r, 503, "could not recheck protected Windows branch")
		return
	}
	if !eligible {
		fail(w, r, 409, "the protected branch changed while reading its pipeline")
		return
	}
	j.PipelineDigest = plan.Digest
	var saved cijob.Job
	already := false
	err = s.auditMutation(ctx, actor, repo.ID, "queue_windows_ci_job", func(t *Server) error {
		if _, e := s.ciScope(ctx, t.orm, row, true); e != nil {
			return e
		}
		if e := find(t.orm.Clauses(clause.Locking{Strength: "UPDATE"})); e != nil {
			return e
		}
		allowed, e := s.windowsQueueActorAuthorized(ctx, t.orm, row, j)
		if e != nil {
			return e
		}
		if !allowed {
			return &apiError{409, "Windows job requires an active repository administrator and a repository without managed variables"}
		}
		var existing int64
		q := func() *gorm.DB {
			return t.orm.Model(&cijob.Job{}).Where("runner_id=? AND revision=?", row.ID, j.Revision)
		}
		if e := q().Count(&existing).Error; e != nil {
			return e
		}
		already = existing != 0
		if !already {
			if e := enqueueDedicatedJob(t.orm, row, j, time.Now().Unix()); errors.Is(e, errCIQueueFull) {
				return &apiError{409, "CI queue at capacity"}
			} else if e != nil {
				return e
			}
		}
		if e := q().Take(&saved).Error; e != nil {
			return e
		}
		if already {
			return errAuditNoChange
		}
		return nil
	})
	if err != nil {
		statusMutationError(w, r, err, "could not queue Windows pipeline")
		return
	}
	status := http.StatusCreated
	if already {
		status = http.StatusOK
	}
	writeJSON(w, status, struct {
		ID       string `json:"id"`
		Revision string `json:"revision"`
		State    string `json:"state"`
	}{saved.ID, saved.Revision, saved.State})
}

func (s *Server) windowsQueueActorAuthorized(ctx context.Context, db *gorm.DB, row cijob.Runner, j cijob.Job) (bool, error) {
	if row.PullRequests || row.PipelineProtocol != ciWindowsPipeline || !isUUID(j.QueuedBy) || !windowsPin(j.Branch, 32) || !windowsPin(j.Revision, 64) || !windowsPin(j.PipelineDigest, 64) || j.Branch != row.Branch || j.PullID != "" {
		return false, nil
	}
	repo, _, err := s.checkStatusScope(ctx, db, revisionstatus.Credential{RepositoryID: row.RepositoryID, ActorID: j.QueuedBy}, false)
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if *repo.LoreRepositoryID != row.NativeID {
		return false, nil
	}
	vars, err := dagRepositoryHasVariables(db, row.RepositoryID)
	return !vars, err
}

// Never hold a database transaction while consulting Lore. The assignment
// transaction admits only the exact job inspected here and rechecks SQL policy.
func (s *Server) checkWindowsAttempt(ctx context.Context, db *gorm.DB, row cijob.Runner, action, id, lease string, now int64) (cijob.Job, bool, error) {
	var j cijob.Job
	repo, err := s.ciScope(ctx, db, row, false)
	if err != nil {
		return j, false, &apiError{403, "runner no longer has repository access"}
	}
	q := db.Where("runner_id=?", row.ID)
	if action == "claim" {
		q = q.Where("finished=0 AND lease_until<=?", now).Order("created,id")
	} else {
		q = q.Where("id=? AND lease=?", id, lease)
	}
	err = q.Take(&j).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		if action == "claim" {
			return j, false, nil
		}
		return j, false, &apiError{409, "job lease no longer valid"}
	}
	if err != nil {
		return j, false, err
	}
	if action == "finish" && (j.State == "success" || (j.State == "failure" && row.PipelineOutput == ciWindowsOutput)) && j.Finished != 0 {
		return j, true, nil
	}
	if action != "claim" && (j.Finished != 0 || j.LeaseUntil <= now) {
		return j, false, &apiError{409, "job lease no longer valid"}
	}
	ok, err := s.windowsQueueActorAuthorized(ctx, db, row, j)
	if !ok || err != nil {
		return j, false, err
	}
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		return j, false, &apiError{429, "Lore verification is busy"}
	}
	ok, err = s.verifyProtectedCIBranchTip(ctx, repo, j.QueuedBy, j.Branch, j.Revision)
	if err != nil {
		return j, false, &apiError{503, "could not verify protected Windows branch"}
	}
	return j, ok, nil
}

// Retrying is itself a manual admission, not an escape from the protected-head
// check. Native I/O precedes acquiring the existing job mutation's SQL locks.
func (s *Server) checkWindowsRetry(ctx context.Context, repo *repository, actor, runnerID, jobID string) (cijob.Job, error) {
	var j cijob.Job
	db := statusDB(s.orm, ctx)
	var runner cijob.Runner
	err := db.Where("id=? AND repository_id=? AND revoked_at=0 AND expires_at>?", runnerID, repo.ID, time.Now().Unix()).Take(&runner).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return j, &apiError{404, "active runner not found"}
	}
	if err != nil || runner.PipelineProtocol == "" {
		return j, err
	}
	if runner.PipelineProtocol != ciWindowsPipeline {
		return j, &apiError{409, "unknown runner pipeline capability"}
	}
	if err = db.Where("id=? AND runner_id=?", jobID, runner.ID).Take(&j).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return j, &apiError{404, "job not found"}
	} else if err != nil {
		return j, err
	}
	if j.Finished == 0 {
		return j, &apiError{409, "job state changed; refresh the list"}
	}
	j.QueuedBy = actor
	allowed, err := s.windowsQueueActorAuthorized(ctx, db, runner, j)
	if err != nil {
		return j, err
	}
	if !allowed {
		return j, &apiError{409, "Windows retry requires the current administrator and a repository without managed variables"}
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		return j, &apiError{429, "Lore verification is busy"}
	}
	allowed, err = s.verifyProtectedCIBranchTip(ctx, repo, actor, j.Branch, j.Revision)
	if err != nil {
		return j, &apiError{503, "could not verify protected Windows branch"}
	}
	if !allowed {
		return j, &apiError{409, "only the current protected branch revision can be retried"}
	}
	return j, nil
}
