package store

// TeamInvitation is an identity-bound, pending entry. No reusable
// bearer link or email address is stored. Resolved entries are removed.
type TeamInvitation struct {
	ID                   string `gorm:"type:varchar(36);primaryKey"`
	TeamID               string `gorm:"type:varchar(36);not null;uniqueIndex:idx_team_invite_recipient,priority:1"`
	RecipientID          string `gorm:"type:varchar(36);not null;uniqueIndex:idx_team_invite_recipient,priority:2;index"`
	InviterMembershipID  string `gorm:"type:varchar(36);not null;index"`
	ExistingMembershipID string `gorm:"type:varchar(36);not null;default:'';index"`
	Role                 string `gorm:"type:varchar(16);not null"`
	AccessGroupID        string `gorm:"type:varchar(36);not null;default:''"`
	AccessGroupScope     string `gorm:"type:varchar(64);not null;default:''"`
	ExpiresAt            int64  `gorm:"not null;index"`
}

func (TeamInvitation) TableName() string { return "team_invitations" }
