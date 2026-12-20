package store

// TeamProjectBoard's revision serializes edits to an independent team board.
// Repository boards are a separate workflow and are never changed here.
type TeamProjectBoard struct {
	TeamID   string `gorm:"type:varchar(36);primaryKey"`
	Revision int64  `gorm:"not null;default:0"`
}

func (TeamProjectBoard) TableName() string { return "team_project_boards" }

type TeamProjectBoardCard struct {
	TeamID       string `gorm:"type:varchar(36);primaryKey;index:idx_team_project_board_lane,priority:1"`
	IssueID      string `gorm:"type:varchar(36);primaryKey;index"`
	RepositoryID string `gorm:"type:varchar(36);not null;index"`
	Lane         string `gorm:"type:varchar(20);not null;index:idx_team_project_board_lane,priority:2"`
	Position     int64  `gorm:"not null;index:idx_team_project_board_lane,priority:3"`
}

func (TeamProjectBoardCard) TableName() string { return "team_project_board_cards" }
