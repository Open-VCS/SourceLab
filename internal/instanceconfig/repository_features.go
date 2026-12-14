package instanceconfig

const DefaultRepositoryIssuesEnabledKey = "repositories.default_issues_enabled"

// DefaultRepositoryIssuesEnabled is a creation default, not a restriction on
// changing an existing repository's issue settings.
func (m *Manager) DefaultRepositoryIssuesEnabled() bool {
	if m != nil {
		if enabled, ok := m.Value(DefaultRepositoryIssuesEnabledKey).(bool); ok {
			return enabled
		}
	}
	return true
}

const AllowManagedRepositoryDeletionKey = "repositories.allow_managed_deletion"

// AllowManagedRepositoryDeletion applies at SourceLab's delete endpoint only.
func (m *Manager) AllowManagedRepositoryDeletion() bool {
	if m != nil {
		if enabled, ok := m.Value(AllowManagedRepositoryDeletionKey).(bool); ok {
			return enabled
		}
	}
	return true
}

const AllowNewIssuesKey = "repositories.allow_new_issues"

// NewIssueRestriction reports only the administrator's instance-wide intake
// policy. Repository visibility, feature state and actor permissions still apply.
func (m *Manager) NewIssueRestriction() string {
	if m != nil && m.Value(AllowNewIssuesKey) == false {
		return "An instance administrator has paused new issues. Existing issues remain available."
	}
	return ""
}
