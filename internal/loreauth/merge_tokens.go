package loreauth

import (
	"context"
	"database/sql"
	"errors"
)

// ScopedMergePermissions keeps the usual Lore actor ACL, including protected
// pushes for admins/owners, while withholding unrelated repository actions.
func (a SQLRepositoryAccess) ScopedMergePermissions(ctx context.Context, userID, repoID, resourceID string) ([]string, error) {
	loreID, err := resourcePrefixID(resourceID)
	if err != nil || a.DB == nil || userID == "" || repoID == "" {
		return nil, nil
	}
	var repo sqlRepository
	var currentUserID string
	err = a.DB.QueryRowContext(ctx, `
		SELECT r.id, r.project_id, r.owner_id, r.archived, r.lore_repository_id, r.visibility, u.id
		FROM repositories r JOIN users u ON u.id = ? AND u.suspended = FALSE
		WHERE r.id = ? AND r.provisioning_state = 'active'`, userID, repoID,
	).Scan(&repo.ID, &repo.ProjectID, &repo.OwnerID, &repo.Archived, &repo.LoreID, &repo.Visibility, &currentUserID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Check exact identity independently of the SQL collation.
	if currentUserID != userID || repo.ID != repoID || repo.LoreID != loreID || repo.Archived {
		return nil, nil
	}
	level, err := a.levelFor(ctx, repo, userID)
	if err != nil || level < levelWrite {
		return nil, err
	}
	var out []string
	for _, action := range actionsForLevel(level) {
		switch action {
		case "read", "write", "push-protected":
			out = append(out, action)
		}
	}
	return out, nil
}
