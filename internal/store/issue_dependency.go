package store

// IssueDependency records one directed edge: BlockerID blocks BlockedID. Both
// endpoints are issues in RepositoryID; edits and deletion share its fence.
type IssueDependency struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey;index:idx_issue_dependency_blocked,priority:1"`
	BlockerID    string `gorm:"type:varchar(36);primaryKey"`
	BlockedID    string `gorm:"type:varchar(36);primaryKey;index:idx_issue_dependency_blocked,priority:2"`
}

func (IssueDependency) TableName() string { return "issue_dependencies" }
