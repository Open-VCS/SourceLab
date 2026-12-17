package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
)

type mergePullRecord struct {
	ID, State, Title, SourceBranch, TargetBranch, SourceBranchID, TargetBranchID string
	BaseRevision, HeadRevision, MergeRevision, MergedRevision                    string
	Draft                                                                        bool
}

type pullMergeResponse struct {
	Checks                   []mergeChecklistItem `json:"checks,omitempty"`
	State                    string               `json:"state"`
	Reason                   string               `json:"reason,omitempty"`
	Revision                 string               `json:"revision,omitempty"`
	CanRefreshSource         bool                 `json:"can_refresh_source,omitempty"`
	CanRefreshMirror         bool                 `json:"can_refresh_mirror,omitempty"`
	HeadRevision             string               `json:"head_revision,omitempty"`
	CanWaitForRequiredChecks bool                 `json:"can_wait_for_required_checks,omitempty"`
	RetainSourceBranch       bool                 `json:"retain_source_branch,omitempty"`
	SourceBranchDeleted      bool                 `json:"source_branch_deleted,omitempty"`
	SourceBranchDeleteError  string               `json:"source_branch_delete_error,omitempty"`
}

func blockedMerge(reason string) pullMergeResponse {
	return pullMergeResponse{State: "blocked", Reason: reason}
}
func pendingMerge(reason, revision string) pullMergeResponse {
	return pullMergeResponse{State: "pending", Reason: reason, Revision: revision}
}
func mergedPull(revision string) pullMergeResponse {
	return pullMergeResponse{State: "merged", Revision: revision}
}

var mergePreparation = make(chan struct{}, 1)

var mergeRelevantReviews = `
		FROM pull_request_discussion d JOIN users reviewer ON reviewer.id = d.author_id
		JOIN repositories rr ON rr.id = pull_requests.repository_id
		WHERE d.pull_request_id = pull_requests.id AND d.author_id <> pull_requests.author_id
			AND reviewer.suspended = FALSE AND d.kind = 'review'
			AND ` + repositoryacl.Canonical.SQL(repositoryacl.ViewRepository, "rr", "reviewer.id") + `
			AND NOT EXISTS (SELECT 1 FROM pull_request_discussion later
			  WHERE later.pull_request_id = d.pull_request_id AND later.author_id = d.author_id
			    AND later.kind = 'review' AND later.verdict IN ('approve', 'request_changes')
			    AND (later.occurred_at > d.occurred_at OR (later.occurred_at = d.occurred_at AND later.id > d.id)))
`

var mergeBlockingReviews = `EXISTS (SELECT 1 ` + mergeRelevantReviews + ` AND d.verdict = 'request_changes')`
var mergeApprovalCount = `(SELECT COUNT(DISTINCT d.author_id) ` +
	mergeRelevantReviews + ` AND d.verdict = 'approve'
	  AND (COALESCE(d.head_revision,'') = COALESCE(pull_requests.head_revision,'')
	    OR (NOT EXISTS (SELECT 1 FROM mirror_resolution_reviews mr WHERE mr.pull_id = pull_requests.id)
	      AND (NOT pull_requests.source_refreshed OR (
	        NOT rr.invalidate_approvals_on_source_refresh AND NOT ?
	        AND NOT EXISTS (SELECT 1 FROM projects p JOIN teams t ON t.id=p.team_id
	          WHERE p.id=rr.project_id AND t.require_refreshed_source_approval=TRUE))))))`

const mergeApprovalsRequired = `(SELECT CASE
	WHEN r.minimum_pull_approvals >= COALESCE(o.minimum_web_merge_approvals, 0) THEN r.minimum_pull_approvals
	ELSE o.minimum_web_merge_approvals END
	FROM repositories r LEFT JOIN projects p ON p.id=r.project_id
	LEFT JOIN teams o ON o.id=p.team_id WHERE r.id=pull_requests.repository_id)`

