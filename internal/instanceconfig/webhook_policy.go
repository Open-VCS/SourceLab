package instanceconfig

// WebhookDeliveryPaused is a live admission control for outbound deliveries.
func WebhookDeliveryPaused(manager *Manager) bool {
	return WebhookDeliveryPauseReason(manager) != ""
}

// WebhookDeliveryPauseReason returns the running policy used at dispatch, not
// the health of a receiver or the eligibility of a particular endpoint.
func WebhookDeliveryPauseReason(manager *Manager) string {
	if manager.ReadOnlyMode() {
		return "instance_read_only"
	}
	if boolSettingDisabled(manager, WebhookDeliveryEnabledKey) {
		return "instance_policy"
	}
	return ""
}
