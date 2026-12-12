package instance

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// userBootstrapRow is the minimal projection needed to choose and promote the
// initial administrator. It intentionally avoids the password hash and email.
type userBootstrapRow struct {
	ID        string `gorm:"column:id;primaryKey"`
	CreatedAt string `gorm:"column:created_at"`
	IsAdmin   bool   `gorm:"column:is_admin"`
}

func (userBootstrapRow) TableName() string { return "users" }

// EnsureBootstrapAdmin promotes the earliest user to instance administrator
// exactly once and records the choice in app_metadata.
//
// Authority is decided inside a single transaction. The candidate is selected
// first (an existing administrator wins, otherwise the earliest user by
// created_at and id), then the bootstrap marker is inserted with an
// ON CONFLICT DO NOTHING upsert. Only the transaction whose insert affected a
// row performs the promotion; every loser observes RowsAffected == 0 and
// leaves the account untouched. This works on SQLite, PostgreSQL, MySQL, and
// MariaDB without relying on dialect-specific advisory locks.
//
// An empty users table is a no-op and does not write the marker, so the first
// account created later still becomes the administrator. The function is
// idempotent: once the marker exists, later calls do nothing.
func EnsureBootstrapAdmin(ctx context.Context, db *sql.DB) (bool, error) {
	if db == nil {
		return false, errors.New("instance: nil database handle")
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		return false, fmt.Errorf("instance: %w", err)
	}
	return EnsureBootstrapAdminORM(ctx, orm)
}

// EnsureBootstrapAdminORM is the GORM-handle form of EnsureBootstrapAdmin.
// It reports whether this call promoted a user.
func EnsureBootstrapAdminORM(ctx context.Context, orm *gorm.DB) (bool, error) {
	if orm == nil {
		return false, errors.New("instance: nil database handle")
	}

	promoted := false
	err := orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.LockInstanceAdminLifecycle(tx); err != nil {
			return fmt.Errorf("instance: lock administrator lifecycle: %w", err)
		}
		var marker metadataRow
		err := tx.Where(clause.Eq{
			Column: clause.Column{Name: "key"},
			Value:  bootstrapAdminKey,
		}).Take(&marker).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("instance: inspect bootstrap marker: %w", err)
		}

		// Prefer an administrator that already exists (for example an account
		// provisioned by an operator before this feature shipped), then fall
		// back to the earliest account by created_at and id.
		var candidate userBootstrapRow
		candidateErr := tx.Where("is_admin = ? AND suspended = ?", true, false).
			Order("created_at ASC").Order("id ASC").
			Take(&candidate).Error
		alreadyAdmin := true
		if errors.Is(candidateErr, gorm.ErrRecordNotFound) {
			alreadyAdmin = false
			candidateErr = tx.Where("suspended = ?", false).Order("created_at ASC").Order("id ASC").Take(&candidate).Error
			if errors.Is(candidateErr, gorm.ErrRecordNotFound) {
				// Fresh install with no accounts yet: leave the marker absent
				// so the first registration can claim it.
				return nil
			}
		}
		if candidateErr != nil {
			return fmt.Errorf("instance: choose bootstrap administrator: %w", candidateErr)
		}

		result := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&metadataRow{
			Key:       bootstrapAdminKey,
			Value:     candidate.ID,
			UpdatedAt: formatTime(time.Now().UTC()),
		})
		if result.Error != nil {
			return fmt.Errorf("instance: record bootstrap administrator: %w", result.Error)
		}
		if result.RowsAffected == 0 {
			// Another concurrent registration/startup won the marker. Do not
			// promote a second account.
			return nil
		}
		if alreadyAdmin {
			return nil
		}

		update := tx.Model(&userBootstrapRow{}).
			Where("id = ? AND is_admin = ?", candidate.ID, false).
			Update("is_admin", true)
		if update.Error != nil {
			return fmt.Errorf("instance: promote bootstrap administrator: %w", update.Error)
		}
		promoted = update.RowsAffected > 0
		return nil
	})
	if err != nil {
		return false, err
	}
	return promoted, nil
}