func (s *Server) instanceApprovalFloor() int {
	return instanceconfig.MinimumWebMergeApprovals(s.configuration)
}

// Compare one approval count with the greatest of the two floors. A missing
// repository floor remains NULL and does not satisfy the predicate.
var mergeReviewPolicy = `NOT ` + mergeBlockingReviews + ` AND ` + mergeApprovalCount + ` >= CASE
	WHEN ` + mergeApprovalsRequired + ` < ? THEN ? ELSE ` + mergeApprovalsRequired + ` END`

func (s *Server) instanceReviewPolicyArgs() []any {
	floor := s.instanceApprovalFloor()
	return []any{s.instanceRequiresRefreshedSourceApproval(), floor, floor}
}

func (s *Server) instanceRequiresRefreshedSourceApproval() bool {
	return instanceconfig.RequireRefreshedSourceApproval(s.configuration)
}

var mergeRepoPermission = `
	EXISTS (SELECT 1 FROM repositories r JOIN users u ON u.id = ? AND u.suspended = FALSE
		WHERE r.id = pull_requests.repository_id AND r.archived = FALSE AND r.pulls_enabled = TRUE
		  AND r.provisioning_state = 'active'
		  AND ` + repositoryacl.Canonical.SQL(repositoryacl.PushRepository, "r", "u.id") + `
	)
`

var mergeDeleteBranchPolicy = `(? = FALSE OR (NOT ? AND EXISTS (
	SELECT 1 FROM repositories delete_repository
	JOIN users delete_actor ON delete_actor.id = ? AND delete_actor.suspended = FALSE
	LEFT JOIN projects p ON p.id=delete_repository.project_id
	LEFT JOIN teams o ON o.id=p.team_id
	WHERE delete_repository.id = pull_requests.repository_id AND delete_repository.archived = FALSE
	  AND delete_repository.provisioning_state = 'active' AND NOT ` + mergeSourceBranchRetention + `
	  AND ` + repositoryacl.Canonical.SQL(repositoryacl.AdministerRepository, "delete_repository", "delete_actor.id") + `
)))`

func (s *Server) readMergePull(ctx context.Context, repoID, id string) (mergePullRecord, bool, error) {
	var pull mergePullRecord
	res := s.orm.WithContext(ctx).Raw(`SELECT id, state, title, source_branch, target_branch, draft,
		COALESCE(source_branch_id,'') AS source_branch_id, COALESCE(target_branch_id,'') AS target_branch_id,
		COALESCE(base_revision,'') AS base_revision, COALESCE(head_revision,'') AS head_revision,
		COALESCE(merge_revision,'') AS merge_revision, COALESCE(merged_revision,'') AS merged_revision
		FROM pull_requests WHERE id = ? AND repository_id = ? AND state <> 'deleted'`, id, repoID).Scan(&pull)
	return pull, res.RowsAffected != 0, res.Error
}

func (s *Server) pullForMerge(w http.ResponseWriter, r *http.Request) (string, *repository, mergePullRecord, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, ok := s.caller(w, r, true)
	if !ok {
		return "", nil, mergePullRecord{}, false
	}
	id, repoID := r.PathValue("id"), r.PathValue("repo_id")
	if !isUUID(id) || !isUUID(repoID) {
		fail(w, r, http.StatusNotFound, "pull request not found")
		return "", nil, mergePullRecord{}, false
	}
	repo, err := s.repositoryForView(r.Context(), repoID, user)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return "", nil, mergePullRecord{}, false
	}
	pull, found, err := s.readMergePull(r.Context(), repoID, id)
	if err != nil {
		fail(w, r, 500, "unable to read pull request")
		return "", nil, mergePullRecord{}, false
	}
	if !found {
		fail(w, r, 404, "pull request not found")
		return "", nil, mergePullRecord{}, false
	}
	allowed, err := s.hasRepositoryPermission(r.Context(), repo, user, permPushRepository)
	if err != nil {
		fail(w, r, 500, "unable to check repository permissions")
		return "", nil, mergePullRecord{}, false
	}
	if !allowed || !repo.PullsEnabled || repo.Archived || repo.ProvisioningState != "active" {
		fail(w, r, 403, "repository write access and an active repository are required to merge")
		return "", nil, mergePullRecord{}, false
	}
	return user, repo, pull, true
}

