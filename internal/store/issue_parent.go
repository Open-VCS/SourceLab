package store

// IssueParent is the same-repository association between a child issue and its
// sole parent. Identities use the original UUIDs, not display numbers or paths.
type IssueParent struct {
	ChildID      string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID string `gorm:"type:varchar(36);not null;index:idx_issue_parent_repo,priority:1"`
	ParentID     string `gorm:"type:varchar(36);not null;index:idx_issue_parent_repo,priority:2"`
}

func (IssueParent) TableName() string { return "issue_parents" }
