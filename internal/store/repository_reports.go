package store

// RepositoryReport is an instance-private moderation record for a repository
// or a public profile. Reporting does not change the target; the reporter ID
// is retained for abuse limits only. The historical table name is intentional.
type RepositoryReport struct {
	ID              string  `gorm:"type:varchar(36);primaryKey"`
	RepositoryID    string  `gorm:"type:varchar(36);not null;index"`
	RepositoryPath  string  `gorm:"type:varchar(512);not null"`
	ProfileUserID   *string `gorm:"type:varchar(36);index"`
	ProfileUsername *string `gorm:"type:varchar(255)"`
	ReporterID      string  `gorm:"type:varchar(36);not null;index:idx_reports_reporter_created,priority:1"`
	PendingKey      *string `gorm:"type:varchar(64);uniqueIndex"`
	Category        string  `gorm:"type:varchar(24);not null"`
	Reason          string  `gorm:"type:text;not null"`
	Status          string  `gorm:"type:varchar(16);not null;index:idx_reports_queue,priority:1"`
	CreatedAt       string  `gorm:"type:varchar(64);not null;index:idx_reports_reporter_created,priority:2;index:idx_reports_queue,priority:2"`
	ResolvedAt      *string `gorm:"type:varchar(64)"`
	ResolvedBy      *string `gorm:"type:varchar(36)"`
}

func (RepositoryReport) TableName() string { return "repository_reports" }
