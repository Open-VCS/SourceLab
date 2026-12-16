package instanceconfig

// WebhookDeliveryPaused is a live admission control for outbound deliveries.
func WebhookDeliveryPaused(manager *Manager) bool {
	return manager.ReadOnlyMode() || boolSettingDisabled(manager, WebhookDeliveryEnabledKey)
}
