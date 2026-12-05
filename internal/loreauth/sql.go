package loreauth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// SQLTokenStore implements TokenStore against the existing lore_tokens table.
// The table and column names are part of the legacy migration ledger, so the
// Go rewrite reads them without changing the schema.
type SQLTokenStore struct {
	DB *sql.DB
}

// FindTokenByJTI returns the persisted row for a token. Revoked rows are
// returned with RevokedAt set so the caller can distinguish revocation from an
// unknown token without leaking which one it was.
func (s SQLTokenStore) FindTokenByJTI(ctx context.Context, jti string) (PersistedToken, bool, error) {
	if s.DB == nil {
		return PersistedToken{}, false, errors.New("loreauth: token store has no database")
	}
	var (
		userID    string
		scope     string
		expiresAt any
		revokedAt any
	)
	err := s.DB.QueryRowContext(ctx,
		`SELECT user_id, scopes, expires_at, revoked_at
		 FROM lore_tokens WHERE jti = ? LIMIT 1`,
		jti,
	).Scan(&userID, &scope, &expiresAt, &revokedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PersistedToken{}, false, nil
	}
	if err != nil {
		return PersistedToken{}, false, err
	}
	expiry, err := parseDBTime(expiresAt)
	if err != nil {
		return PersistedToken{}, false, fmt.Errorf("loreauth: parse token expiry: %w", err)
	}
	record := PersistedToken{
		UserID:    userID,
		JTI:       jti,
		Scopes:    scope,
		ExpiresAt: expiry,
	}
	revoked, err := parseNullableDBTime(revokedAt)
	if err != nil {
		return PersistedToken{}, false, fmt.Errorf("loreauth: parse token revocation: %w", err)
	}
	record.RevokedAt = revoked
	return record, true, nil
}

// SQLUserDirectory implements UserDirectory against the users table.
type SQLUserDirectory struct {
	DB *sql.DB
}

