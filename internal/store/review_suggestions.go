package store

type reviewSuggestionModel struct {
	ThreadID         string `gorm:"type:varchar(36);primaryKey"`
	Replacement      string `gorm:"type:text;not null"`
	OriginalSHA      string `gorm:"type:varchar(64);not null"`
	PreparedRevision string `gorm:"type:varchar(64);not null;default:''"`
	AppliedRevision  string `gorm:"type:varchar(64);not null;default:''"`
}

func (reviewSuggestionModel) TableName() string { return "pull_review_suggestions" }
