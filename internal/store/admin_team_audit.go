package store

// AdminTeamAudit records instance-level team management without recording names,
// contact details, or any repository content.
type AdminTeamAudit struct {
	ID            string `gorm:"type:varchar(36);primaryKey"`
	ActorID       string `gorm:"type:varchar(36);not null"`
	TeamID        string `gorm:"type:varchar(36);not null;index"`
	AccessGroupID string `gorm:"type:varchar(36);not null;index"`
	Action        string `gorm:"type:varchar(24);not null"`
	PreviousOwner string `gorm:"type:varchar(36);not null"`
	NextOwner     string `gorm:"type:varchar(36);not null"`
	OccurredAt    string `gorm:"type:varchar(35);not null"`
}

func (AdminTeamAudit) TableName() string { return "admin_access_group_audit" }
