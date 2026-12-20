package issueapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/issueintake"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	slstore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/timeutil"
	"github.com/Open-VCS/SourceLab/internal/workmail"
	"github.com/Open-VCS/SourceLab/internal/worksearch"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"time"
)

var (
	errNotFound        = errors.New("not found")
	errForbidden       = errors.New("insufficient permissions")
	errIssuesDisabled  = errors.New("issues are disabled")
	errNewIssuesPaused = errors.New("new issues are paused")
)

// permission models the team-role permissions that gate issue and
// comment operations.
type permission int

const (
	permViewRepository permission = iota
	permCreateIssue
	permCommentOnIssue
	permWriteRepository
	permAdministerRepository
)

// store is the persistence seam used by the HTTP handlers. The GORM
// implementation below targets the existing SourceLab schema; tests provide a
// stub implementation.
type store interface {
	// Listings.
	authorizeRepository(ctx context.Context, repositoryID, userID string) error
	authorizeIssue(ctx context.Context, issueID, userID string) error
	listRepositoryIssues(ctx context.Context, repositoryID string, filter issueFilter, limit, offset int) ([]issueDTO, int, error)
	listUserIssues(ctx context.Context, userID string) ([]issueDTO, error)
	listIssueComments(ctx context.Context, issueID string, limit, offset int) ([]commentDTO, int, error)
	listUserPullRequests(ctx context.Context, userID string) ([]pullRequestDTO, error)

	// Issue point lookups and mutations.
	issueRepository(ctx context.Context, issueID string) (string, error)
	createIssue(ctx context.Context, repositoryID, authorID, title, body string, options issueCreateOptions) (issueDTO, error)
	getIssue(ctx context.Context, issueID, userID string) (issueDTO, error)
	updateIssue(ctx context.Context, issueID, userID, title, body, state string) (issueDTO, error)
	closeIssue(ctx context.Context, issueID, userID string) (issueDTO, error)
	reopenIssue(ctx context.Context, issueID, userID string) (issueDTO, error)
	deleteIssue(ctx context.Context, issueID, userID string) error

	// Comment point lookups and mutations.
	createComment(ctx context.Context, issueID, authorID, body string) (commentDTO, error)
	getComment(ctx context.Context, commentID, userID string) (commentDTO, error)
	updateComment(ctx context.Context, commentID, userID, body string) (commentDTO, error)
	deleteComment(ctx context.Context, commentID, userID string) error
}

// issueDTO matches the frontend issue schema. The issues table has no
// updated_at column, so updated_at mirrors created_at.
type issueDTO struct {
	ID             string               `json:"id"`
	Number         *int64               `json:"number,omitempty"`
	RepositoryID   string               `json:"repository_id"`
	Title          string               `json:"title"`
	Body           string               `json:"body"`
	State          string               `json:"state"`
	AuthorID       string               `json:"author_id"`
	AuthorUsername string               `json:"author_username"`
	CreatedAt      string               `json:"created_at"`
	UpdatedAt      string               `json:"updated_at"`
	ClosedAt       *string              `json:"closed_at,omitempty"`
	Labels         []labelSummaryDTO    `json:"labels"`
	Milestone      *milestoneSummaryDTO `json:"milestone"`
	Assignees      []assigneeSummaryDTO `json:"assignees"`
	CommentsCount  int                  `json:"comments_count"`
	CanClose       *bool                `json:"can_close,omitempty"`
	CanDelete      *bool                `json:"can_delete,omitempty"`
}

// issueFilter carries the optional repository issue list filters. The zero
// value preserves the historical behaviour: every state, newest first.
type issueFilter struct {
	State     string
	Query     string
	Number    int64
	LabelIDs  []string
	Milestone *string
	Assignee  *string
	Sort      string
	Order     string
}

// issueCreateOptions carries the optional relations applied with a new issue.
// The zero value keeps the title/body-only behaviour unchanged.
type issueCreateOptions struct {
	LabelIDs    []string
	MilestoneID *string
	AssigneeIDs []string
}

// Comments expose the same public username as the issue, not the user ID
// or any other account fields. Older comments can outlive their author.
type commentDTO struct {
	ID             string `json:"id"`
	IssueID        string `json:"issue_id"`
	AuthorUsername string `json:"author_username,omitempty"`
	Body           string `json:"body"`
	CreatedAt      string `json:"created_at"`
}

