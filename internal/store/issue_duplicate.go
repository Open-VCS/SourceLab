package store

// IssueDuplicate links a duplicate to its sole canonical issue in the same
// repository. Canonical issues themselves must not be duplicates.
type IssueDuplicate struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey;index:idx_issue_duplicate_canonical,priority:1"`
	DuplicateID  string `gorm:"type:varchar(36);primaryKey"`
	CanonicalID  string `gorm:"type:varchar(36);not null;index:idx_issue_duplicate_canonical,priority:2"`
}

func (IssueDuplicate) TableName() string { return "issue_duplicates" }
