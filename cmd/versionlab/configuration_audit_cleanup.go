package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"github.com/Open-VCS/VersionLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const configurationAuditBatchSize = 500

func startConfigurationAuditCleanup(ctx context.Context, db *gorm.DB, cfg *instanceconfig.Manager, status io.Writer) func() {
	if cfg == nil {
		return func() {}
	}
	db = db.Session(&gorm.Session{Logger: logger.Discard})
	return startPeriodicMaintenance(ctx, time.Minute, 20*time.Second, func(ctx context.Context) error {
		return pruneConfigurationAudit(ctx, db, cfg, time.Now())
	}, func() {
		fmt.Fprintln(status, "versionlab: configuration history cleanup did not complete; it will retry")
	})
}

func pruneConfigurationAudit(ctx context.Context, db *gorm.DB, cfg *instanceconfig.Manager, now time.Time) error {
	days, ok := cfg.Value(instanceconfig.ConfigurationAuditRetentionDaysKey).(int64)
	if !ok || days <= 0 || days > 3650 {
		return nil
	}
	// Original rows use UTC RFC3339Nano with optional fractions. Use the
	// cutoff's whole-second prefix without Z so entries during that second
	// aren't misordered or deleted early by lexical comparison.
	cutoff := now.UTC().AddDate(0, 0, -int(days)).Format("2006-01-02T15:04:05")
	eligible := func() *gorm.DB {
		return db.WithContext(ctx).Model(&store.AdminConfigurationAudit{}).
			Where("outcome = ? AND occurred_at < ?", "saved", cutoff)
	}
	var ids []int64
	if err := eligible().Order("occurred_at ASC, id ASC").Limit(configurationAuditBatchSize).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	// Repeat the eligibility check in the deletion so overlapping workers
	// cannot delete a changed row. Concurrent batches can safely be retried.
	return eligible().Where("id IN ?", ids).Delete(&store.AdminConfigurationAudit{}).Error
}
