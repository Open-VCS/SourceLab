package repoapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/teamprofile"
	"github.com/Open-VCS/SourceLab/internal/timeutil"
	"gorm.io/gorm"
)

type repository struct {
	TemplateSharingGeneration string
	ID                        string
	ProjectID                 string
	StorageID                 string
	OwnerID                   string
	Slug                      string
	Description               string
	Website                   string
	Topics                    []string
	Visibility                string
	Archived                  bool
	IssuesEnabled             bool
	PullsEnabled              bool
	LoreRepositoryID          *string
	LoreRemoteName            string
	ProvisioningState         string
	IconVersion               string
	CreatedAt                 string
}

func (r repository) isPublic() bool { return r.Visibility == "public" }

// isUserVisible reports whether a repository should appear in normal listings
// and pages. Only verified repositories can be read or used.
func (r repository) isUserVisible() bool {
	return r.ProvisioningState == "active"
}

type collaborator struct {
	ID           string
	RepositoryID string
	UserID       string
	Role         string
	CreatedAt    string
}

// The row models mirror the shared table shape exactly. Timestamps stay as
// strings because SQLite keeps RFC3339 text and the portable schema declares
// varchar(64); the surrounding domain types normalize them at the DTO edge.

type repositoryRow struct {
	TemplateSharingGeneration string  `gorm:"column:template_sharing_generation"`
	ID                        string  `gorm:"column:id;primaryKey"`
	ProjectID                 string  `gorm:"column:project_id"`
	StorageID                 string  `gorm:"column:storage_id"`
	OwnerID                   string  `gorm:"column:owner_id"`
	Slug                      string  `gorm:"column:slug"`
	Description               string  `gorm:"column:description"`
	Website                   string  `gorm:"column:website"`
	TopicsData                string  `gorm:"column:topics_data"`
	Visibility                string  `gorm:"column:visibility"`
	Archived                  bool    `gorm:"column:archived"`
	IssuesEnabled             bool    `gorm:"column:issues_enabled"`
	PullsEnabled              bool    `gorm:"column:pulls_enabled"`
	LoreRepositoryID          *string `gorm:"column:lore_repository_id"`
	LoreRemoteName            string  `gorm:"column:lore_remote_name"`
	ProvisioningState         string  `gorm:"column:provisioning_state"`
	IconVersion               string  `gorm:"column:icon_version"`
	CreatedAt                 string  `gorm:"column:created_at"`
}

func (repositoryRow) TableName() string { return "repositories" }

type collaboratorRow struct {
	ID           string `gorm:"column:id;primaryKey"`
	RepositoryID string `gorm:"column:repository_id"`
	UserID       string `gorm:"column:user_id"`
	Role         string `gorm:"column:role"`
	CreatedAt    string `gorm:"column:created_at"`
}

func (collaboratorRow) TableName() string { return "repository_collaborators" }

type userRow struct {
	ID       string `gorm:"column:id;primaryKey"`
	Username string `gorm:"column:username"`
}

func (userRow) TableName() string { return "users" }

type projectRow struct {
	ID        string `gorm:"column:id;primaryKey"`
	TeamID    string `gorm:"column:team_id"`
	CreatedAt string `gorm:"column:created_at"`
}

func (projectRow) TableName() string { return "projects" }

type membershipRow struct {
	ID        string `gorm:"column:id;primaryKey"`
	TeamID    string `gorm:"column:team_id"`
	UserID    string `gorm:"column:user_id"`
	Role      string `gorm:"column:role"`
	CreatedAt string `gorm:"column:created_at"`
}

func (membershipRow) TableName() string { return "memberships" }

func (s *Server) findRepository(ctx context.Context, id string) (*repository, error) {
	var row repositoryRow
	err := s.orm.WithContext(ctx).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	repo := repositoryFromRow(row)
	return &repo, nil
}

func (s *Server) getRepositoryByProjectSlug(ctx context.Context, projectID, slug string) (*repository, error) {
	var row repositoryRow
	err := s.orm.WithContext(ctx).
		Where("project_id = ? AND slug = ?", projectID, slug).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	repo := repositoryFromRow(row)
	return &repo, nil
}

