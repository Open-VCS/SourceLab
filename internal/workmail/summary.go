package workmail

import (
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/store"
	"gorm.io/gorm"
)

type QueueSummary struct {
	Counts            map[string]int64 `json:"counts"`
	OldestPendingUnix int64            `json:"oldest_pending_unix"`
	PausedReason      string           `json:"paused_reason,omitempty"`
}

// Summarize exposes only aggregate persisted outcomes, no repository, subscriber
// or delivery identifiers and no raw SMTP diagnostics.
func Summarize(db *gorm.DB, config *instanceconfig.Manager) (QueueSummary, error) {
	view := QueueSummary{Counts: make(map[string]int64), PausedReason: PauseReason(config)}
	var rows []struct {
		State      string
		Count      int64
		OldestUnix int64
	}
	if err := db.Model(&store.WorkEmailDelivery{}).
		Select("state, COUNT(*) AS count, MIN(created_unix) AS oldest_unix").
		Group("state").Scan(&rows).Error; err != nil {
		return QueueSummary{}, err
	}
	for _, row := range rows {
		view.Counts[row.State] = row.Count
		if (row.State == queued || row.State == preparing || row.State == finalizing) &&
			(view.OldestPendingUnix == 0 || view.OldestPendingUnix > row.OldestUnix) {
			view.OldestPendingUnix = row.OldestUnix
		}
	}
	return view, nil
}
