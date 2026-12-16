package instanceconfig

const UserOwnedRepositoryLimitKey = "repositories.user_owned_limit"
const MaxUserOwnedRepositoryLimit = 100000

const TeamRepositoryLimitKey = "repositories.team_limit"
const MaxTeamRepositoryLimit = 100000

func TeamRepositoryLimit(manager *Manager) int64 {
	if manager == nil {
		return 0
	}
	limit, _ := manager.Value(TeamRepositoryLimitKey).(int64)
	return limit
}

// UserOwnedRepositoryLimit returns the current limit; nil keeps embedded
// deployments at the schema default (unlimited).
func UserOwnedRepositoryLimit(manager *Manager) int64 {
	if manager == nil {
		return 0
	}
	limit, _ := manager.Value(UserOwnedRepositoryLimitKey).(int64)
	return limit
}
