package repoapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"gorm.io/gorm"
)

type repository struct {
	ID                string
	ProjectID         string
	StorageID         string
	OwnerID           string
	Slug              string
	Visibility        string
	LoreRepositoryID  *string
	LoreRemoteName    string
	ProvisioningState string
	CreatedAt         string
}

func (r repository) isPublic() bool { return r.Visibility == "public" }

type collaborator struct {
	ID           string
	RepositoryID string
	UserID       string
	Role         string
	CreatedAt    string
}

// The row models mirror the legacy table shape exactly. Timestamps stay as
// strings because SQLite keeps RFC3339 text and the portable schema declares
// varchar(64); the surrounding domain types normalize them at the DTO edge.

type repositoryRow struct {
	ID                string  `gorm:"column:id;primaryKey"`
	ProjectID         string  `gorm:"column:project_id"`
	StorageID         string  `gorm:"column:storage_id"`
	OwnerID           string  `gorm:"column:owner_id"`
	Slug              string  `gorm:"column:slug"`
	Visibility        string  `gorm:"column:visibility"`
	LoreRepositoryID  *string `gorm:"column:lore_repository_id"`
	LoreRemoteName    string  `gorm:"column:lore_remote_name"`
	ProvisioningState string  `gorm:"column:provisioning_state"`
	CreatedAt         string  `gorm:"column:created_at"`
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
	ID             string `gorm:"column:id;primaryKey"`
	OrganisationID string `gorm:"column:organisation_id"`
	CreatedAt      string `gorm:"column:created_at"`
}

func (projectRow) TableName() string { return "projects" }

