package instanceconfig

const ReadOnlyModeKey = "instance.read_only"

// ReadOnlyMode returns the running value, not the pending saved value.
// Enabling or disabling the mode requires an application restart.
func (m *Manager) ReadOnlyMode() bool {
	return m != nil && m.Value(ReadOnlyModeKey) == true
}