// pullRequestDTO matches the frontend pull request schema.
type pullRequestDTO struct {
	ID           string `json:"id"`
	Number       *int64 `json:"number,omitempty"`
	RepositoryID string `json:"repository_id"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	State        string `json:"state"`
	AuthorID     string `json:"author_id"`
	SourceBranch string `json:"source_branch"`
	TargetBranch string `json:"target_branch"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

// The GORM row models use the shared table names. Timestamps stay as text
// because the portable schema stores RFC3339 strings; the DTOs expose the same
// representation.

type issueRow struct {
	ID           string  `gorm:"column:id;primaryKey"`
	Number       *int64  `gorm:"column:work_number"`
	RepositoryID string  `gorm:"column:repository_id"`
	AuthorID     string  `gorm:"column:author_id"`
	Title        string  `gorm:"column:title"`
	Body         string  `gorm:"column:body"`
	State        string  `gorm:"column:state"`
	CreatedAt    string  `gorm:"column:created_at"`
	ClosedAt     *string `gorm:"column:closed_at"`
}

func (issueRow) TableName() string { return "issues" }

type commentRow struct {
	ID        string `gorm:"column:id;primaryKey"`
	IssueID   string `gorm:"column:issue_id"`
	AuthorID  string `gorm:"column:author_id"`
	Body      string `gorm:"column:body"`
	CreatedAt string `gorm:"column:created_at"`
}

func (commentRow) TableName() string { return "issue_comments" }

type pullRequestRow struct {
	ID           string `gorm:"column:id;primaryKey"`
	Number       *int64 `gorm:"column:work_number"`
	RepositoryID string `gorm:"column:repository_id"`
	AuthorID     string `gorm:"column:author_id"`
	Title        string `gorm:"column:title"`
	Description  string `gorm:"column:description"`
	State        string `gorm:"column:state"`
	SourceBranch string `gorm:"column:source_branch"`
	TargetBranch string `gorm:"column:target_branch"`
	CreatedAt    string `gorm:"column:created_at"`
	UpdatedAt    string `gorm:"column:updated_at"`
}

func (pullRequestRow) TableName() string { return "pull_requests" }

var _ store = (*sqlStore)(nil)

type sqlStore struct {
	db                  *sql.DB
	orm                 *gorm.DB
	newIssueRestriction func() string
	configuration       *instanceconfig.Manager
}

func newSQLStore(db *sql.DB) *sqlStore {
	if db == nil {
		// Some focused tests exercise authentication only and never reach the
		// store, matching the previous *sql.DB construction.
		return &sqlStore{}
	}
	orm, err := slstore.OpenGORMFromDB(db)
	if err != nil {
		panic(fmt.Errorf("issueapi: initialize gorm store: %w", err))
	}
	return &sqlStore{db: db, orm: orm}
}

// repositoryGrant is the resolved access a caller holds on a repository.
// Access precedence matches internal/repoapi: owner, then explicit
// collaborator, then teamNamespace membership. An empty caller is anonymous and
// may only read public repositories.
type repositoryGrant struct {
	owner             bool
	visibility        string
	collaboratorRole  string
	teamNamespaceRole string
	teamWrite         bool
	archived          bool
	issuesEnabled     bool
}

func (g repositoryGrant) allows(required permission) bool {
	if g.owner {
		return true
	}
	if g.visibility == "public" && required == permViewRepository {
		return true
	}
	if collaboratorAllows(g.collaboratorRole, required) {
		return true
	}
	return roleAllows(g.teamNamespaceRole, required) || g.teamWrite && repositoryacl.TeamAllows(issueACLPermission(required))
}

// resolveRepositoryGrant loads the repository and resolves every grant that
// may apply to userID. A missing repository is reported as not found.
func (s *sqlStore) resolveRepositoryGrant(ctx context.Context, repositoryID, userID string) (repositoryGrant, error) {
	var repo struct {
		Archived      bool   `gorm:"column:archived"`
		IssuesEnabled bool   `gorm:"column:issues_enabled"`
		OwnerID       string `gorm:"column:owner_id"`
		Visibility    string `gorm:"column:visibility"`
		ProjectID     string `gorm:"column:project_id"`
	}
	err := s.orm.WithContext(ctx).
		Table("repositories").
		Select("owner_id, visibility, project_id, archived, issues_enabled").
		Where("id = ? AND provisioning_state = ?", repositoryID, "active").
		Take(&repo).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return repositoryGrant{}, fmt.Errorf("%w: repository %s", errNotFound, repositoryID)
	}
	if err != nil {
		return repositoryGrant{}, err
	}

	grant := repositoryGrant{
		owner:         userID != "" && repo.OwnerID == userID,
		visibility:    repo.Visibility,
		archived:      repo.Archived,
		issuesEnabled: repo.IssuesEnabled,
	}
	if userID == "" {
		return grant, nil
	}

	var collaborator struct {
		Role *string `gorm:"column:role"`
	}
	err = s.orm.WithContext(ctx).
		Table("repository_collaborators").
		Select("role").
		Where("repository_id = ? AND user_id = ?", repositoryID, userID).
		Take(&collaborator).Error
	if err == nil && collaborator.Role != nil {
		grant.collaboratorRole = *collaborator.Role
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return repositoryGrant{}, err
	}

	var membership struct {
		Role *string `gorm:"column:role"`
	}
	err = s.orm.WithContext(ctx).
		Table("projects").
		Select("memberships.role").
		Joins("LEFT JOIN memberships ON memberships.team_id = projects.team_id AND memberships.user_id = ?", userID).
		Where("projects.id = ?", repo.ProjectID).
		Take(&membership).Error
	if err == nil && membership.Role != nil {
		grant.teamNamespaceRole = *membership.Role
	} else if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return repositoryGrant{}, err
	}
	if !grant.owner && !grant.archived && grant.teamNamespaceRole != "" &&
		!roleAllows(grant.teamNamespaceRole, permWriteRepository) && !collaboratorAllows(grant.collaboratorRole, permWriteRepository) {
		grant.teamWrite, err = repositoryacl.TeamWrite(ctx, func(ctx context.Context, statement string, args ...any) *sql.Row {
			return s.orm.WithContext(ctx).Raw(statement, args...).Row()
		}, repositoryID, userID)
		if err != nil {
			return repositoryGrant{}, err
		}
	}
	return grant, nil
}

