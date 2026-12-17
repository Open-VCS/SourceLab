package repoapi

import (
	"context"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/overviewtraffic"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type overviewTrafficDay struct {
	Date  string `json:"date"`
	Reads int64  `json:"reads"`
}

type overviewTrafficResponse struct {
	Selected  bool                 `json:"selected"`
	Recording bool                 `json:"recording"`
	Through   string               `json:"through"`
	Days      []overviewTrafficDay `json:"days"`
}

func (s *Server) getOverviewTraffic(w http.ResponseWriter, r *http.Request) {
	caller, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	if caller == "" {
		fail(w, r, http.StatusUnauthorized, "authentication required")
		return
	}
	allowed, err := s.canAdmin(r.Context(), repo, caller)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "insufficient permissions to administer repository")
		return
	}
	day := overviewtraffic.UTCDay(time.Now())
	result := overviewTrafficResponse{
		Selected: s.overviewTraffic.Selected(repo.ID), Recording: s.overviewTraffic.Recording(repo.ID),
		Through: overviewtraffic.UTCDate(day), Days: []overviewTrafficDay{},
	}
	if result.Selected {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		var rows []overviewtraffic.Daily
		permission := repositoryacl.Canonical.SQL(repositoryacl.AdministerRepository, "r", "actor.id")
		// The live authorization join uses a session's account ID. Do not
		// expand it into slow-query diagnostics for this aggregate report.
		db := s.orm.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx)
		if err := db.Table("repository_overview_daily d").Select("d.day_utc, d.read_count").
			Joins("JOIN repositories r ON r.id=d.repository_id AND r.provisioning_state='active'").
			Joins("JOIN users actor ON actor.id=? AND actor.suspended=FALSE", caller).
			Where("r.id=? AND d.day_utc BETWEEN ? AND ? AND "+permission, repo.ID, day-overviewtraffic.Days+1, day).
			Order("d.day_utc DESC").Limit(overviewtraffic.Days).Scan(&rows).Error; err != nil {
			fail(w, r, http.StatusServiceUnavailable, "Unable to load recorded overview responses. Try again shortly.")
			return
		}
		for _, row := range rows {
			result.Days = append(result.Days, overviewTrafficDay{overviewtraffic.UTCDate(row.DayUTC), row.ReadCount})
		}
	}
	writeJSON(w, http.StatusOK, result)
}
