package store

// WorkEmailPreference is an explicit opt-in to an event at one verified
// mailbox generation. In-app preferences are a separate channel.
type WorkEmailPreference struct {
	UserID          string `gorm:"primaryKey;size:36"`
	EventKind       string `gorm:"primaryKey;size:40"`
	Generation      string `gorm:"not null;size:36"`
	EmailGeneration uint64 `gorm:"not null"`
}

func (WorkEmailPreference) TableName() string { return "work_email_preferences" }

// WorkEmailDelivery is an ID-only snapshot taken with the source event. The
// address and any event text are deliberately not stored in the queue.
type WorkEmailDelivery struct {
	EventKind            string `gorm:"primaryKey;size:40"`
	EventID              string `gorm:"primaryKey;size:36"`
	UserID               string `gorm:"primaryKey;size:36"`
	RepositoryID         string `gorm:"not null;size:36"`
	WatchID              string `gorm:"not null;size:36"`
	PreferenceGeneration string `gorm:"not null;size:36"`
	EmailGeneration      uint64 `gorm:"not null"`
	State                string `gorm:"not null;size:24;index:idx_work_email_due,priority:1"`
	CreatedUnix          int64  `gorm:"not null"`
	DueUnix              int64  `gorm:"not null;index:idx_work_email_due,priority:2"`
	ExpiresUnix          int64  `gorm:"not null;index"`
	FinishedUnix         int64  `gorm:"not null;default:0;index"`
	Lease                string `gorm:"not null;size:36;default:''"`
	LeaseUntil           int64  `gorm:"not null;default:0;index"`
	MessageID            string `gorm:"not null;size:36;default:''"`
	Attempts             int    `gorm:"not null;default:0"`
}

func (WorkEmailDelivery) TableName() string { return "work_email_deliveries" }

// WorkEmailPacing coordinates send budgets across server processes.
type WorkEmailPacing struct {
	Scope    string `gorm:"primaryKey;size:40"`
	NextUnix int64  `gorm:"not null"`
}

func (WorkEmailPacing) TableName() string { return "work_email_pacing" }