type membershipRow struct {
	ID             string `gorm:"column:id;primaryKey"`
	OrganisationID string `gorm:"column:organisation_id"`
	UserID         string `gorm:"column:user_id"`
	Role           string `gorm:"column:role"`
	CreatedAt      string `gorm:"column:created_at"`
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

func (s *Server) listRepositoriesByOrg(ctx context.Context, orgID string) ([]repository, error) {
	var rows []repositoryRow
	if err := s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Select("repositories.*").
		Joins("JOIN projects ON projects.id = repositories.project_id").
		Where("projects.organisation_id = ?", orgID).
		Order("repositories.slug ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return repositoriesFromRows(rows), nil
}

// candidatesForOwnerSlug returns repositories with the given slug that belong
// to projects in organisations where owner is a member, in membership order.
func (s *Server) candidatesForOwnerSlug(ctx context.Context, owner, slug string) ([]repository, error) {
	var rows []repositoryRow
	if err := s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Select("repositories.*").
		Joins("JOIN projects ON projects.id = repositories.project_id").
		Joins("JOIN memberships ON memberships.organisation_id = projects.organisation_id").
		Joins("JOIN users ON users.id = memberships.user_id").
		Where("users.username = ? AND repositories.slug = ?", owner, slug).
		Order("memberships.created_at ASC, projects.created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return repositoriesFromRows(rows), nil
}

func (s *Server) projectOrg(ctx context.Context, projectID string) (string, error) {
	var row projectRow
	err := s.orm.WithContext(ctx).
		Select("organisation_id").
		Where("id = ?", projectID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", &apiError{status: http.StatusNotFound, message: fmt.Sprintf("project %q", projectID)}
	}
	if err != nil {
		return "", err
	}
	return row.OrganisationID, nil
}

func (s *Server) membershipRole(ctx context.Context, orgID, userID string) (string, bool, error) {
	var row membershipRow
	err := s.orm.WithContext(ctx).
		Where("organisation_id = ? AND user_id = ?", orgID, userID).
		Order("created_at ASC").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return row.Role, true, nil
}

func (s *Server) membershipOrgIDs(ctx context.Context, userID string) ([]string, error) {
	var rows []membershipRow
	if err := s.orm.WithContext(ctx).
		Select("organisation_id").
		Where("user_id = ?", userID).
		Order("created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(rows))
	for _, row := range rows {
		ids = append(ids, row.OrganisationID)
	}
	return ids, nil
}

func (s *Server) projectIDsForOrg(ctx context.Context, orgID string) ([]string, error) {
	var rows []projectRow
	if err := s.orm.WithContext(ctx).
		Select("id").
		Where("organisation_id = ?", orgID).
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

func (s *Server) ownerUsernameForRepository(ctx context.Context, repoID string) (string, error) {
	var row userRow
	err := s.orm.WithContext(ctx).
		Model(&userRow{}).
		Select("users.username").
		Joins("JOIN memberships ON memberships.user_id = users.id").
		Joins("JOIN projects ON projects.organisation_id = memberships.organisation_id").
		Joins("JOIN repositories ON repositories.project_id = projects.id").
		Where("repositories.id = ? AND memberships.role = ?", repoID, "owner").
		Order("memberships.created_at ASC").
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", &apiError{status: http.StatusNotFound, message: "no owner found for organisation"}
	}
	if err != nil {
		return "", err
	}
	return row.Username, nil
}

func (s *Server) collaboratorRole(ctx context.Context, repoID, userID string) (string, bool, error) {
	var row collaboratorRow
	err := s.orm.WithContext(ctx).
		Where("repository_id = ? AND user_id = ?", repoID, userID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return row.Role, true, nil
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

func (s *Server) insertRepository(ctx context.Context, repo repository) error {
	return s.orm.WithContext(ctx).Create(&repositoryRow{
		ID:                repo.ID,
		ProjectID:         repo.ProjectID,
		StorageID:         repo.StorageID,
		OwnerID:           repo.OwnerID,
		Slug:              repo.Slug,
		Visibility:        repo.Visibility,
		LoreRepositoryID:  repo.LoreRepositoryID,
		LoreRemoteName:    repo.LoreRemoteName,
		ProvisioningState: repo.ProvisioningState,
		CreatedAt:         repo.CreatedAt,
	}).Error
}

func (s *Server) updateRepositoryRow(ctx context.Context, id, slug, visibility string) error {
	result := s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Where("id = ?", id).
		Updates(map[string]any{"slug": slug, "visibility": visibility})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &apiError{status: http.StatusNotFound, message: fmt.Sprintf("repository %q", id)}
	}
	return nil
}

func (s *Server) deleteRepositoryRow(ctx context.Context, id string) error {
	result := s.orm.WithContext(ctx).Where("id = ?", id).Delete(&repositoryRow{})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &apiError{status: http.StatusNotFound, message: fmt.Sprintf("repository %q", id)}
	}
	return nil
}

func (s *Server) markProvisioning(ctx context.Context, id, from string) error {
	result := s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Where("id = ? AND provisioning_state = ?", id, from).
		Update("provisioning_state", "provisioning")
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &apiError{status: http.StatusConflict, message: "stale provisioning state"}
	}
	return nil
}

// setPendingLoreID records the immutable Lore identity before provisioning
// touches the daemon. Callers retry with this value, which stock Lore treats
// idempotently.
func (s *Server) setPendingLoreID(ctx context.Context, id, loreID string) error {
	result := s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Where("id = ? AND (lore_repository_id IS NULL OR lore_repository_id = '')", id).
		Update("lore_repository_id", loreID)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &apiError{status: http.StatusConflict, message: "repository identity is already set"}
	}
	return nil
}

func (s *Server) markActive(ctx context.Context, id, loreID string) error {
	result := s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Where("id = ? AND provisioning_state = ?", id, "provisioning").
		Updates(map[string]any{"lore_repository_id": loreID, "provisioning_state": "active"})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return &apiError{status: http.StatusConflict, message: "stale provisioning state"}
	}
	return nil
}

func (s *Server) markFailed(ctx context.Context, id string) {
	_ = s.orm.WithContext(ctx).
		Model(&repositoryRow{}).
		Where("id = ? AND provisioning_state = ?", id, "provisioning").
		Update("provisioning_state", "failed").Error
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
		ID:                row.ID,
		ProjectID:         row.ProjectID,
		StorageID:         row.StorageID,
		OwnerID:           row.OwnerID,
		Slug:              row.Slug,
		Visibility:        row.Visibility,
		LoreRepositoryID:  row.LoreRepositoryID,
		LoreRemoteName:    row.LoreRemoteName,
		ProvisioningState: row.ProvisioningState,
		CreatedAt:         row.CreatedAt,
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
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC().Format(time.RFC3339)
		}
	}
	return value
}
