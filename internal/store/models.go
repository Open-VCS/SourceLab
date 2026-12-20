package store

import (
	"github.com/Open-VCS/SourceLab/internal/civariable"
	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"github.com/Open-VCS/SourceLab/internal/mirrorconfig"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/overviewtraffic"
	"github.com/Open-VCS/SourceLab/internal/personalapi"
	"github.com/Open-VCS/SourceLab/internal/plugincatalog"
	"github.com/Open-VCS/SourceLab/internal/pullversion"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"github.com/Open-VCS/SourceLab/internal/workaccess"
	"github.com/Open-VCS/SourceLab/internal/workfeed"
	"github.com/Open-VCS/SourceLab/internal/workqueue"
)

// The models below are the single source of truth for the application schema
// on every backend (SQLite, PostgreSQL, MySQL, MariaDB). They are intentionally
// unexported: they exist so Migrate can create the schema with GORM, not to
// leak persistence types into handlers or domain services.
//
// Timestamp columns use a text representation because raw-SQL writers store
// RFC3339 strings through the transitional *sql.DB handle.

type appMetadataModel struct {
	Key       string `gorm:"column:key;type:varchar(255);not null;primaryKey"`
	Value     string `gorm:"column:value;type:text;not null"`
	UpdatedAt string `gorm:"column:updated_at;type:varchar(64);not null"`
}

func (appMetadataModel) TableName() string { return "app_metadata" }

type appSchemaVersionModel struct {
	Version   string `gorm:"column:version;type:varchar(255);not null;primaryKey"`
	AppliedAt string `gorm:"column:applied_at;type:varchar(64);not null"`
	Checksum  string `gorm:"column:checksum;type:varchar(64);not null"`
}

func (appSchemaVersionModel) TableName() string { return "app_schema_version" }

type userModel struct {
	Appearance   string `gorm:"column:appearance;type:varchar(256);not null;default:''"`
	ID           string `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	Username     string `gorm:"column:username;type:varchar(255);not null;uniqueIndex:idx_users_username"`
	Email        string `gorm:"column:email;type:varchar(255);not null;uniqueIndex:idx_users_email"`
	PasswordHash string `gorm:"column:password_hash;type:varchar(255);not null;default:''"`
	// IsAdmin marks an instance administrator. AutoMigrate adds the column
	// with a false default, so existing accounts stay regular until the
	// one-time bootstrap promotes the earliest user (see internal/instance).
	IsAdmin bool `gorm:"column:is_admin;type:boolean;not null;default:false"`
	// Suspended blocks interactive sign-in and invalidates sessions. The
	// column is added with a false default for existing rows.
	Suspended bool   `gorm:"column:suspended;type:boolean;not null;default:false"`
	CreatedAt string `gorm:"column:created_at;type:varchar(64);not null"`
}

func (userModel) TableName() string { return "users" }

type sessionModel struct {
	ID     string `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	UserID string `gorm:"column:user_id;type:varchar(36);not null;index:idx_sessions_user_id"`
	// Historical column names are retained. Values are digests after startup.
	SessionDigest      string `gorm:"column:session_token;type:varchar(255);not null;default:'';uniqueIndex:idx_sessions_session_token"`
	CSRFDigest         string `gorm:"column:csrf_token;type:varchar(255);not null;default:''"`
	CreatedAt          string `gorm:"column:created_at;type:varchar(64);not null"`
	ExpiresAt          string `gorm:"column:expires_at;type:varchar(64);not null;index:idx_sessions_expires_at"`
	LastRotatedAt      string `gorm:"column:last_rotated_at;type:varchar(64);not null"`
	ExternalIdentityID string `gorm:"type:varchar(36);not null;default:'';index"`
}

func (sessionModel) TableName() string { return "sessions" }

