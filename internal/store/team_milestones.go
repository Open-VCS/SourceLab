package store

// TeamMilestone is independent of repository-local milestones. Revision covers
// metadata, not issue placements: it discloses no changes to concealed issues.
type TeamMilestone struct {
	ID       string `gorm:"type:varchar(36);primaryKey" json:"id"`
	TeamID   string `gorm:"type:varchar(36);not null;index" json:"-"`
	Title    string `gorm:"type:varchar(255);not null" json:"title"`
	State    string `gorm:"type:varchar(16);not null" json:"state"`
	Revision int64  `gorm:"not null" json:"revision"`
}
type TeamMilestoneIssue struct {
	MilestoneID  string `gorm:"type:varchar(36);primaryKey"`
	IssueID      string `gorm:"type:varchar(36);primaryKey;index"`
	RepositoryID string `gorm:"type:varchar(36);not null;index"`
}

func (TeamMilestone) TableName() string      { return "team_milestones" }
func (TeamMilestoneIssue) TableName() string { return "team_milestone_issues" }
