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