type teamNamespaceModel struct {
	RequireRefreshedSourceApproval bool   `gorm:"not null;default:false"`
	PullMaxCommits                 int64  `gorm:"not null;default:0"`
	PauseManagedDeletion           bool   `gorm:"not null;default:false"`
	PauseManagedMirrors            bool   `gorm:"not null;default:false"`
	PauseNewIssues                 bool   `gorm:"not null;default:false"`
	RequireMergeHeadRevision       bool   `gorm:"not null;default:false"`
	RetainMergeSourceBranch        bool   `gorm:"not null;default:false"`
	RequireResolvedMergeThreads    bool   `gorm:"not null;default:false"`
	RequireCodeOwnerApproval       bool   `gorm:"not null;default:false"`
	MinimumWebMergeApprovals       int    `gorm:"not null;default:0"`
	ProfilePublic                  bool   `gorm:"column:profile_public;not null;default:false"`
	ID                             string `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	Slug                           string `gorm:"column:slug;type:varchar(255);not null;uniqueIndex:idx_teams_slug"`
	Name                           string `gorm:"column:name;type:varchar(255);not null"`
	CreatedAt                      string `gorm:"column:created_at;type:varchar(64);not null"`
	RepositoryLimit                int64  `gorm:"not null;default:0"`
	DefaultRepositoryIssuesEnabled *bool
	DefaultRepositoryVisibility    *string `gorm:"type:varchar(16)"`
	RequirePrivateRepositories     bool    `gorm:"not null;default:false"`
}

func (teamNamespaceModel) TableName() string { return "teams" }

type membershipModel struct {
	ID        string `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	TeamID    string `gorm:"column:team_id;type:varchar(36);not null;uniqueIndex:idx_memberships_team_user,priority:1"`
	UserID    string `gorm:"column:user_id;type:varchar(36);not null;uniqueIndex:idx_memberships_team_user,priority:2;index:idx_memberships_user_id"`
	Role      string `gorm:"column:role;type:varchar(32);not null"`
	CreatedAt string `gorm:"column:created_at;type:varchar(64);not null"`
}

func (membershipModel) TableName() string { return "memberships" }

