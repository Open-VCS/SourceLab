package repoapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"time"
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

func (s *Server) findRepository(ctx context.Context, id string) (*repository, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, storage_id, owner_id, slug, visibility,
		       lore_repository_id, lore_remote_name, provisioning_state, created_at
		FROM repositories WHERE id = ?`, id)
	return scanRepository(row)
}

func (s *Server) getRepositoryByProjectSlug(ctx context.Context, projectID, slug string) (*repository, error) {
	row := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, storage_id, owner_id, slug, visibility,
		       lore_repository_id, lore_remote_name, provisioning_state, created_at
		FROM repositories WHERE project_id = ? AND slug = ?`, projectID, slug)
	return scanRepository(row)
}

func (s *Server) listRepositoriesByProject(ctx context.Context, projectID string) ([]repository, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, storage_id, owner_id, slug, visibility,
		       lore_repository_id, lore_remote_name, provisioning_state, created_at
		FROM repositories WHERE project_id = ? ORDER BY slug`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRepositories(rows)
}

func (s *Server) listRepositoriesByOrg(ctx context.Context, orgID string) ([]repository, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.project_id, r.storage_id, r.owner_id, r.slug, r.visibility,
		       r.lore_repository_id, r.lore_remote_name, r.provisioning_state, r.created_at
		FROM repositories r
		JOIN projects p ON p.id = r.project_id
		WHERE p.organisation_id = ?
		ORDER BY r.slug`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRepositories(rows)
}

// candidatesForOwnerSlug returns repositories with the given slug that belong
// to projects in organisations where owner is a member, in membership order.
func (s *Server) candidatesForOwnerSlug(ctx context.Context, owner, slug string) ([]repository, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.project_id, r.storage_id, r.owner_id, r.slug, r.visibility,
		       r.lore_repository_id, r.lore_remote_name, r.provisioning_state, r.created_at
		FROM repositories r
		JOIN projects p ON p.id = r.project_id
		JOIN memberships m ON m.organisation_id = p.organisation_id
		JOIN users u ON u.id = m.user_id
		WHERE u.username = ? AND r.slug = ?
		ORDER BY m.created_at, p.created_at`, owner, slug)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanRepositories(rows)
}

func (s *Server) projectOrg(ctx context.Context, projectID string) (string, error) {
	var orgID string
	err := s.db.QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, projectID).Scan(&orgID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", &apiError{status: 404, message: fmt.Sprintf("project %q", projectID)}
	}
	if err != nil {
		return "", err
	}
	return orgID, nil
}

func (s *Server) membershipRole(ctx context.Context, orgID, userID string) (string, bool, error) {
	var role string
	err := s.db.QueryRowContext(ctx, `
		SELECT role FROM memberships WHERE organisation_id = ? AND user_id = ?
		ORDER BY created_at LIMIT 1`, orgID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return role, true, nil
}

func (s *Server) membershipOrgIDs(ctx context.Context, userID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT organisation_id FROM memberships WHERE user_id = ? ORDER BY created_at`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Server) projectIDsForOrg(ctx context.Context, orgID string) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id FROM projects WHERE organisation_id = ? ORDER BY created_at`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Server) usernameByID(ctx context.Context, userID string) (string, error) {
	var username string
	err := s.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, userID).Scan(&username)
	if errors.Is(err, sql.ErrNoRows) {
		return "", &apiError{status: 404, message: fmt.Sprintf("user %q", userID)}
	}
	if err != nil {
		return "", err
	}
	return username, nil
}

func (s *Server) userIDByUsername(ctx context.Context, username string) (string, error) {
	var id string
	err := s.db.QueryRowContext(ctx, `SELECT id FROM users WHERE username = ?`, username).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", &apiError{status: 404, message: fmt.Sprintf("user %q", username)}
	}
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Server) ownerUsernameForRepository(ctx context.Context, repoID string) (string, error) {
	var username string
	err := s.db.QueryRowContext(ctx, `
		SELECT u.username
		FROM repositories r
		JOIN projects p ON p.id = r.project_id
		JOIN memberships m ON m.organisation_id = p.organisation_id
		JOIN users u ON u.id = m.user_id
		WHERE r.id = ? AND m.role = 'owner'
		ORDER BY m.created_at LIMIT 1`, repoID).Scan(&username)
	if errors.Is(err, sql.ErrNoRows) {
		return "", &apiError{status: 404, message: "no owner found for organisation"}
	}
	if err != nil {
		return "", err
	}
	return username, nil
}

func (s *Server) collaboratorRole(ctx context.Context, repoID, userID string) (string, bool, error) {
	var role string
	err := s.db.QueryRowContext(ctx, `
		SELECT role FROM repository_collaborators
		WHERE repository_id = ? AND user_id = ? LIMIT 1`, repoID, userID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return role, true, nil
}

func (s *Server) listCollaboratorRows(ctx context.Context, repoID string) ([]collaborator, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, repository_id, user_id, role, created_at
		FROM repository_collaborators WHERE repository_id = ?
		ORDER BY created_at`, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var collaborators []collaborator
	for rows.Next() {
		var c collaborator
		if err := rows.Scan(&c.ID, &c.RepositoryID, &c.UserID, &c.Role, &c.CreatedAt); err != nil {
			return nil, err
		}
		collaborators = append(collaborators, c)
	}
	return collaborators, rows.Err()
}