type mergeInspection struct {
	codeOwners                       codeOwnerEvidence
	codeOwnerCheck                   mergeChecklistItem
	source, target                   string
	sourceAttempted, targetAttempted bool
	status                           pullMergeResponse
	token, workspace                 string
	confirmed                        bool
}

func (s *Server) inspectPullMerge(ctx context.Context, user string, repo *repository, pull mergePullRecord) (mergeInspection, error) {
	var check mergeInspection
	switch pull.State {
	case "merged":
		check.status = mergedPull(pull.MergedRevision)
		return check, nil
	case "open":
	default:
		check.status = blockedMerge("Reopen this pull request before merging.")
		return check, nil
	}
	if s.remote == "" || s.lore == nil || repo.LoreRepositoryID == nil || !validLoreRemoteName(repo.LoreRemoteName) {
		check.status = blockedMerge("Web merges require a managed native Lore repository.")
		return check, nil
	}
	if !fullMergeHash(pull.BaseRevision, 64) || !fullMergeHash(pull.HeadRevision, 64) ||
		!fullMergeHash(pull.SourceBranchID, 32) || !fullMergeHash(pull.TargetBranchID, 32) ||
		strings.EqualFold(pull.SourceBranchID, pull.TargetBranchID) || strings.EqualFold(pull.BaseRevision, pull.HeadRevision) {
		check.status = blockedMerge("This pull request does not have distinct, verified native branch identities and revisions. Open a new pull request.")
		return check, nil
	}
	if pull.MergeRevision != "" && !fullMergeHash(pull.MergeRevision, 64) {
		return check, errors.New("invalid recorded candidate")
	}
	var err error
	check.workspace, err = s.repositoryWorkspace(ctx, repo)
	if err != nil {
		return check, err
	}
	check.token, err = s.accessToken(ctx, user)
	if err != nil {
		return check, err
	}
	target, err := s.actualMergeBranch(ctx, check.workspace, check.token, pull.TargetBranchID)
	check.target, check.targetAttempted = target, true
	if err != nil {
		return check, err
	}
	if pull.MergeRevision != "" && strings.EqualFold(target, pull.MergeRevision) {
		check.confirmed = true
		check.status = pendingMerge("Lore has the merge revision. Retry to finish updating this pull request.", pull.MergeRevision)
		return check, nil
	}
	if !strings.EqualFold(target, pull.BaseRevision) {
		if pull.MergeRevision != "" {
			check.confirmed = s.hasRemoteMergeHistory(ctx, check.workspace, check.token, pull)
			check.status = pendingMerge("The target advanced after the merge attempt. Retry to reconcile its native history.", pull.MergeRevision)
		} else {
			check.status = blockedMerge("The target has advanced. Open a pull request for the current revisions.")
		}
		return check, nil
	}
	source, err := s.actualMergeBranch(ctx, check.workspace, check.token, pull.SourceBranchID)
	check.source, check.sourceAttempted = source, true
	if err != nil {
		return check, err
	}
	if !strings.EqualFold(source, pull.HeadRevision) {
		check.status = blockedMerge("The source has advanced. Open a pull request for the current revisions.")
		if pull.MergeRevision == "" {
			resolution, err := s.isMirrorResolution(ctx, pull.ID)
			if err != nil {
				return check, err
			}
			if resolution {
				check.status = blockedMerge("The mirror resolution branch has new commits. Refresh the revisions to review those changes.")
				check.status.CanRefreshMirror = true
			} else if !strings.EqualFold(source, target) {
				check.status = blockedMerge("The source branch has new commits. Refresh the source revision to review them in this pull request.")
				check.status.CanRefreshSource = true
			}
		}
		return check, nil
	}
	if pull.Draft {
		check.status = blockedMerge("Mark this draft pull request ready for review before merging.")
		return check, nil
	}
	var changes, discussionsPassed bool
	var approved, required int
	if err := s.orm.WithContext(ctx).Raw("SELECT "+mergeBlockingReviews+", "+mergeApprovalCount+", "+mergeApprovalsRequired+", "+mergeDiscussionPolicy+
		" FROM pull_requests WHERE id = ?", s.instanceRequiresRefreshedSourceApproval(), s.instanceRequiresResolvedDiscussions(), pull.ID).Row().Scan(&changes, &approved, &required, &discussionsPassed); err != nil {
		return check, err
	}
	if changes {
		check.status = blockedMerge("A current repository participant requested changes.")
		return check, nil
	}
	required = max(required, s.instanceApprovalFloor())
	if approved < required {
		check.status = blockedMerge(fmt.Sprintf("Independent approvals required: %d of %d received.", approved, required))
		return check, nil
	}
	if !discussionsPassed {
		check.status = blockedMerge(unresolvedMergeDiscussionDetail)
		return check, nil
	}
	check.codeOwners, check.codeOwnerCheck = s.inspectCodeOwnerPolicy(ctx, user, repo.ID, pull)
	if check.codeOwnerCheck.Status != checkPassed {
		check.status = blockedMerge(check.codeOwnerCheck.Detail)
		return check, nil
	}

	external := s.revisionChecklistItem(ctx, repo.ID, pull.HeadRevision)
	if external.Status != checkPassed {
		check.status = blockedMerge(external.Detail)
		return check, nil
	}
	if pull.MergeRevision != "" {
		check.status = pendingMerge("A merge is prepared but not yet confirmed. Retry the same merge.", pull.MergeRevision)
	} else {
		check.status = pullMergeResponse{State: "ready"}
	}
	return check, nil
}

