// Package cijob defines the forge-owned job queue and runner credentials.
package cijob

type Runner struct {
	PipelineOutput   string `gorm:"type:varchar(32);not null;default:''" json:"pipeline_output,omitempty"`
	PipelineProtocol string `gorm:"type:varchar(32);not null;default:''" json:"pipeline_protocol,omitempty"`
	ID               string `gorm:"type:varchar(36);primaryKey" json:"id"`
	RepositoryID     string `gorm:"type:varchar(36);not null;index" json:"repository_id"`
	ActorID          string `gorm:"type:varchar(36);not null" json:"-"`
	NativeID         string `gorm:"type:varchar(32);not null" json:"native_repository_id"`
	Branch           string `gorm:"type:varchar(32);not null" json:"branch_id"`
	Context          string `gorm:"column:status_context;type:varchar(80);not null" json:"context"`
	Digest           string `gorm:"type:varchar(64);not null" json:"-"`
	ExpiresAt        int64  `gorm:"not null" json:"expires_at"`
	RevokedAt        int64  `gorm:"not null;default:0" json:"-"`
	NextScan         int64  `gorm:"not null;default:0;index" json:"-"`
	LastRevision     string `gorm:"type:varchar(64);not null" json:"-"`
	PullRequests     bool   `gorm:"not null;default:false" json:"pull_requests"`
	PullCursor       string `gorm:"type:varchar(36);not null;default:''" json:"-"`
	ScanLease        string `gorm:"type:varchar(36);not null" json:"-"`
}

func (Runner) TableName() string { return "ci_runners" }

type Job struct {
	PipelineDigest string `gorm:"type:varchar(64);not null;default:''" json:"-"`
	QueuedBy       string `gorm:"type:varchar(36);not null;default:''" json:"-"`
	ID             string `gorm:"type:varchar(36);primaryKey" json:"id"`
	RunnerID       string `gorm:"type:varchar(36);not null;uniqueIndex:idx_ci_revision;index:idx_ci_dispatch" json:"-"`
	Branch         string `gorm:"type:varchar(32);not null;default:''" json:"branch_id"`
	PullID         string `gorm:"type:varchar(36);not null;default:''" json:"pull_request_id,omitempty"`
	Revision       string `gorm:"type:varchar(64);not null;uniqueIndex:idx_ci_revision" json:"revision"`
	Lease          string `gorm:"type:varchar(36);not null" json:"-"`
	Attempts       int    `gorm:"not null;default:0" json:"attempts"`
	LeaseUntil     int64  `gorm:"not null;index:idx_ci_dispatch" json:"-"`
	State          string `gorm:"type:varchar(16);not null;index:idx_ci_dispatch" json:"state"`
	Created        int64  `gorm:"not null" json:"created_at"`
	Finished       int64  `gorm:"not null" json:"finished_at"`
}

func (Job) TableName() string { return "ci_runner_jobs" }

// Output is optional and short-lived. A job's lease joins its exact verified
// revision; contents are never selected when listing or dispatching jobs.
type Output struct {
	SourceRevision string `gorm:"type:varchar(64);not null;default:''" json:"-"`
	PlanDigest     string `gorm:"type:varchar(64);not null;default:''" json:"-"`
	JobID          string `gorm:"type:varchar(36);primaryKey"`
	Kind           string `gorm:"type:varchar(12);primaryKey"`
	RepositoryID   string `gorm:"type:varchar(36);not null;index"`
	Lease          string `gorm:"type:varchar(36);not null"`
	Position       int64  `gorm:"not null;default:0"`
	SizeBytes      int64  `gorm:"not null"`
	Digest         string `gorm:"type:varchar(64);not null"`
	ExpiresAt      int64  `gorm:"not null;index"`
	ObjectID       string `gorm:"type:varchar(36);not null;default:'';index" json:"-"`
	StorageScope   string `gorm:"type:varchar(64);not null;default:''" json:"-"`
	Content        []byte `gorm:"not null"`
}

func (Output) TableName() string { return "ci_job_outputs" }

// ArtifactObject is the cleanup receipt, committed before object I/O. It
// survives output deletion and contains no provider address or credentials.
type ArtifactObject struct {
	ID           string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID string `gorm:"type:varchar(36);not null;index"`
	Scope        string `gorm:"type:varchar(64);not null;index"`
	JobID        string `gorm:"type:varchar(36);not null"`
	Lease        string `gorm:"type:varchar(36);not null"`
	SizeBytes    int64  `gorm:"not null"`
	KeepUntil    int64  `gorm:"not null;index"`
	State        string `gorm:"type:varchar(12);not null"`
}

func (ArtifactObject) TableName() string { return "ci_artifact_objects" }
