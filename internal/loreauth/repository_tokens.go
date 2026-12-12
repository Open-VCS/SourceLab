package loreauth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

const repositoryTokenPrefix = "repo_"
const repositoryMirrorTokenPrefix = "repow_"
const repositoryMergeTokenPrefix = "repom_"
const repositoryInitializationTokenPrefix = "repoi_"

func IsRepositoryTokenJTI(jti string) bool {
	return strings.HasPrefix(jti, repositoryTokenPrefix) || IsRepositoryMirrorTokenJTI(jti) || isRepositoryMergeTokenJTI(jti) || isRunnerCheckoutJTI(jti) || isRepositoryInitializationTokenJTI(jti)
}

func RepositoryTokenJTI(id string) string { return repositoryTokenPrefix + id }

func IsRepositoryMirrorTokenJTI(jti string) bool {
	return strings.HasPrefix(jti, repositoryMirrorTokenPrefix)
}
func RepositoryMirrorTokenJTI(id string) string { return repositoryMirrorTokenPrefix + id }

// RepositoryMergeTokenJTI marks a process-local credential bound to a single
// repository and an active actor. It is never backed by a stored API token.
func RepositoryMergeTokenJTI(id string) string { return repositoryMergeTokenPrefix + id }

func isRepositoryMergeTokenJTI(jti string) bool {
	return strings.HasPrefix(jti, repositoryMergeTokenPrefix)
}

// RepositoryInitializationTokenJTI identifies process-local credentials that
// can only initialize one repository while its private creation lease is held.
func RepositoryInitializationTokenJTI(id string) string {
	return repositoryInitializationTokenPrefix + id
}

func isRepositoryInitializationTokenJTI(jti string) bool {
	return strings.HasPrefix(jti, repositoryInitializationTokenPrefix)
}

func repositoryScopes(jti string) string {
	if IsRepositoryMirrorTokenJTI(jti) || isRepositoryMergeTokenJTI(jti) || isRepositoryInitializationTokenJTI(jti) {
		return ScopeReadWrite
	}
	return ScopeRead
}

// RepositoryTokenStore dispatches by disjoint identifier prefix. A missing,
// deleted, suspended, or rebound repository token never falls back to a PAT.
type RepositoryTokenStore struct {
	DB             *sql.DB
	Personal       TokenStore
	RunnerCheckout RunnerCheckoutLookup
}

func (s RepositoryTokenStore) FindTokenByJTI(ctx context.Context, jti string) (PersistedToken, bool, error) {
	if isRepositoryMergeTokenJTI(jti) || isRepositoryInitializationTokenJTI(jti) {
		return PersistedToken{}, false, nil
	}
	if isRunnerCheckoutJTI(jti) {
		return s.findRunnerCheckout(ctx, jti)
	}
	if !IsRepositoryTokenJTI(jti) {
		if s.Personal == nil {
			return PersistedToken{}, false, nil
		}
		return s.Personal.FindTokenByJTI(ctx, jti)
	}
	var record PersistedToken
	var loreID, canonicalLoreID, persistedJTI string
	var expiresAt, revokedAt any
	err := s.DB.QueryRowContext(ctx, `
		SELECT t.user_id, t.repository_id, t.lore_id, t.expires_at, t.revoked_at, r.lore_repository_id, t.jti
		FROM repository_lore_tokens t
		JOIN users u ON u.id = t.user_id AND u.suspended = false
		JOIN repositories r ON r.id = t.repository_id AND r.lore_repository_id = t.lore_id
		WHERE t.jti = ? AND r.provisioning_state = 'active'`, jti,
	).Scan(&record.UserID, &record.RepositoryID, &loreID, &expiresAt, &revokedAt, &canonicalLoreID, &persistedJTI)
	if errors.Is(err, sql.ErrNoRows) {
		return PersistedToken{}, false, nil
	}
	if err != nil {
		return PersistedToken{}, false, err
	}
	// Protect exact binding independently of the database's string collation.
	if canonicalLoreID != loreID || persistedJTI != jti {
		return PersistedToken{}, false, nil
	}
	record.JTI = jti
	record.ResourceID = "urc-" + loreID
	record.Scopes = repositoryScopes(jti)
	allowed, err := (SQLRepositoryAccess{DB: s.DB}).scopedTokenAccess(ctx, record.UserID, record.RepositoryID, record.ResourceID, IsRepositoryMirrorTokenJTI(jti))
	if err != nil || !allowed {
		return PersistedToken{}, false, err
	}
	record.ExpiresAt, err = parseDBTime(expiresAt)
	if err != nil {
		return PersistedToken{}, false, err
	}
	record.RevokedAt, err = parseNullableDBTime(revokedAt)
	return record, err == nil, err
}

