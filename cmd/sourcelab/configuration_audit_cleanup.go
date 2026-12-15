package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const configurationAuditBatchSize = 500

func startConfigurationAuditCleanup(ctx context.Context, db *gorm.DB, cfg *instanceconfig.Manager, status io.Writer) func() {
	return startAuditCleanup(ctx, db, cfg, status, "configuration history", pruneConfigurationAudit)
}

func startAuditCleanup(ctx context.Context, db *gorm.DB, cfg *instanceconfig.Manager, status io.Writer, name string, prune func(context.Context, *gorm.DB, *instanceconfig.Manager, time.Time) error) func() {
	if cfg == nil {
		return func() {}
	}
	db = db.Session(&gorm.Session{Logger: logger.Discard})
	return startPeriodicMaintenance(ctx, time.Minute, 20*time.Second, func(ctx context.Context) error {
		return prune(ctx, db, cfg, time.Now())
	}, func() {
		fmt.Fprintf(status, "sourcelab: %s cleanup did not complete; it will retry\n", name)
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
	return pruneAuditBatch[int64](eligible, &store.AdminConfigurationAudit{}, func() bool {
		return cfg.Value(instanceconfig.ConfigurationAuditRetentionDaysKey) == days
	})
}

func pruneAuditBatch[ID int64 | string](eligible func() *gorm.DB, model any, stillEnabled func() bool) error {
	var ids []ID
	if err := eligible().Order("occurred_at ASC, id ASC").Limit(configurationAuditBatchSize).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 || !stillEnabled() {
		return nil
	}
	// Repeat eligibility in the deletion so overlapping workers cannot
	// delete a changed row. Concurrent batches can safely be retried.
	return eligible().Where("id IN ?", ids).Delete(model).Error
}