type projectModel struct {
	ID        string `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	TeamID    string `gorm:"column:team_id;type:varchar(36);not null;uniqueIndex:idx_projects_team_slug,priority:1"`
	Slug      string `gorm:"column:slug;type:varchar(255);not null;uniqueIndex:idx_projects_team_slug,priority:2"`
	Name      string `gorm:"column:name;type:varchar(255);not null"`
	CreatedAt string `gorm:"column:created_at;type:varchar(64);not null"`
}

func (projectModel) TableName() string { return "projects" }

type repositoryModel struct {
	TemplateSharingGeneration string `gorm:"column:template_sharing_generation;type:varchar(36);not null;default:''"`
	ID                        string `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	ProjectID                 string `gorm:"column:project_id;type:varchar(36);not null;uniqueIndex:idx_repositories_project_slug,priority:1"`
	StorageID                 string `gorm:"column:storage_id;type:varchar(36);not null;uniqueIndex:idx_repositories_storage_id"`
	OwnerID                   string `gorm:"column:owner_id;type:varchar(36);not null;index:idx_repositories_owner_id"`
	Slug                      string `gorm:"column:slug;type:varchar(255);not null;uniqueIndex:idx_repositories_project_slug,priority:2"`
	Description               string `gorm:"column:description;type:varchar(350);not null;default:''"`
	Website                   string `gorm:"column:website;type:varchar(2048);not null;default:''"`
	TopicsData                string `gorm:"column:topics_data;type:varchar(700);not null;default:''"`
	Visibility                string `gorm:"column:visibility;type:varchar(32);not null"`

	Archived            bool    `gorm:"column:archived;type:boolean;not null;default:false"`
	PauseManagedMirrors bool    `gorm:"column:pause_managed_mirrors;type:boolean;not null;default:false"`
	PauseNewIssues      bool    `gorm:"column:pause_new_issues;type:boolean;not null;default:false"`
	IssuesEnabled       bool    `gorm:"column:issues_enabled;type:boolean;not null;default:true"`
	PullsEnabled        bool    `gorm:"column:pulls_enabled;type:boolean;not null;default:true"`
	LoreRepositoryID    *string `gorm:"column:lore_repository_id;type:text"`
	LoreRemoteName      string  `gorm:"column:lore_remote_name;type:varchar(255);not null;uniqueIndex:idx_repositories_lore_remote_name"`
	ProvisioningState   string  `gorm:"column:provisioning_state;type:text;not null"`
	IconVersion         string  `gorm:"column:icon_version;type:varchar(64);not null;default:''"`
	CreatedAt           string  `gorm:"column:created_at;type:varchar(64);not null"`

	// Logical tracked bytes of one exactly pinned native default-branch revision.
	// Null means no verified, complete scan; zero is a measured empty tree.
	UsageLogicalBytes *int64 `gorm:"column:usage_logical_bytes;index:idx_repository_usage_rank,sort:desc"`
	UsageBranchID     string `gorm:"column:usage_branch_id;type:varchar(64);not null;default:''"`
	UsageRevision     string `gorm:"column:usage_revision;type:varchar(128);not null;default:''"`
	UsageObservedAt   int64  `gorm:"column:usage_observed_at;not null;default:0"`
	UsageAttemptedAt  int64  `gorm:"column:usage_attempted_at;not null;default:0;index"`

	// Bumped by repository archival and ownership transfer.
	AccessGroupGrantGeneration int64 `gorm:"column:access_group_grant_generation;not null;default:0"`

	// Independent high-water marks; deletion never makes a number reusable.
	LastIssueNumber       int64 `gorm:"column:last_issue_number;not null;default:0"`
	LastPullRequestNumber int64 `gorm:"column:last_pull_request_number;not null;default:0"`

	PullMaxCommits int64 `gorm:"not null;default:0"`
	// Web merge policy is optional and applies to this repository only.
	RequireMergeHeadRevision    bool    `gorm:"not null;default:false"`
	RetainMergeSourceBranch     bool    `gorm:"not null;default:false"`
	RequireResolvedMergeThreads bool    `gorm:"not null;default:false"`
	MinimumPullApprovals        int     `gorm:"column:minimum_pull_approvals;not null;default:0"`
	MergeMessageTemplate        *string `gorm:"column:merge_message_template;type:text"`

	InvalidateApprovalsOnSourceRefresh bool `gorm:"column:invalidate_approvals_on_source_refresh;type:boolean;not null;default:true"`

	// Repository-defined, reader-visible metadata and its optimistic version.
	CustomProperties         *string `gorm:"column:custom_properties;type:text"`
	CustomPropertiesRevision *string `gorm:"column:custom_properties_revision;type:varchar(64)"`
	RequireCodeOwnerApproval bool    `gorm:"not null;default:false"`
}

func (repositoryModel) TableName() string { return "repositories" }

// Keep icon bytes separate so repository and settings queries stay small.
type repositoryIconModel struct {
	RepositoryID string `gorm:"column:repository_id;type:varchar(36);not null;primaryKey"`
	Version      string `gorm:"column:version;type:varchar(64);not null"`
	ContentType  string `gorm:"column:content_type;type:varchar(32);not null"`
	Data         []byte `gorm:"column:data;not null"`
}

func (repositoryIconModel) TableName() string { return "repository_icons" }

// Repository creation receipts reserve a native identity without creating
// a repository visible to SourceLab users or granting native access.
type repositoryCreationModel struct {
	GoverningAccessGroupID *string `gorm:"type:varchar(36);index"`
	GoverningTeamID        *string `gorm:"type:varchar(36);index"`
	NativeAttempted        bool    `gorm:"not null;default:false"`
	RepositoryID           string  `gorm:"column:repository_id;type:varchar(36);primaryKey"`
	ProjectID              string  `gorm:"column:project_id;type:varchar(36);not null;uniqueIndex:idx_repo_creations_project_slug,priority:1"`
	Slug                   string  `gorm:"column:slug;type:varchar(255);not null;uniqueIndex:idx_repo_creations_project_slug,priority:2"`
	OwnerID                string  `gorm:"column:owner_id;type:varchar(36);not null;index:idx_repo_creation_owner_lease,priority:1"`
	StorageID              string  `gorm:"column:storage_id;type:varchar(36);not null"`
	LoreID                 string  `gorm:"column:lore_id;type:varchar(32);not null"`
	RemoteName             string  `gorm:"column:remote_name;type:varchar(255);not null;uniqueIndex:idx_repo_creations_remote_name"`
	LeaseID                string  `gorm:"column:lease_id;type:varchar(36);not null"`
	LeaseUntil             int64   `gorm:"column:lease_until;not null;index:idx_repo_creation_owner_lease,priority:2"`
	InitialFiles           *string `gorm:"column:initial_files;type:varchar(64)"`
	TemplateBinding        *string `gorm:"type:varchar(512)"`
	InitialRevision        *string `gorm:"column:initial_revision;type:varchar(64)"`
	Visibility             *string `gorm:"type:varchar(16)"`
	IssuesEnabled          *bool
}

