package store

import (
	"context"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UsageTrendDays includes the current UTC date. No earlier values are
// reconstructed from account creation dates or current repository totals.
const UsageTrendDays = 365

type usageTrendSample struct {
	Day          int64 `gorm:"column:utc_day_key;primaryKey;autoIncrement:false"`
	ObservedMS   int64 `gorm:"not null"`
	Users        int64 `gorm:"not null"`
	Repositories int64 `gorm:"not null"`
	AccessGroups int64 `gorm:"not null"`
}

func (usageTrendSample) TableName() string { return "instance_usage_trends" }

type UsageTrendPoint struct {
	SampledAt    time.Time `json:"sampled_at"`
	Users        int64     `json:"users"`
	Repositories int64     `json:"repositories"`
	AccessGroups int64     `json:"access_groups"`
}

func usageTrendDay(now time.Time) int64 {
	return now.UTC().Truncate(24*time.Hour).Unix() / 86400
}

// CaptureUsageTrend records the first successful observation for one UTC day.
// A unique key and non-overwriting insert make the daily decision durable
// across restart and safe for processes sharing a database.
func CaptureUsageTrend(ctx context.Context, db *gorm.DB, now time.Time) error {
	op := db.WithContext(ctx)
	day := usageTrendDay(now)
	model := op.Model(&usageTrendSample{})
	var existing int64
	if err := model.Where("utc_day_key = ?", day).Count(&existing).Error; err != nil || existing != 0 {
		return err
	}
	sample := usageTrendSample{}
	// One aggregate statement gives a database snapshot of these three counts
	// without loading entities or addressing either external/native transport.
	if err := op.Raw(`SELECT (SELECT COUNT(*) FROM users) AS users,
		(SELECT COUNT(*) FROM repositories) AS repositories,
		(SELECT COUNT(*) FROM access_groups) AS access_groups`).Scan(&sample).Error; err != nil {
		return err
	}
	sample.Day, sample.ObservedMS = day, now.UnixMilli()
	return op.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "utc_day_key"}}, DoNothing: true}).Create(&sample).Error; err != nil {
			return err
		}
		// Insert and pruning share the transaction. The same-day no-op path
		// therefore cannot strand older history after an interrupted capture.
		return tx.Where("utc_day_key < ?", day-UsageTrendDays+1).Delete(&usageTrendSample{}).Error
	})
}

func ReadUsageTrend(ctx context.Context, db *gorm.DB, now time.Time) ([]UsageTrendPoint, error) {
	day := usageTrendDay(now)
	var rows []usageTrendSample
	if err := db.WithContext(ctx).Where("utc_day_key >= ? AND utc_day_key <= ?", day-UsageTrendDays+1, day).
		Order("utc_day_key ASC").Limit(UsageTrendDays).Find(&rows).Error; err != nil {
		return nil, err
	}
	points := make([]UsageTrendPoint, 0, len(rows))
	for _, row := range rows {
		points = append(points, UsageTrendPoint{
			SampledAt: time.UnixMilli(row.ObservedMS).UTC(), Users: row.Users, Repositories: row.Repositories, AccessGroups: row.AccessGroups,
		})
	}
	return points, nil
}
