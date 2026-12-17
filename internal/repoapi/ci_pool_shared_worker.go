package repoapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/loreauth"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/Open-VCS/sourcelab-runner/pipeline"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	ciSharedRunnerPrefix = "sl_shared_runner_"
	ciSharedRepository   = "repository"
)

func (s *Server) dispatchCIPoolWorker(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer "+ciSharedRunnerPrefix) {
		s.ciSharedWorker(w, r)
		return
	}
	s.ciPoolWorker(w, r)
}

func (s *Server) ciSharedAuthority(ctx context.Context, tx *gorm.DB, worker cijob.SharedPoolRunner) error {
	switch worker.Scope {
	case ciSharedRepository:
		return s.ciPoolScope(ctx, tx, worker.ScopeID, worker.NativeID, worker.ActorID, false)
	case ciSharedTeam:
		if worker.MembershipID == "" {
			return errStatusScope
		}
		return ciTeamRunnerOwner(ctx, tx, ciTeamRunnerAuthority{
			ActorID: worker.ActorID, TeamID: worker.TeamID, AccessGroupID: worker.ScopeID, MembershipID: worker.MembershipID,
		}, false)
	case ciSharedInstance:
		if worker.ScopeID != "" {
			return errStatusScope
		}
		return requireCIInstanceRunnerIssuer(ctx, tx, worker.ActorID)
	default:
		return errStatusScope
	}
}

func (s *Server) ciSharedRunScope(ctx context.Context, tx *gorm.DB, worker cijob.SharedPoolRunner, run cijob.PoolRun, expectedGrant string, fenceGrant bool) (*repository, string, error) {
	if !worker.SupportsRun(run) || run.ActorID == "" {
		return nil, "", errStatusScope
	}
	repo, _, err := s.checkStatusScope(ctx, tx, revisionstatus.Credential{RepositoryID: run.RepositoryID, ActorID: run.ActorID}, false)
	if err != nil {
		return nil, "", err
	}
	if *repo.LoreRepositoryID != run.NativeID {
		return nil, "", errStatusScope
	}
	if err := s.ciSharedAuthority(ctx, tx, worker); err != nil {
		return nil, "", err
	}
	if worker.Scope == ciSharedRepository {
		if worker.ScopeID != repo.ID || worker.NativeID != run.NativeID || expectedGrant != "" {
			return nil, "", errStatusScope
		}
		return repo, "", nil
	}
	grant, err := lookupCIPoolShareGrant(ctx, tx, repo.ID, run.NativeID, worker.Scope, worker.ScopeID, expectedGrant)
	if err != nil {
		return nil, "", err
	}
	if fenceGrant {
		// Serialize the attempt's consent against deletion without taking
		// any additional teamNamespace locks. Checkout revalidates again
		// via the resolver in a fresh transaction before minting.
		var locked cijob.PoolShareGrant
		lockErr := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", grant.ID).Take(&locked).Error
		if errors.Is(lockErr, gorm.ErrRecordNotFound) {
			return nil, "", errStatusScope
		}
		if lockErr != nil {
			return nil, "", lockErr
		}
		grant, err = lookupCIPoolShareGrant(ctx, tx, repo.ID, run.NativeID, worker.Scope, worker.ScopeID, locked.ID)
		if err != nil {
			return nil, "", err
		}
	}
	if worker.Scope == ciSharedTeam {
		if err := s.ciTeamRunnerScope(ctx, tx, ciTeamRunnerAuthority{
			ActorID: worker.ActorID, TeamID: worker.TeamID, AccessGroupID: worker.ScopeID, MembershipID: worker.MembershipID,
		}, repo.ID, run.NativeID, &ciTeamRepoConsent{
			AccessGroupID: worker.ScopeID, RepositoryID: repo.ID, Generation: grant.Generation, AssignmentEpoch: grant.AccessGroupEpoch,
		}, false); err != nil {
			return nil, "", err
		}
	}
	return repo, grant.ID, nil
}

