package store

import (
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const activeAdminLifecycleLockKey = "instance_admin_lifecycle_write_lock"

// LockInstanceAdminLifecycle serializes bootstrap, promotion, demotion,
// suspension, rehabilitation and deletion. Call it before any reads in the
// transaction so InnoDB cannot hold a snapshot from before lock acquisition.
// Acquire it before any login namespace or account-row lock if both are used.
func LockInstanceAdminLifecycle(tx *gorm.DB) error {
	row := appMetadataModel{Key: activeAdminLifecycleLockKey, Value: "", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	// Materialize the lock for existing installations without a schema change.
	if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		return err
	}
	// Even if the row already existed, the write takes an exclusive lock.
	// GORM quotes the reserved MySQL key identifier.
	return tx.Model(&appMetadataModel{}).Where(&appMetadataModel{Key: row.Key}).UpdateColumn("updated_at", row.UpdatedAt).Error
}