func (s *sqlStore) authorizeRepositoryPermission(ctx context.Context, repositoryID, userID string, required permission) error {
	grant, err := s.resolveRepositoryGrant(ctx, repositoryID, userID)
	if err != nil {
		return err
	}
	if grant.allows(required) {
		return nil
	}
	return grant.denied(repositoryID, userID)
}

func (g repositoryGrant) denied(repositoryID, userID string) error {
	// Conceal private repositories from anonymous callers, matching the
	// repository metadata surface.
	if userID == "" && g.visibility != "public" {
		return fmt.Errorf("%w: repository %s", errNotFound, repositoryID)
	}
	return fmt.Errorf("%w: repository %s", errForbidden, repositoryID)
}

func (s *sqlStore) issueIdentity(ctx context.Context, issueID string) (issueRow, error) {
	var row issueRow
	err := s.orm.WithContext(ctx).
		Select("repository_id, author_id").
		Where("id = ?", issueID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return issueRow{}, fmt.Errorf("%w: issue %s", errNotFound, issueID)
	}
	return row, err
}

func (s *sqlStore) issueRepository(ctx context.Context, issueID string) (string, error) {
	row, err := s.issueIdentity(ctx, issueID)
	return row.RepositoryID, err
}

func (s *sqlStore) authorizeIssuePermission(ctx context.Context, issueID, userID string, required permission) error {
	repositoryID, err := s.issueRepository(ctx, issueID)
	if err != nil {
		return err
	}
	return s.authorizeRepositoryPermission(ctx, repositoryID, userID, required)
}

func (s *sqlStore) authorizeRepository(ctx context.Context, repositoryID, userID string) error {
	return s.authorizeRepositoryPermission(ctx, repositoryID, userID, permViewRepository)
}

// issuesEnabled reports the repository-level issue switch. Disabled issues are
// enforced here so a client cannot bypass the settings page.
func (s *sqlStore) issuesEnabled(ctx context.Context, repositoryID string) (bool, error) {
	var row struct {
		Enabled bool `gorm:"column:issues_enabled"`
	}
	err := s.orm.WithContext(ctx).
		Table("repositories").
		Select("issues_enabled").
		Where("id = ?", repositoryID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, fmt.Errorf("%w: repository %s", errNotFound, repositoryID)
	}
	if err != nil {
		return false, err
	}
	return row.Enabled, nil
}

func (s *sqlStore) authorizeIssue(ctx context.Context, issueID, userID string) error {
	return s.authorizeIssuePermission(ctx, issueID, userID, permViewRepository)
}

