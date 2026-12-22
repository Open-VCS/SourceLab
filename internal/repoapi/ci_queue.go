package repoapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const CIWorkerPath = "/api/v1/ci/runner-job"
const ciLeaseSeconds = 90

// Check the current instance policy at the authenticated claim boundary.
// Existing leases can still check out, report progress, and complete.
func (s *Server) ciRunnerClaimsPaused() bool {
	return instanceconfig.CIRunnerClaimsPaused(s.configuration)
}

func (s *Server) registerCIQueue(mux *http.ServeMux) {
	s.registerCIPool(mux)
	s.registerCIPipelineSchedule(mux)
	mux.HandleFunc("POST "+CIWorkerPath, s.ciWorker)
	mux.HandleFunc("PUT "+CIWorkerPath+"/{job_id}/output/{kind}", s.ciUploadJobOutput)
	const base = "/api/v1/repos/{repo_id}/ci-runners"
	mux.HandleFunc("GET "+base, s.listCIRunners)
	mux.HandleFunc("POST "+base, s.registerCIRunner)
	mux.HandleFunc("DELETE "+base+"/{runner_id}", s.revokeCIRunner)
	mux.HandleFunc("GET "+base+"/{runner_id}/jobs", s.listCIJobs)
	mux.HandleFunc("POST "+base+"/{runner_id}/jobs", s.queueWindowsPipeline)
	mux.HandleFunc("GET "+base+"/{runner_id}/jobs/{job_id}/output/{kind}", s.ciReadJobOutput)
	mux.HandleFunc("POST "+base+"/{runner_id}/jobs/{job_id}/{action}", s.mutateCIJob)
	s.registerCIRepositoryConcurrency(mux)
}

// Keep machine credentials distinct from status reporters, even though both
// use the same cryptographic token format and comparison implementation.
func ciSecret(s string) string { return strings.Replace(s, "sl_status_", "sl_runner_", 1) }
func ciBearer(h string) (string, string, bool) {
	const prefix = "Bearer sl_runner_"
	if !strings.HasPrefix(h, prefix) {
		return "", "", false
	}
	return revisionstatus.ParseBearer("Bearer sl_status_" + strings.TrimPrefix(h, prefix))
}

func (s *Server) ciNativeTip(ctx context.Context, repo *repository, actor, branch string) (string, error) {
	scoped, ok := s.tokens.(branchReadTokens)
	if !ok {
		return "", errStatusScope
	}
	dir, err := s.repositoryWorkspace(ctx, repo)
	if err != nil || !mergeCloneMatches(dir, repo) {
		return "", errStatusScope
	}
	token, done, err := scoped.LoreBranchReadToken(ctx, actor, repo.ID, *repo.LoreRepositoryID)
	if err != nil {
		return "", err
	}
	defer done()
	events, err := s.runMirrorLore(ctx, dir, token, false, "--remote", "branch", "info", branch)
	if err != nil {
		return "", err
	}
	tip, err := confirmedBranchTip(events, branch)
	return tip.Revision, err
}

func (s *Server) listCIRunners(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	rows := make([]cijob.Runner, 0)
	if err := s.orm.WithContext(r.Context()).Where("repository_id=? AND revoked_at=0 AND expires_at>?", repo.ID, time.Now().Unix()).Order("status_context, id").Limit(32).Find(&rows).Error; err != nil {
		fail(w, r, 503, "could not list runners")
		return
	}
	writeJSON(w, 200, rows)
}

