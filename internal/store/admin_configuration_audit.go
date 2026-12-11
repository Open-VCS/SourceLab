package store

// AdminConfigurationAudit records validated configuration write intents and
// their outcomes. It stores no setting values, environment, or credentials.
type AdminConfigurationAudit struct {
	ID          int64  `gorm:"primaryKey;autoIncrement"`
	ActorID     string `gorm:"type:varchar(36);not null"`
	Source      string `gorm:"type:varchar(24);not null"`
	Outcome     string `gorm:"type:varchar(16);not null;index:idx_admin_configuration_audit_retention,priority:1"`
	SettingKeys string `gorm:"type:text;not null"`
	OccurredAt  string `gorm:"type:varchar(35);not null;index:idx_admin_configuration_audit_retention,priority:2"`
}

func (AdminConfigurationAudit) TableName() string { return "admin_configuration_audit" }