func (s *sqlStore) listRepositoryIssues(ctx context.Context, repositoryID string, filter issueFilter, limit, offset int) ([]issueDTO, int, error) {
	base := func() *gorm.DB {
		q := s.orm.WithContext(ctx).Model(&issueRow{}).Where("issues.repository_id = ?", repositoryID)
		if filter.State == "open" || filter.State == "closed" {
			q = q.Where("issues.state = ?", filter.State)
		}
		if filter.Query != "" {
			pattern := worksearch.Pattern(filter.Query)
			q = q.Where(`(LOWER(issues.title) LIKE ? ESCAPE '!' OR LOWER(issues.body) LIKE ? ESCAPE '!')`, pattern, pattern)
		}
		if filter.Number > 0 {
			q = q.Where("issues.work_number = ?", filter.Number)
		}
		for _, labelID := range filter.LabelIDs {
			q = q.Where("EXISTS (SELECT 1 FROM issue_labels il WHERE il.issue_id = issues.id AND il.label_id = ?)", labelID)
		}
		if filter.Milestone != nil {
			if *filter.Milestone == "" {
				q = q.Where("NOT EXISTS (SELECT 1 FROM issue_milestones im WHERE im.issue_id = issues.id)")
			} else {
				q = q.Where("EXISTS (SELECT 1 FROM issue_milestones im WHERE im.issue_id = issues.id AND im.milestone_id = ?)", *filter.Milestone)
			}
		}
		if filter.Assignee != nil {
			if *filter.Assignee == "" {
				q = q.Where("NOT EXISTS (SELECT 1 FROM issue_assignees ia WHERE ia.issue_id = issues.id)")
			} else {
				q = q.Where("EXISTS (SELECT 1 FROM issue_assignees ia WHERE ia.issue_id = issues.id AND ia.user_id = ?)", *filter.Assignee)
			}
		}
		return q
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	if int64(offset) >= total {
		return nil, int(total), nil
	}
	var rows []issueRow
	if err := base().Order(issueOrderClause(filter)).Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	items, err := issueDTOsFromRows(rows)
	if err != nil {
		return nil, 0, err
	}
	items, err = s.hydrateIssues(ctx, items)
	return items, int(total), err
}

func (s *sqlStore) listUserIssues(ctx context.Context, userID string) ([]issueDTO, error) {
	var rows []issueRow
	err := s.orm.WithContext(ctx).
		Model(&issueRow{}).
		Select("issues.id, issues.work_number, issues.repository_id, issues.author_id, issues.title, issues.body, issues.state, issues.created_at, issues.closed_at").
		Joins("JOIN repositories ON repositories.id = issues.repository_id").
		Joins("JOIN projects ON projects.id = repositories.project_id").
		Joins("JOIN memberships ON memberships.team_id = projects.team_id").
		Where("memberships.user_id = ? AND repositories.provisioning_state = ?", userID, "active").
		Order("issues.created_at DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	items, err := issueDTOsFromRows(rows)
	if err != nil {
		return nil, err
	}
	return s.hydrateIssues(ctx, items)
}

func (s *sqlStore) listIssueComments(ctx context.Context, issueID string, limit, offset int) ([]commentDTO, int, error) {
	base := func() *gorm.DB {
		return s.orm.WithContext(ctx).Model(&commentRow{}).Where("issue_id = ?", issueID)
	}

	var total int64
	if err := base().Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var rows []commentRow
	if err := base().Order("created_at ASC, id ASC").Limit(limit).Offset(offset).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	items, err := s.commentsFromRows(ctx, rows)
	return items, int(total), err
}

func (s *sqlStore) listUserPullRequests(ctx context.Context, userID string) ([]pullRequestDTO, error) {
	var rows []pullRequestRow
	err := s.orm.WithContext(ctx).
		Model(&pullRequestRow{}).
		Select("pull_requests.id, pull_requests.work_number, pull_requests.repository_id, pull_requests.author_id, pull_requests.title, pull_requests.description, pull_requests.state, pull_requests.source_branch, pull_requests.target_branch, pull_requests.created_at, pull_requests.updated_at").
		Joins("JOIN repositories ON repositories.id = pull_requests.repository_id").
		Joins("JOIN projects ON projects.id = repositories.project_id").
		Joins("JOIN memberships ON memberships.team_id = projects.team_id").
		Where("memberships.user_id = ? AND repositories.provisioning_state = ? AND pull_requests.state <> 'deleted'", userID, "active").
		Order("pull_requests.updated_at DESC").
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return pullRequestDTOsFromRows(rows)
}

func (s *sqlStore) createIssue(ctx context.Context, repositoryID, authorID, title, body string, options issueCreateOptions) (issueDTO, error) {
	grant, err := s.resolveRepositoryGrant(ctx, repositoryID, authorID)
	if err != nil {
		return issueDTO{}, err
	}
	if authorID == "" && grant.visibility != "public" {
		return issueDTO{}, fmt.Errorf("%w: repository %s", errNotFound, repositoryID)
	}
	if grant.archived || !grant.allows(permCreateIssue) {
		return issueDTO{}, fmt.Errorf("%w: repository %s", errForbidden, repositoryID)
	}
	hasRelations := len(options.LabelIDs) > 0 || options.MilestoneID != nil || len(options.AssigneeIDs) > 0
	if hasRelations && !grant.allows(permWriteRepository) {
		return issueDTO{}, fmt.Errorf("%w: cannot set issue relations in repository %s", errForbidden, repositoryID)
	}
	enabled, err := s.issuesEnabled(ctx, repositoryID)
	if err != nil {
		return issueDTO{}, err
	}
	if !enabled {
		return issueDTO{}, fmt.Errorf("%w: repository %s", errIssuesDisabled, repositoryID)
	}
	// Validate every optional relation before writing so a bad ID never leaves
	// a partially-created issue behind.
	if err := s.validateIssueRelations(ctx, repositoryID, options); err != nil {
		return issueDTO{}, err
	}

	id, err := newUUID()
	if err != nil {
		return issueDTO{}, err
	}
	row := issueRow{
		ID:           id,
		RepositoryID: repositoryID,
		AuthorID:     authorID,
		Title:        title,
		Body:         body,
		State:        "open",
		CreatedAt:    storedTime(time.Now().UTC()),
	}
	err = s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := issueintake.LockAdmission(tx, repositoryID); err != nil {
			if errors.Is(err, issueintake.ErrAdmissionTeamChanged) {
				return fmt.Errorf("%w: %s", errConflict, err)
			}
			return err
		}
		var instanceReason string
		if s.newIssueRestriction != nil {
			instanceReason = s.newIssueRestriction()
		}
		reason, err := issueintake.Restriction(tx, repositoryID, instanceReason)
		if err != nil {
			return err
		}
		if reason != "" {
			return fmt.Errorf("%w: %s", errNewIssuesPaused, reason)
		}
		number, err := slstore.ReserveRepositoryWorkNumber(tx, repositoryID, slstore.IssueNumber)
		if err != nil {
			return err
		}
		row.Number = &number
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		for _, labelID := range options.LabelIDs {
			if err := tx.Create(&issueLabelRow{IssueID: id, LabelID: labelID}).Error; err != nil {
				return err
			}
		}
		if options.MilestoneID != nil {
			if err := tx.Create(&issueMilestoneRow{IssueID: id, MilestoneID: *options.MilestoneID}).Error; err != nil {
				return err
			}
		}
		for _, assigneeID := range options.AssigneeIDs {
			if err := tx.Create(&issueAssigneeRow{IssueID: id, UserID: assigneeID}).Error; err != nil {
				return err
			}
		}
		return workmail.EnqueueIssueOpened(tx, s.configuration, id, time.Now().UTC())
	}, issueintake.AdmissionOptions(s.orm)...)
	if err != nil {
		return issueDTO{}, err
	}
	return s.queryOneIssue(ctx, id)
}