func (s *Server) pullMergeStatus(w http.ResponseWriter, r *http.Request) {
	user, repo, pull, ok := s.pullForMerge(w, r)
	if !ok {
		return
	}
	var status pullMergeResponse
	if r.Header.Get("X-SourceLab-Merge-Checklist") == "1" {
		status = s.inspectMergeChecklist(r.Context(), user, repo, pull)
	} else {
		check, err := s.inspectPullMerge(r.Context(), user, repo, pull)
		if err != nil {
			fail(w, r, 503, "unable to verify native Lore branches")
			return
		}
		status = check.status
	}
	if pull.State == "open" {
		retain, err := s.retainMergeSourceBranch(r.Context(), repo.ID)
		if err != nil {
			fail(w, r, 503, "unable to verify the source branch retention policy")
			return
		}
		status.RetainSourceBranch = retain
	}
	writeJSON(w, http.StatusOK, status)
}

type mergeRequestOptions struct {
	HeadRevision       string
	DeleteSourceBranch bool
}

func decodeMergeRequest(body io.Reader) (mergeRequestOptions, error) {
	if body == nil {
		return mergeRequestOptions{}, nil
	}
	dec := json.NewDecoder(body)
	var fields map[string]json.RawMessage
	err := dec.Decode(&fields)
	if errors.Is(err, io.EOF) {
		return mergeRequestOptions{}, nil
	}
	if err != nil || fields == nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		return mergeRequestOptions{}, errors.New("invalid merge request")
	}
	for key := range fields {
		if key != "head_revision" && key != "delete_source_branch" {
			return mergeRequestOptions{}, errors.New("invalid merge request")
		}
	}
	var out mergeRequestOptions
	if raw, ok := fields["head_revision"]; ok {
		if err := json.Unmarshal(raw, &out.HeadRevision); err != nil || !fullMergeHash(out.HeadRevision, 64) {
			return mergeRequestOptions{}, errors.New("head_revision must be the full 64-character Lore source revision")
		}
	}
	if raw, ok := fields["delete_source_branch"]; ok {
		var flag *bool
		if err := json.Unmarshal(raw, &flag); err != nil || flag == nil {
			return mergeRequestOptions{}, errors.New("delete_source_branch must be a boolean")
		}
		out.DeleteSourceBranch = *flag
	}
	return out, nil
}

