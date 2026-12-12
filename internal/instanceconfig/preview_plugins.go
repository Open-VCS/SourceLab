package instanceconfig

import "github.com/Open-VCS/VersionLab/internal/previewplugins"

// Generate the live operator settings from the bundled preview registry so the
// runtime gates, environment overrides, and examples use the same identifiers.
func previewPluginSettings() []Setting {
	plugins := previewplugins.All()
	settings := make([]Setting, 0, len(plugins))
	for _, plugin := range plugins {
		settings = append(settings, Setting{
			Key: plugin.SettingKey(), Label: plugin.Name, Description: plugin.Description,
			Default: false, Editable: true, Env: []string{plugin.EnvironmentVariable()},
		})
	}
	return settings
}

// PreviewPluginEnabled reads the effective live configuration, including an
// environment override. Unknown or unconfigured plugins stay disabled.
func PreviewPluginEnabled(manager *Manager, id previewplugins.ID) bool {
	descriptor, ok := previewplugins.Lookup(id)
	if !ok || manager == nil {
		return false
	}
	value, _ := manager.Value(descriptor.SettingKey()).(bool)
	return value
}
