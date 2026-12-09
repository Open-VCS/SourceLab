package cijob

// PoolRunner is a repository-scoped worker, not a pipeline trigger.
type PoolRunner struct {
	ID           string `gorm:"type:varchar(36);primaryKey" json:"id"`
	RepositoryID string `gorm:"type:varchar(36);not null;index" json:"repository_id"`
	NativeID     string `gorm:"type:varchar(32);not null" json:"native_repository_id"`
	ActorID      string `gorm:"type:varchar(36);not null" json:"-"`
	Name         string `gorm:"type:varchar(80);not null" json:"name"`
	Digest       string `gorm:"type:varchar(64);not null" json:"-"`
	ExpiresAt    int64  `gorm:"not null" json:"expires_at"`
	RevokedAt    int64  `gorm:"not null;default:0" json:"-"`
}

func (PoolRunner) TableName() string { return "ci_pool_runners" }

// PoolRun is a manually requested, immutable native source pin. The runner
// and its lease belong to an attempt, not to the run's identity.
type PoolRun struct {
	ID           string `gorm:"type:varchar(36);primaryKey" json:"id"`
	RepositoryID string `gorm:"type:varchar(36);not null;index:idx_ci_pool_dispatch" json:"repository_id"`
	NativeID     string `gorm:"type:varchar(32);not null" json:"-"`
	Branch       string `gorm:"type:varchar(32);not null" json:"branch_id"`
	Revision     string `gorm:"type:varchar(64);not null" json:"revision"`
	RunnerID     string `gorm:"type:varchar(36);not null;index" json:"runner_id,omitempty"`
	Lease        string `gorm:"type:varchar(36);not null" json:"-"`
	LeaseUntil   int64  `gorm:"not null;index:idx_ci_pool_dispatch" json:"-"`
	Attempts     int    `gorm:"not null" json:"attempts"`
	State        string `gorm:"type:varchar(16);not null" json:"state"`
	Created      int64  `gorm:"not null" json:"created_at"`
	Finished     int64  `gorm:"not null;index:idx_ci_pool_dispatch" json:"finished_at"`
}

func (PoolRun) TableName() string { return "ci_pool_runs" }
