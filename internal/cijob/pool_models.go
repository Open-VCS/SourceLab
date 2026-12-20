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
	DAGApprovalProtocol  bool   `gorm:"not null;default:false" json:"-"`
	DAGApprovalID        string `gorm:"type:varchar(36);not null;default:''" json:"-"`
	SerialApprovalPolicy int    `gorm:"not null;default:0" json:"-"`
	DAGOutputCapability  string `gorm:"type:varchar(24);not null;default:''" json:"-"`
	DAGRole              string `gorm:"type:varchar(8);not null;default:''" json:"-"`
	DAGParent            string `gorm:"type:varchar(36);not null;default:'';index" json:"-"`
	DAGJob               string `gorm:"type:varchar(32);not null;default:''" json:"-"`
	DAGCacheKey          string `gorm:"type:varchar(64);not null;default:''" json:"-"`
	DAGCacheImage        string `gorm:"type:varchar(64);not null;default:''" json:"-"`
	DAGCacheProtected    bool   `gorm:"not null;default:false" json:"-"`
	DAGDigest            string `gorm:"type:varchar(64);not null;default:''" json:"-"`
	RetryOf              string `gorm:"type:varchar(36);not null;default:''" json:"retry_of,omitempty"`
	ID                   string `gorm:"type:varchar(36);primaryKey" json:"id"`
	RepositoryID         string `gorm:"type:varchar(36);not null;index:idx_ci_pool_dispatch" json:"repository_id"`
	NativeID             string `gorm:"type:varchar(32);not null" json:"-"`
	Branch               string `gorm:"type:varchar(32);not null" json:"branch_id"`
	Revision             string `gorm:"type:varchar(64);not null" json:"revision"`
	RunnerID             string `gorm:"type:varchar(36);not null;index" json:"runner_id,omitempty"`
	Lease                string `gorm:"type:varchar(36);not null" json:"-"`
	LeaseUntil           int64  `gorm:"not null;index:idx_ci_pool_dispatch" json:"-"`
	Attempts             int    `gorm:"not null" json:"attempts"`
	State                string `gorm:"type:varchar(16);not null" json:"state"`
	Created              int64  `gorm:"not null" json:"created_at"`
	Finished             int64  `gorm:"not null;index:idx_ci_pool_dispatch" json:"finished_at"`
	ActorID              string `gorm:"type:varchar(36);not null;default:''" json:"-"`
	GrantID              string `gorm:"type:varchar(36);not null;default:''" json:"-"`
	RequiredTags         string `gorm:"type:varchar(2400);not null;default:''" json:"-"`
	Executor             string `gorm:"type:varchar(16);not null;default:''" json:"executor,omitempty"`
	ProtectedVariablePin bool   `gorm:"not null;default:false" json:"-"`
	VariableProtocol     int    `gorm:"not null;default:0" json:"-"`
	OS                   string `gorm:"type:varchar(16);not null;default:''" json:"-"`
	Arch                 string `gorm:"type:varchar(16);not null;default:''" json:"-"`
}

func (PoolRun) TableName() string { return "ci_pool_runs" }

// SharedPoolRunner uses a separate credential namespace. Its scope is
// authority to claim eligible work, not a native repository credential.
type SharedPoolRunner struct {
	ID           string `gorm:"type:varchar(36);primaryKey" json:"id"`
	Scope        string `gorm:"type:varchar(12);not null;index:idx_ci_shared_worker_scope,priority:1" json:"scope"`
	ScopeID      string `gorm:"type:varchar(36);not null;index:idx_ci_shared_worker_scope,priority:2" json:"scope_id"`
	TeamID       string `gorm:"type:varchar(36);not null" json:"-"`
	NativeID     string `gorm:"type:varchar(32);not null" json:"-"`
	ActorID      string `gorm:"type:varchar(36);not null" json:"-"`
	MembershipID string `gorm:"type:varchar(36);not null" json:"-"`
	Name         string `gorm:"type:varchar(80);not null" json:"name"`
	Digest       string `gorm:"type:varchar(64);not null" json:"-"`
	Executor     string `gorm:"type:varchar(16);not null" json:"executor"`
	OS           string `gorm:"type:varchar(16);not null" json:"os"`
	Arch         string `gorm:"type:varchar(16);not null" json:"arch"`
	Tags         string `gorm:"type:varchar(2400);not null" json:"-"`
	RunUntagged  bool   `gorm:"not null;default:false" json:"run_untagged"`
	ExpiresAt    int64  `gorm:"not null" json:"expires_at"`
	RevokedAt    int64  `gorm:"not null;default:0" json:"-"`
}

func (SharedPoolRunner) TableName() string { return "ci_shared_pool_runners" }
