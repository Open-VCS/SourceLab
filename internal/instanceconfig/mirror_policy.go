package instanceconfig

// ManagedMirrorsPaused reports the current admission policy. It does not
// describe an individual mapping or prove that already running work ended.
func ManagedMirrorsPaused(manager *Manager) bool {
	if manager == nil {
		return false
	}
	enabled, ok := manager.Value(ManagedMirrorsEnabledKey).(bool)
	return ok && !enabled
}
