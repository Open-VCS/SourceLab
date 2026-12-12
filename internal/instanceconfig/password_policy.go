package instanceconfig

const (
	MinimumPasswordLengthKey           = "authentication.minimum_password_length"
	DefaultMinimumPasswordLength int64 = 12
	minimumAllowedPasswordLength int64 = 8
	maximumAllowedPasswordLength int64 = 128
)

func minimumPasswordLengthSetting() Setting {
	return Setting{
		Key: MinimumPasswordLengthKey, Label: "Minimum local password length",
		Description: "Minimum Unicode characters for new local passwords on registration, administrator provisioning, password changes, and operator resets. Existing passwords, passkeys, external sign-in, and native Lore credentials are unaffected.",
		Constraints: "8–128 characters. New passwords must also be at most 1024 UTF-8 bytes.",
		Default:     DefaultMinimumPasswordLength, Env: []string{"VERSIONLAB_MINIMUM_PASSWORD_LENGTH"},
		Editable: true, Validate: integerRange(minimumAllowedPasswordLength, maximumAllowedPasswordLength),
	}
}

// MinimumPasswordLength is readable without locking the configuration writer.
func (m *Manager) MinimumPasswordLength() int64 {
	if m != nil {
		if value, ok := m.Value(MinimumPasswordLengthKey).(int64); ok &&
			value >= minimumAllowedPasswordLength && value <= maximumAllowedPasswordLength {
			return value
		}
	}
	return DefaultMinimumPasswordLength
}
