package instanceconfig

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
