package store

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"time"

	"github.com/Open-VCS/VersionLab/internal/pullversion"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Capture only the current stored pair at upgrade. Old pairs cannot be
// recovered completely from reviews and are deliberately not reconstructed.
func backfillPullComparisonVersions(db *gorm.DB) error {
	const key = "pull-comparison-baseline-v1"
	if marker := db.Where("version = ?", key).Limit(1).Find(&appSchemaVersionModel{}); marker.Error != nil || marker.RowsAffected > 0 {
		return marker.Error
	}
	const batchSize = 128
	now := time.Now().UTC().Format(time.RFC3339Nano)
	after := ""
	for {
		var existing []struct{ ID, Base, Head string }
		query := db.Table("pull_requests AS p").
			Select("p.id, p.base_revision AS base, p.head_revision AS head").
			Where("p.id > ? AND p.base_revision IS NOT NULL AND p.head_revision IS NOT NULL", after).
			Where("NOT EXISTS (SELECT 1 FROM pull_comparison_versions AS v WHERE v.pull_id = p.id)").
			Order("p.id").Limit(batchSize)
		if err := query.Scan(&existing).Error; err != nil {
			return err
		}
		if len(existing) == 0 {
			break
		}
		for _, row := range existing {
			after = row.ID
			if !pullversion.ValidPins(row.Base, row.Head) {
				continue
			}
			version := pullversion.Version{PullID: row.ID, Number: 1, Base: row.Base, Head: row.Head, Reason: pullversion.Baseline, RecordedAt: now}
			// Lock and re-read the parent within this short batch operation so a
			// simultaneous refresh or deletion cannot leave an orphan baseline.
			if err := db.Transaction(func(tx *gorm.DB) error {
				var parent pullRequestModel
				if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "base_revision", "head_revision").Where("id = ?", row.ID).Take(&parent).Error; errors.Is(err, gorm.ErrRecordNotFound) {
					return nil
				} else if err != nil {
					return err
				}
				if parent.BaseRevision == nil || parent.HeadRevision == nil || *parent.BaseRevision != row.Base || *parent.HeadRevision != row.Head {
					return nil // a concurrent writer records the refresh itself
				}
				return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&version).Error
			}); err != nil {
				return err
			}
		}
	}
	checksum := sha256.Sum256([]byte(key))
	return db.Clauses(clause.OnConflict{DoNothing: true}).Create(&appSchemaVersionModel{Version: key, AppliedAt: now, Checksum: hex.EncodeToString(checksum[:])}).Error
}