// UserInfo resolves known users, preserving the requested order and omitting
// unknown IDs rather than inventing names.
func (d SQLUserDirectory) UserInfo(ctx context.Context, _ string, userIDs []string) ([]UserInfo, error) {
	if d.DB == nil {
		return nil, errors.New("loreauth: user directory has no database")
	}
	infos := make([]UserInfo, 0, len(userIDs))
	for _, userID := range userIDs {
		if userID == "" {
			continue
		}
		var username string
		err := d.DB.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ? LIMIT 1`, userID).Scan(&username)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		infos = append(infos, UserInfo{UserID: userID, DisplayName: username})
	}
	return infos, nil
}

// UserIDByDisplayName resolves a canonical SourceLab username to its user ID.
func (d SQLUserDirectory) UserIDByDisplayName(ctx context.Context, _ string, displayName string) (UserInfo, bool, error) {
	if d.DB == nil {
		return UserInfo{}, false, errors.New("loreauth: user directory has no database")
	}
	var userID, username string
	err := d.DB.QueryRowContext(ctx,
		`SELECT id, username FROM users WHERE username = ? LIMIT 1`, displayName,
	).Scan(&userID, &username)
	if errors.Is(err, sql.ErrNoRows) {
		return UserInfo{}, false, nil
	}
	if err != nil {
		return UserInfo{}, false, err
	}
	return UserInfo{UserID: userID, DisplayName: username}, true, nil
}

// SQLRepositoryAccess is the default RepositoryAccess implementation. It
// mirrors SourceLab's repository precedence: owner, explicit collaborator, then
// organisation membership. Public repositories grant read to any authenticated
// caller. An unknown resource grants nothing.
type SQLRepositoryAccess struct {
	DB *sql.DB
}

type sqlRepository struct {
	ID         string
	ProjectID  string
	OwnerID    string
	Visibility string
	Archived   bool
	LoreID     string
}

const (
	levelNone = iota
	levelRead
	levelWrite
	levelAdmin
	levelOwner
)

func (a SQLRepositoryAccess) Permissions(ctx context.Context, userID, resourceID string) ([]string, error) {
	loreID, err := resourcePrefixID(resourceID)
	if err != nil {
		return nil, nil
	}
	repo, found, err := a.findRepository(ctx, loreID)
	if err != nil || !found {
		return nil, err
	}
	level, err := a.levelFor(ctx, repo, userID)
	if err != nil {
		return nil, err
	}
	return actionsForLevel(level), nil
}

func (a SQLRepositoryAccess) ListReadable(
	ctx context.Context,
	userID, resourceFilter, pageToken string,
	pageSize int,
) ([]ResourceGrant, string, error) {
	if a.DB == nil {
		return nil, "", errors.New("loreauth: repository access has no database")
	}
	if resourceFilter != "" && resourceFilter != "urc" && !strings.HasPrefix(resourceFilter, "urc-") {
		return nil, "", nil
	}
	if pageSize < 1 {
		pageSize = 100
	}
	after := strings.TrimPrefix(pageToken, "urc-")
	rows, err := a.DB.QueryContext(ctx, `
		SELECT id, project_id, owner_id, visibility, archived, lore_repository_id
		FROM repositories
		WHERE lore_repository_id IS NOT NULL
		  AND lore_repository_id <> ''
		  AND provisioning_state = 'active'
		  AND lore_repository_id > ?
		ORDER BY lore_repository_id
		LIMIT ?`, after, pageSize+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	var repos []sqlRepository
	for rows.Next() {
		var repo sqlRepository
		var loreID sql.NullString
		if err := rows.Scan(&repo.ID, &repo.ProjectID, &repo.OwnerID, &repo.Visibility, &repo.Archived, &loreID); err != nil {
			return nil, "", err
		}
		if loreID.Valid {
			repo.LoreID = loreID.String
		}
		repos = append(repos, repo)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	next := ""
	if len(repos) > pageSize {
		repos = repos[:pageSize]
		next = repos[len(repos)-1].LoreID
	}

	grants := make([]ResourceGrant, 0, len(repos))
	for _, repo := range repos {
		level, err := a.levelFor(ctx, repo, userID)
		if err != nil {
			return nil, "", err
		}
		actions := actionsForLevel(level)
		if len(actions) == 0 {
			continue
		}
		grants = append(grants, ResourceGrant{
			ResourceID:  "urc-" + repo.LoreID,
			Permissions: actions,
		})
	}
	return grants, next, nil
}

func (a SQLRepositoryAccess) findRepository(ctx context.Context, loreID string) (sqlRepository, bool, error) {
	if a.DB == nil {
		return sqlRepository{}, false, errors.New("loreauth: repository access has no database")
	}
	var repo sqlRepository
	err := a.DB.QueryRowContext(ctx, `
		SELECT id, project_id, owner_id, visibility, archived
		FROM repositories WHERE lore_repository_id = ? LIMIT 1`, loreID,
	).Scan(&repo.ID, &repo.ProjectID, &repo.OwnerID, &repo.Visibility, &repo.Archived)
	if errors.Is(err, sql.ErrNoRows) {
		return sqlRepository{}, false, nil
	}
	if err != nil {
		return sqlRepository{}, false, err
	}
	repo.LoreID = loreID
	return repo, true, nil
}

func (a SQLRepositoryAccess) levelFor(ctx context.Context, repo sqlRepository, userID string) (int, error) {
	level := levelNone
	if repo.Visibility == "public" {
		level = levelRead
	}
	if userID == "" {
		return capArchivedLevel(repo, level), nil
	}
	if repo.OwnerID == userID {
		return capArchivedLevel(repo, levelOwner), nil
	}

	var collaboratorRole string
	err := a.DB.QueryRowContext(ctx, `
		SELECT role FROM repository_collaborators
		WHERE repository_id = ? AND user_id = ? LIMIT 1`, repo.ID, userID,
	).Scan(&collaboratorRole)
	switch {
	case err == nil:
		if mapped := collaboratorLevel(collaboratorRole); mapped > level {
			level = mapped
		}
	case !errors.Is(err, sql.ErrNoRows):
		return 0, err
	}

	var organisationID string
	err = a.DB.QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, repo.ProjectID).Scan(&organisationID)
	if errors.Is(err, sql.ErrNoRows) {
		return capArchivedLevel(repo, level), nil
	}
	if err != nil {
		return 0, err
	}
	var membershipRole string
	err = a.DB.QueryRowContext(ctx, `
		SELECT role FROM memberships
		WHERE organisation_id = ? AND user_id = ?
		ORDER BY created_at LIMIT 1`, organisationID, userID,
	).Scan(&membershipRole)
	if err == nil {
		if mapped := membershipLevel(membershipRole); mapped > level {
			level = mapped
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	return capArchivedLevel(repo, level), nil
}

// capArchivedLevel keeps read access on archived repositories but removes every
// action that could advance the repository through a native client.
func capArchivedLevel(repo sqlRepository, level int) int {
	if repo.Archived && level > levelRead {
		return levelRead
	}
	return level
}

func collaboratorLevel(role string) int {
	switch role {
	case "read":
		return levelRead
	case "write":
		return levelWrite
	case "admin":
		return levelAdmin
	default:
		return levelNone
	}
}

func membershipLevel(role string) int {
	switch role {
	case "guest", "reporter":
		return levelRead
	case "developer":
		return levelWrite
	case "maintainer":
		return levelAdmin
	case "owner":
		return levelOwner
	default:
		return levelNone
	}
}

func actionsForLevel(level int) []string {
	switch level {
	case levelRead:
		return []string{"read"}
	case levelWrite:
		return []string{"read", "write"}
	case levelAdmin:
		return []string{"read", "write", "admin", "migrate", "push-protected", "set-protected"}
	case levelOwner:
		return []string{
			"read", "write", "owner", "admin", "migrate",
			"push-protected", "set-protected", "obliterate", "presign",
		}
	default:
		return nil
	}
}

func parseDBTime(value any) (time.Time, error) {
	switch typed := value.(type) {
	case time.Time:
		return typed.UTC(), nil
	case string:
		return parseTimeString(typed)
	case []byte:
		return parseTimeString(string(typed))
	default:
		return time.Time{}, fmt.Errorf("unsupported timestamp type %T", value)
	}
}

func parseNullableDBTime(value any) (*time.Time, error) {
	if value == nil {
		return nil, nil
	}
	if text, ok := value.(string); ok && text == "" {
		return nil, nil
	}
	if raw, ok := value.([]byte); ok && len(raw) == 0 {
		return nil, nil
	}
	parsed, err := parseDBTime(value)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}

func parseTimeString(value string) (time.Time, error) {
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999+00:00",
		"2006-01-02 15:04:05.999999999",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if parsed, err := time.Parse(layout, value); err == nil {
			return parsed.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("unsupported timestamp %q", value)
}