// FindRunnerCheckout only resolves a running attempt that still owns the
// same grant and is eligible today. A revoked/expired lease never exchanges
// for new native auth even if the repo subsequently opts into the same pool.
func (s *Server) FindRunnerCheckout(ctx context.Context, lease string) (loreauth.RunnerCheckoutGrant, bool, error) {
	now := time.Now().Unix()
	var grant loreauth.RunnerCheckoutGrant
	err := statusDB(s.orm, ctx).Transaction(func(tx *gorm.DB) error {
		var run cijob.PoolRun
		if err := tx.Where("lease=? AND state='running' AND finished=0 AND lease_until>?", lease, now).Take(&run).Error; err != nil {
			return err
		}
		if run.DAGApprovalProtocol && run.DAGApprovalID != "" {
			if err := cijob.LockDeploymentPolicyRepository(ctx, tx, run.RepositoryID, run.NativeID); err != nil {
				return err
			}
		}
		var worker cijob.SharedPoolRunner
		if err := tx.Where("id=? AND revoked_at=0 AND expires_at>?", run.RunnerID, now).Take(&worker).Error; err != nil {
			return err
		}
		if run.DAGApprovalProtocol {
			_, actor, proof, err := s.approvedCIPoolAttemptAuthority(ctx, tx, worker, run, now, true)
			if err != nil {
				return err
			}
			grant = loreauth.RunnerCheckoutGrant{Lease: lease, ActorID: actor, RepositoryID: run.RepositoryID, NativeID: run.NativeID, LeaseUntil: time.Unix(proof.Until, 0)}
			return nil
		}
		if run.DAGRole == ciCacheJob {
			if err := s.authorizeCacheLifecycle(tx, &run, now); err != nil {
				return err
			}
		}
		if _, currentID, err := s.ciSharedRunScope(ctx, tx, worker, run, run.GrantID, false); err != nil {
			return err
		} else if currentID != run.GrantID {
			return errStatusScope
		}
		if run.DAGRole == "" && run.SerialApprovalPolicy != ciSerialApprovalPolicy {
			return errStatusScope
		}
		grant = loreauth.RunnerCheckoutGrant{
			Lease: lease, ActorID: run.ActorID, RepositoryID: run.RepositoryID, NativeID: run.NativeID,
			LeaseUntil: time.Unix(min(run.LeaseUntil, worker.ExpiresAt), 0),
		}
		return nil
	})
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		return loreauth.RunnerCheckoutGrant{}, false, nil
	}
	return grant, err == nil, err
}

