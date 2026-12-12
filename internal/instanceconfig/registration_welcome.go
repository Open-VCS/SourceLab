package instanceconfig

import "strings"

const RegistrationWelcomeMarkdownKey = "authentication.registration_welcome_markdown"

func registrationWelcomeSetting() Setting {
	return Setting{
		Key: RegistrationWelcomeMarkdownKey, Label: "Registration welcome message",
		Description: "Public Markdown shown on the registration page when public or invitation-only registration is open. Leave empty to hide it. Do not include secrets or private instructions.",
		Constraints: "Up to 16 KiB of valid UTF-8 Markdown.", Default: "",
		Env: []string{"VERSIONLAB_REGISTRATION_WELCOME_MARKDOWN"}, Editable: true, Validate: validatePublicMarkdown,
	}
}

func (m *Manager) RegistrationWelcome() string {
	if m == nil {
		return ""
	}
	value, _ := m.Value(RegistrationWelcomeMarkdownKey).(string)
	if strings.TrimSpace(value) == "" {
		return ""
	}
	return value
}
