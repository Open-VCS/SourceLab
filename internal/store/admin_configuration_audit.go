package store

// AdminConfigurationAudit records validated configuration write intents and
// their outcomes. It stores no setting values, environment, or credentials.
type AdminConfigurationAudit struct {
	ID          int64  `gorm:"primaryKey;autoIncrement"`
	ActorID     string `gorm:"type:varchar(36);not null"`
	Source      string `gorm:"type:varchar(24);not null"`
	Outcome     string `gorm:"type:varchar(16);not null"`
	SettingKeys string `gorm:"type:text;not null"`
	OccurredAt  string `gorm:"type:varchar(35);not null"`
}

func (AdminConfigurationAudit) TableName() string { return "admin_configuration_audit" }
