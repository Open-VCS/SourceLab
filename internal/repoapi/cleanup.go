package repoapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"

	"github.com/Open-VCS/SourceLab/internal/store"
)

// CleanupIncompleteRepositories removes repositories left in a failed or
// provisioning state by an older SourceLab build. Current builds insert a
// repository row only after native provisioning succeeds, so those states are
// always stale at startup. Active and deleting repositories are untouched.
//
// Native storage is not deleted here: the supervised Lore server may not be
// running yet, and a legacy failed row may not correspond to a native
// repository. Operators reconcile any unreferenced native repository by its
// immutable ID.
func CleanupIncompleteRepositories(ctx context.Context, db *sql.DB, root string) (int, error) {
	if db == nil {
		return 0, nil
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		return 0, fmt.Errorf("repoapi: initialize cleanup store: %w", err)
	}
	var rows []repositoryRow
	if err := orm.WithContext(ctx).
		Select("id, storage_id").
		Where("provisioning_state IN ?", []string{"failed", "provisioning"}).
		Find(&rows).Error; err != nil {
		return 0, fmt.Errorf("repoapi: list incomplete repositories: %w", err)
	}
	if len(rows) == 0 {
		return 0, nil
	}

	helper := &Server{orm: orm, root: root}
	var errs []error
	removed := 0
	for _, row := range rows {
		if err := helper.deleteRepositoryMetadata(ctx, row.ID); err != nil {
			errs = append(errs, fmt.Errorf("remove repository %s: %w", row.ID, err))
			continue
		}
		if workspace, err := helper.workspacePath(row.StorageID); err == nil {
			if removeErr := os.RemoveAll(workspace); removeErr != nil {
				errs = append(errs, fmt.Errorf("remove workspace for repository %s: %w", row.ID, removeErr))
			}
		}
		removed++
	}
	return removed, errors.Join(errs...)
}