func decodeExpectedMergeHead(body io.Reader) (string, error) {
	options, err := decodeMergeRequest(body)
	return options.HeadRevision, err
}

func (s *Server) deleteMergedSourceBranch(ctx context.Context, user string, repo *repository, pull mergePullRecord) (bool, string) {
	if failure := s.checkMergeSourceDeletion(ctx, user, repo); failure != nil {
		return false, failure.message
	}
	if !fullMergeHash(pull.SourceBranchID, 32) || !fullMergeHash(pull.HeadRevision, 64) {
		return false, "the source branch revision is unavailable"
	}
	if failure := s.archiveNativeBranch(ctx, user, repo, pull.SourceBranchID, pull.HeadRevision, func(ctx context.Context) *apiError {
		return s.checkMergeSourceRetention(ctx, repo.ID)
	}); failure != nil {
		return false, failure.message
	}
	return true, ""
}

func (s *Server) admitUnpinnedMerge(w http.ResponseWriter, r *http.Request, repoID string) bool {
	owner := "instance"
	if !instanceconfig.RequireMergeHeadRevision(s.configuration) {
		var scopes struct {
			RequireMergeHeadRevision bool
			TeamHeadRevision         bool
		}
		res := s.orm.WithContext(r.Context()).Raw(`SELECT `+mergeHeadRevisionColumns+` `+mergeHeadRevisionScopes, repoID).Scan(&scopes)
		if res.Error != nil || res.RowsAffected != 1 {
			fail(w, r, http.StatusInternalServerError, "unable to verify merge source revision policy")
			return false
		}
		switch {
		case scopes.TeamHeadRevision:
			owner = "team"
		case scopes.RequireMergeHeadRevision:
			owner = "repository"
		default:
			return true
		}
	}
	fail(w, r, http.StatusPreconditionRequired, "this "+owner+" requires head_revision; reload the pull request and send its exact source revision")
	return false
}

