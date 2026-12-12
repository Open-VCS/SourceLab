package instanceconfig

import "time"

const (
	TeamInvitationLifetimeKey                = "teams.invitation_lifetime_hours"
	RegistrationInvitationLifetimeKey        = "authentication.registration_invitation_lifetime_hours"
	defaultTeamInvitationHours         int64 = 7 * 24
	defaultRegistrationInvitationHours int64 = 24
	maxInvitationLifetimeHours               = 30 * 24
)

// TeamInvitationLifetime supplies the live expiry budget for new membership invitations.
func (m *Manager) TeamInvitationLifetime() time.Duration {
	return m.invitationLifetime(TeamInvitationLifetimeKey, defaultTeamInvitationHours)
}

// RegistrationInvitationLifetime supplies the live expiry budget for new account invitations.
func (m *Manager) RegistrationInvitationLifetime() time.Duration {
	return m.invitationLifetime(RegistrationInvitationLifetimeKey, defaultRegistrationInvitationHours)
}

func (m *Manager) invitationLifetime(key string, fallback int64) time.Duration {
	if m != nil {
		if hours, ok := m.Value(key).(int64); ok {
			return time.Duration(hours) * time.Hour
		}
	}
	return time.Duration(fallback) * time.Hour
}
