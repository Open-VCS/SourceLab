package instanceconfig

import (
	"errors"
	"net"
	"strconv"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/instancemail"
)

const (
	smtpAddressKey               = "smtp.address"
	smtpTLSKey                   = "smtp.tls"
	smtpFromKey                  = "smtp.from"
	smtpUserKey                  = "smtp.username"
	smtpPasswordKey              = "smtp.password"
	smtpCAKey                    = "smtp.ca_file"
	EmailVerificationEnabledKey  = "smtp.email_verification_enabled"
	EmailNotificationsEnabledKey = "smtp.email_notifications_enabled"
)

func smtpSettings() []Setting {
	const relayReason = "Manage trusted mail relay destinations and sender identities in sourcelab.toml or the deployment environment."
	return []Setting{
		{Key: smtpAddressKey, Label: "SMTP relay address", Description: "Trusted SMTP submission relay. An empty address disables SMTP delivery. Configuring a relay does not send mail automatically.", Constraints: "Host:port, or empty. Bracket IPv6 addresses.", Default: "", Env: []string{"SOURCELAB_SMTP_ADDRESS"}, DeploymentReason: relayReason, Validate: validateSMTPAddress},
		{Key: smtpTLSKey, Label: "SMTP TLS mode", Description: "Require verified STARTTLS (usually port 587), or start with implicit TLS (usually port 465). Plaintext delivery is never allowed.", Default: instancemail.ModeSTARTTLS, Env: []string{"SOURCELAB_SMTP_TLS"}, DeploymentReason: relayReason, Validate: oneOf(instancemail.ModeSTARTTLS, instancemail.ModeImplicitTLS), Choices: []string{instancemail.ModeSTARTTLS, instancemail.ModeImplicitTLS}},
		{Key: smtpFromKey, Label: "SMTP sender", Description: "Mailbox the relay permits SourceLab to send from.", Constraints: "A single bare ASCII email address, or empty when disabled.", Default: "", Env: []string{"SOURCELAB_SMTP_FROM"}, DeploymentReason: relayReason, Validate: validateSMTPFrom},
		{Key: smtpUserKey, Label: "SMTP username", Description: "Relay login when using SMTP AUTH PLAIN over verified TLS. Leave both username and password empty for an operator-trusted relay that does not require login.", Default: "", Env: []string{"SOURCELAB_SMTP_USERNAME"}, Sensitive: true, Validate: validateSMTPCredential},
		{Key: smtpPasswordKey, Label: "SMTP password", Description: "Relay password. Use a read-only mounted secret in preference to inline TOML.", Default: "", Env: []string{"SOURCELAB_SMTP_PASSWORD"}, Sensitive: true, SecretFileKey: "smtp.password_file", Validate: validateSMTPCredential},
		{Key: "smtp.password_file", Label: "SMTP password secret file", Description: "Optional file supplying the relay password. Reload configuration after secret rotation.", Default: "", Env: []string{"SOURCELAB_SMTP_SECRET_PATH"}, Sensitive: true},
		{Key: EmailVerificationEnabledKey, Label: "Allow email verification", Description: "Signed-in users can request a code to verify their current login email over the configured SMTP relay. This does not change sign-in or enable notification emails.", Default: false, Env: []string{"SOURCELAB_SMTP_EMAIL_VERIFICATION_ENABLED"}, DeploymentReason: "The deployment operator controls whether accounts can request verification mail through the trusted SMTP relay. Set this in sourcelab.toml or the deployment environment."},
		{Key: EmailNotificationsEnabledKey, Label: "Allow watched issue email", Description: "Allow verified accounts to opt in to email about new issues on watched repositories. Enable separately from mailbox verification. No accounts subscribe automatically.", Default: false, Env: []string{"SOURCELAB_SMTP_EMAIL_NOTIFICATIONS_ENABLED"}, DeploymentReason: "The deployment operator controls automatic delivery through the trusted SMTP relay. Set this in sourcelab.toml or the deployment environment."},
		{Key: smtpCAKey, Label: "SMTP CA bundle", Description: "Optional PEM trust bundle for the relay only, replacing system trust for SMTP. Empty uses the system's certificate authorities. SourceLab still checks the relay's hostname.", Default: "", Env: []string{"SOURCELAB_SMTP_CA_FILE"}, Sensitive: true},
	}
}

func validateSMTPAddress(v any) error {
	address := v.(string)
	if address == "" {
		return nil
	}
	host, port, err := net.SplitHostPort(address)
	p, portErr := strconv.ParseUint(port, 10, 16)
	if len(address) > 261 || err != nil || portErr != nil || p == 0 || validateBindHost(host) != nil || host == "" {
		return errors.New("must be a DNS hostname or IP with a port from 1 to 65535")
	}
	return nil
}

func validateSMTPFrom(v any) error {
	if from := v.(string); from != "" {
		return instancemail.ValidateMailbox(from)
	}
	return nil
}

func validateSMTPCredential(v any) error {
	if value := v.(string); len(value) > 4096 || strings.ContainsAny(value, "\x00\r\n") {
		return errors.New("SMTP credentials must be at most 4096 bytes without control separators")
	}
	return nil
}

func (m *Manager) SMTPSettings() instancemail.Settings {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return smtpSettingsFrom(m.running)
}

func smtpSettingsFrom(values map[string]any) instancemail.Settings {
	str := func(key string) string { result, _ := values[key].(string); return result }
	return instancemail.Settings{
		Address: str(smtpAddressKey), TLSMode: str(smtpTLSKey), From: str(smtpFromKey),
		User: str(smtpUserKey), Secret: str(smtpPasswordKey), CAFile: str(smtpCAKey),
	}
}

func validateSMTP(values map[string]any) error {
	settings := smtpSettingsFrom(values)
	if settings.Address == "" {
		return nil
	}
	if settings.From == "" {
		return errors.New("smtp.from is required with smtp.address")
	}
	if (settings.User == "") != (settings.Secret == "") {
		return errors.New("smtp.username and smtp.password must either both be configured or both be empty")
	}
	return nil
}