func (s *Server) mergePull(w http.ResponseWriter, r *http.Request) {
	user, repo, pull, ok := s.pullForMerge(w, r)
	if !ok {
		return
	}
	var body io.Reader
	if r.Body != nil {
		body = http.MaxBytesReader(w, r.Body, 256)
	}
	options, err := decodeMergeRequest(body)
	if err != nil {
		fail(w, r, http.StatusBadRequest, err.Error())
		return
	}
	expected, deleteSourceBranch := options.HeadRevision, options.DeleteSourceBranch
	// If a candidate may already have landed, establish its result before
	// checking the optional archive. Unconfirmed candidates still pass
	// the full publication gate below; confirmed merges remain successful.
	if deleteSourceBranch && pull.State != "merged" && pull.MergeRevision == "" {
		if failure := s.checkMergeSourceDeletion(r.Context(), user, repo); failure != nil {
			fail(w, r, failure.status, failure.message)
			return
		}
	}
	if expected == "" && !s.admitUnpinnedMerge(w, r, repo.ID) {
		return
	}
	isMirror, err := s.isMirrorResolution(r.Context(), pull.ID)
	if err != nil {
		fail(w, r, 500, "could not verify mirror resolution")
		return
	}
	ctx := r.Context()
	if !isMirror {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
	}
	select {
	case mergePreparation <- struct{}{}:
		defer func() { <-mergePreparation }()
	default:
		fail(w, r, 503, "another web merge is currently running")
		return
	}
	pull, found, err := s.readMergePull(ctx, repo.ID, pull.ID)
	if err != nil {
		fail(w, r, 500, "unable to read pull request")
		return
	}
	if !found {
		fail(w, r, 404, "pull request not found")
		return
	}
	// Use the freshly read row: the source may have been refreshed since
	// permission lookup or while this request waited for a merge slot. The
	// existing reservation/publication fences bind this same immutable pin.
	if expected != "" && !strings.EqualFold(expected, pull.HeadRevision) {
		fail(w, r, http.StatusConflict, "the reviewed source revision changed; reload the pull request and review its current changes")
		return
	}
	if s.mergeQueueWorker && !isMirror && pull.State != "merged" {
		j, err := s.fetchMergeJob(ctx, repo.ID, pull.ID)
		if err != nil {
			fail(w, r, 503, "merge job status unavailable")
			return
		}
		if (j != nil && mergeJobBlocksLegacy(j.State)) || (s.mergeQueueEnabled() && pull.MergeRevision == "") {
			writeJSON(w, http.StatusConflict, blockedMerge("Use the background merge job for this pull request."))
			return
		}
	}
	if pull.Draft {
		writeJSON(w, http.StatusConflict, blockedMerge("Mark this draft pull request ready for review before merging."))
		return
	}
	check, err := s.inspectPullMerge(ctx, user, repo, pull)
	if err != nil {
		fail(w, r, 503, "unable to verify native Lore branches")
		return
	}
	switch check.status.State {
	case "merged":
		if deleteSourceBranch {
			archiveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
			check.status.SourceBranchDeleted, check.status.SourceBranchDeleteError = s.deleteMergedSourceBranch(archiveCtx, user, repo, pull)
			cancel()
		}
		writeJSON(w, 200, check.status)
		return
	case "blocked":
		writeJSON(w, 409, check.status)
		return
	}
	if check.confirmed {
		s.finishPullMerge(w, r, user, repo, pull, isMirror, deleteSourceBranch)
		return
	}
	if pull.MergeRevision == "" {
		revision, dir, err := s.preparePullMerge(ctx, check.workspace, user, repo, pull, isMirror)
		if err != nil {
			reason := err.Error()
			if errors.Is(err, errNativeMergeConflict) {
				if isMirror {
					reason = "Resolve the conflict on the temporary Lore branch and push the fix, then refresh this resolution branch."
				}
			}
			writeJSON(w, 409, blockedMerge(reason))
			return
		}
		check.token, err = s.accessToken(ctx, user)
		if err != nil {
			_ = os.RemoveAll(dir)
			fail(w, r, 503, "native Lore credential unavailable")
			return
		}
		source, sourceErr := s.actualMergeBranch(ctx, check.workspace, check.token, pull.SourceBranchID)
		target, targetErr := s.actualMergeBranch(ctx, check.workspace, check.token, pull.TargetBranchID)
		if sourceErr != nil || targetErr != nil || !strings.EqualFold(source, pull.HeadRevision) ||
			!strings.EqualFold(target, pull.BaseRevision) {
			_ = os.RemoveAll(dir)
			writeJSON(w, http.StatusConflict, blockedMerge("The native branch heads changed or could not be verified. No push was attempted."))
			return
		}
		queueFence := ""
		if s.mergeQueueWorker {
			queueFence = " AND NOT EXISTS (SELECT 1 FROM web_merge_jobs w WHERE w.pull_id=pull_requests.id AND w.state IN ('queued','preparing','publishing','indeterminate','waiting_checks'))"
		}
		ownerSQL, ownerArgs := s.codeOwnerCondition(check.codeOwners)
		claimArgs := append([]any{revision, pull.ID, repo.ID, pull.BaseRevision, pull.HeadRevision, pull.SourceBranchID, pull.TargetBranchID, user}, s.instanceMergePolicyArgs()...)
		claimArgs = append(claimArgs, s.mergeDeleteBranchArgs(deleteSourceBranch, user)...)
		claimArgs = append(claimArgs, ownerArgs...)

		claim := s.orm.WithContext(ctx).Exec(`UPDATE pull_requests SET merge_revision = ?
			WHERE id = ? AND repository_id = ? AND state = 'open' AND draft=FALSE AND COALESCE(merge_revision,'') = ''
			AND base_revision = ? AND head_revision = ? AND source_branch_id = ? AND target_branch_id = ?
			AND `+mergeRepoPermission+" AND "+mergeReviewPolicy+" AND "+mergeDiscussionPolicy+" AND "+mergeRevisionPolicy+" AND "+mergeDeleteBranchPolicy+" AND "+ownerSQL+queueFence, claimArgs...)
		if claim.Error != nil {
			fail(w, r, 500, "unable to reserve the verified merge revision")
			return
		}
		if claim.RowsAffected != 1 {
			_ = os.RemoveAll(dir)
			writeJSON(w, 409, blockedMerge("Pull request permissions, readiness, reviews, or required checks changed. Check again before merging."))
			return
		}
		pull.MergeRevision = revision
	}

	dir := s.preparedMergePath(pull.ID, pull.MergeRevision, isMirror)
	if !s.validPreparedMerge(ctx, dir, repo, pull) {
		writeJSON(w, 409, pendingMerge("The prepared merge workspace is unavailable or invalid. No new push was attempted.", pull.MergeRevision))
		return
	}
	source, sourceErr := s.actualMergeBranch(ctx, check.workspace, check.token, pull.SourceBranchID)
	target, targetErr := s.actualMergeBranch(ctx, check.workspace, check.token, pull.TargetBranchID)
	if sourceErr != nil || targetErr != nil || !strings.EqualFold(source, pull.HeadRevision) || !strings.EqualFold(target, pull.BaseRevision) {
		writeJSON(w, 409, pendingMerge("The native branch heads changed or could not be verified. No new push was attempted.", pull.MergeRevision))
		return
	}
	check.token, err = s.accessToken(ctx, user)
	if err != nil {
		writeJSON(w, 503, pendingMerge("Native Lore credential unavailable. No push was attempted.", pull.MergeRevision))
		return
	}
	var allowed, discussionsPassed, revisionChecksPassed, codeOwnerPassed, deleteAllowed bool
	ownerSQL, ownerArgs := s.codeOwnerCondition(check.codeOwners)
	finalArgs := append([]any{user}, s.instanceMergePolicyArgs()...)
	finalArgs = append(finalArgs, ownerArgs...)
	finalArgs = append(finalArgs, s.mergeDeleteBranchArgs(deleteSourceBranch, user)...)
	finalArgs = append(finalArgs, pull.ID, repo.ID, pull.MergeRevision, pull.HeadRevision, pull.BaseRevision, pull.SourceBranchID, pull.TargetBranchID)
	// This statement is the final publication authorization. All policies,
	// including exact-pin checks, are evaluated in one DB snapshot. Nothing
	// mutable is read before initiating the push after authorization.
	err = s.orm.WithContext(ctx).Raw("SELECT "+mergeRepoPermission+" AND "+mergeReviewPolicy+", "+mergeDiscussionPolicy+", "+mergeRevisionPolicy+", "+ownerSQL+", "+mergeDeleteBranchPolicy+
		" FROM pull_requests WHERE id = ? AND repository_id = ? AND state = 'open' AND draft=FALSE AND merge_revision = ? AND head_revision = ? AND base_revision = ? AND source_branch_id = ? AND target_branch_id = ?",
		finalArgs...).Row().Scan(&allowed, &discussionsPassed, &revisionChecksPassed, &codeOwnerPassed, &deleteAllowed)
	if err != nil || !allowed {
		fail(w, r, 403, "repository access or reviews changed before the push")
		return
	}
	if !deleteAllowed {
		fail(w, r, 403, "source branch deletion is no longer allowed; retry without deleting the source branch")
		return
	}

	if !discussionsPassed {
		writeJSON(w, http.StatusConflict, blockedMerge(unresolvedMergeDiscussionDetail))
		return
	}
	if !codeOwnerPassed {
		writeJSON(w, http.StatusConflict, blockedMerge("Code Owner policy or approvals changed before publication. No push was attempted."))
		return
	}

	if !revisionChecksPassed {
		writeJSON(w, http.StatusConflict, blockedMerge("Required external checks no longer pass for this source revision. No push was attempted."))
		return
	}

	// Plain push lets the stock server compare-and-swap the target. The source
	// is immutable in this prepared commit; a racing source push is never included.
	_ = s.runMirrorTransfer(ctx, dir, check.token, "push", pull.TargetBranchID)
	check.token, err = s.accessToken(ctx, user)
	if err != nil {
		writeJSON(w, 503, pendingMerge("Could not confirm the native result. Retry to reconcile it safely.", pull.MergeRevision))
		return
	}
	target, err = s.actualMergeBranch(ctx, check.workspace, check.token, pull.TargetBranchID)
	if err != nil || (!strings.EqualFold(target, pull.MergeRevision) &&
		(strings.EqualFold(target, pull.BaseRevision) || !s.hasRemoteMergeHistory(ctx, check.workspace, check.token, pull))) {
		writeJSON(w, 409, pendingMerge("Lore did not confirm this exact merge revision. Retry to reconcile it safely.", pull.MergeRevision))
		return
	}
	s.finishPullMerge(w, r, user, repo, pull, isMirror, deleteSourceBranch)
}

