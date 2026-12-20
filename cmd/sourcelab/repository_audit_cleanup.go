package main

import (
	"context"
	"io"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

func startRepositoryAuditCleanup(ctx context.Context, db *gorm.DB, cfg *instanceconfig.Manager, status io.Writer) func() {
	return startAuditCleanup(ctx, db, cfg, status, "repository audit history", pruneRepositoryAudit)
}

func pruneRepositoryAudit(ctx context.Context, db *gorm.DB, cfg *instanceconfig.Manager, now time.Time) error {
	days, ok := cfg.Value(instanceconfig.RepositoryAuditRetentionDaysKey).(int64)
	if !ok || days <= 0 || days > 3650 || cfg.ReadOnlyMode() {
		return nil
	}
	// Repository audit events store UTC times with exactly nine fractional
	// digits. Use the same lexical representation for the cutoff.
	cutoff := now.UTC().AddDate(0, 0, -int(days)).Format("2006-01-02T15:04:05.000000000Z")
	eligible := func() *gorm.DB {
		return db.WithContext(ctx).Model(&store.RepositoryAuditEvent{}).Where("occurred_at < ?", cutoff)
	}
	return pruneAuditBatch[string](eligible, &store.RepositoryAuditEvent{}, func() bool {
		return !cfg.ReadOnlyMode() && cfg.Value(instanceconfig.RepositoryAuditRetentionDaysKey) == days
	})
}
