package store

// IssueBoard keeps the aggregate revision used to fence concurrent changes.
type IssueBoard struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey"`
	Revision     int64  `gorm:"not null;default:0"`
}

func (IssueBoard) TableName() string { return "issue_boards" }

// IssueBoardCard contains placement only, never copied issue metadata.
type IssueBoardCard struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey;index:idx_board_order,priority:1"`
	IssueID      string `gorm:"type:varchar(36);primaryKey;index:idx_board_issue"`
	Lane         string `gorm:"type:varchar(16);not null;index:idx_board_order,priority:2"`
	Position     int64  `gorm:"not null;index:idx_board_order,priority:3"`
}

func (IssueBoardCard) TableName() string { return "issue_board_cards" }
