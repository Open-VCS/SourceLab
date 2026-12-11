package instanceconfig

// LoreDeviceApprovalAllowed governs new device approvals only. The zero
// configuration path (embedded callers) keeps the default-enabled behavior.
func (m *Manager) LoreDeviceApprovalAllowed() bool {
	if m != nil {
		if value, ok := m.Value(AllowLoreDeviceApprovalKey).(bool); ok {
			return value
		}
	}
	return DefaultValue(AllowLoreDeviceApprovalKey) == true
}
