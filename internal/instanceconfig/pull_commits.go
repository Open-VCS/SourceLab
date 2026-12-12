package instanceconfig

const (
	PullMaxCommitsKey  = "repositories.pull_max_commits"
	MaxPullCommitLimit = 1000
)

// PullMaxCommits reads the latest live value without taking a config writer
// lock, including when pull request admission holds a database transaction.
func (m *Manager) PullMaxCommits() int64 {
	if m == nil {
		return 0
	}
	limit, _ := m.Value(PullMaxCommitsKey).(int64)
	return limit
}
