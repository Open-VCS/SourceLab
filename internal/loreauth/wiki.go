package loreauth

import (
	"context"
	"database/sql"
	"errors"

	"github.com/Open-VCS/SourceLab/internal/repositorywiki"
)

// wikiPermissions resolves an exact child resource back to a live parent.
// This entrypoint is intentionally separate from native repository listing,
// which continues to list the parent repository only.
func (a SQLRepositoryAccess) wikiParent(ctx context.Context, nativeID string) (*sqlRepository, string, error) {
	var parent sqlRepository
	var state string
	err := a.DB.QueryRowContext(ctx, `
		SELECT COALESCE(r.id,''), COALESCE(r.project_id,''), COALESCE(r.owner_id,''),
		       COALESCE(r.visibility,''), COALESCE(r.archived,FALSE), w.state
		FROM `+(repositorywiki.Binding{}).TableName()+` w
		LEFT JOIN repositories r ON r.id = w.repository_id AND r.provisioning_state = 'active'
		  AND r.lore_repository_id IS NOT NULL AND r.lore_repository_id <> ''
		WHERE w.lore_id = ?`, nativeID).
		Scan(&parent.ID, &parent.ProjectID, &parent.OwnerID, &parent.Visibility, &parent.Archived, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	if parent.ID == "" {
		return nil, state, nil
	}
	return &parent, state, nil
}

func (a SQLRepositoryAccess) wikiPermissions(ctx context.Context, nativeID, userID string) ([]string, error) {
	parent, state, err := a.wikiParent(ctx, nativeID)
	if err != nil {
		return nil, err
	}
	if parent == nil || state != repositorywiki.StateActive {
		return nil, nil
	}
	level, err := a.levelFor(ctx, *parent, userID)
	if err != nil {
		return nil, err
	}
	switch {
	case level >= levelWrite:
		// A companion inherits content access, not native administration,
		// ownership or obliteration rights from its parent.
		return []string{"read", "write"}, nil
	case level >= levelRead:
		return []string{"read"}, nil
	default:
		return nil, nil
	}
}

// WikiDeletionBlocked guards both a native companion and its parent while a
// binding exists. Disabling a wiki must not authorize deleting native data.
func (a SQLRepositoryAccess) WikiDeletionBlocked(ctx context.Context, nativeID string) (bool, error) {
	if !a.IncludeWikiPermissions {
		return false, nil
	}
	var blocked bool
	err := a.DB.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM repository_wikis w LEFT JOIN repositories r ON r.id=w.repository_id
		WHERE w.lore_id=? OR r.lore_repository_id=?
	)`, nativeID, nativeID).Scan(&blocked)
	return blocked, err
}