type issueLifecycleAccess struct {
	repositoryID string
	canEdit      bool
	canClose     bool
	canDelete    bool
}

// issueLifecycle uses the issue's actual repository and creator. Authorship
// grants close and reopen, not deletion. An instance admin can moderate a
// visible repository without acquiring repository code access; neither role
// overrides an archived repository.
func (s *sqlStore) issueLifecycle(ctx context.Context, issueID, userID string) (issueLifecycleAccess, error) {
	row, err := s.issueIdentity(ctx, issueID)
	if err != nil {
		return issueLifecycleAccess{}, err
	}
	grant, err := s.resolveRepositoryGrant(ctx, row.RepositoryID, userID)
	if err != nil {
		return issueLifecycleAccess{}, err
	}
	if !grant.allows(permViewRepository) {
		return issueLifecycleAccess{}, grant.denied(row.RepositoryID, userID)
	}
	access := issueLifecycleAccess{repositoryID: row.RepositoryID}
	if userID == "" || grant.archived || !grant.issuesEnabled {
		return access, nil
	}
	moderator := grant.allows(permAdministerRepository)
	if !moderator {
		var count int64
		err := s.orm.WithContext(ctx).Table("users").
			Where("id = ? AND is_admin = ? AND suspended = ?", userID, true, false).
			Count(&count).Error
		if err != nil {
			return issueLifecycleAccess{}, err
		}
		moderator = count != 0
	}
	access.canEdit = grant.allows(permCommentOnIssue)
	access.canClose = moderator || access.canEdit || row.AuthorID == userID
	access.canDelete = moderator
	return access, nil
}

func (s *sqlStore) issueWithActions(ctx context.Context, issueID string, access issueLifecycleAccess) (issueDTO, error) {
	issue, err := s.queryOneIssue(ctx, issueID)
	if err == nil {
		issue.CanClose = &access.canClose
		issue.CanDelete = &access.canDelete
	}
	return issue, err
}

func (s *sqlStore) getIssue(ctx context.Context, issueID, userID string) (issueDTO, error) {
	access, err := s.issueLifecycle(ctx, issueID, userID)
	if err != nil {
		return issueDTO{}, err
	}
	return s.issueWithActions(ctx, issueID, access)
}

