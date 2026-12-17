package cijob

// PipelineSchedule queues at most one occurrence for its exact native branch
// after downtime. The scheduler advances its cursor atomically with enqueue.
type PipelineSchedule struct {
	RepositoryID    string `gorm:"type:varchar(36);primaryKey" json:"-"`
	NativeID        string `gorm:"type:varchar(32);not null" json:"-"`
	ActorID         string `gorm:"type:varchar(36);not null" json:"-"`
	Branch          string `gorm:"type:varchar(32);not null" json:"branch_id"`
	IntervalMinutes int    `gorm:"not null" json:"interval_minutes"`
	Parallel        bool   `gorm:"not null;default:false" json:"parallel,omitempty"`
	Cache           bool   `gorm:"column:cache_enabled;not null;default:false" json:"cache,omitempty"`
	Paused          bool   `gorm:"not null;default:false" json:"paused"`
	NextAt          int64  `gorm:"not null;index" json:"next_at"`
	Lease           string `gorm:"type:varchar(36);not null" json:"-"`
	LeaseUntil      int64  `gorm:"not null" json:"-"`
	LastAt          int64  `gorm:"not null" json:"last_at"`
	LastRun         string `gorm:"type:varchar(36);not null" json:"last_run_id,omitempty"`
	LastResult      string `gorm:"type:varchar(30);not null" json:"last_result,omitempty"`
}

func (PipelineSchedule) TableName() string { return "ci_pipeline_schedules" }

func ValidPipelineInterval(minutes int) bool { return minutes >= 15 && minutes <= 7*24*60 }

func (row PipelineSchedule) NextAfter(now int64) int64 {
	interval := int64(row.IntervalMinutes) * 60
	if interval <= 0 || now < row.NextAt {
		return row.NextAt
	}
	return row.NextAt + ((now-row.NextAt)/interval+1)*interval
}
