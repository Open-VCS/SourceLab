package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const queueMergeSetting = "features.background_pull_merges"
const queueMergeTimeout = 15 * time.Minute
const queueMergeLease = 16 * time.Minute

type mergeQueueTokens interface {
	LoreMergeStageToken(context.Context, string, string, string, bool) (string, func(), error)
}

type mergeQueueJobView struct {
	ID                      string `json:"id"`
	State                   string `json:"state"`
	Reason                  string `json:"reason,omitempty"`
	Revision                string `json:"revision,omitempty"`
	CanCancel               bool   `json:"can_cancel"`
	DeleteSourceBranch      bool   `json:"delete_source_branch,omitempty"`
	SourceBranchDeleted     bool   `json:"source_branch_deleted,omitempty"`
	SourceBranchDeleteError string `json:"source_branch_delete_error,omitempty"`
}
type mergeQueueView struct {
	Enabled bool               `json:"enabled"`
	Job     *mergeQueueJobView `json:"job"`
}

func (s *Server) configureMergeQueue(mux *http.ServeMux) bool {
	const path = "/api/v1/repos/{repo_id}/pulls/{id}/merge-job"
	mux.HandleFunc("GET "+path, s.mergeJob)
	mux.HandleFunc("POST "+path, s.enqueueMergeJob)
	mux.HandleFunc("DELETE "+path, s.cancelMergeJob)
	_, ok := s.tokens.(mergeQueueTokens)
	return ok && s.remote != "" && s.orm != nil
}

func (s *Server) mergeQueueEnabled() bool {
	return mergeScratchAvailable && s.mergeQueueWorker && s.configuration != nil && s.configuration.Value(queueMergeSetting) == true
}

func (s *Server) fetchMergeJob(ctx context.Context, repo, pull string) (*mergejob.Job, error) {
	if !s.mergeQueueWorker {
		return nil, nil
	}
	var job mergejob.Job
	err := s.orm.WithContext(ctx).Where("pull_id=? AND repository_id=?", pull, repo).Take(&job).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &job, err
}

func mergeJobView(j *mergejob.Job, actor string, enabled bool) mergeQueueView {
	out := mergeQueueView{Enabled: enabled}
	if j != nil {
		reasons := map[string]string{
			"changed":       "The pinned revisions, permissions, or review requirements changed. No push was attempted.",
			"prepare":       "Lore could not safely prepare this merge. Refresh readiness before requesting another attempt.",
			"conflicts":     "Lore found conflicts in the pinned revisions. No push was attempted.",
			"capacity":      "The merge worker was interrupted before publication. No push was attempted.",
			"wait_expired":  "The request expired while waiting for required checks. No push was attempted.",
			"checks_failed": "A required check failed or was cancelled. No push was attempted.",
			"unknown":       "SourceLab cannot prove whether Lore accepted this exact revision. No automatic re-push will be attempted.",
		}
		out.Job = &mergeQueueJobView{ID: j.ID, State: j.State, Reason: reasons[j.Reason], Revision: j.Revision,
			CanCancel:          j.ActorID == actor && mergeCancellable(j.State),
			DeleteSourceBranch: j.DeleteSourceBranch, SourceBranchDeleted: j.SourceBranchDeleted,
			SourceBranchDeleteError: j.SourceBranchDeleteError}
	}
	return out
}

func (s *Server) getMergeQueueView(r *http.Request, actor string, repo *repository, pull mergePullRecord) (mergeQueueView, error) {
	j, err := s.fetchMergeJob(r.Context(), repo.ID, pull.ID)
	if err != nil {
		return mergeQueueView{}, err
	}
	enabled := s.mergeQueueEnabled() && repo.LoreRepositoryID != nil
	if enabled {
		mirror, err := s.isMirrorResolution(r.Context(), pull.ID)
		if err != nil {
			return mergeQueueView{}, err
		}
		enabled = !mirror
	}
	return mergeJobView(j, actor, enabled), nil
}

func (s *Server) mergeJob(w http.ResponseWriter, r *http.Request) {
	actor, repo, pull, ok := s.pullForMerge(w, r)
	if !ok {
		return
	}
	out, err := s.getMergeQueueView(r, actor, repo, pull)
	if err != nil {
		fail(w, r, 503, "merge job status unavailable")
		return
	}
	writeJSON(w, http.StatusOK, out)
}

var errMergeJobConflict = errors.New("merge job no longer eligible")

func exactQueuedPull(j mergejob.Job, p mergePullRecord) bool {
	return j.PullID == p.ID && p.HeadRevision == j.Head && p.BaseRevision == j.Base && p.SourceBranchID == j.SourceID && p.TargetBranchID == j.TargetID
}

