package issueapi

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	errNotFound  = errors.New("not found")
	errForbidden = errors.New("insufficient permissions")
)

// permission models the organisation-role permissions that gate issue and
// comment operations.
type permission int

const (
	permViewRepository permission = iota
	permCreateIssue
	permCommentOnIssue
	permAdministerRepository
)

// store is the persistence seam used by the HTTP handlers. The SQL
// implementation below targets the existing SourceLab schema; tests provide a
// stub implementation.
type store interface {
	// Listings.
	authorizeRepository(ctx context.Context, repositoryID, userID string) error
	authorizeIssue(ctx context.Context, issueID, userID string) error
	listRepositoryIssues(ctx context.Context, repositoryID, state string, limit, offset int) ([]issueDTO, int, error)
	listUserIssues(ctx context.Context, userID string) ([]issueDTO, error)
	listIssueComments(ctx context.Context, issueID string, limit, offset int) ([]commentDTO, int, error)
	listUserPullRequests(ctx context.Context, userID string) ([]pullRequestDTO, error)

	// Issue point lookups and mutations.
	createIssue(ctx context.Context, repositoryID, authorID, title, body string) (issueDTO, error)
	getIssue(ctx context.Context, issueID, userID string) (issueDTO, error)
	updateIssue(ctx context.Context, issueID, userID, title, body, state string) (issueDTO, error)
	closeIssue(ctx context.Context, issueID, userID string) (issueDTO, error)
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
	ID           string  `json:"id"`
	RepositoryID string  `json:"repository_id"`
	Title        string  `json:"title"`
	Body         string  `json:"body"`
	State        string  `json:"state"`
	AuthorID     string  `json:"author_id"`
	CreatedAt    string  `json:"created_at"`
	UpdatedAt    string  `json:"updated_at"`
	ClosedAt     *string `json:"closed_at,omitempty"`
}

