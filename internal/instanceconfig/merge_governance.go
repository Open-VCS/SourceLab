package instanceconfig

import "github.com/Open-VCS/SourceLab/internal/revisionstatus"

const (
	MinimumWebMergeApprovalsKey = "repositories.minimum_web_merge_approvals"
	MaxWebMergeApprovals        = 20
)

// MinimumWebMergeApprovals reads the current instance floor, which may be
// set by TOML or an environment override. Older embedded callers without a
// manager retain the default.
func MinimumWebMergeApprovals(manager *Manager) int {
	if manager == nil {
		return 0
	}
	return int(manager.Value(MinimumWebMergeApprovalsKey).(int64))
}

// RequireMergeHeadRevision reads the currently enforced instance policy.
func RequireMergeHeadRevision(manager *Manager) bool {
	return manager != nil && manager.Value(RequireMergeHeadRevisionKey) == true
}

const RetainMergeSourceBranchKey = "repositories.retain_merge_source_branch"

func RetainMergeSourceBranch(manager *Manager) bool {
	return manager != nil && manager.Value(RetainMergeSourceBranchKey) == true
}

const RequireResolvedMergeThreadsKey = "repositories.require_resolved_merge_threads"

func RequireResolvedMergeThreads(manager *Manager) bool {
	return manager != nil && manager.Value(RequireResolvedMergeThreadsKey) == true
}

const RequireRefreshedSourceApprovalKey = "repositories.require_refreshed_source_approval"

func RequireRefreshedSourceApproval(manager *Manager) bool {
	return manager != nil && manager.Value(RequireRefreshedSourceApprovalKey) == true
}

const RequiredWebMergeChecksKey = "repositories.required_web_merge_checks"

func RequiredWebMergeChecks(manager *Manager) []string {
	if manager == nil {
		return nil
	}
	contexts, _ := manager.Value(RequiredWebMergeChecksKey).([]string)
	return contexts
}

func validateRequiredWebMergeChecks(value any) error {
	return revisionstatus.ValidateRequiredContexts(value.([]string))
}

const RequireCodeOwnerApprovalKey = "repositories.require_code_owner_approval"

func RequireCodeOwnerApproval(manager *Manager) bool {
	return manager != nil && manager.Value(RequireCodeOwnerApprovalKey) == true
}