func (repositoryCreationModel) TableName() string { return "repository_creations" }

type issueModel struct {
	ID           string  `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	RepositoryID string  `gorm:"column:repository_id;type:varchar(36);not null;index:idx_issues_repository_state,priority:1;uniqueIndex:uq_issue_work_number,priority:1"`
	WorkNumber   *int64  `gorm:"column:work_number;uniqueIndex:uq_issue_work_number,priority:2"`
	AuthorID     string  `gorm:"column:author_id;type:varchar(36);not null"`
	Title        string  `gorm:"column:title;type:varchar(1024);not null"`
	Body         string  `gorm:"column:body;type:text;not null"`
	State        string  `gorm:"column:state;type:varchar(32);not null;index:idx_issues_repository_state,priority:2"`
	CreatedAt    string  `gorm:"column:created_at;type:varchar(64);not null;index:idx_issues_created_at"`
	ClosedAt     *string `gorm:"column:closed_at;type:varchar(64)"`
}

func (issueModel) TableName() string { return "issues" }

type issueCommentModel struct {
	ID        string `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	IssueID   string `gorm:"column:issue_id;type:varchar(36);not null;index:idx_issue_comments_issue_id"`
	AuthorID  string `gorm:"column:author_id;type:varchar(36);not null"`
	Body      string `gorm:"column:body;type:text;not null"`
	CreatedAt string `gorm:"column:created_at;type:varchar(64);not null;index:idx_issue_comments_created_at"`
}

func (issueCommentModel) TableName() string { return "issue_comments" }

type labelModel struct {
	ID           string `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	RepositoryID string `gorm:"column:repository_id;type:varchar(36);not null;uniqueIndex:idx_labels_repository_name,priority:1"`
	Name         string `gorm:"column:name;type:varchar(64);not null;uniqueIndex:idx_labels_repository_name,priority:2"`
	Color        string `gorm:"column:color;type:varchar(7);not null"`
	Description  string `gorm:"column:description;type:varchar(255);not null;default:''"`
	CreatedAt    string `gorm:"column:created_at;type:varchar(64);not null"`
}

func (labelModel) TableName() string { return "labels" }

type milestoneModel struct {
	ID           string  `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	RepositoryID string  `gorm:"column:repository_id;type:varchar(36);not null;index:idx_milestones_repository_state,priority:1"`
	Title        string  `gorm:"column:title;type:varchar(255);not null"`
	Description  string  `gorm:"column:description;type:text;not null"`
	DueDate      *string `gorm:"column:due_date;type:varchar(64)"`
	State        string  `gorm:"column:state;type:varchar(32);not null;index:idx_milestones_repository_state,priority:2"`
	CreatedAt    string  `gorm:"column:created_at;type:varchar(64);not null"`
	ClosedAt     *string `gorm:"column:closed_at;type:varchar(64)"`
}

func (milestoneModel) TableName() string { return "milestones" }

// issueLabelModel associates an issue with a repository label. The composite
// primary key makes duplicate assignments impossible on every backend.
type issueLabelModel struct {
	IssueID string `gorm:"column:issue_id;type:varchar(36);not null;primaryKey"`
	LabelID string `gorm:"column:label_id;type:varchar(36);not null;primaryKey;index:idx_issue_labels_label_id"`
}

func (issueLabelModel) TableName() string { return "issue_labels" }

