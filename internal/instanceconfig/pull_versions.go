package instanceconfig

const (
	PullMaxComparisonVersionsKey  = "repositories.pull_max_diff_versions"
	MaxPullComparisonVersionLimit = 100000
)

// PullMaxComparisonVersions reads the live snapshot without acquiring the
// configuration writer lock, so refresh can call it in its DB transaction.
func (m *Manager) PullMaxComparisonVersions() int64 {
	if m == nil {
		return 0
	}
	limit, _ := m.Value(PullMaxComparisonVersionsKey).(int64)
	return limit
}
