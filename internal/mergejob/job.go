// Package mergejob contains the durable queue's storage contract.
package mergejob

// Job stores only immutable request pins and a native publication receipt.
// No token, browser session, command output or repository content is stored.
type Job struct {
	PullID                  string `gorm:"primaryKey;size:36"`
	ID                      string `gorm:"not null;size:36;uniqueIndex"`
	RepositoryID            string `gorm:"not null;size:36;index"`
	NativeID                string `gorm:"not null;size:32"`
	ActorID                 string `gorm:"not null;size:36"`
	SourceID                string `gorm:"not null;size:32"`
	TargetID                string `gorm:"not null;size:32"`
	Head                    string `gorm:"not null;size:64"`
	Base                    string `gorm:"not null;size:64"`
	State                   string `gorm:"not null;size:16;index:idx_merge_queue,priority:1"`
	NextAt                  int64  `gorm:"not null;index:idx_merge_queue,priority:2"`
	Lease                   string `gorm:"not null;size:36"`
	Revision                string `gorm:"not null;size:64"`
	Reason                  string `gorm:"not null;size:32"`
	RequestedAt             int64  `gorm:"not null"`
	WaitContexts            string `gorm:"size:5200;not null;default:''"`
	DeleteSourceBranch      bool   `gorm:"not null;default:false"`
	SourceBranchDeleted     bool   `gorm:"not null;default:false"`
	SourceBranchDeleteError string `gorm:"not null;size:255;default:''"`
}

func (Job) TableName() string { return "web_merge_jobs" }