// issueMilestoneModel keeps at most one milestone per issue; the issue id is
// the primary key so replacing a milestone is a single delete/insert pair.
type issueMilestoneModel struct {
	IssueID     string `gorm:"column:issue_id;type:varchar(36);not null;primaryKey"`
	MilestoneID string `gorm:"column:milestone_id;type:varchar(36);not null;index:idx_issue_milestones_milestone_id"`
}

func (issueMilestoneModel) TableName() string { return "issue_milestones" }

// issueAssigneeModel associates an issue with one or more users. The composite
// primary key makes duplicate assignments impossible on every backend.
type issueAssigneeModel struct {
	IssueID string `gorm:"column:issue_id;type:varchar(36);not null;primaryKey"`
	UserID  string `gorm:"column:user_id;type:varchar(36);not null;primaryKey;index:idx_issue_assignees_user_id"`
}

func (issueAssigneeModel) TableName() string { return "issue_assignees" }

type pullRequestModel struct {
	ID             string  `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	RepositoryID   string  `gorm:"column:repository_id;type:varchar(36);not null;index:idx_pull_requests_repository_state,priority:1;uniqueIndex:uq_pull_request_work_number,priority:1"`
	WorkNumber     *int64  `gorm:"column:work_number;uniqueIndex:uq_pull_request_work_number,priority:2"`
	AuthorID       string  `gorm:"column:author_id;type:varchar(36);not null"`
	Title          string  `gorm:"column:title;type:varchar(255);not null"`
	Description    string  `gorm:"column:description;type:text;not null"`
	State          string  `gorm:"column:state;type:varchar(20);not null;index:idx_pull_requests_repository_state,priority:2"`
	SourceBranch   string  `gorm:"column:source_branch;type:varchar(255);not null"`
	TargetBranch   string  `gorm:"column:target_branch;type:varchar(255);not null"`
	CreatedAt      string  `gorm:"column:created_at;type:varchar(64);not null;index:idx_pull_requests_created_at"`
	UpdatedAt      string  `gorm:"column:updated_at;type:varchar(64);not null"`
	BaseRevision   *string `gorm:"column:base_revision;type:varchar(64)"`
	HeadRevision   *string `gorm:"column:head_revision;type:varchar(64)"`
	SourceBranchID *string `gorm:"column:source_branch_id;type:varchar(64)"`
	TargetBranchID *string `gorm:"column:target_branch_id;type:varchar(64)"`
	MergeRevision  *string `gorm:"column:merge_revision;type:varchar(64)"`
	MergedRevision *string `gorm:"column:merged_revision;type:varchar(64)"`
	MergedAt       *string `gorm:"column:merged_at;type:varchar(64)"`
	MergedBy       *string `gorm:"column:merged_by;type:varchar(36)"`

	Draft bool `gorm:"column:draft;type:boolean;not null;default:false"`

	// Legacy approvals may be unpinned until the first explicit source refresh.
	SourceRefreshed bool `gorm:"column:source_refreshed;type:boolean;not null;default:false"`

	// Tombstones preserve discussion, merge receipts and the exact actor and
	// previous state while excluding the pull from ordinary application reads.
	DeletedFromState *string `gorm:"column:deleted_from_state;type:varchar(20)"`
	DeletedAt        *string `gorm:"column:deleted_at;type:varchar(64)"`
	DeletedBy        *string `gorm:"column:deleted_by;type:varchar(36)"`
}

func (pullRequestModel) TableName() string { return "pull_requests" }

type repositoryReleaseModel struct {
	ID           string `gorm:"column:id;type:varchar(36);primaryKey"`
	RepositoryID string `gorm:"column:repository_id;type:varchar(36);not null;uniqueIndex:idx_release_version,priority:1;index:idx_release_created,priority:1"`
	Version      string `gorm:"column:version;type:varchar(64);not null"`
	VersionKey   string `gorm:"column:version_key;type:varchar(64);not null;uniqueIndex:idx_release_version,priority:2"`
	Title        string `gorm:"column:title;type:varchar(200);not null"`
	Notes        string `gorm:"column:notes;type:text;not null"`
	BranchID     string `gorm:"column:branch_id;type:varchar(32);not null"`
	BranchName   string `gorm:"column:branch_name;type:varchar(255);not null"`
	Revision     string `gorm:"column:revision;type:varchar(64);not null"`
	CreatedAt    string `gorm:"column:created_at;type:varchar(64);not null;index:idx_release_created,priority:2"`
	UpdatedAt    string `gorm:"column:updated_at;type:varchar(64);not null"`
}

func (repositoryReleaseModel) TableName() string { return "repository_releases" }

type repositoryPackageModel struct {
	ID             string  `gorm:"column:id;type:varchar(36);primaryKey"`
	RepositoryID   string  `gorm:"column:repository_id;type:varchar(36);not null;uniqueIndex:idx_package_version,priority:1;index:idx_package_list,priority:1"`
	Name           string  `gorm:"column:name;type:varchar(64);not null;uniqueIndex:idx_package_version,priority:2"`
	Version        string  `gorm:"column:version;type:varchar(64);not null"`
	VersionKey     string  `gorm:"column:version_key;type:varchar(64);not null;uniqueIndex:idx_package_version,priority:3"`
	Filename       string  `gorm:"column:filename;type:varchar(255);not null"`
	SHA256         string  `gorm:"column:sha256;type:varchar(64);not null"`
	SizeBytes      int64   `gorm:"column:size_bytes;not null"`
	StorageBackend string  `gorm:"column:storage_backend;type:varchar(16);not null;default:database"`
	CreatedAt      string  `gorm:"column:created_at;type:varchar(64);not null;index:idx_package_list,priority:3"`
	RemovedAt      *string `gorm:"column:removed_at;type:varchar(64);index:idx_package_list,priority:2"`
}

func (repositoryPackageModel) TableName() string { return "repository_packages" }

// Keep payloads separate from the list/metadata table. Size tags select a
// MEDIUMBLOB on MySQL, while SQLite and PostgreSQL use BLOB and bytea.
type repositoryPackageBlobModel struct {
	PackageID string `gorm:"column:package_id;type:varchar(36);primaryKey"`
	Payload   []byte `gorm:"column:payload;size:8388608;not null"`
}

func (repositoryPackageBlobModel) TableName() string { return "repository_package_blobs" }

// RemotePackageWrite is the durable authorization to collect an S3 payload
// after a failed publish or an explicit removal. It deliberately survives
// repository deletion. Objects with no matching record are never collected.
type RemotePackageWrite struct {
	ID           string `gorm:"column:id;type:varchar(36);primaryKey"`
	Scope        string `gorm:"column:scope;type:varchar(64);not null;index:idx_remote_package_gc,priority:1"`
	CollectAfter int64  `gorm:"column:collect_after;not null;index:idx_remote_package_gc,priority:2"`
}

func (RemotePackageWrite) TableName() string { return "repository_package_remote_writes" }

type repositoryCollaboratorModel struct {
	ID           string `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	RepositoryID string `gorm:"column:repository_id;type:varchar(36);not null;uniqueIndex:idx_collaborators_repository_user,priority:1"`
	UserID       string `gorm:"column:user_id;type:varchar(36);not null;uniqueIndex:idx_collaborators_repository_user,priority:2"`
	Role         string `gorm:"column:role;type:varchar(32);not null"`
	CreatedAt    string `gorm:"column:created_at;type:varchar(64);not null"`
}