func (s *sqlStore) updateIssue(ctx context.Context, issueID, userID, title, body, state string) (issueDTO, error) {
	access, err := s.issueLifecycle(ctx, issueID, userID)
	if err != nil {
		return issueDTO{}, err
	}
	if !access.canEdit {
		return issueDTO{}, fmt.Errorf("%w: issue %s", errForbidden, issueID)
	}
	updates := map[string]any{"title": title, "body": body, "state": state}
	if state == "closed" {
		updates["closed_at"] = storedTime(time.Now().UTC())
	}
	if err := s.orm.WithContext(ctx).
		Model(&issueRow{}).
		Where("id = ?", issueID).
		Updates(updates).Error; err != nil {
		return issueDTO{}, err
	}
	return s.issueWithActions(ctx, issueID, access)
}

func (s *sqlStore) setIssueState(ctx context.Context, issueID, userID, state string) (issueDTO, error) {
	access, err := s.issueLifecycle(ctx, issueID, userID)
	if err != nil {
		return issueDTO{}, err
	}
	if !access.canClose {
		return issueDTO{}, fmt.Errorf("%w: issue %s", errForbidden, issueID)
	}
	if _, err := writeIssueState(s.orm.WithContext(ctx), access.repositoryID, issueID, state); err != nil {
		return issueDTO{}, err
	}
	return s.issueWithActions(ctx, issueID, access)
}

func writeIssueState(tx *gorm.DB, repoID, issueID, state string) (int64, error) {
	var closedAt any
	if state == "closed" {
		closedAt = storedTime(time.Now().UTC())
	}
	result := tx.Model(&issueRow{}).
		Where("repository_id = ? AND id = ?", repoID, issueID).
		Updates(map[string]any{"state": state, "closed_at": closedAt})
	return result.RowsAffected, result.Error
}

func (s *sqlStore) closeIssue(ctx context.Context, issueID, userID string) (issueDTO, error) {
	return s.setIssueState(ctx, issueID, userID, "closed")
}

func (s *sqlStore) reopenIssue(ctx context.Context, issueID, userID string) (issueDTO, error) {
	return s.setIssueState(ctx, issueID, userID, "open")
}

func (s *sqlStore) deleteIssue(ctx context.Context, issueID, userID string) error {
	access, err := s.issueLifecycle(ctx, issueID, userID)
	if err != nil {
		return err
	}
	if !access.canDelete {
		return fmt.Errorf("%w: issue %s", errForbidden, issueID)
	}
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return deleteIssueAndBoardCards(tx, access.repositoryID, issueID)
	})
}

func deleteIssueAndBoardCards(tx *gorm.DB, repo, issueID string) error {
	if err := lockIssueRelationships(tx, repo); err != nil {
		return err
	}
	hasDuplicates, err := issueHasDuplicates(tx, repo, issueID)
	if err != nil {
		return err
	}
	if hasDuplicates {
		return ErrIssueHasDuplicates
	}
	// Serialize deletion with card placement. A changed board revision
	// stops a second client reordering against a vanished neighbor.
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&slstore.IssueBoard{RepositoryID: repo}).Error; err != nil {
		return err
	}
	var board slstore.IssueBoard
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("repository_id=?", repo).Take(&board).Error; err != nil {
		return err
	}
	res := tx.Where("repository_id = ? AND id = ?", repo, issueID).Delete(&issueRow{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("%w: issue %s", errNotFound, issueID)
	}
	if err := tx.Where("repository_id=? AND issue_id=?", repo, issueID).Delete(&slstore.IssueFieldValue{}).Error; err != nil {
		return err
	}
	if err := tx.Where("repository_id=? AND issue_id=?", repo, issueID).Delete(&slstore.TeamMilestoneIssue{}).Error; err != nil {
		return err
	}
	if err := tx.Where("repository_id=? AND issue_id=?", repo, issueID).Delete(&slstore.TeamProjectBoardCard{}).Error; err != nil {
		return err
	}

	if err := tx.Where("repository_id=? AND (child_id=? OR parent_id=?)", repo, issueID, issueID).Delete(&slstore.IssueParent{}).Error; err != nil {
		return err
	}
	if err := tx.Where("repository_id=? AND (blocker_id=? OR blocked_id=?)", repo, issueID, issueID).Delete(&slstore.IssueDependency{}).Error; err != nil {
		return err
	}

	if err := tx.Where("repository_id=? AND duplicate_id=?", repo, issueID).Delete(&slstore.IssueDuplicate{}).Error; err != nil {
		return err
	}

	cards := tx.Where("repository_id=? AND issue_id = ?", repo, issueID).Delete(&slstore.IssueBoardCard{})
	if cards.Error != nil {
		return cards.Error
	}
	if cards.RowsAffected == 0 {
		return nil
	}
	return tx.Model(&board).UpdateColumn("revision", gorm.Expr("revision+1")).Error
}

