package store

// IssueFieldDefinition is optional typed metadata for existing issues in one
// repository. Kind is immutable; archive/restore preserves existing values.
type IssueFieldDefinition struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey"`
	ID           string `gorm:"type:varchar(36);primaryKey"`
	Name         string `gorm:"type:varchar(80);not null"`
	Kind         string `gorm:"type:varchar(16);not null"`
	Archived     bool   `gorm:"not null;default:false"`
	Revision     int64  `gorm:"not null"`
}

func (IssueFieldDefinition) TableName() string { return "issue_field_definitions" }

// IssueFieldChoice has an immutable ID. Preserving retired options retains
// the meaning of earlier issue values after a choice is renamed or retired.
type IssueFieldChoice struct {
	RepositoryID string `gorm:"type:varchar(36);primaryKey"`
	FieldID      string `gorm:"type:varchar(36);primaryKey"`
	ID           string `gorm:"type:varchar(36);primaryKey"`
	Label        string `gorm:"type:varchar(60);not null"`
	Archived     bool   `gorm:"not null;default:false"`
	Position     int    `gorm:"not null"`
}

func (IssueFieldChoice) TableName() string { return "issue_field_choices" }

// IssueFieldValue has at most one populated typed column. Clearing a value
// keeps its revision, distinct from a never-set value, for optimistic writes.
type IssueFieldValue struct {
	RepositoryID string  `gorm:"type:varchar(36);primaryKey"`
	IssueID      string  `gorm:"type:varchar(36);primaryKey"`
	FieldID      string  `gorm:"type:varchar(36);primaryKey"`
	Revision     int64   `gorm:"not null"`
	TextValue    *string `gorm:"type:varchar(240)"`
	IntegerValue *int64
	BooleanValue *bool
	DateValue    *string `gorm:"type:varchar(10)"`
	ChoiceID     *string `gorm:"type:varchar(36)"`
}

func (IssueFieldValue) TableName() string { return "issue_field_values" }
