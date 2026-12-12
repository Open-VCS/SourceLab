package instanceconfig

import "time"

const (
	LoreDeviceCredentialLifetimeKey        = "authentication.lore_device_credential_lifetime_hours"
	DefaultLoreDeviceCredentialHours int64 = 24
)

func loreDeviceCredentialLifetimeSetting() Setting {
	return Setting{
		Key: LoreDeviceCredentialLifetimeKey, Label: "Lore device credential lifetime",
		Description: "How long a new native Lore credential lasts after the browser-approved request is redeemed. Applies to both gRPC and OIDC sign-in. Shorter lifetimes can require more frequent sign-in. Previously issued credentials, pending approval windows, personal and repository tokens, and web sessions are unchanged.",
		Constraints: "1–168 hours (up to seven days).", Default: DefaultLoreDeviceCredentialHours,
		Env: []string{"VERSIONLAB_LORE_DEVICE_CREDENTIAL_LIFETIME_HOURS"}, Editable: true, Validate: integerRange(1, 168),
	}
}

func (m *Manager) LoreDeviceCredentialLifetime() time.Duration {
	if m != nil {
		if hours, ok := m.Value(LoreDeviceCredentialLifetimeKey).(int64); ok {
			return time.Duration(hours) * time.Hour
		}
	}
	return time.Duration(DefaultLoreDeviceCredentialHours) * time.Hour
}
