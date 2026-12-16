package repoapi

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type mergeChecklistItem struct {
	Key    string `json:"key"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

const (
	checkPassed      = "passed"
	checkFailed      = "failed"
	checkUnavailable = "unavailable"
	checkNotChecked  = "not_checked"
	checkPending     = "pending"
)

func mergeCheck(key, status, detail string) mergeChecklistItem {
	return mergeChecklistItem{Key: key, Status: status, Detail: detail}
}

// inspectMergeChecklist is used by read-only GET only. The existing inspector
// remains authoritative for the overall action and all merge/push paths.
func (s *Server) inspectMergeChecklist(ctx context.Context, user string, repo *repository, pull mergePullRecord) pullMergeResponse {
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	summary, err := s.inspectPullMerge(ctx, user, repo, pull)
	status := summary.status
	if err != nil {
		status = blockedMerge("Some merge checks could not be verified. Check again before merging.")
	}

	pullCheck := mergeCheck("pull_state", checkPassed, "The pull request is open.")
	sourceCheck := mergeCheck("source_revision", checkNotChecked, "The current source was not checked.")
	targetCheck := mergeCheck("target_revision", checkNotChecked, "The current target was not checked.")
	approvals := mergeCheck("approvals", checkNotChecked, "The approval rule was not checked.")
	discussions := mergeCheck("review_discussions", checkNotChecked, "Discussions were not checked.")
	changeRequests := mergeCheck("change_requests", checkNotChecked, "Change requests were not checked.")
	previous := mergeCheck("previous_attempt", checkPassed, "No merge attempt is awaiting confirmation.")
	conflicts := mergeCheck("native_conflicts", checkNotChecked, "Lore checks file conflicts when preparing the merge, not during this check.")

	// Query the same approval and change-request rules used by merge. A
	// renamed or unavailable policy never becomes a successful check. The
	// pull row supplies draft if that additive column exists in this build.
	// SELECT is restricted to this already-authorised PR and exact observed
	// state/pins; no row data is exposed except the checklist fields below.
	var policy struct {
		Draft, Changes, DiscussionsRequired, DiscussionsUnresolved bool
		Approved, Required                                         int
	}
	recorded := s.orm.WithContext(ctx).Raw("SELECT pull_requests.*, "+mergeBlockingReviews+" AS changes, "+
		mergeApprovalCount+" AS approved, "+mergeApprovalsRequired+" AS required, "+mergeRequiresResolvedDiscussions+" AS discussions_required, "+mergeUnresolvedDiscussions+" AS discussions_unresolved FROM pull_requests "+
		"WHERE id = ? AND repository_id = ? AND state = ? AND COALESCE(base_revision,'') = ? "+
		"AND COALESCE(head_revision,'') = ? AND COALESCE(merge_revision,'') = ?",
		s.instanceRequiresRefreshedSourceApproval(), s.instanceRequiresResolvedDiscussions(), pull.ID, repo.ID, pull.State, pull.BaseRevision, pull.HeadRevision, pull.MergeRevision).Scan(&policy)
	known := recorded.Error == nil && recorded.RowsAffected == 1
	policy.Required = max(policy.Required, s.instanceApprovalFloor())

	switch {
	case pull.State == "merged":
		pullCheck = mergeCheck("pull_state", checkPassed, "The pull request is recorded as merged.")
		previous = mergeCheck("previous_attempt", checkPassed, "The merge result was recorded.")
	case pull.State != "open":
		pullCheck = mergeCheck("pull_state", checkFailed, "Reopen the pull request before merging.")
	case !known:
		pullCheck = mergeCheck("pull_state", checkUnavailable, "The pull request or review rules could not be read again.")
		approvals = mergeCheck("approvals", checkUnavailable, "The approval rule could not be verified.")
		discussions = mergeCheck("review_discussions", checkUnavailable, "Discussion requirements could not be verified.")
		changeRequests = mergeCheck("change_requests", checkUnavailable, "Change requests could not be verified.")
		if status.State == "ready" {
			status = blockedMerge("Pull request state or review rules could not be verified again.")
		}
	default:
		switch {
		case summary.confirmed:
			discussions = mergeCheck("review_discussions", checkNotChecked, "Discussion requirements do not affect an already accepted merge.")
		case !policy.DiscussionsRequired:
			discussions = mergeCheck("review_discussions", checkPassed, "Resolving all discussions is not required.")
		case !policy.DiscussionsUnresolved:
			discussions = mergeCheck("review_discussions", checkPassed, "All inline review discussions are resolved.")
		default:
			discussions = mergeCheck("review_discussions", checkFailed, unresolvedMergeDiscussionDetail)
			if status.State == "ready" || status.State == "pending" && !summary.confirmed && strings.EqualFold(summary.target, pull.BaseRevision) {
				status = blockedMerge(discussions.Detail)
			}
		}
		if policy.Draft {
			pullCheck = mergeCheck("pull_state", checkFailed, "Mark this draft ready for review before merging.")
			if status.State == "ready" {
				status = blockedMerge(pullCheck.Detail)
			}
		}
		approvalDetail := fmt.Sprintf("%d of %d required independent approvals.", policy.Approved, policy.Required)
		if policy.Approved < policy.Required {
			approvals = mergeCheck("approvals", checkFailed, approvalDetail)
			if status.State == "ready" {
				status = blockedMerge(approvalDetail)
			}
		} else {
			approvals = mergeCheck("approvals", checkPassed, approvalDetail)
		}
		if policy.Changes {
			changeRequests = mergeCheck("change_requests", checkFailed, "A current repository participant requested changes.")
			if status.State == "ready" {
				status = blockedMerge(changeRequests.Detail)
			}
		} else {
			changeRequests = mergeCheck("change_requests", checkPassed, "No active request for changes.")
		}
	}

	if pull.MergeRevision != "" && pull.State != "merged" {
		switch {
		case !fullMergeHash(pull.MergeRevision, 64):
			previous = mergeCheck("previous_attempt", checkUnavailable, "The stored merge candidate could not be verified.")
		case summary.confirmed:
			previous = mergeCheck("previous_attempt", checkPending, "Lore contains the recorded merge. SourceLab still needs to record the result.")
		default:
			previous = mergeCheck("previous_attempt", checkPending, "A recorded merge attempt requires confirmation. Resume it rather than starting another merge.")
		}
	}

	if pull.State == "open" {
		// The original inspection deliberately stops at the first target
		// problem. Use its authenticated workspace/credential to check the
		// source independently, never repeat an attempted read.
		managed := s.remote != "" && s.lore != nil && repo.LoreRepositoryID != nil && validLoreRemoteName(repo.LoreRemoteName)
		distinct := !strings.EqualFold(pull.SourceBranchID, pull.TargetBranchID) && !strings.EqualFold(pull.HeadRevision, pull.BaseRevision)
		if managed && distinct && summary.workspace != "" && !summary.sourceAttempted && fullMergeHash(pull.SourceBranchID, 32) {
			// If the initial credential acquisition failed, don't invoke an
			// unauthenticated fallback against an authenticated remote.
			if summary.targetAttempted {
				summary.source, _ = s.actualMergeBranch(ctx, summary.workspace, summary.token, pull.SourceBranchID)
			}
		}
		sourceCheck = nativeMergeChecklistItem("source_revision", pull.SourceBranchID, pull.HeadRevision, summary.source, managed, distinct)
		targetCheck = nativeMergeChecklistItem("target_revision", pull.TargetBranchID, pull.BaseRevision, summary.target, managed, distinct)
	}
	external := mergeCheck("required_revision_checks", checkNotChecked, "External checks do not affect an already accepted merge.")
	if pull.State == "open" && !summary.confirmed {
		external = s.revisionChecklistItem(ctx, repo.ID, pull.HeadRevision)
		if external.Status != checkPassed && (status.State == "ready" || status.State == "pending" && strings.EqualFold(summary.target, pull.BaseRevision)) {
			status = blockedMerge(external.Detail)
		}
	}

	owners := summary.codeOwnerCheck
	if owners.Key == "" {
		owners = mergeCheck("code_owner_approval", checkNotChecked, "Code Owner approvals were not checked.")
	}
	if pull.MergeRevision == "" && status.State == "blocked" && external.Status == checkPending && s.mergeQueueEnabled() &&
		pullCheck.Status == checkPassed && sourceCheck.Status == checkPassed && targetCheck.Status == checkPassed &&
		approvals.Status == checkPassed && changeRequests.Status == checkPassed && discussions.Status == checkPassed && owners.Status == checkPassed {
		mirror, err := s.isMirrorResolution(ctx, pull.ID)
		status.CanWaitForRequiredChecks = err == nil && !mirror
	}
	status.Checks = []mergeChecklistItem{pullCheck, sourceCheck, targetCheck, approvals, changeRequests, discussions, external, owners, previous, conflicts}
	return status
}

func nativeMergeChecklistItem(key, branch, pinned, actual string, managed, distinct bool) mergeChecklistItem {
	switch {
	case !fullMergeHash(pinned, 64) || !fullMergeHash(branch, 32):
		return mergeCheck(key, checkFailed, "No verified branch and revision were pinned. Open a pull request with native revisions.")
	case !distinct:
		return mergeCheck(key, checkFailed, "The source and target must have distinct pinned revisions and branches.")
	case !managed:
		return mergeCheck(key, checkUnavailable, "This repository has no managed native Lore endpoint.")
	case actual == "":
		return mergeCheck(key, checkUnavailable, "Lore did not provide a current branch revision. The branch may be archived or unavailable.")
	case !strings.EqualFold(actual, pinned):
		return mergeCheck(key, checkFailed, "The current branch revision differs from the reviewed pin.")
	default:
		return mergeCheck(key, checkPassed, "The current branch is still at the reviewed revision.")
	}
}
