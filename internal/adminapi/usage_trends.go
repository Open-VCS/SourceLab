package adminapi

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
)

func (s *server) getUsageTrends(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	observedAt := s.now().UTC()
	points, err := store.ReadUsageTrend(ctx, s.orm, observedAt)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Samples       []store.UsageTrendPoint `json:"samples"`
		RetentionDays int                     `json:"retention_days"`
		ObservedAt    time.Time               `json:"observed_at"`
	}{points, store.UsageTrendDays, observedAt})
}