func (s *Server) registerCIRunner(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, 409, "runner registration requires an active managed Lore repository")
		return
	}
	var in struct {
		Branch           string `json:"branch_id"`
		Context          string `json:"context"`
		Days             int    `json:"expires_in_days"`
		PullRequests     bool   `json:"pull_requests"`
		PipelineProtocol string `json:"pipeline_protocol,omitempty"`
		PipelineOutput   string `json:"pipeline_output,omitempty"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if in.PipelineOutput != "" && (in.PipelineProtocol != ciWindowsPipeline || in.PipelineOutput != ciWindowsOutput) {
		fail(w, r, 422, "hosted Windows output requires the protected Windows attachment capability")
		return
	}
	if in.PipelineProtocol != "" && (in.PipelineProtocol != ciWindowsPipeline || in.PullRequests) {
		fail(w, r, 422, "the dedicated Windows pipeline requires manual jobs only")
		return
	}
	if !fullMergeHash(in.Branch, 32) || in.Branch != strings.ToLower(in.Branch) || !revisionstatus.ValidContext(in.Context) || in.Days < 1 || in.Days > 365 {
		fail(w, r, 422, "choose an exact branch, valid check context, and expiry between 1 and 365 days")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	select {
	case statusVerificationSlots <- struct{}{}:
		defer func() { <-statusVerificationSlots }()
	default:
		fail(w, r, 429, "Lore verification is busy")
		return
	}
	rev, err := s.ciNativeTip(ctx, repo, actor, in.Branch)
	if err != nil || rev == "" {
		fail(w, r, 422, "could not verify an active branch with a revision")
		return
	}
	id, token, digest, err := revisionstatus.Issue()
	if err != nil {
		fail(w, r, 503, "could not register a runner")
		return
	}
	now := time.Now().Unix()
	row := cijob.Runner{ID: id, Digest: digest, RepositoryID: repo.ID, ActorID: actor, NativeID: *repo.LoreRepositoryID,
		PipelineOutput: in.PipelineOutput, PipelineProtocol: in.PipelineProtocol, Branch: in.Branch, Context: in.Context, PullRequests: in.PullRequests, ExpiresAt: now + int64(in.Days)*86400, NextScan: now + 60, LastRevision: rev}
	err = s.auditMutation(ctx, actor, repo.ID, "register_ci_runner", func(t *Server) error {
		if _, e := s.ciScope(ctx, t.orm, row, true); e != nil {
			return e
		}
		var count int64
		live := t.orm.Model(&cijob.Runner{}).Where("repository_id=? AND revoked_at=0 AND expires_at>?", repo.ID, now)
		if e := live.Count(&count).Error; e != nil {
			return e
		}
		if count >= 32 {
			return &apiError{409, "maximum active runner registrations reached"}
		}
		if e := live.Where("status_context=?", row.Context).Count(&count).Error; e != nil {
			return e
		}
		if count != 0 {
			return &apiError{409, "there is already an active runner for this check context"}
		}
		if e := t.orm.Create(&row).Error; e != nil {
			return e
		}
		if row.PipelineProtocol != "" {
			return nil
		}
		return enqueueCI(t.orm, row, rev, now)
	})
	if err != nil {
		statusMutationError(w, r, err, "could not register runner")
		return
	}
	writeJSON(w, 201, struct {
		cijob.Runner
		Token string `json:"token"`
	}{row, ciSecret(token)})
}

func (s *Server) revokeCIRunner(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	id := r.PathValue("runner_id")
	if !isUUID(id) {
		fail(w, r, 404, "runner not found")
		return
	}
	err := s.auditMutation(r.Context(), actor, repo.ID, "revoke_ci_runner", func(t *Server) error {
		result := t.orm.Model(&cijob.Runner{}).Where("id=? AND repository_id=? AND revoked_at=0", id, repo.ID).Update("revoked_at", time.Now().Unix())
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{404, "active runner not found"}
		}
		if err := t.orm.Model(&revisionstatus.Report{}).Where("repository_id=? AND credential_id=? AND state IN ?", repo.ID, id, []string{"pending", "running"}).
			Updates(map[string]any{"state": "cancelled", "description": "Runner registration revoked", "updated_at": time.Now().Unix()}).Error; err != nil {
			return err
		}
		if err := deleteCIOutputForJobs(t.orm, t.orm.Model(&cijob.Job{}).Select("id").Where("runner_id=?", id)); err != nil {
			return err
		}
		return t.orm.Where("runner_id=?", id).Delete(&cijob.Job{}).Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not revoke runner")
		return
	}
	w.WriteHeader(204)
}

func (s *Server) ciScope(ctx context.Context, db *gorm.DB, row cijob.Runner, lock bool) (*repository, error) {
	repo, _, err := s.checkStatusScope(ctx, db, revisionstatus.Credential{RepositoryID: row.RepositoryID, ActorID: row.ActorID}, lock)
	if err == nil && *repo.LoreRepositoryID != row.NativeID {
		return nil, errStatusScope
	}
	return repo, err
}

var errCIQueueFull = errors.New("CI queue at capacity")

func enqueueCI(db *gorm.DB, row cijob.Runner, rev string, now int64) error {
	return enqueueCIPin(db, row, row.Branch, "", rev, now)
}

func enqueueCIPin(db *gorm.DB, row cijob.Runner, branch, pullID, rev string, now int64) error {
	if row.PipelineProtocol != "" {
		return errStatusScope
	}
	return enqueueDedicatedJob(db, row, cijob.Job{Branch: branch, PullID: pullID, Revision: rev}, now)
}

func enqueueDedicatedJob(db *gorm.DB, row cijob.Runner, j cijob.Job, now int64) error {
	var found int64
	jobs := db.Model(&cijob.Job{}).Where("runner_id=?", row.ID)
	if e := jobs.Where("revision=?", j.Revision).Count(&found).Error; e != nil || found != 0 {
		return e
	}
	if e := deleteCIOutputForJobs(db, db.Model(&cijob.Job{}).Select("id").Where("runner_id=? AND finished>0 AND finished<?", row.ID, now-ciOutputTTL)); e != nil {
		return e
	}
	if e := db.Where("runner_id=? AND finished>0 AND finished<?", row.ID, now-ciOutputTTL).Delete(&cijob.Job{}).Error; e != nil {
		return e
	}
	if e := db.Model(&cijob.Job{}).Where("runner_id=?", row.ID).Count(&found).Error; e != nil {
		return e
	}
	if found >= 128 {
		var old cijob.Job
		e := db.Where("runner_id=? AND finished>0", row.ID).Order("finished,id").Take(&old).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return errCIQueueFull
		}
		if e != nil {
			return e
		}
		if e = db.Where("job_id=?", old.ID).Delete(&cijob.Output{}).Error; e != nil {
			return e
		}
		if e = db.Delete(&old).Error; e != nil {
			return e
		}
	}
	j.ID, j.RunnerID, j.State, j.Created = uuid.NewString(), row.ID, "queued", now
	if e := db.Create(&j).Error; e != nil {
		return e
	}
	return ciReport(db, row, j, "pending", now)
}

// Caller holds the repository lock. A queue runner can only write its lease's
// exact revision and its assigned context; it cannot call the external API.
func ciReport(db *gorm.DB, row cijob.Runner, j cijob.Job, state string, now int64) error {
	var used int64
	if err := db.Model(&revisionstatus.Report{}).Where("repository_id=? AND revision=? AND status_context<>?", row.RepositoryID, j.Revision, row.Context).Count(&used).Error; err != nil {
		return err
	}
	if used >= maxStatusContexts {
		return &apiError{409, "too many check contexts for this revision"}
	}
	report := revisionstatus.Report{RepositoryID: row.RepositoryID, Revision: j.Revision, Context: row.Context, State: state, Description: "SourceLab Runner: " + state, CredentialID: row.ID, UpdatedAt: now}
	return db.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "repository_id"}, {Name: "revision"}, {Name: "status_context"}},
		DoUpdates: clause.AssignmentColumns([]string{"state", "description", "target_url", "credential_id", "updated_at"})}).Create(&report).Error
}

func (s *Server) ciWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, token, ok := ciBearer(r.Header.Get("Authorization"))
	deny := func() { fail(w, r, 401, "valid runner credential required") }
	if !ok {
		deny()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	db := statusDB(s.orm, ctx)
	var row cijob.Runner
	now := time.Now().Unix()
	err := db.Where("id=? AND revoked_at=0 AND expires_at>?", id, now).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !revisionstatus.Matches(token, row.Digest) {
		deny()
		return
	}
	if err != nil {
		fail(w, r, 503, "CI queue temporarily unavailable")
		return
	}
	var in struct {
		Action string `json:"action"`
		ID     string `json:"id,omitempty"`
		Lease  string `json:"lease,omitempty"`
		Result string `json:"result,omitempty"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if in.Action == "claim" {
		if in.ID != "" || in.Lease != "" || in.Result != "" {
			fail(w, r, 422, "invalid claim")
			return
		}
	} else if !isUUID(in.ID) || !isUUID(in.Lease) ||
		(in.Action != "heartbeat" || in.Result != "") && (in.Action != "finish" || (in.Result != "success" && in.Result != "failure" && in.Result != "cancelled")) {
		fail(w, r, 422, "invalid job action")
		return
	}
	if !matchesWindowsProtocol(r, row.PipelineProtocol) || !matchesWindowsOutput(r, row) {
		fail(w, r, 409, "dedicated runner pipeline capability does not match registration")
		return
	}
	var checked cijob.Job
	var protected bool
	reportsProtectedOutput := in.Action == "finish" && (in.Result == "success" || (row.PipelineOutput == ciWindowsOutput && in.Result == "failure"))
	if row.PipelineProtocol == ciWindowsPipeline && (in.Action == "claim" || in.Action == "heartbeat" || reportsProtectedOutput) {
		if in.Action == "claim" && s.ciRunnerClaimsPaused() {
			w.WriteHeader(204)
			return
		}
		var verifyErr error
		checked, protected, verifyErr = s.checkWindowsAttempt(ctx, db, row, in.Action, in.ID, in.Lease, now)
		if verifyErr != nil {
			statusMutationError(w, r, verifyErr, "could not verify protected Windows job")
			return
		}
		if in.Action == "claim" && checked.ID == "" {
			w.WriteHeader(204)
			return
		}
		if in.Action != "claim" && !protected {
			fail(w, r, 409, "the queued Windows revision is no longer the protected branch head")
			return
		}
	}
	if in.Action == "claim" {
		// Avoid write transactions for quiet polling. Eligibility is still
		// checked again under a lock before assigning a job.
		var exists int64
		if err := db.Model(&cijob.Job{}).Where("runner_id=? AND finished=0 AND lease_until<=?", id, now).Count(&exists).Error; err != nil {
			fail(w, r, 503, "CI queue unavailable")
			return
		}
		if exists == 0 {
			if _, err := s.ciScope(ctx, db, row, false); err != nil {
				deny()
				return
			}
			w.WriteHeader(204)
			return
		}
	}
	var j cijob.Job
	now = time.Now().Unix()
	err = db.Transaction(func(tx *gorm.DB) error {
		if _, err := s.ciScope(ctx, tx, row, true); err != nil {
			return err
		}
		now = time.Now().Unix()
		if in.Action == "claim" {
			if s.ciRunnerClaimsPaused() {
				return nil
			}
			// Other admission paths acquire the repository fence before
			// reading legacy runner rows. Keep the same lock ordering.
			if _, err := cijob.LockRepositoryConcurrency(tx, row.RepositoryID); err != nil {
				return err
			}
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND revoked_at=0 AND expires_at>?", id, now).Take(&row).Error; err != nil {
			return errStatusScope
		}
		if in.Action == "claim" {
			if s.ciRunnerClaimsPaused() {
				return nil
			}
			var running int64
			if err := tx.Model(&cijob.Job{}).Where("runner_id=? AND finished=0 AND lease_until>?", id, now).Count(&running).Error; err != nil {
				return err
			}
			if running != 0 {
				return nil
			}
			pending := tx.Where("runner_id=? AND finished=0 AND lease_until<=?", id, now)
			if row.PipelineProtocol == ciWindowsPipeline {
				pending = pending.Where("id=? AND revision=? AND pipeline_digest=? AND queued_by=?", checked.ID, checked.Revision, checked.PipelineDigest, checked.QueuedBy)
			}
			err := pending.Order("created,id").Take(&j).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			if err != nil {
				return err
			}
			available, err := cijob.RepositoryHasCapacity(tx, row.RepositoryID, now)
			if err != nil || !available || s.ciRunnerClaimsPaused() {
				j = cijob.Job{}
				return err
			}
			if _, err := s.ciScope(ctx, tx, row, false); err != nil {
				return err
			}
			if err := tx.Where("job_id=?", j.ID).Delete(&cijob.Output{}).Error; err != nil {
				return err
			}
			if row.PipelineProtocol == ciWindowsPipeline {
				allowed, e := s.windowsQueueActorAuthorized(ctx, tx, row, j)
				if e != nil {
					return e
				}
				if !protected || !allowed {
					if err := tx.Model(&j).Updates(map[string]any{"state": "cancelled", "finished": now, "lease": "", "lease_until": 0}).Error; err != nil {
						return err
					}
					err := ciReport(tx, row, j, "cancelled", now)
					j = cijob.Job{}
					return err
				}
			}
			if j.Attempts >= 3 {
				if err := tx.Model(&j).Updates(map[string]any{"state": "cancelled", "finished": now}).Error; err != nil {
					return err
				}
				err := ciReport(tx, row, j, "cancelled", now)
				j = cijob.Job{}
				return err
			}
			j.State, j.Lease, j.LeaseUntil = "running", uuid.NewString(), now+ciLeaseSeconds
			res := tx.Model(&cijob.Job{}).Where("id=? AND finished=0 AND lease_until<=?", j.ID, now).
				Updates(map[string]any{"state": j.State, "lease": j.Lease, "lease_until": j.LeaseUntil, "attempts": j.Attempts + 1})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				j = cijob.Job{}
				return nil
			}
			return ciReport(tx, row, j, "running", now)
		}
		err := tx.Where("id=? AND runner_id=? AND lease=?", in.ID, id, in.Lease).Take(&j).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &apiError{409, "job lease no longer valid"}
		}
		if err != nil {
			return err
		}
		// Finish is idempotent even if a response was lost after commit.
		if in.Action == "finish" && j.Finished != 0 && j.State == in.Result {
			return nil
		}
		if j.Finished != 0 || j.LeaseUntil <= now {
			return &apiError{409, "job lease no longer valid"}
		}
		if row.PipelineProtocol == ciWindowsPipeline && (in.Action == "heartbeat" || reportsProtectedOutput) {
			allowed, e := s.windowsQueueActorAuthorized(ctx, tx, row, j)
			if e != nil {
				return e
			}
			if j.ID != checked.ID || j.PipelineDigest != checked.PipelineDigest || !allowed {
				return errStatusScope
			}
		}
		query := tx.Model(&cijob.Job{}).Where("id=? AND lease=? AND lease_until>? AND finished=0", j.ID, in.Lease, now)
		if in.Action == "heartbeat" {
			return query.Update("lease_until", now+ciLeaseSeconds).Error
		}
		if row.PipelineOutput == ciWindowsOutput && in.Result == "success" {
			var available int64
			if err := tx.Model(&cijob.Output{}).Where("job_id=? AND lease=? AND repository_id=? AND expires_at>? AND size_bytes>0 AND source_revision=? AND plan_digest=? AND kind IN ?", j.ID, j.Lease, row.RepositoryID, now, j.Revision, j.PipelineDigest, []string{"log", "artifact"}).Count(&available).Error; err != nil {
				return err
			}
			if available != 2 {
				return &apiError{409, "successful Windows job requires both accepted outputs from this lease"}
			}
		}
		if row.PipelineOutput == ciWindowsOutput && in.Result != "success" {
			// Never retain a failed attempt's artifacts or any canceled output.
			cleanup := tx.Where("job_id=? AND lease=?", j.ID, j.Lease)
			if in.Result == "failure" {
				cleanup = cleanup.Where("kind=?", "artifact")
			}
			if err := cleanup.Delete(&cijob.Output{}).Error; err != nil {
				return err
			}
		}
		result := query.Updates(map[string]any{"state": in.Result, "finished": now})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return &apiError{409, "job lease no longer valid"}
		}
		return ciReport(tx, row, j, in.Result, now)
	}, cijob.RepositoryAdmissionOptions(db, in.Action == "claim")...)
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		deny()
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "CI queue temporarily unavailable")
		return
	}
	if in.Action != "claim" || j.ID == "" {
		w.WriteHeader(204)
		return
	}
	branch := j.Branch
	if branch == "" {
		branch = row.Branch
	} // migrated jobs predate exact source branch fields
	output := ciOutputCapability
	if row.PipelineProtocol == ciWindowsPipeline {
		output = row.PipelineOutput
	}
	writeJSON(w, 200, struct {
		PipelineProtocol string `json:"pipeline_protocol,omitempty"`
		PipelineDigest   string `json:"pipeline_digest,omitempty"`
		ID               string `json:"id"`
		Lease            string `json:"lease"`
		Repository       string `json:"repository_id"`
		Native           string `json:"native_repository_id"`
		Branch           string `json:"branch_id"`
		Revision         string `json:"revision"`
		Output           string `json:"output_capability"`
	}{row.PipelineProtocol, j.PipelineDigest, j.ID, j.Lease, row.RepositoryID, row.NativeID, branch, j.Revision, output})
}