func (s *Server) listRepositoriesByProject(ctx context.Context, projectID string) ([]repository, error) {
	var rows []repositoryRow
	if err := s.orm.WithContext(ctx).
		Where("project_id = ?", projectID).
		Order("slug ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return repositoriesFromRows(rows), nil
}

// searchRepositoriesByMetadata matches repository slug, description, and owner
// username case-insensitively. LOWER is portable across SQLite, PostgreSQL,
// MySQL, and MariaDB; LIKE wildcards in the caller's term are removed so the
// value is treated as literal text.
func (s *Server) searchRepositoriesByMetadata(ctx context.Context, query string, limit int, publicOnly bool) ([]repository, error) {
	term := strings.TrimSpace(strings.Map(func(char rune) rune {
		switch char {
		case '%', '_', '\\':
			return -1
		default:
			return char
		}
	}, strings.ToLower(query)))
	if term == "" && query != "" {
		return []repository{}, nil
	}
	pattern := "%" + term + "%"
	var rows []repositoryRow
	db := s.orm.WithContext(ctx)
	if publicOnly {
		db = db.Where("repositories.visibility = ?", "public")
	}
	if err := db.Model(&repositoryRow{}).
		Select("repositories.*").
		Joins("JOIN users ON users.id = repositories.owner_id").
		Where("repositories.provisioning_state = ?", "active").
		Where("LOWER(repositories.slug) LIKE ? OR LOWER(repositories.description) LIKE ? OR LOWER(users.username) LIKE ?",
			pattern, pattern, pattern).
		Order("LOWER(repositories.slug) ASC, repositories.created_at ASC, repositories.id ASC").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return repositoriesFromRows(rows), nil
}

func (s *Server) listRepositoriesByOwner(ctx context.Context, ownerID string) ([]repository, error) {
	var rows []repositoryRow
	if err := s.orm.WithContext(ctx).
		Where("owner_id = ?", ownerID).
		Order("slug ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return repositoriesFromRows(rows), nil
}

func (s *Server) listRepositoriesByOrg(ctx context.Context, orgID string) ([]repository, error) {
	var rows []repositoryRow
	if err := s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Select("repositories.*").
		Joins("JOIN projects ON projects.id = repositories.project_id").
		Where("projects.team_id = ?", orgID).
		Order("repositories.slug ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return repositoriesFromRows(rows), nil
}

// candidatesForOwnerSlug returns repositories with the given slug whose owner
// is the named user. Repository ownership is stored on the repository row and
// can be transferred, so this is the authority rather than teamNamespace
// membership.
func (s *Server) candidatesForOwnerSlug(ctx context.Context, owner, slug string) ([]repository, error) {
	var rows []repositoryRow
	query := s.orm.WithContext(ctx).Model(&repositoryRow{}).Select("repositories.*")
	if _, special := teamprofile.RequiredVisibility(slug); special {
		query = query.Joins("JOIN projects ON projects.id = repositories.project_id").
			Joins("JOIN teams ON teams.id = projects.team_id").
			Where("teams.slug = ? AND repositories.slug = ?", owner, slug)
	} else {
		query = query.Joins("JOIN users ON users.id = repositories.owner_id").
			Where(accountnamespace.UsernameOrAliasSQL("users")+" AND repositories.slug = ?", owner, accountnamespace.AliasKey(owner), slug)
	}
	if err := query.Order("repositories.created_at ASC").Find(&rows).Error; err != nil {
		return nil, err
	}
	return repositoriesFromRows(rows), nil
}

func (s *Server) readACLRow(ctx context.Context, statement string, args ...any) *sql.Row {
	return s.orm.WithContext(ctx).Raw(statement, args...).Row()
}

func (s *Server) projectOrg(ctx context.Context, projectID string) (string, error) {
	org, found, err := repositoryacl.ProjectTeamNamespace(ctx, s.readACLRow, projectID)
	if err != nil {
		return "", err
	}
	if !found {
		return "", &apiError{status: http.StatusNotFound, message: fmt.Sprintf("project %q", projectID)}
	}
	return org, nil
}

func (s *Server) membershipRole(ctx context.Context, orgID, userID string) (string, bool, error) {
	return repositoryacl.MembershipRole(ctx, s.readACLRow, orgID, userID)
}

func (s *Server) membershipTeamNamespaceIDs(ctx context.Context, userID string) ([]string, error) {
	var rows []membershipRow
	if err := s.orm.WithContext(ctx).
		Select("team_id").
		Where("user_id = ?", userID).
		Order("created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.TeamID)
	}
	return ids, nil
}

func (s *Server) projectIDsForOrg(ctx context.Context, orgID string) ([]string, error) {
	var rows []projectRow
	if err := s.orm.WithContext(ctx).
		Select("id").
		Where("team_id = ?", orgID).
		Order("created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.ID)
	}
	return ids, nil
}

func (s *Server) usernameByID(ctx context.Context, userID string) (string, error) {
	var row userRow
	err := s.orm.WithContext(ctx).
		Select("username").
		Where("id = ?", userID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", &apiError{status: http.StatusNotFound, message: fmt.Sprintf("user %q", userID)}
	}
	if err != nil {
		return "", err
	}
	return row.Username, nil
}

func (s *Server) userIDByUsername(ctx context.Context, username string) (string, error) {
	var row userRow
	err := s.orm.WithContext(ctx).
		Select("id").
		Where("username = ?", username).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", &apiError{status: http.StatusNotFound, message: fmt.Sprintf("user %q", username)}
	}
	if err != nil {
		return "", err
	}
	return row.ID, nil
}

func (s *Server) teamNamespaceSlugByID(ctx context.Context, id string) (string, error) {
	var row struct{ Slug string }
	if err := s.orm.WithContext(ctx).Table("teams").Select("slug").Where("id = ?", id).Take(&row).Error; err != nil {
		return "", err
	}
	return row.Slug, nil
}

func (s *Server) repositoryRouteNamespace(ctx context.Context, repo *repository) (string, error) {
	if _, special := teamprofile.RequiredVisibility(repo.Slug); special {
		id, err := s.projectOrg(ctx, repo.ProjectID)
		if err != nil {
			return "", err
		}
		return s.teamNamespaceSlugByID(ctx, id)
	}
	return s.ownerUsernameForRepository(ctx, repo.ID)
}
func (s *Server) ownerUsernameForRepository(ctx context.Context, repoID string) (string, error) {
	var row userRow
	err := s.orm.WithContext(ctx).
		Model(&userRow{}).
		Select("users.username").
		Joins("JOIN repositories ON repositories.owner_id = users.id").
		Where("repositories.id = ?", repoID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", &apiError{status: http.StatusNotFound, message: "no owner found for repository"}
	}
	if err != nil {
		return "", err
	}
	return row.Username, nil
}

func (s *Server) collaboratorRole(ctx context.Context, repoID, userID string) (string, bool, error) {
	return repositoryacl.DirectRole(ctx, s.readACLRow, repoID, userID)
}

func (s *Server) listCollaboratorRows(ctx context.Context, repoID string) ([]collaborator, error) {
	var rows []collaboratorRow
	if err := s.orm.WithContext(ctx).
		Where("repository_id = ?", repoID).
		Order("created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	collaborators := make([]collaborator, 0, len(rows))
	for _, row := range rows {
		collaborators = append(collaborators, collaboratorFromRow(row))
	}
	return collaborators, nil
}

func repositoryRowFor(repo repository) *repositoryRow {
	return &repositoryRow{
		ID:                repo.ID,
		ProjectID:         repo.ProjectID,
		StorageID:         repo.StorageID,
		OwnerID:           repo.OwnerID,
		Slug:              repo.Slug,
		Description:       repo.Description,
		Visibility:        repo.Visibility,
		Archived:          repo.Archived,
		IssuesEnabled:     repo.IssuesEnabled,
		PullsEnabled:      repo.PullsEnabled,
		LoreRepositoryID:  repo.LoreRepositoryID,
		LoreRemoteName:    repo.LoreRemoteName,
		ProvisioningState: repo.ProvisioningState,
		CreatedAt:         repo.CreatedAt,
	}
}

// updateRepositorySettings writes the mutable repository metadata as one row
// update. Callers validate names and permissions first. Some engines report
// zero changed rows when the values are unchanged, so a no-op is not an error.
func (s *Server) updateRepositorySettings(ctx context.Context, id string, updates map[string]any) error {
	db := s.orm.WithContext(ctx)
	_, transfer := updates["owner_id"]
	visibility, changingVisibility := updates["visibility"]
	if updates["archived"] == true || transfer || changingVisibility && visibility != "public" {
		updates["template_sharing_generation"] = ""
	}
	if updates["archived"] == true || transfer {
		updates["access_group_grant_generation"] = gorm.Expr("access_group_grant_generation + 1")
		if err := db.Model(&repositoryRow{}).Where("id = ?", id).Updates(updates).Error; err != nil {
			return err
		}
		if err := store.DeleteTeamReadRepositoryGrants(db, id); err != nil {
			return err
		}
		if transfer {
			if err := db.Exec("DELETE FROM team_milestone_issues WHERE repository_id = ?", id).Error; err != nil {
				return err
			}
		}
		return db.Exec("DELETE FROM access_group_repositories WHERE repository_id = ?", id).Error
	}
	return db.Model(&repositoryRow{}).Where("id = ?", id).Updates(updates).Error
}

func (s *Server) updateCollaboratorRole(ctx context.Context, repoID, userID, role string) error {
	result := s.orm.WithContext(ctx).
		Model(&collaboratorRow{}).
		Where("repository_id = ? AND user_id = ?", repoID, userID).
		Update("role", role)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &apiError{status: http.StatusNotFound, message: "collaborator not found"}
	}
	return nil
}

// repositorySlugOwnedBy reports whether another repository with the same slug
// is already owned by userID. It prevents two repositories addressing the same
// owner/name path after a rename or ownership transfer.
func (s *Server) repositorySlugOwnedBy(ctx context.Context, ownerID, slug, excludeID string) (bool, error) {
	if _, special := teamprofile.RequiredVisibility(slug); special {
		// Profile names are scoped to the teamNamespace via their stable, unique native name.
		return false, nil
	}
	var count int64
	err := s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Where("owner_id = ? AND slug = ? AND id <> ?", ownerID, slug, excludeID).
		Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (s *Server) searchUsers(ctx context.Context, query string, limit int) ([]userSummary, error) {
	pattern := strings.ToLower(strings.TrimSpace(query)) + "%"
	var rows []userRow
	if err := s.orm.WithContext(ctx).
		Select("id, username").
		Where("LOWER(username) LIKE ?", pattern).
		Order("username ASC").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return nil, err
	}
	users := make([]userSummary, 0, len(rows))
	for _, row := range rows {
		users = append(users, userSummary{ID: row.ID, Username: row.Username})
	}
	return users, nil
}

// setProvisioningState records a lifecycle transition used by deletion so an
// interrupted remote delete can be retried without losing the repository row.
func (s *Server) setProvisioningState(ctx context.Context, id, state string) error {
	return s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Where("id = ?", id).
		Update("provisioning_state", state).Error
}

// deleteRepositoryMetadata removes the repository row and the SourceLab data
// scoped to it. It runs in one transaction so a failure leaves the row intact
// for a retry.
func (s *Server) deleteRepositoryMetadata(ctx context.Context, id string) error {
	return s.deleteRepositoryMetadataAfter(ctx, id, nil)
}

func (s *Server) deleteRepositoryMetadataAfter(ctx context.Context, id string, authorize func(*gorm.DB) (bool, error), options ...*sql.TxOptions) error {
	unlock, err := s.acquirePackagePublication(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Issue relationship and custom-field writers take this same repository
		// fence before checking current state and writing their scoped records.
		if err := tx.Exec("UPDATE repositories SET id=id WHERE id=?", id).Error; err != nil {
			return err
		}
		if authorize != nil {
			proceed, err := authorize(tx)
			if err != nil || !proceed {
				return err
			}
		}
		if err := s.queueDeletedRepositoryPackageRemovals(tx, id); err != nil {
			return err
		}
		// Serialize with a writer that has already passed its repository
		// state check before this deletion reserved the repository.
		if err := tx.Exec("UPDATE pull_requests SET id=id WHERE repository_id=?", id).Error; err != nil {
			return err
		}
		if err := store.DeleteTeamReadRepositoryGrants(tx, id); err != nil {
			return err
		}
		statements := []string{
			`DELETE FROM issue_comments WHERE issue_id IN (SELECT id FROM issues WHERE repository_id = ?)`,
			`DELETE FROM issue_board_cards WHERE repository_id = ?`,
			`DELETE FROM issue_parents WHERE repository_id = ?`,
			`DELETE FROM issue_dependencies WHERE repository_id = ?`,
			`DELETE FROM issue_duplicates WHERE repository_id = ?`,
			`DELETE FROM team_project_board_cards WHERE repository_id = ?`,
			`DELETE FROM team_milestone_issues WHERE repository_id = ?`,
			`DELETE FROM access_group_repositories WHERE repository_id = ?`,
			`DELETE FROM access_group_repository_lineage WHERE repository_id = ?`,
			`DELETE FROM issue_boards WHERE repository_id = ?`,
			`DELETE FROM issue_field_values WHERE repository_id = ?`,
			`DELETE FROM issue_field_choices WHERE repository_id = ?`,
			`DELETE FROM issue_field_definitions WHERE repository_id = ?`,
			`DELETE FROM issues WHERE repository_id = ?`,
			`DELETE FROM pull_review_replies WHERE thread_id IN (SELECT t.id FROM pull_review_threads t JOIN pull_requests p ON p.id=t.pull_id WHERE p.repository_id = ?)`,
			`DELETE FROM pull_reviewed_files WHERE pull_id IN (SELECT id FROM pull_requests WHERE repository_id = ?)`,
			`DELETE FROM pull_review_drafts WHERE pull_id IN (SELECT id FROM pull_requests WHERE repository_id = ?)`,
			`DELETE FROM pull_review_threads WHERE pull_id IN (SELECT id FROM pull_requests WHERE repository_id = ?)`,
			`DELETE FROM pull_request_discussion WHERE pull_request_id IN (SELECT id FROM pull_requests WHERE repository_id = ?)`,
			`DELETE FROM pull_request_people WHERE pull_request_id IN (SELECT id FROM pull_requests WHERE repository_id = ?)`,
			`DELETE FROM web_merge_jobs WHERE repository_id = ?`,
			`DELETE FROM mirror_resolution_reviews WHERE pull_id IN (SELECT id FROM pull_requests WHERE repository_id = ?)`,
			`DELETE FROM repository_mirror_jobs WHERE repository_id = ?`,
			`DELETE FROM managed_mirror_peers WHERE repository_id = ?`,
			`DELETE FROM pull_comparison_versions WHERE pull_id IN (SELECT id FROM pull_requests WHERE repository_id = ?)`,
			`DELETE FROM pull_requests WHERE repository_id = ?`,
			`DELETE FROM user_work_visits WHERE repository_id = ?`,
			`DELETE FROM user_work_stars WHERE repository_id = ?`,
			`DELETE FROM repository_notification_reads WHERE watch_id IN (SELECT id FROM repository_watches WHERE repository_id = ?)`,
			`DELETE FROM repository_watches WHERE repository_id = ?`,
			`DELETE FROM user_work_todos WHERE repository_id = ?`,
			`DELETE FROM work_lore_revisions WHERE repository_id = ?`,
			`DELETE FROM work_lore_native_cursors WHERE repository_id = ?`,
			`DELETE FROM repository_releases WHERE repository_id = ?`,
			`DELETE FROM repository_webhook_deliveries WHERE endpoint_id IN (SELECT id FROM repository_webhooks WHERE repository_id = ?)`,
			`DELETE FROM repository_webhook_branch_subscriptions WHERE repository_id = ?`,
			`DELETE FROM repository_webhooks WHERE repository_id = ?`,
			`DELETE FROM repository_package_blobs WHERE package_id IN (SELECT id FROM repository_packages WHERE repository_id = ?)`,
			`DELETE FROM repository_packages WHERE repository_id = ?`,
			`DELETE FROM revision_status_reports WHERE repository_id = ?`,
			`DELETE FROM ci_repository_variables WHERE repository_id = ?`,
			`DELETE FROM ci_pipeline_cache_entries WHERE repository_id = ?`,
			`DELETE FROM ci_deployment_targets WHERE repository_id = ?`,
			`DELETE FROM revision_status_credentials WHERE repository_id = ?`,
			`DELETE FROM repository_metadata_tokens WHERE repository_id = ?`,
			`DELETE FROM issue_label_bots WHERE repository_id = ?`,
			`DELETE FROM required_revision_checks WHERE repository_id = ?`,
			`DELETE FROM repository_collaborators WHERE repository_id = ?`,
			`DELETE FROM repository_lore_tokens WHERE repository_id = ?`,
			`DELETE FROM repository_registry_credentials WHERE repository_id = ?`,
			`DELETE FROM revision_status_service_identities WHERE repository_id = ?`,
			`DELETE FROM repository_icons WHERE repository_id = ?`,
			`DELETE FROM repositories WHERE id = ?`,
		}
		for _, statement := range statements {
			if err := tx.Exec(statement, id).Error; err != nil {
				return err
			}
		}
		return nil
	}, options...)
}

func (s *Server) insertCollaborator(ctx context.Context, c collaborator) error {
	return s.orm.WithContext(ctx).Create(&collaboratorRow{
		ID:           c.ID,
		RepositoryID: c.RepositoryID,
		UserID:       c.UserID,
		Role:         c.Role,
		CreatedAt:    c.CreatedAt,
	}).Error
}

func (s *Server) deleteCollaboratorRow(ctx context.Context, repoID, userID string) error {
	result := s.orm.WithContext(ctx).
		Where("repository_id = ? AND user_id = ?", repoID, userID).
		Delete(&collaboratorRow{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &apiError{status: http.StatusNotFound, message: "collaborator not found"}
	}
	return nil
}

func repositoryFromRow(row repositoryRow) repository {
	return repository{
		TemplateSharingGeneration: row.TemplateSharingGeneration,
		ID:                        row.ID,
		ProjectID:                 row.ProjectID,
		StorageID:                 row.StorageID,
		OwnerID:                   row.OwnerID,
		Slug:                      row.Slug,
		Description:               row.Description,
		Website:                   row.Website,
		Topics:                    storedRepositoryTopics(row.TopicsData),
		Visibility:                row.Visibility,
		Archived:                  row.Archived,
		IssuesEnabled:             row.IssuesEnabled,
		PullsEnabled:              row.PullsEnabled,
		LoreRepositoryID:          row.LoreRepositoryID,
		LoreRemoteName:            row.LoreRemoteName,
		ProvisioningState:         row.ProvisioningState,
		IconVersion:               row.IconVersion,
		CreatedAt:                 row.CreatedAt,
	}
}

func repositoriesFromRows(rows []repositoryRow) []repository {
	repos := make([]repository, 0, len(rows))
	for _, row := range rows {
		repos = append(repos, repositoryFromRow(row))
	}
	return repos
}

func collaboratorFromRow(row collaboratorRow) collaborator {
	return collaborator{
		ID:           row.ID,
		RepositoryID: row.RepositoryID,
		UserID:       row.UserID,
		Role:         row.Role,
		CreatedAt:    row.CreatedAt,
	}
}

func normalizeTimestamp(value string) string {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999+00:00",
		"2006-01-02 15:04:05",
	}
	if parsed, ok := timeutil.ParseFirst(value, layouts); ok {
		return parsed.UTC().Format(time.RFC3339)
	}
	return value
}