// commentDTO matches the existing comment response body.
type commentDTO struct {
	ID        string `json:"id"`
	IssueID   string `json:"issue_id"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

// pullRequestDTO matches the frontend pull request schema.
type pullRequestDTO struct {
	ID           string `json:"id"`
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

var _ store = (*sqlStore)(nil)

type sqlStore struct {
	db *sql.DB
}

func newSQLStore(db *sql.DB) *sqlStore {
	return &sqlStore{db: db}
}

// repositoryRole resolves the caller's organisation role for a repository.
// A missing repository is reported as not found; a missing membership or an
// unusable role is reported as forbidden.
func (s *sqlStore) repositoryRole(ctx context.Context, repositoryID, userID string) (string, error) {
	var role sql.NullString
	err := s.db.QueryRowContext(ctx, `
		SELECT m.role
		FROM repositories r
		JOIN projects p ON p.id = r.project_id
		LEFT JOIN memberships m
			ON m.organisation_id = p.organisation_id AND m.user_id = ?
		WHERE r.id = ?`, userID, repositoryID).Scan(&role)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: repository %s", errNotFound, repositoryID)
	}
	if err != nil {
		return "", err
	}
	if !role.Valid {
		return "", fmt.Errorf("%w: repository %s", errForbidden, repositoryID)
	}
	return role.String, nil
}

func (s *sqlStore) authorizeRepositoryPermission(ctx context.Context, repositoryID, userID string, required permission) error {
	role, err := s.repositoryRole(ctx, repositoryID, userID)
	if err != nil {
		return err
	}
	if !roleAllows(role, required) {
		return fmt.Errorf("%w: repository %s", errForbidden, repositoryID)
	}
	return nil
}

func (s *sqlStore) issueRepository(ctx context.Context, issueID string) (string, error) {
	var repositoryID string
	err := s.db.QueryRowContext(ctx, `SELECT repository_id FROM issues WHERE id = ?`, issueID).Scan(&repositoryID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: issue %s", errNotFound, issueID)
	}
	if err != nil {
		return "", err
	}
	return repositoryID, nil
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

func (s *sqlStore) authorizeIssue(ctx context.Context, issueID, userID string) error {
	return s.authorizeIssuePermission(ctx, issueID, userID, permViewRepository)
}

func (s *sqlStore) listRepositoryIssues(ctx context.Context, repositoryID, state string, limit, offset int) ([]issueDTO, int, error) {
	where := `repository_id = ?`
	args := []any{repositoryID}
	if state == "open" || state == "closed" {
		where += ` AND state = ?`
		args = append(args, state)
	}

	total, err := countRows(ctx, s.db, `SELECT COUNT(*) FROM issues WHERE `+where, args...)
	if err != nil {
		return nil, 0, err
	}

	query := `SELECT id, repository_id, author_id, title, body, state, created_at, closed_at
		FROM issues WHERE ` + where + ` ORDER BY created_at DESC LIMIT ? OFFSET ?`
	items, err := queryIssues(ctx, s.db, query, append(append([]any{}, args...), limit, offset)...)
	return items, total, err
}

func (s *sqlStore) listUserIssues(ctx context.Context, userID string) ([]issueDTO, error) {
	const query = `
		SELECT i.id, i.repository_id, i.author_id, i.title, i.body, i.state, i.created_at, i.closed_at
		FROM issues i
		JOIN repositories r ON r.id = i.repository_id
		JOIN projects p ON p.id = r.project_id
		JOIN memberships m ON m.organisation_id = p.organisation_id
		WHERE m.user_id = ?
		ORDER BY i.created_at DESC`
	return queryIssues(ctx, s.db, query, userID)
}

func (s *sqlStore) listIssueComments(ctx context.Context, issueID string, limit, offset int) ([]commentDTO, int, error) {
	total, err := countRows(ctx, s.db, `SELECT COUNT(*) FROM issue_comments WHERE issue_id = ?`, issueID)
	if err != nil {
		return nil, 0, err
	}

	const query = `SELECT id, issue_id, body, created_at
		FROM issue_comments WHERE issue_id = ?
		ORDER BY created_at ASC LIMIT ? OFFSET ?`
	items, err := queryComments(ctx, s.db, query, issueID, limit, offset)
	return items, total, err
}

func (s *sqlStore) listUserPullRequests(ctx context.Context, userID string) ([]pullRequestDTO, error) {
	const query = `
		SELECT pr.id, pr.repository_id, pr.author_id, pr.title, pr.description, pr.state,
		       pr.source_branch, pr.target_branch, pr.created_at, pr.updated_at
		FROM pull_requests pr
		JOIN repositories r ON r.id = pr.repository_id
		JOIN projects p ON p.id = r.project_id
		JOIN memberships m ON m.organisation_id = p.organisation_id
		WHERE m.user_id = ?
		ORDER BY pr.updated_at DESC`
	return queryPullRequests(ctx, s.db, query, userID)
}

func (s *sqlStore) createIssue(ctx context.Context, repositoryID, authorID, title, body string) (issueDTO, error) {
	if err := s.authorizeRepositoryPermission(ctx, repositoryID, authorID, permCreateIssue); err != nil {
		return issueDTO{}, err
	}

	id, err := newUUID()
	if err != nil {
		return issueDTO{}, err
	}
	const query = `INSERT INTO issues (id, repository_id, author_id, title, body, state, created_at, closed_at)
		VALUES (?, ?, ?, ?, ?, 'open', ?, NULL)`
	if _, err := s.db.ExecContext(ctx, query, id, repositoryID, authorID, title, body, time.Now().UTC()); err != nil {
		return issueDTO{}, err
	}
	return s.queryOneIssue(ctx, id)
}

func (s *sqlStore) getIssue(ctx context.Context, issueID, userID string) (issueDTO, error) {
	if err := s.authorizeIssuePermission(ctx, issueID, userID, permViewRepository); err != nil {
		return issueDTO{}, err
	}
	return s.queryOneIssue(ctx, issueID)
}

func (s *sqlStore) updateIssue(ctx context.Context, issueID, userID, title, body, state string) (issueDTO, error) {
	if err := s.authorizeIssuePermission(ctx, issueID, userID, permCommentOnIssue); err != nil {
		return issueDTO{}, err
	}

	var err error
	if state == "closed" {
		_, err = s.db.ExecContext(ctx, `UPDATE issues SET title = ?, body = ?, state = ?, closed_at = ? WHERE id = ?`,
			title, body, state, time.Now().UTC(), issueID)
	} else {
		_, err = s.db.ExecContext(ctx, `UPDATE issues SET title = ?, body = ?, state = ? WHERE id = ?`,
			title, body, state, issueID)
	}
	if err != nil {
		return issueDTO{}, err
	}
	return s.queryOneIssue(ctx, issueID)
}

func (s *sqlStore) closeIssue(ctx context.Context, issueID, userID string) (issueDTO, error) {
	if err := s.authorizeIssuePermission(ctx, issueID, userID, permCommentOnIssue); err != nil {
		return issueDTO{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE issues SET state = 'closed', closed_at = ? WHERE id = ?`,
		time.Now().UTC(), issueID); err != nil {
		return issueDTO{}, err
	}
	return s.queryOneIssue(ctx, issueID)
}

