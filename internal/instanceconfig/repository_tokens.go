package instanceconfig

const (
	RepositoryTokenMaxDaysKey           = "authentication.repository_token_max_days"
	DefaultRepositoryTokenMaxDays int64 = 365
)

// RepositoryTokenMaxDays limits new repository-scoped Lore tokens; it does not
// modify the persisted expiry of an already issued token.
func (m *Manager) RepositoryTokenMaxDays() int64 {
	if m != nil {
		if days, ok := m.Value(RepositoryTokenMaxDaysKey).(int64); ok {
			return days
		}
	}
	return DefaultRepositoryTokenMaxDays
}