func (s *sqlStore) createComment(ctx context.Context, issueID, authorID, body string) (commentDTO, error) {
	if err := s.authorizeIssuePermission(ctx, issueID, authorID, permCommentOnIssue); err != nil {
		return commentDTO{}, err
	}

	id, err := newUUID()
	if err != nil {
		return commentDTO{}, err
	}
	row := commentRow{
		ID:        id,
		IssueID:   issueID,
		AuthorID:  authorID,
		Body:      body,
		CreatedAt: storedTime(time.Now().UTC()),
	}
	if err := s.orm.WithContext(ctx).Create(&row).Error; err != nil {
		return commentDTO{}, err
	}
	return s.queryOneComment(ctx, id)
}

type commentRecord struct {
	issueID      string
	authorID     string
	repositoryID string
}

func (s *sqlStore) lookupComment(ctx context.Context, commentID string) (commentRecord, error) {
	var row struct {
		IssueID      string `gorm:"column:issue_id"`
		AuthorID     string `gorm:"column:author_id"`
		RepositoryID string `gorm:"column:repository_id"`
	}
	err := s.orm.WithContext(ctx).
		Table("issue_comments c").
		Select("c.issue_id, c.author_id, i.repository_id").
		Joins("JOIN issues i ON i.id = c.issue_id").
		Where("c.id = ?", commentID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return commentRecord{}, fmt.Errorf("%w: comment %s", errNotFound, commentID)
	}
	if err != nil {
		return commentRecord{}, err
	}
	return commentRecord{
		issueID:      row.IssueID,
		authorID:     row.AuthorID,
		repositoryID: row.RepositoryID,
	}, nil
}

func (s *sqlStore) getComment(ctx context.Context, commentID, userID string) (commentDTO, error) {
	record, err := s.lookupComment(ctx, commentID)
	if err != nil {
		return commentDTO{}, err
	}
	if err := s.authorizeRepositoryPermission(ctx, record.repositoryID, userID, permViewRepository); err != nil {
		return commentDTO{}, err
	}
	return s.queryOneComment(ctx, commentID)
}

// authorizeCommentChange allows the author or an administrator to modify a
// comment. The caller must still be a member of the owning teamNamespace.
func (s *sqlStore) authorizeCommentChange(ctx context.Context, commentID, userID string) (commentRecord, error) {
	record, err := s.lookupComment(ctx, commentID)
	if err != nil {
		return commentRecord{}, err
	}
	grant, err := s.resolveRepositoryGrant(ctx, record.repositoryID, userID)
	if err != nil {
		return commentRecord{}, err
	}
	// Removing a caller's access must also revoke comment editing on private
	// repositories, even for the original author.
	if !grant.allows(permViewRepository) {
		return commentRecord{}, fmt.Errorf("%w: comment %s", errForbidden, commentID)
	}
	if record.authorID != userID && !grant.allows(permAdministerRepository) {
		return commentRecord{}, fmt.Errorf("%w: comment %s", errForbidden, commentID)
	}
	return record, nil
}

func (s *sqlStore) updateComment(ctx context.Context, commentID, userID, body string) (commentDTO, error) {
	if _, err := s.authorizeCommentChange(ctx, commentID, userID); err != nil {
		return commentDTO{}, err
	}
	if err := s.orm.WithContext(ctx).
		Model(&commentRow{}).
		Where("id = ?", commentID).
		Update("body", body).Error; err != nil {
		return commentDTO{}, err
	}
	return s.queryOneComment(ctx, commentID)
}

