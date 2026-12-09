package store

// OrganisationInvitation is an identity-bound, pending entry. No reusable
// bearer link or email address is stored. Resolved entries are removed.
type OrganisationInvitation struct {
	ID                   string `gorm:"type:varchar(36);primaryKey"`
	OrganisationID       string `gorm:"type:varchar(36);not null;uniqueIndex:idx_org_invite_recipient,priority:1"`
	RecipientID          string `gorm:"type:varchar(36);not null;uniqueIndex:idx_org_invite_recipient,priority:2;index"`
	InviterMembershipID  string `gorm:"type:varchar(36);not null;index"`
	ExistingMembershipID string `gorm:"type:varchar(36);not null;default:'';index"`
	Role                 string `gorm:"type:varchar(16);not null"`
	TeamID               string `gorm:"type:varchar(36);not null;default:''"`
	TeamScope            string `gorm:"type:varchar(64);not null;default:''"`
	ExpiresAt            int64  `gorm:"not null;index"`
}

func (OrganisationInvitation) TableName() string { return "organisation_invitations" }