func (repositoryCollaboratorModel) TableName() string { return "repository_collaborators" }

type loreTokenModel struct {
	ID         string  `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	UserID     string  `gorm:"column:user_id;type:varchar(36);not null;index:idx_lore_tokens_user_created,priority:1"`
	Name       string  `gorm:"column:name;type:varchar(255);not null"`
	JTI        string  `gorm:"column:jti;type:varchar(36);not null;uniqueIndex:idx_lore_tokens_jti"`
	Scopes     string  `gorm:"column:scopes;type:varchar(32);not null"`
	CreatedAt  string  `gorm:"column:created_at;type:varchar(64);not null;index:idx_lore_tokens_user_created,priority:2"`
	ExpiresAt  string  `gorm:"column:expires_at;type:varchar(64);not null"`
	RevokedAt  *string `gorm:"column:revoked_at;type:varchar(64)"`
	LastUsedAt *string `gorm:"column:last_used_at;type:varchar(64)"`
}

type repositoryLoreTokenModel struct {
	ID           string  `gorm:"column:id;type:varchar(36);primaryKey"`
	UserID       string  `gorm:"column:user_id;type:varchar(36);not null;index"`
	RepositoryID string  `gorm:"column:repository_id;type:varchar(36);not null;index"`
	LoreID       string  `gorm:"column:lore_id;type:varchar(255);not null"`
	Name         string  `gorm:"column:name;type:varchar(100);not null"`
	JTI          string  `gorm:"column:jti;type:varchar(48);not null;uniqueIndex"`
	CreatedAt    string  `gorm:"column:created_at;type:varchar(64);not null"`
	ExpiresAt    string  `gorm:"column:expires_at;type:varchar(64);not null"`
	RevokedAt    *string `gorm:"column:revoked_at;type:varchar(64)"`
}

func (repositoryLoreTokenModel) TableName() string { return "repository_lore_tokens" }

func (loreTokenModel) TableName() string { return "lore_tokens" }

// deviceCodeModel is one RFC 8628 device authorization request. Only the hash
// of the device code is stored so a database read cannot mint the credential;
// the user-facing code is kept for the approval page. AutoMigrate adds the
// table without touching existing rows.
type deviceCodeModel struct {
	ID              string  `gorm:"column:id;type:varchar(36);not null;primaryKey"`
	DeviceCodeHash  string  `gorm:"column:device_code_hash;type:varchar(64);not null;uniqueIndex:idx_device_codes_device_hash"`
	UserCode        string  `gorm:"column:user_code;type:varchar(32);not null;uniqueIndex:idx_device_codes_user_code"`
	ClientID        string  `gorm:"column:client_id;type:varchar(255);not null"`
	RequestedScope  string  `gorm:"column:requested_scope;type:varchar(255);not null;default:''"`
	Scopes          string  `gorm:"column:scopes;type:varchar(64);not null;default:''"`
	Status          string  `gorm:"column:status;type:varchar(16);not null"`
	UserID          *string `gorm:"column:user_id;type:varchar(36)"`
	CreatedAt       string  `gorm:"column:created_at;type:varchar(64);not null"`
	ExpiresAt       string  `gorm:"column:expires_at;type:varchar(64);not null"`
	ApprovedAt      *string `gorm:"column:approved_at;type:varchar(64)"`
	DeniedAt        *string `gorm:"column:denied_at;type:varchar(64)"`
	ConsumedAt      *string `gorm:"column:consumed_at;type:varchar(64)"`
	IntervalSeconds int     `gorm:"column:interval_seconds;type:integer;not null;default:5"`
	LastPolledAt    *string `gorm:"column:last_polled_at;type:varchar(64)"`
	JTI             *string `gorm:"column:jti;type:varchar(36)"`
}

func (deviceCodeModel) TableName() string { return "lore_device_codes" }

// RepositoryAuditEvent records a completed repository administration action.
type RepositoryAuditEvent struct {
	ID           string  `gorm:"column:id;type:varchar(36);primaryKey;index:idx_repo_audit_page,priority:3;index:idx_repo_audit_retention,priority:2"`
	RepositoryID string  `gorm:"column:repository_id;type:varchar(36);not null;index:idx_repo_audit_page,priority:1"`
	ActorID      string  `gorm:"column:actor_id;type:varchar(36);not null"`
	ActorKind    string  `gorm:"type:varchar(8);not null;default:user"`
	ActorLabel   string  `gorm:"type:varchar(48);not null;default:''"`
	IssueID      *string `gorm:"type:varchar(36)"`
	LabelID      *string `gorm:"type:varchar(36)"`
	Action       string  `gorm:"column:action;type:varchar(40);not null"`
	OccurredAt   string  `gorm:"column:occurred_at;type:varchar(35);not null;index:idx_repo_audit_page,priority:2;index:idx_repo_audit_retention,priority:1"`
}

func (RepositoryAuditEvent) TableName() string { return "repository_audit_events" }

// schemaModels is ordered parents-first so AutoMigrate can create the schema
// on every backend without external DDL.
func schemaModels() []any {
	base := []any{
		&appMetadataModel{},
		&InstanceAnnouncement{},
		&appSchemaVersionModel{},
		&userModel{},
		&AccountEmailVerification{},
		&WorkEmailPreference{},
		&WorkEmailDelivery{},
		&WorkEmailPacing{},
		&UsernameAlias{},
		&PersonalProfile{},
		&sessionModel{},
		&WebTOTP{},
		&WebPolicyAcceptance{},
		&WebPasskey{},
		&WebPasskeyChallenge{},
		&WebOIDCIdentity{},
		&WebOIDCFlow{},
		&teamNamespaceModel{},
		&membershipModel{},
		&AccessGroup{},
		&AccessGroupMember{},
		&AccessGroupRepository{},
		&AdminTeamAudit{},
		&AdminConfigurationAudit{},
		&TeamInvitation{},
		&projectModel{},
		&repositoryModel{},
		&RepositoryReport{},
		&RegistrationInvite{},
		&RepositoryAuditEvent{},
		&overviewtraffic.Daily{},
		&overviewtraffic.WriteFence{},
		revisionStatusCredentialModel(),
		repositoryMetadataCredentialModel(),
		&IssueLabelBot{},
		&personalapi.Credential{},
		&TeamReadToken{},
		&TeamReadGrant{},
		revisionStatusReportModel(),
		ciRunnerModel(),
		ciJobModel(),
		ciOutputModel(),
		ciRepositoryConcurrencyModel(),
		ciPoolRunnerModel(),
		ciSharedPoolRunnerModel(),
		ciPoolShareGrantModel(),
		ciPoolRunModel(),
		ciDAGRunModel(),
		ciDeploymentTargetModel(),
		ciPipelineCacheModel(),
		ciPipelineScheduleModel(),
		&civariable.Record{},
		requiredRevisionCheckModel(),
		teamRequiredRevisionCheckModel(),
		ciServiceIdentityModel(),
		ciArtifactObjectModel(),
		&mirrorjob.Job{},
		&mirrorconfig.ManagedPeer{},
		&mirrorjob.ResolutionRecord{},
		&repositoryIconModel{},
		&repositoryCreationModel{},
		&teamcreation.Policy{},
		&teamcreation.AllowedCreator{},
		&teamcreation.Lineage{},
		&teamcreation.Audit{},
		&issueModel{},
		&IssueFieldDefinition{},
		&IssueFieldChoice{},
		&IssueFieldValue{},
		&IssueParent{},
		&IssueDependency{},
		&IssueDuplicate{},
		&IssueBoard{},
		&IssueBoardCard{},
		&TeamProjectBoard{},
		&TeamProjectBoardCard{},
		&TeamMilestone{},
		&TeamMilestoneIssue{},
		&issueCommentModel{},
		&labelModel{},
		&DefaultLabel{},
		&milestoneModel{},
		&issueLabelModel{},
		&issueMilestoneModel{},
		&issueAssigneeModel{},
		&pullRequestModel{},
		&pullversion.Version{},
		&reviewSuggestionModel{},
		&repositoryCollaboratorModel{},
		&repositoryReleaseModel{},
		&repositoryhook.Endpoint{},
		&repositoryhook.BranchSubscription{},
		&mergejob.Job{},
		&usageTrendSample{},
		&repositoryhook.Delivery{},
		&repositoryPackageModel{},
		&repositoryPackageBlobModel{},
		&RemotePackageWrite{},
		&loreTokenModel{},
		&repositoryLoreTokenModel{},
		&repositorywiki.Binding{},
		&deviceCodeModel{},
	}
	base = append(base, ociregistry.SchemaModels()...)
	base = append(base, plugincatalog.SchemaModels()...)
	base = append(base, workaccess.SchemaModels()...)
	base = append(base, workfeed.SchemaModels()...)
	return append(base, workqueue.SchemaModels()...)
}