func (s *Server) runCIObserver(ctx context.Context) {
	if _, ok := s.tokens.(branchReadTokens); !ok || s.orm == nil || s.remote == "" {
		return
	}
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	nextGC := time.Time{}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		op, cancel := context.WithTimeout(ctx, 8*time.Second)
		if time.Now().After(nextGC) {
			s.retireCIOutput(op)
			nextGC = time.Now().Add(time.Minute)
		}
		s.scanCI(op)
		cancel()
		op, cancel = context.WithTimeout(ctx, 8*time.Second)
		s.scanCIPipelineSchedule(op, time.Now().Unix())
		cancel()
	}
}
func (s *Server) scanCI(ctx context.Context) {
	db := statusDB(s.orm, ctx)
	now := time.Now().Unix()
	var row cijob.Runner
	if db.Where("next_scan<=? AND revoked_at=0 AND expires_at>? AND pipeline_protocol=''", now, now).Order("next_scan,id").Take(&row).Error != nil {
		return
	}
	key := uuid.NewString()
	res := db.Model(&cijob.Runner{}).Where("id=? AND next_scan<=? AND revoked_at=0", row.ID, now).
		Updates(map[string]any{"next_scan": now + 60, "scan_lease": key})
	if res.Error != nil || res.RowsAffected != 1 {
		return
	}
	repo, err := s.ciScope(ctx, db, row, false)
	if err != nil {
		return
	}
	rev, err := s.ciNativeTip(ctx, repo, row.ActorID, row.Branch)
	if err != nil {
		return
	}
	if row.PullRequests && rev != "" {
		defer s.scanCIPull(ctx, db, repo, row, key)
	}
	if rev == row.LastRevision {
		return
	}
	_ = db.Transaction(func(tx *gorm.DB) error {
		if _, err := s.ciScope(ctx, tx, row, true); err != nil {
			return err
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND scan_lease=? AND revoked_at=0 AND expires_at>?", row.ID, key, time.Now().Unix()).Take(&row).Error; err != nil {
			return err
		}
		if rev != "" {
			if err := enqueueCI(tx, row, rev, time.Now().Unix()); err != nil {
				return err
			}
		}
		return tx.Model(&row).Update("last_revision", rev).Error
	})
}