// Every mutable admission predicate is correlated to the same pinned pull row.
const eligibleQueuedPull = `id=? AND repository_id=? AND state='open' AND draft=FALSE
	AND head_revision=? AND base_revision=? AND source_branch_id=? AND target_branch_id=?
	AND NOT EXISTS (SELECT 1 FROM mirror_resolution_reviews WHERE pull_id=pull_requests.id)`

func (s *Server) queuedPolicyIdentityArgs(j mergejob.Job) []any {
	args := []any{j.PullID, j.RepositoryID, j.Head, j.Base, j.SourceID, j.TargetID, j.ActorID, j.NativeID}
	return append(append(args, s.instanceReviewPolicyArgs()...), s.instanceRequiresResolvedDiscussions())
}

func (s *Server) queuedReviewArgs(j mergejob.Job) []any {
	return append(s.queuedPolicyIdentityArgs(j), j.DeleteSourceBranch, j.ActorID)
}

func (s *Server) queuedPolicyArgs(j mergejob.Job) []any {
	return append(s.queuedReviewArgs(j), s.instanceRevisionCheckArgs()...)
}

// The second component binds the same immutable managed native repository.
var queuedReviewPolicies = mergeRepoPermission + ` AND EXISTS (SELECT 1 FROM repositories q
	WHERE q.id=pull_requests.repository_id AND q.lore_repository_id=?) AND ` + mergeReviewPolicy + " AND " + mergeDiscussionPolicy + " AND " + mergeDeleteBranchPolicy

var queuedLivePolicies = queuedReviewPolicies + " AND " + mergeRevisionPolicy