func (s *sqlStore) deleteIssue(ctx context.Context, issueID, userID string) error {
	if err := s.authorizeIssuePermission(ctx, issueID, userID, permAdministerRepository); err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM issues WHERE id = ?`, issueID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: issue %s", errNotFound, issueID)
	}
	return nil
}

func (s *sqlStore) createComment(ctx context.Context, issueID, authorID, body string) (commentDTO, error) {
	if err := s.authorizeIssuePermission(ctx, issueID, authorID, permCommentOnIssue); err != nil {
		return commentDTO{}, err
	}

	id, err := newUUID()
	if err != nil {
		return commentDTO{}, err
	}
	const query = `INSERT INTO issue_comments (id, issue_id, author_id, body, created_at)
		VALUES (?, ?, ?, ?, ?)`
	if _, err := s.db.ExecContext(ctx, query, id, issueID, authorID, body, time.Now().UTC()); err != nil {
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
	var record commentRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT c.issue_id, c.author_id, i.repository_id
		FROM issue_comments c
		JOIN issues i ON i.id = c.issue_id
		WHERE c.id = ?`, commentID).Scan(&record.issueID, &record.authorID, &record.repositoryID)
	if errors.Is(err, sql.ErrNoRows) {
		return commentRecord{}, fmt.Errorf("%w: comment %s", errNotFound, commentID)
	}
	if err != nil {
		return commentRecord{}, err
	}
	return record, nil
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
// comment. The caller must still be a member of the owning organisation.
func (s *sqlStore) authorizeCommentChange(ctx context.Context, commentID, userID string) (commentRecord, error) {
	record, err := s.lookupComment(ctx, commentID)
	if err != nil {
		return commentRecord{}, err
	}
	role, err := s.repositoryRole(ctx, record.repositoryID, userID)
	if err != nil {
		return commentRecord{}, err
	}
	if record.authorID != userID && !roleAllows(role, permAdministerRepository) {
		return commentRecord{}, fmt.Errorf("%w: comment %s", errForbidden, commentID)
	}
	return record, nil
}

func (s *sqlStore) updateComment(ctx context.Context, commentID, userID, body string) (commentDTO, error) {
	if _, err := s.authorizeCommentChange(ctx, commentID, userID); err != nil {
		return commentDTO{}, err
	}
	if _, err := s.db.ExecContext(ctx, `UPDATE issue_comments SET body = ? WHERE id = ?`, body, commentID); err != nil {
		return commentDTO{}, err
	}
	return s.queryOneComment(ctx, commentID)
}

func (s *sqlStore) deleteComment(ctx context.Context, commentID, userID string) error {
	if _, err := s.authorizeCommentChange(ctx, commentID, userID); err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `DELETE FROM issue_comments WHERE id = ?`, commentID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return fmt.Errorf("%w: comment %s", errNotFound, commentID)
	}
	return nil
}

func (s *sqlStore) queryOneIssue(ctx context.Context, issueID string) (issueDTO, error) {
	const query = `SELECT id, repository_id, author_id, title, body, state, created_at, closed_at
		FROM issues WHERE id = ?`
	items, err := queryIssues(ctx, s.db, query, issueID)
	if err != nil {
		return issueDTO{}, err
	}
	if len(items) == 0 {
		return issueDTO{}, fmt.Errorf("%w: issue %s", errNotFound, issueID)
	}
	return items[0], nil
}