func (s *Service) IssueRepositoryToken(userID, username, jti string, expiresAt time.Time) (string, error) {
	if !IsRepositoryTokenJTI(jti) || isRepositoryMergeTokenJTI(jti) || isRunnerCheckoutJTI(jti) || isRepositoryInitializationTokenJTI(jti) {
		return "", errTokenRejected
	}
	return s.IssueForUser(userID, username, jti, repositoryScopes(jti), expiresAt)
}

func (s *Service) identityPermissions(ctx context.Context, identity Identity, resourceID string) ([]string, error) {
	if isRepositoryInitializationTokenJTI(identity.JTI) {
		if identity.ResourceID == "" || resourceID != identity.ResourceID || identity.Scopes != ScopeReadWrite {
			return nil, nil
		}
		access, ok := s.repos.(interface {
			ScopedInitializationPermissions(context.Context, string, string, string) ([]string, error)
		})
		if !ok {
			return nil, nil
		}
		return access.ScopedInitializationPermissions(ctx, identity.UserID, identity.RepositoryID, resourceID)
	}
	if isRepositoryMergeTokenJTI(identity.JTI) {
		if identity.ResourceID == "" || resourceID != identity.ResourceID {
			return nil, nil
		}
		access, ok := s.repos.(interface {
			ScopedMergePermissions(context.Context, string, string, string) ([]string, error)
		})
		if !ok || identity.Scopes != ScopeReadWrite {
			return nil, nil
		}
		return access.ScopedMergePermissions(ctx, identity.UserID, identity.RepositoryID, resourceID)
	}
	if identity.ResourceID == "" {
		return s.permissions(ctx, identity.UserID, resourceID)
	}
	if resourceID != identity.ResourceID {
		return nil, nil
	}
	repos, ok := s.repos.(interface {
		ScopedTokenRead(context.Context, string, string, string) (bool, error)
	})
	if !ok {
		return nil, nil
	}
	if IsRepositoryMirrorTokenJTI(identity.JTI) && identity.Scopes == ScopeReadWrite {
		writer, ok := s.repos.(interface {
			ScopedTokenWrite(context.Context, string, string, string) (bool, error)
		})
		if !ok {
			return nil, nil
		}
		if allowed, err := writer.ScopedTokenWrite(ctx, identity.UserID, identity.RepositoryID, resourceID); err != nil || !allowed {
			return nil, err
		}
		// Deliberately not the creator's actions. Native branch protection
		// requires push-protected, which is never granted to this token.
		return []string{"read", "write"}, nil
	}
	if allowed, err := repos.ScopedTokenRead(ctx, identity.UserID, identity.RepositoryID, resourceID); err != nil || !allowed {
		return nil, err
	}
	return []string{"read"}, nil
}

func (s *Service) identityReadable(ctx context.Context, identity Identity, filter, pageToken string, pageSize int) ([]ResourceGrant, string, error) {
	if identity.ResourceID == "" {
		return s.listReadable(ctx, identity.UserID, filter, pageToken, pageSize)
	}
	if pageToken != "" || (filter != "" && filter != "urc" && filter != identity.ResourceID) {
		return nil, "", nil
	}
	actions, err := s.identityPermissions(ctx, identity, identity.ResourceID)
	if err != nil {
		return nil, "", err
	}
	if len(actions) == 0 {
		return nil, "", nil
	}
	return []ResourceGrant{{ResourceID: identity.ResourceID, Permissions: actions}}, "", nil
}

// ScopedTokenRead authorizes via exact VersionLab and native repository IDs.
// Public access alone does not keep a departed creator's credential alive.
func (a SQLRepositoryAccess) ScopedTokenRead(ctx context.Context, userID, repoID, resourceID string) (bool, error) {
	return a.scopedTokenAccess(ctx, userID, repoID, resourceID, false)
}

func (a SQLRepositoryAccess) ScopedTokenWrite(ctx context.Context, userID, repoID, resourceID string) (bool, error) {
	return a.scopedTokenAccess(ctx, userID, repoID, resourceID, true)
}

func (a SQLRepositoryAccess) scopedTokenAccess(ctx context.Context, userID, repoID, resourceID string, write bool) (bool, error) {
	loreID, err := resourcePrefixID(resourceID)
	if err != nil || a.DB == nil || userID == "" || repoID == "" {
		return false, nil
	}
	var repo sqlRepository
	err = a.DB.QueryRowContext(ctx, `
		SELECT id, project_id, owner_id, archived, lore_repository_id
		FROM repositories WHERE id = ? AND provisioning_state = 'active'`, repoID,
	).Scan(&repo.ID, &repo.ProjectID, &repo.OwnerID, &repo.Archived, &repo.LoreID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if repo.ID != repoID || repo.LoreID != loreID {
		return false, nil
	}
	level, err := a.levelFor(ctx, repo, userID)
	if write {
		// A credential cannot outlive its creator's ability to delegate it.
		return !repo.Archived && level >= levelAdmin, err
	}
	return level >= levelRead, err
}
