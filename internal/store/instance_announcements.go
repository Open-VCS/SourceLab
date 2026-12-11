package store

// InstanceAnnouncement is operator-authored content, not instance configuration.
type InstanceAnnouncement struct {
	ID          string `gorm:"type:varchar(36);primaryKey"`
	Revision    string `gorm:"type:varchar(36);not null"`
	Title       string `gorm:"type:varchar(480);not null"`
	Message     string `gorm:"type:text;not null"`
	Audience    string `gorm:"type:varchar(16);not null;index:idx_instance_announcements_active,priority:1"`
	Severity    string `gorm:"type:varchar(12);not null"`
	Dismissible bool   `gorm:"not null"`
	StartsAt    int64  `gorm:"not null;autoCreateTime:false;index:idx_instance_announcements_active,priority:2"`
	EndsAt      *int64 `gorm:"index:idx_instance_announcements_active,priority:3"`
	PublishedAt int64  `gorm:"not null;autoCreateTime:false;index"`
}