func (s *Server) insertRepository(ctx context.Context, repo repository) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO repositories
			(id, project_id, storage_id, owner_id, slug, visibility,
			 lore_repository_id, lore_remote_name, provisioning_state, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		repo.ID, repo.ProjectID, repo.StorageID, repo.OwnerID, repo.Slug,
		repo.Visibility, repo.LoreRepositoryID, repo.LoreRemoteName,
		repo.ProvisioningState, repo.CreatedAt)
	return err
}

func (s *Server) updateRepositoryRow(ctx context.Context, id, slug, visibility string) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET slug = ?, visibility = ? WHERE id = ?`, slug, visibility, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return &apiError{status: 404, message: fmt.Sprintf("repository %q", id)}
	}
	return nil
}

func (s *Server) deleteRepositoryRow(ctx context.Context, id string) error {
	result, err := s.db.ExecContext(ctx, `DELETE FROM repositories WHERE id = ?`, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return &apiError{status: 404, message: fmt.Sprintf("repository %q", id)}
	}
	return nil
}

func (s *Server) markProvisioning(ctx context.Context, id, from string) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET provisioning_state = 'provisioning'
		 WHERE id = ? AND provisioning_state = ?`, id, from)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return &apiError{status: 409, message: "stale provisioning state"}
	}
	return nil
}

// setPendingLoreID records the immutable Lore identity before provisioning
// touches the daemon. Callers retry with this value, which stock Lore treats
// idempotently.
func (s *Server) setPendingLoreID(ctx context.Context, id, loreID string) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET lore_repository_id = ?
		 WHERE id = ? AND (lore_repository_id IS NULL OR lore_repository_id = '')`,
		loreID, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return &apiError{status: http.StatusConflict, message: "repository identity is already set"}
	}
	return nil
}

func (s *Server) markActive(ctx context.Context, id, loreID string) error {
	result, err := s.db.ExecContext(ctx,
		`UPDATE repositories SET lore_repository_id = ?, provisioning_state = 'active'
		 WHERE id = ? AND provisioning_state = 'provisioning'`, loreID, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return &apiError{status: 409, message: "stale provisioning state"}
	}
	return nil
}

func (s *Server) markFailed(ctx context.Context, id string) {
	_, _ = s.db.ExecContext(ctx,
		`UPDATE repositories SET provisioning_state = 'failed'
		 WHERE id = ? AND provisioning_state = 'provisioning'`, id)
}

func (s *Server) insertCollaborator(ctx context.Context, c collaborator) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO repository_collaborators (id, repository_id, user_id, role, created_at)
		VALUES (?, ?, ?, ?, ?)`, c.ID, c.RepositoryID, c.UserID, c.Role, c.CreatedAt)
	return err
}

func (s *Server) deleteCollaboratorRow(ctx context.Context, repoID, userID string) error {
	result, err := s.db.ExecContext(ctx,
		`DELETE FROM repository_collaborators WHERE repository_id = ? AND user_id = ?`, repoID, userID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return &apiError{status: 404, message: "collaborator not found"}
	}
	return nil
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanRepository(row rowScanner) (*repository, error) {
	var repo repository
	var loreID sql.NullString
	err := row.Scan(
		&repo.ID, &repo.ProjectID, &repo.StorageID, &repo.OwnerID, &repo.Slug,
		&repo.Visibility, &loreID, &repo.LoreRemoteName, &repo.ProvisioningState,
		&repo.CreatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if loreID.Valid {
		value := loreID.String
		repo.LoreRepositoryID = &value
	}
	return &repo, nil
}

func scanRepositories(rows *sql.Rows) ([]repository, error) {
	var repos []repository
	for rows.Next() {
		repo, err := scanRepository(rows)
		if err != nil {
			return nil, err
		}
		repos = append(repos, *repo)
	}
	return repos, rows.Err()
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
