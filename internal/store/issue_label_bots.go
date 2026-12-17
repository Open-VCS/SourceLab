package store

import "gorm.io/gorm"

// IssueLabelBot is a repository-scoped machine identity, not a User or native
// Lore credential. Only the digest of its one purpose-bound key is retained.
type IssueLabelBot struct {
	ID           string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID string `gorm:"type:varchar(36);not null;index:idx_label_bot_repository,priority:1"`
	NativeID     string `gorm:"type:varchar(64);not null"`
	IssuerID     string `gorm:"type:varchar(36);not null;index"`
	LabelID      string `gorm:"type:varchar(36);not null"`
	Name         string `gorm:"type:varchar(48);not null"`
	Digest       string `gorm:"type:varchar(64);not null" json:"-"`
	CreatedAt    int64  `gorm:"not null;autoCreateTime:false;index:idx_label_bot_repository,priority:2"`
	ExpiresAt    int64  `gorm:"not null"`
	RevokedAt    int64  `gorm:"not null;default:0"`
}

func (IssueLabelBot) TableName() string { return "issue_label_bots" }

// RevokeRepositoryLabelBots invalidates consent across archive and transfer,
// even if the repository later returns to the previous state or owner.
func RevokeRepositoryLabelBots(tx *gorm.DB, repo string, now int64) error {
	return tx.Model(&IssueLabelBot{}).Where("repository_id=? AND revoked_at=0", repo).
		UpdateColumn("revoked_at", now).Error
}