func (s *sqlStore) deleteComment(ctx context.Context, commentID, userID string) error {
	if _, err := s.authorizeCommentChange(ctx, commentID, userID); err != nil {
		return err
	}
	res := s.orm.WithContext(ctx).Where("id = ?", commentID).Delete(&commentRow{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return fmt.Errorf("%w: comment %s", errNotFound, commentID)
	}
	return nil
}

func (s *sqlStore) queryOneIssue(ctx context.Context, issueID string) (issueDTO, error) {
	return s.queryOneIssueInRepository(ctx, issueID, "")
}

func (s *sqlStore) queryOneIssueInRepository(ctx context.Context, issueID, repoID string) (issueDTO, error) {
	query := s.orm.WithContext(ctx).Where("id = ?", issueID)
	if repoID != "" {
		query = query.Where("repository_id = ?", repoID)
	}
	var rows []issueRow
	if err := query.Find(&rows).Error; err != nil {
		return issueDTO{}, err
	}
	if len(rows) == 0 {
		return issueDTO{}, fmt.Errorf("%w: issue %s", errNotFound, issueID)
	}
	item, err := issueDTOFromRow(rows[0])
	if err != nil {
		return issueDTO{}, err
	}
	items, err := s.hydrateIssues(ctx, []issueDTO{item})
	if err != nil {
		return issueDTO{}, err
	}
	return items[0], nil
}

func (s *sqlStore) queryOneComment(ctx context.Context, commentID string) (commentDTO, error) {
	var rows []commentRow
	if err := s.orm.WithContext(ctx).Where("id = ?", commentID).Find(&rows).Error; err != nil {
		return commentDTO{}, err
	}
	if len(rows) == 0 {
		return commentDTO{}, fmt.Errorf("%w: comment %s", errNotFound, commentID)
	}
	items, err := s.commentsFromRows(ctx, rows)
	if err != nil {
		return commentDTO{}, err
	}
	return items[0], nil
}

// Map issue capabilities to the shared policy without teaching the native
// or canonical repository APIs the issue module's legacy role aliases.
func issueACLPermission(required permission) string {
	switch required {
	case permViewRepository:
		return repositoryacl.ViewRepository
	case permCreateIssue:
		return repositoryacl.CreateIssue
	case permCommentOnIssue:
		return repositoryacl.CommentOnIssue
	case permWriteRepository:
		return repositoryacl.PushRepository
	case permAdministerRepository:
		return repositoryacl.AdministerRepository
	default:
		return ""
	}
}

func roleAllows(role string, required permission) bool {
	permission := issueACLPermission(required)
	return permission != "" && repositoryacl.MembershipAllows(role, permission)
}

func collaboratorAllows(role string, required permission) bool {
	return repositoryacl.IssueCompatibility.DirectAllows(role, issueACLPermission(required))
}

func newUUID() (string, error) {
	id, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

func storedTime(t time.Time) string {
	return timeutil.FormatTimestamp(t)
}

func issueDTOsFromRows(rows []issueRow) ([]issueDTO, error) {
	items := make([]issueDTO, 0, len(rows))
	for _, row := range rows {
		item, err := issueDTOFromRow(row)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func issueDTOFromRow(row issueRow) (issueDTO, error) {
	created, err := formatTimestamp(row.CreatedAt)
	if err != nil {
		return issueDTO{}, fmt.Errorf("issue %s created_at: %w", row.ID, err)
	}
	item := issueDTO{
		ID:           row.ID,
		Number:       row.Number,
		RepositoryID: row.RepositoryID,
		Title:        row.Title,
		Body:         row.Body,
		State:        row.State,
		AuthorID:     row.AuthorID,
		CreatedAt:    created,
		UpdatedAt:    created,
	}
	if row.ClosedAt != nil {
		closed, err := formatTimestamp(*row.ClosedAt)
		if err != nil {
			return issueDTO{}, fmt.Errorf("issue %s closed_at: %w", row.ID, err)
		}
		item.ClosedAt = &closed
	}
	return item, nil
}

func (s *sqlStore) commentsFromRows(ctx context.Context, rows []commentRow) ([]commentDTO, error) {
	authorIDs := make([]string, len(rows))
	for i, row := range rows {
		authorIDs[i] = row.AuthorID
	}
	usernames, err := s.usernamesByID(ctx, authorIDs)
	if err != nil {
		return nil, err
	}
	items := make([]commentDTO, 0, len(rows))
	for _, row := range rows {
		created, err := formatTimestamp(row.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("comment %s created_at: %w", row.ID, err)
		}
		items = append(items, commentDTO{
			ID: row.ID, IssueID: row.IssueID, AuthorUsername: usernames[row.AuthorID],
			Body: row.Body, CreatedAt: created,
		})
	}
	return items, nil
}

func pullRequestDTOsFromRows(rows []pullRequestRow) ([]pullRequestDTO, error) {
	items := make([]pullRequestDTO, 0, len(rows))
	for _, row := range rows {
		created, err := formatTimestamp(row.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("pull request %s created_at: %w", row.ID, err)
		}
		updated, err := formatTimestamp(row.UpdatedAt)
		if err != nil {
			return nil, fmt.Errorf("pull request %s updated_at: %w", row.ID, err)
		}
		items = append(items, pullRequestDTO{
			ID:           row.ID,
			Number:       row.Number,
			RepositoryID: row.RepositoryID,
			Title:        row.Title,
			Description:  row.Description,
			State:        row.State,
			AuthorID:     row.AuthorID,
			SourceBranch: row.SourceBranch,
			TargetBranch: row.TargetBranch,
			CreatedAt:    created,
			UpdatedAt:    updated,
		})
	}
	return items, nil
}