func (s *Server) finishPullMerge(w http.ResponseWriter, r *http.Request, user string, repo *repository, pull mergePullRecord, isMirror, deleteSourceBranch bool) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
	defer cancel()
	now := nowTimestamp()
	result := s.orm.WithContext(ctx).Exec(`UPDATE pull_requests SET state = 'merged', merge_revision = NULL,
		merged_revision = ?, merged_at = ?, merged_by = ?, updated_at = ?
		WHERE id = ? AND repository_id = ? AND state = 'open' AND merge_revision = ?`,
		pull.MergeRevision, now, user, now, pull.ID, repo.ID, pull.MergeRevision)
	if result.Error != nil || result.RowsAffected != 1 {
		current, found, err := s.readMergePull(ctx, repo.ID, pull.ID)
		if err != nil || !found || current.State != "merged" || current.MergedRevision != pull.MergeRevision {
			writeJSON(w, 503, pendingMerge("Lore confirmed the merge but SourceLab still needs to record it. Retry safely.", pull.MergeRevision))
			return
		}
	}
	_ = os.RemoveAll(s.preparedMergePath(pull.ID, pull.MergeRevision, isMirror))
	response := mergedPull(pull.MergeRevision)
	if deleteSourceBranch {
		archiveCtx, archiveCancel := context.WithTimeout(context.WithoutCancel(r.Context()), 15*time.Second)
		response.SourceBranchDeleted, response.SourceBranchDeleteError = s.deleteMergedSourceBranch(archiveCtx, user, repo, pull)
		archiveCancel()
	}
	writeJSON(w, 200, response)
}

func (s *Server) mergeRoot(_ bool) string {
	// Prepared merges must survive a service restart and changes to the
	// optional peer manifest. Per-process mirror scratch is only for sync jobs.
	return filepath.Join(s.root, ".sourcelab-merges")
}

func (s *Server) preparedMergePath(pullID, revision string, isMirror bool) string {
	name := pullID + "-" + revision
	stable := filepath.Join(s.mergeRoot(isMirror), name)
	if _, err := os.Lstat(stable); os.IsNotExist(err) && isMirror {
		// A previously prepared merge from #55 may still be under the
		// operator workspace. Preserve its safe-retry ability on upgrades.
		if manifest := s.currentMirrorManifest(); manifest != nil {
			older := filepath.Join(manifest.WorkspaceRoot, "prepared-resolutions", name)
			if _, err := os.Lstat(older); err == nil {
				return older
			}
		}
	}
	return stable
}
