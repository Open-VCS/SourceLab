package loreauth

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
)

// ScopedInitializationPermissions authorizes only the current creation lease
// holder, only for that reserved native identity, and only before publishing.
// Normal native credentials do not inherit any rights to creation reservations.
func (a SQLRepositoryAccess) ScopedInitializationPermissions(ctx context.Context, actor, lease, resource string) ([]string, error) {
	loreID, err := resourcePrefixID(resource)
	if err != nil || a.DB == nil || actor == "" || lease == "" {
		return nil, nil
	}
	var storedActor, storedLease, storedLoreID, orgID string
	err = a.DB.QueryRowContext(ctx, `
		SELECT c.owner_id, c.lease_id, c.lore_id, p.team_id
		FROM repository_creations c
		JOIN users u ON u.id = c.owner_id AND u.suspended = FALSE
		JOIN projects p ON p.id = c.project_id
		WHERE c.lease_id = ? AND c.lore_id = ? AND c.owner_id = ? AND c.lease_until > ? AND c.initial_files IS NOT NULL
			AND NOT EXISTS (SELECT 1 FROM repositories r WHERE r.id = c.repository_id OR r.lore_repository_id = c.lore_id)`,
		lease, loreID, actor, time.Now().Unix()).Scan(&storedActor, &storedLease, &storedLoreID, &orgID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if storedActor != actor || storedLease != lease || storedLoreID != loreID {
		return nil, nil
	}
	if a.IncludeWikiPermissions {
		parent, state, err := a.wikiParent(ctx, loreID)
		if err != nil {
			return nil, err
		}
		if state != "" {
			if parent == nil || state != repositorywiki.StatePreparing {
				return nil, nil
			}
			level, err := a.levelFor(ctx, *parent, actor)
			if err != nil || level < levelAdmin {
				return nil, err
			}
			return []string{"read", "write"}, nil
		}
	}
	role, found, err := repositoryacl.MembershipRole(ctx, a.DB.QueryRowContext, orgID, actor)
	if err != nil || !found || !repositoryacl.MembershipAllows(role, repositoryacl.ManageProject) {
		return nil, err
	}
	return []string{"read", "write"}, nil
}