func (s *Server) enqueueMergeJob(w http.ResponseWriter, r *http.Request) {
	actor, repo, pull, ok := s.pullForMerge(w, r)
	if !ok {
		return
	}
	if !s.mergeQueueEnabled() || repo.LoreRepositoryID == nil || !fullMergeHash(*repo.LoreRepositoryID, 32) ||
		!fullMergeHash(pull.HeadRevision, 64) || !fullMergeHash(pull.BaseRevision, 64) || pull.HeadRevision == pull.BaseRevision ||
		!fullMergeHash(pull.SourceBranchID, 32) || !fullMergeHash(pull.TargetBranchID, 32) || pull.SourceBranchID == pull.TargetBranchID {
		fail(w, r, 409, "this pull request cannot be queued")
		return
	}
	var body struct {
		Head               string `json:"head_revision"`
		Base               string `json:"base_revision"`
		WaitForChecks      bool   `json:"wait_for_required_checks"`
		DeleteSourceBranch bool   `json:"delete_source_branch"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || !fullMergeHash(body.Head, 64) || !fullMergeHash(body.Base, 64) || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, 400, "invalid merge job request")
		return
	}
	if body.Head != pull.HeadRevision || body.Base != pull.BaseRevision {
		fail(w, r, 409, "the confirmed merge pins changed; reload and confirm again")
		return
	}
	if body.DeleteSourceBranch {
		allowed, err := s.canArchiveBranch(r.Context(), actor, repo)
		if err != nil {
			fail(w, r, 500, "unable to check repository permissions")
			return
		}
		if !allowed {
			fail(w, r, http.StatusForbidden, "deleting the source branch requires an active native repository and repository administration permission")
			return
		}
	}
	ownerProof, ownerStatus := s.inspectCodeOwnerPolicy(r.Context(), actor, repo.ID, pull)
	if ownerStatus.Status != checkPassed {
		fail(w, r, http.StatusConflict, ownerStatus.Detail)
		return
	}
	ownerSQL, ownerArgs := s.codeOwnerCondition(ownerProof)

	j := mergejob.Job{PullID: pull.ID, ID: uuid.NewString(), RepositoryID: repo.ID, NativeID: *repo.LoreRepositoryID, ActorID: actor,
		SourceID: pull.SourceBranchID, TargetID: pull.TargetBranchID, Head: pull.HeadRevision, Base: pull.BaseRevision, State: "queued", RequestedAt: time.Now().Unix(),
		DeleteSourceBranch: body.DeleteSourceBranch}
	if body.WaitForChecks {
		j.State = mergeWaitingChecks
		_, dir, err := s.queuedMergeResource(r.Context(), j)
		if err != nil || !s.queuedNativePins(r.Context(), j, dir) {
			fail(w, r, http.StatusConflict, "the current native branches no longer match the confirmed pins")
			return
		}
	}
	err := s.orm.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		// Bound how much pending work one repository can place in the queue.
		repository := tx.Exec("UPDATE repositories SET id=id WHERE id=?", j.RepositoryID)
		if repository.Error != nil {
			return repository.Error
		}
		// Same PR lock order as native reservation, cancellation and receipt.
		// No network operation is allowed inside this transaction.
		pin := tx.Exec("UPDATE pull_requests SET id=id WHERE id=? AND repository_id=?", j.PullID, j.RepositoryID)
		if pin.Error != nil {
			return pin.Error
		}
		var old mergejob.Job
		read := tx.Where("pull_id=?", j.PullID).Take(&old).Error
		if read != nil && !errors.Is(read, gorm.ErrRecordNotFound) {
			return read
		}
		if read == nil && old.ActorID == actor && exactQueuedPull(old, pull) &&
			old.DeleteSourceBranch == j.DeleteSourceBranch && (mergeCancellable(old.State) || old.State == "publishing") {
			j = old
			return nil
		}
		if read == nil && (mergeJobBlocksLegacy(old.State) || old.State == "merged") {
			return errMergeJobConflict
		}
		if j.State == mergeWaitingChecks {
			if err := s.admitCheckWait(tx, &j, ownerProof); err != nil {
				return err
			}
		} else {
			var can bool
			err := tx.Raw("SELECT EXISTS (SELECT 1 FROM pull_requests WHERE "+eligibleQueuedPull+
				" AND COALESCE(merge_revision,'')='' AND "+queuedLivePolicies+" AND "+ownerSQL+")", append(s.queuedPolicyArgs(j), ownerArgs...)...).Row().Scan(&can)
			if err != nil {
				return err
			}
			if !can {
				return errMergeJobConflict
			}
		}
		var pending int64
		if err := tx.Model(&mergejob.Job{}).Where("repository_id=? AND state IN ?", j.RepositoryID, []string{"queued", "preparing", "publishing", mergeWaitingChecks}).Count(&pending).Error; err != nil {
			return err
		}
		if pending >= 8 {
			return errMergeJobConflict
		}
		return tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "pull_id"}}, UpdateAll: true}).Create(&j).Error
	})
	if errors.Is(err, errMergeJobConflict) {
		fail(w, r, 409, "merge eligibility changed or a merge is already recorded")
		return
	}
	if err != nil {
		fail(w, r, 503, "unable to queue merge")
		return
	}
	writeJSON(w, http.StatusAccepted, mergeJobView(&j, actor, true))
}

func (s *Server) cancelMergeJob(w http.ResponseWriter, r *http.Request) {
	actor, repo, pull, ok := s.pullForMerge(w, r)
	if !ok {
		return
	}
	id := r.URL.Query().Get("job_id")
	if !s.mergeQueueWorker || !isUUID(id) {
		fail(w, r, 409, "reload the merge job before cancelling")
		return
	}
	var job mergejob.Job
	err := s.orm.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
		res := tx.Exec("UPDATE pull_requests SET id=id WHERE id=? AND repository_id=?", pull.ID, repo.ID)
		if res.Error != nil {
			return res.Error
		}
		err := tx.Where("pull_id=? AND repository_id=? AND id=? AND actor_id=?", pull.ID, repo.ID, id, actor).Take(&job).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errMergeJobConflict
		}
		if err != nil {
			return err
		}
		return finishPrepublication(tx, job, "cancelled", "")
	})
	if errors.Is(err, errMergeJobConflict) {
		fail(w, r, 409, "this job cannot be cancelled once publication was admitted")
		return
	}
	if err != nil {
		fail(w, r, 503, "unable to cancel merge job")
		return
	}
	job.State = "cancelled"
	job.Revision = ""
	writeJSON(w, http.StatusOK, mergeJobView(&job, actor, s.mergeQueueEnabled()))
}

func finishPrepublication(tx *gorm.DB, j mergejob.Job, state, reason string) error {
	res := tx.Model(&mergejob.Job{}).Where("pull_id=? AND id=? AND lease=? AND state IN ?", j.PullID, j.ID, j.Lease, []string{"queued", "preparing", mergeWaitingChecks}).
		Updates(map[string]any{"state": state, "reason": reason, "revision": "", "lease": "", "next_at": int64(0)})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errMergeJobConflict
	}
	if j.Revision == "" {
		return nil
	}
	return tx.Exec("UPDATE pull_requests SET merge_revision=NULL WHERE id=? AND repository_id=? AND merge_revision=?", j.PullID, j.RepositoryID, j.Revision).Error
}

func queueMergeReason(err error) string {
	if errors.Is(err, errNativeMergeConflict) {
		return "conflicts"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "capacity"
	}
	return "prepare"
}

func mergeJobBlocksLegacy(state string) bool {
	switch state {
	case "queued", "preparing", "publishing", "indeterminate", mergeWaitingChecks:
		return true
	default:
		return false
	}
}
