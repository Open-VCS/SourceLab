package instanceconfig

import "time"

const (
	TeamInvitationLifetimeKey        = "teams.invitation_lifetime_hours"
	defaultTeamInvitationHours int64 = 7 * 24
)

// TeamInvitationLifetime supplies the live expiry budget for newly sent invitations.
func (m *Manager) TeamInvitationLifetime() time.Duration {
	hours := defaultTeamInvitationHours
	if m != nil {
		hours = m.Value(TeamInvitationLifetimeKey).(int64)
	}
	return time.Duration(hours) * time.Hour
}
