package instanceconfig

// CIRunnerClaimsPaused reports live admission policy, not the fate of
// previously assigned work.
func CIRunnerClaimsPaused(manager *Manager) bool {
	return manager.ReadOnlyMode() || boolSettingDisabled(manager, CIRunnerClaimsEnabledKey)
}

func boolSettingDisabled(manager *Manager, key string) bool {
	if manager == nil {
		return false
	}
	enabled, ok := manager.Value(key).(bool)
	return ok && !enabled
}