func (s *Server) ciSharedWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	header := r.Header.Get("Authorization")
	id, secret, ok := revisionstatus.ParseBearer(strings.Replace(header, ciSharedRunnerPrefix, "sl_status_", 1))
	deny := func() { fail(w, r, http.StatusUnauthorized, "valid shared runner credential required") }
	if !ok || s.issueRunnerCheckoutToken == nil {
		deny()
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	db := statusDB(s.orm, ctx)
	now := time.Now().Unix()
	var worker cijob.SharedPoolRunner
	err := db.Where("id=? AND revoked_at=0 AND expires_at>?", id, now).Take(&worker).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !revisionstatus.Matches(secret, worker.Digest) {
		deny()
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "shared runner queue unavailable")
		return
	}
	var in struct {
		ciPoolAction
		Executor         string `json:"executor,omitempty"`
		OS               string `json:"os,omitempty"`
		Arch             string `json:"arch,omitempty"`
		VariablesVersion int    `json:"variables_version,omitempty"`
		PipelineProtocol string `json:"pipeline_protocol,omitempty"`
		PipelineOutput   string `json:"pipeline_output,omitempty"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if !in.valid() && !(in.Action == "checkout" && isUUID(in.ID) && isUUID(in.Lease) && in.Result == "") {
		fail(w, r, http.StatusUnprocessableEntity, "invalid job action")
		return
	}
	if in.Action != "claim" && (in.Executor != "" || in.OS != "" || in.Arch != "") {
		fail(w, r, http.StatusUnprocessableEntity, "executor capability is only allowed on a claim")
		return
	}
	if in.VariablesVersion != 0 && (in.VariablesVersion != ciVariableProtocol ||
		(in.Action != "claim" && in.Action != "checkout") || worker.Executor != "docker" || worker.OS != "linux") {
		fail(w, r, http.StatusUnprocessableEntity, "unsupported CI/CD variable protocol")
		return
	}

	if in.PipelineProtocol != "" && (in.Action != "claim" || in.PipelineProtocol != ciDAGProtocol || worker.Executor != "docker" || worker.OS != "linux") {
		fail(w, r, http.StatusUnprocessableEntity, "unsupported pipeline job protocol")
		return
	}

	if in.PipelineOutput != "" && (in.PipelineOutput != ciDAGOutputCapability || in.PipelineProtocol != ciDAGProtocol || in.Action != "claim") {
		fail(w, r, http.StatusUnprocessableEntity, "unsupported pipeline output protocol")
		return
	}

	if in.Action == "claim" && in.Executor == worker.Executor && in.OS == worker.OS && in.Arch == worker.Arch {
		s.prepareHistoricalSerialRuns(ctx, db, sharedSerialPoolCandidates(db, worker, now, in.VariablesVersion), func(ctx context.Context, run cijob.PoolRun) bool {
			_, _, err := s.ciSharedRunScope(ctx, db.WithContext(ctx), worker, run, "", false)
			return err == nil
		})
	}
	headers := r.Header.Values(pipeline.DAGApprovalHeader)
	approvalAware := len(headers) == 1 && headers[0] == pipeline.DAGApprovalHeaderValue
	var verifiedApproval cijob.PoolRun
	if approvalAware && in.Action != "claim" {
		var candidate cijob.PoolRun
		err := db.Where("id=? AND runner_id=? AND lease=?", in.ID, worker.ID, in.Lease).Take(&candidate).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			statusMutationError(w, r, err, "shared runner queue unavailable")
			return
		}
		if candidate.DAGApprovalProtocol {
			if in.VariablesVersion != 0 {
				fail(w, r, http.StatusConflict, "job lease no longer valid")
				return
			}
			if !(in.Action == "finish" && candidate.Finished != 0 && candidate.State == in.Result) {
				if err := s.verifyApprovedCIPoolAttemptTip(ctx, db, worker, candidate, time.Now().Unix()); err != nil {
					if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
						fail(w, r, http.StatusConflict, "job lease no longer valid")
					} else {
						statusMutationError(w, r, err, "could not verify pipeline approval")
					}
					return
				}
				verifiedApproval = candidate
			}
		}
	}
	cacheImage := r.Header.Get(pipeline.CacheImageHeader)
	cacheVersion := r.Header.Get(pipeline.CacheClaimHeader)
	if cacheImage != "" || cacheVersion != "" {
		if in.Action != "claim" || cacheVersion != "1" || !fullMergeHash(cacheImage, 64) ||
			cacheImage != strings.ToLower(cacheImage) || in.PipelineProtocol != ciDAGProtocol ||
			worker.Scope != ciSharedRepository || in.PipelineOutput != "" {
			fail(w, r, http.StatusUnprocessableEntity, "unsupported pipeline cache capability")
			return
		}
	}

	var policyRepo, policyNative string
	if in.Action == "claim" && approvalAware && in.PipelineProtocol == ciDAGProtocol &&
		worker.Scope == ciSharedRepository && worker.Executor == "docker" && worker.OS == "linux" &&
		in.Executor == worker.Executor && in.OS == worker.OS && in.Arch == worker.Arch {
		policyRepo, policyNative = worker.ScopeID, worker.NativeID
	} else if verifiedApproval.DAGApprovalID != "" {
		policyRepo, policyNative = verifiedApproval.RepositoryID, verifiedApproval.NativeID
	}
	var run cijob.PoolRun
	var path string
	var checkoutRepo *repository
	err = db.Transaction(func(tx *gorm.DB) error {
		now := time.Now().Unix()
		// The target policy guard comes before worker or DAG-parent locks.
		// Repository administration and runner revocation take the same order.
		if policyRepo != "" {
			if err := cijob.LockDeploymentPolicyRepository(ctx, tx, policyRepo, policyNative); err != nil {
				return err
			}
		}
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND revoked_at=0 AND expires_at>?", id, now).Take(&worker).Error; err != nil {
			return err
		}
		if !revisionstatus.Matches(secret, worker.Digest) || policyRepo != "" &&
			(worker.Scope != ciSharedRepository || worker.ScopeID != policyRepo || worker.NativeID != policyNative) {
			return errStatusScope
		}
		if err := s.ciSharedAuthority(ctx, tx, worker); err != nil {
			return err
		}
		if in.Action == "claim" {
			if in.Executor != worker.Executor || in.OS != worker.OS || in.Arch != worker.Arch {
				return &apiError{http.StatusConflict, "runner executor capability does not match registration"}
			}
			if s.ciRunnerClaimsPaused() {
				return nil
			}
			var err error
			if in.PipelineProtocol == ciDAGProtocol && worker.Scope == ciSharedRepository {
				if approvalAware && policyRepo != "" {
					run, err = s.claimApprovedCIPoolDAG(ctx, tx, worker, now)
					if err != nil || run.ID != "" {
						return err
					}
				}
				if cacheImage != "" {
					run, err = s.claimCIPoolDAGMode(ctx, tx, worker, now, 0, "", false, cacheImage)
					if err != nil || run.ID != "" {
						return err
					}
				}
				run, err = s.claimCIPoolDAG(ctx, tx, worker, now, in.VariablesVersion, in.PipelineOutput)
				if err != nil || run.ID != "" {
					return err
				}
			}
			run, err = s.claimSharedRun(ctx, tx, worker, now, in.VariablesVersion)
			return err
		}
		q := tx.Where("id=? AND runner_id=? AND lease=?", in.ID, worker.ID, in.Lease)
		stale := &apiError{http.StatusConflict, "job lease no longer valid"}
		if err := q.Take(&run).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return stale
			}
			return err
		}
		if run.DAGApprovalProtocol {
			if !approvalAware || in.VariablesVersion != 0 {
				return stale
			}
			if in.Action == "finish" && run.Finished != 0 && run.State == in.Result {
				return nil
			}
			repo, err := s.applyApprovedCIPoolLifecycle(ctx, tx, worker, verifiedApproval, run, in.ciPoolAction, now)
			if repo != nil {
				path, checkoutRepo = repo.LoreRemoteName, repo
			}
			return err
		}
		if run.DAGRole == ciCacheJob {
			if in.Action == "finish" && run.Finished != 0 && run.State == in.Result {
				return nil
			}
			if err := s.authorizeCacheLifecycle(tx, &run, now); err != nil {
				return err
			}
		}
		repo, currentGrant, err := s.ciSharedRunScope(ctx, tx, worker, run, run.GrantID, true)
		if err != nil {
			return err
		}
		if currentGrant != run.GrantID {
			return stale
		}
		if in.Action == "finish" && run.Finished != 0 && run.State == in.Result {
			return nil
		}
		if run.Finished != 0 || run.LeaseUntil <= now || run.State != "running" {
			return stale
		}
		active := tx.Model(&cijob.PoolRun{}).
			Where("id=? AND runner_id=? AND lease=? AND finished=0 AND lease_until>?", in.ID, worker.ID, in.Lease, now)
		switch in.Action {
		case "checkout":
			if run.DAGRole == "" && run.SerialApprovalPolicy != ciSerialApprovalPolicy {
				return stale
			}
			if run.VariableProtocol != in.VariablesVersion {
				return stale
			}
			path, checkoutRepo = repo.LoreRemoteName, repo
			return nil
		case "heartbeat":
			until := min(now+ciLeaseSeconds, worker.ExpiresAt)
			if isCIPoolDAGJob(run.DAGRole) {
				if err := mutateCIPoolDAGAttempt(ctx, tx, run, in.Action, "", now, until); err != nil {
					return err
				}
			}
			return active.Update("lease_until", until).Error
		case "finish":
			if isCIPoolDAGJob(run.DAGRole) {
				if err := mutateCIPoolDAGAttempt(ctx, tx, run, in.Action, in.Result, now, 0); err != nil {
					return err
				}
			}
			result := active.Updates(map[string]any{"state": in.Result, "finished": now})
			if result.Error == nil && result.RowsAffected != 1 {
				return stale
			}
			return result.Error
		}
		return stale
	}, cijob.RepositoryAdmissionOptions(db, in.Action == "claim" || verifiedApproval.ID != "")...)
	if errors.Is(err, cijob.ErrDeploymentTargetBusy) {
		fail(w, r, http.StatusServiceUnavailable, "deployment target changed while being checked; retry with current state")
		return
	}
	if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
		deny()
		return
	}
	if err != nil {
		statusMutationError(w, r, err, "shared runner queue unavailable")
		return
	}
	if !(in.Action == "checkout" || in.Action == "claim" && run.ID != "") {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var token string
	var variables *[]civariable.Payload
	if in.Action == "checkout" {
		if run.DAGRole == ciCacheJob {
			select {
			case statusVerificationSlots <- struct{}{}:
				defer func() { <-statusVerificationSlots }()
			default:
				fail(w, r, http.StatusTooManyRequests, "Lore verification is busy")
				return
			}
			protection, pinErr := s.inspectCIBranchPin(ctx, checkoutRepo, run.ActorID, run.Branch, run.Revision)
			if pinErr != nil || protection == nil || *protection != run.DAGCacheProtected {
				fail(w, r, http.StatusConflict, "cached pipeline pin or protection changed")
				return
			}
		}
		if !run.DAGApprovalProtocol {
			payload, variableErr := s.checkoutCIVariables(ctx, db, run, checkoutRepo)
			if variableErr != nil {
				statusMutationError(w, r, variableErr, "could not resolve CI/CD variables")
				return
			}
			if run.VariableProtocol == ciVariableProtocol {
				if payload == nil {
					payload = []civariable.Payload{}
				}
				variables = &payload
			}
		}
		// The issuer independently resolves the live lease through the
		// database. Never mint while a dispatch transaction is open.
		token, err = s.issueRunnerCheckoutToken(ctx, run.Lease)
		if err != nil || token == "" {
			deny()
			return
		}
	}
	protocol := ""
	if run.DAGRole == ciDAGJob {
		protocol = ciDAGProtocol
	} else if run.DAGRole == ciCacheJob {
		protocol = pipeline.CacheProtocol
	}
	if run.DAGApprovalProtocol {
		protocol = pipeline.DAGApprovalProtocol
	}
	writeJSON(w, http.StatusOK, struct {
		PipelineProtocol string                `json:"pipeline_protocol,omitempty"`
		PipelineApproval string                `json:"pipeline_approval,omitempty"`
		OutputCapability string                `json:"output_capability,omitempty"`
		PipelineJob      string                `json:"pipeline_job,omitempty"`
		CacheKeyDigest   string                `json:"cache_key_digest,omitempty"`
		PipelineDigest   string                `json:"pipeline_digest,omitempty"`
		ID               string                `json:"id"`
		Lease            string                `json:"lease"`
		RepositoryID     string                `json:"repository_id"`
		NativeID         string                `json:"native_repository_id"`
		Branch           string                `json:"branch_id"`
		Revision         string                `json:"revision"`
		RepositoryPath   string                `json:"repository_path,omitempty"`
		LoreToken        string                `json:"lore_token,omitempty"`
		VariablesVersion int                   `json:"variables_version,omitempty"`
		Variables        *[]civariable.Payload `json:"variables,omitempty"`
	}{protocol, run.DAGApprovalID, run.DAGOutputCapability, run.DAGJob, run.DAGCacheKey, run.DAGDigest, run.ID, run.Lease, run.RepositoryID, run.NativeID, run.Branch, run.Revision, path, token, run.VariableProtocol, variables})
}

func (s *Server) claimSharedRun(ctx context.Context, tx *gorm.DB, worker cijob.SharedPoolRunner, now int64, variableProtocol int) (cijob.PoolRun, error) {
	var active int64
	if err := tx.Model(&cijob.PoolRun{}).Where("runner_id=? AND finished=0 AND lease_until>?", worker.ID, now).Count(&active).Error; err != nil || active != 0 {
		return cijob.PoolRun{}, err
	}
	candidates := sharedSerialPoolCandidates(tx, worker, now, variableProtocol).
		Where("serial_approval_policy=?", ciSerialApprovalPolicy)
	var created int64 = -1
	cursor := ""
	for ctx.Err() == nil {
		var rows []cijob.PoolRun
		if err := candidates.Session(&gorm.Session{}).Where("(created>? OR (created=? AND id>?))", created, created, cursor).
			Order("created,id").Limit(32).Find(&rows).Error; err != nil {
			return cijob.PoolRun{}, err
		}
		if len(rows) == 0 {
			return cijob.PoolRun{}, nil
		}
		for _, run := range rows {
			created, cursor = run.Created, run.ID
			_, grant, err := s.ciSharedRunScope(ctx, tx, worker, run, "", true)
			if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return cijob.PoolRun{}, err
			}
			q := tx.Model(&cijob.PoolRun{}).Where("id=? AND finished=0 AND lease_until<=? AND serial_approval_policy=?", run.ID, now, ciSerialApprovalPolicy)
			if run.Attempts >= ciPoolMaxAttempts {
				if err := q.Updates(map[string]any{"state": "cancelled", "finished": now, "lease": "", "lease_until": 0}).Error; err != nil {
					return cijob.PoolRun{}, err
				}
				continue
			}
			available, err := cijob.RepositoryHasCapacity(tx, run.RepositoryID, now)
			if err != nil {
				return cijob.PoolRun{}, err
			}
			if !available {
				continue
			}
			if s.ciRunnerClaimsPaused() {
				return cijob.PoolRun{}, nil
			}
			// The candidate may have waited at the capacity fence; confirm
			// the actor and exact consent still authorize it before leasing.
			_, _, err = s.ciSharedRunScope(ctx, tx, worker, run, grant, false)
			if errors.Is(err, errStatusScope) || errors.Is(err, gorm.ErrRecordNotFound) {
				continue
			}
			if err != nil {
				return cijob.PoolRun{}, err
			}
			run.RunnerID, run.GrantID, run.State, run.Lease = worker.ID, grant, "running", uuid.NewString()
			run.LeaseUntil = min(now+ciLeaseSeconds, worker.ExpiresAt)
			run.VariableProtocol = variableProtocol
			result := q.Updates(map[string]any{"runner_id": run.RunnerID, "grant_id": grant, "state": run.State, "lease": run.Lease, "lease_until": run.LeaseUntil, "attempts": run.Attempts + 1, "variable_protocol": run.VariableProtocol})
			if result.Error != nil {
				return cijob.PoolRun{}, result.Error
			}
			if result.RowsAffected == 1 {
				return run, nil
			}
		}
	}
	return cijob.PoolRun{}, ctx.Err()
}
