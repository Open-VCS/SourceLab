package workfeed

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type RepositoryWatch struct {
	ID           string `gorm:"primaryKey;size:36"`
	RepositoryID string `gorm:"not null;size:36;uniqueIndex:idx_repo_watch_repository_user,priority:1"`
	UserID       string `gorm:"not null;size:36;uniqueIndex:idx_repo_watch_repository_user,priority:2;index:idx_repo_watch_user"`
	StartedAt    string `gorm:"not null;size:35"`
}

func (RepositoryWatch) TableName() string { return "repository_watches" }

type notificationRead struct {
	WatchID string `gorm:"primaryKey;size:36"`
	Kind    string `gorm:"primaryKey;size:40"`
	EventID string `gorm:"primaryKey;size:36"`
}

func (notificationRead) TableName() string { return "repository_notification_reads" }

type WatchStatus struct {
	Watching bool  `json:"watching"`
	Count    int64 `json:"count"`
}

func ReadWatchStatus(ctx context.Context, db *gorm.DB, repositoryID, caller string) (WatchStatus, error) {
	var row struct {
		Personal int
		Count    int64
	}
	// An aggregate never exposes names or IDs. Exclude stale subscriptions
	// that no longer have read access, e.g. after a public repo goes private.
	err := db.WithContext(ctx).Raw(`SELECT COUNT(*) AS count,
 COALESCE(MAX(CASE WHEN w.user_id = ? THEN 1 ELSE 0 END), 0) AS personal
 FROM repository_watches w JOIN repositories r ON r.id = w.repository_id
 JOIN users account ON account.id = w.user_id
 WHERE w.repository_id = ? AND (r.visibility = 'public' OR r.owner_id = w.user_id
  OR EXISTS (SELECT 1 FROM repository_collaborators c WHERE c.repository_id = r.id
    AND c.user_id = w.user_id AND c.role IN ('read','write','admin'))
  OR EXISTS (SELECT 1 FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id
    WHERE p.id = r.project_id AND m.user_id = w.user_id
    AND m.role IN ('guest','reporter','developer','maintainer','owner')))`, caller, repositoryID).Scan(&row).Error
	return WatchStatus{Watching: row.Personal == 1, Count: row.Count}, err
}

func SetRepositoryWatch(ctx context.Context, db *gorm.DB, repositoryID, caller string, watch bool) error {
	if watch {
		row := RepositoryWatch{ID: uuid.NewString(), RepositoryID: repositoryID, UserID: caller,
			StartedAt: time.Now().UTC().Format(time.RFC3339Nano)}
		return db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "repository_id"}, {Name: "user_id"}}, DoNothing: true,
		}).Create(&row).Error
	}
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row RepositoryWatch
		if err := tx.Where("repository_id = ? AND user_id = ?", repositoryID, caller).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}
		if err := tx.Where("id = ?", row.ID).Delete(&RepositoryWatch{}).Error; err != nil {
			return err
		}
		return tx.Where("watch_id = ?", row.ID).Delete(&notificationRead{}).Error
	})
}