func (s *sqlStore) queryOneComment(ctx context.Context, commentID string) (commentDTO, error) {
	const query = `SELECT id, issue_id, body, created_at FROM issue_comments WHERE id = ?`
	items, err := queryComments(ctx, s.db, query, commentID)
	if err != nil {
		return commentDTO{}, err
	}
	if len(items) == 0 {
		return commentDTO{}, fmt.Errorf("%w: comment %s", errNotFound, commentID)
	}
	return items[0], nil
}

func roleAllows(role string, required permission) bool {
	switch required {
	case permViewRepository:
		return validRole(role)
	case permCreateIssue, permCommentOnIssue:
		return validRole(role) && role != "guest"
	case permAdministerRepository:
		return role == "maintainer" || role == "owner"
	default:
		return false
	}
}

func validRole(role string) bool {
	switch role {
	case "guest", "reporter", "developer", "maintainer", "owner":
		return true
	default:
		return false
	}
}

func newUUID() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	raw[6] = (raw[6] & 0x0f) | 0x40
	raw[8] = (raw[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[0:4], raw[4:6], raw[6:8], raw[8:10], raw[10:16]), nil
}

func countRows(ctx context.Context, db *sql.DB, query string, args ...any) (int, error) {
	var total int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

func queryIssues(ctx context.Context, db *sql.DB, query string, args ...any) ([]issueDTO, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]issueDTO, 0)
	for rows.Next() {
		var (
			id, repositoryID, authorID, title, body, state string
			createdAt, closedAt                            any
		)
		if err := rows.Scan(&id, &repositoryID, &authorID, &title, &body, &state, &createdAt, &closedAt); err != nil {
			return nil, err
		}
		created, err := formatTimestamp(createdAt)
		if err != nil {
			return nil, fmt.Errorf("issue %s created_at: %w", id, err)
		}
		item := issueDTO{
			ID:           id,
			RepositoryID: repositoryID,
			Title:        title,
			Body:         body,
			State:        state,
			AuthorID:     authorID,
			CreatedAt:    created,
			UpdatedAt:    created,
		}
		if closedAt != nil {
			closed, err := formatTimestamp(closedAt)
			if err != nil {
				return nil, fmt.Errorf("issue %s closed_at: %w", id, err)
			}
			item.ClosedAt = &closed
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func queryComments(ctx context.Context, db *sql.DB, query string, args ...any) ([]commentDTO, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]commentDTO, 0)
	for rows.Next() {
		var (
			id, issueID, body string
			createdAt         any
		)
		if err := rows.Scan(&id, &issueID, &body, &createdAt); err != nil {
			return nil, err
		}
		created, err := formatTimestamp(createdAt)
		if err != nil {
			return nil, fmt.Errorf("comment %s created_at: %w", id, err)
		}
		items = append(items, commentDTO{ID: id, IssueID: issueID, Body: body, CreatedAt: created})
	}
	return items, rows.Err()
}

func queryPullRequests(ctx context.Context, db *sql.DB, query string, args ...any) ([]pullRequestDTO, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]pullRequestDTO, 0)
	for rows.Next() {
		var (
			id, repositoryID, authorID, title, description, state string
			sourceBranch, targetBranch                            string
			createdAt, updatedAt                                  any
		)
		if err := rows.Scan(&id, &repositoryID, &authorID, &title, &description, &state,
			&sourceBranch, &targetBranch, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		created, err := formatTimestamp(createdAt)
		if err != nil {
			return nil, fmt.Errorf("pull request %s created_at: %w", id, err)
		}
		updated, err := formatTimestamp(updatedAt)
		if err != nil {
			return nil, fmt.Errorf("pull request %s updated_at: %w", id, err)
		}
		items = append(items, pullRequestDTO{
			ID:           id,
			RepositoryID: repositoryID,
			Title:        title,
			Description:  description,
			State:        state,
			AuthorID:     authorID,
			SourceBranch: sourceBranch,
			TargetBranch: targetBranch,
			CreatedAt:    created,
			UpdatedAt:    updated,
		})
	}
	return items, rows.Err()
}
