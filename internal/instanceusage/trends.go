package instanceusage

import (
	"context"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
	"gorm.io/gorm"
)

// RunTrends samples once at startup and after each UTC day boundary. On a
// temporary failure it retries hourly while running. It never backfills gaps.
func RunTrends(ctx context.Context, db *gorm.DB, reportUnavailable func()) {
	for ctx.Err() == nil {
		now := time.Now().UTC()
		attempt, cancel := context.WithTimeout(ctx, 5*time.Second)
		err := store.CaptureUsageTrend(attempt, db, now)
		cancel()
		next := now.Truncate(24 * time.Hour).Add(24 * time.Hour)
		if err != nil && ctx.Err() == nil {
			if reportUnavailable != nil {
				reportUnavailable()
			}
			next = now.Add(time.Hour)
		}
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
