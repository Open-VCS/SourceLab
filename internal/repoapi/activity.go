package repoapi

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"gorm.io/gorm"
)

const repositoryActivityDays = 30

type repositoryActivityDay struct {
	Date string `json:"date"`
	// Legacy count for existing API callers, not the native activity chart.
	WebCommits   int64  `json:"web_commits"`
	Commits      *int64 `json:"commits"`
	IssuesOpened *int64 `json:"issues_opened"`
	PullsOpened  *int64 `json:"pulls_opened"`
}

type repositoryActivityReport struct {
	ObservedAt     string                  `json:"observed_at"`
	CommitActivity commitActivityView      `json:"commit_activity"`
	Days           []repositoryActivityDay `json:"days"`
}

type repositoryActivityRow struct {
	IssuesEnabled bool
	PullsEnabled  bool
	ActivityDate  *string
	Metric        *string
	Total         *int64
}

var repositoryActivitySQL = `WITH eligible AS (
	SELECT r.id, r.issues_enabled, r.pulls_enabled
	FROM repositories r JOIN users actor ON actor.id = ? AND actor.suspended = FALSE
	WHERE r.id = ? AND r.provisioning_state = 'active' AND ` +
	repositoryacl.Canonical.SQL(repositoryacl.AdministerRepository, "r", "actor.id") + `
), daily AS (
	SELECT SUBSTR(l.occurred_at, 1, 10) AS activity_date, 'web_commits' AS metric, COUNT(*) AS total
	FROM eligible r JOIN work_lore_revisions l ON l.repository_id = r.id
	WHERE l.origin = 'web' AND l.occurred_at >= ? AND l.occurred_at < ?
	GROUP BY SUBSTR(l.occurred_at, 1, 10)
	UNION ALL
	SELECT SUBSTR(i.created_at, 1, 10), 'issues_opened', COUNT(*)
	FROM eligible r JOIN issues i ON i.repository_id = r.id
	WHERE r.issues_enabled = TRUE AND i.created_at >= ? AND i.created_at < ?
	GROUP BY SUBSTR(i.created_at, 1, 10)
	UNION ALL
	SELECT SUBSTR(p.created_at, 1, 10), 'pulls_opened', COUNT(*)
	FROM eligible r JOIN pull_requests p ON p.repository_id = r.id
	WHERE r.pulls_enabled = TRUE AND p.state <> 'deleted' AND p.created_at >= ? AND p.created_at < ?
	GROUP BY SUBSTR(p.created_at, 1, 10)
)
SELECT r.issues_enabled, r.pulls_enabled, d.activity_date, d.metric, d.total
FROM eligible r LEFT JOIN daily d ON 1 = 1`

func loadRepositoryActivity(ctx context.Context, db *gorm.DB, repoID, caller string, now time.Time) (repositoryActivityReport, bool, error) {
	now = now.UTC()
	first := now.AddDate(0, 0, 1-repositoryActivityDays)
	from, end := first.Format(time.DateOnly), now.AddDate(0, 0, 1).Format(time.DateOnly)

	// Recheck the active administrator and feature flags in the same SQL
	// snapshot as the counts. The outer join distinguishes an empty calendar
	// from loss of access, even if the grant changed after the initial lookup.
	var rows []repositoryActivityRow
	if err := db.WithContext(ctx).Raw(repositoryActivitySQL, caller, repoID, from, end, from, end, from, end).Scan(&rows).Error; err != nil {
		return repositoryActivityReport{}, false, err
	}
	if len(rows) == 0 {
		return repositoryActivityReport{}, false, nil
	}
	report := repositoryActivityReport{
		ObservedAt:     now.Format(time.RFC3339Nano),
		CommitActivity: activityResult("unavailable").view,
		Days:           make([]repositoryActivityDay, repositoryActivityDays),
	}
	buckets := make(map[string]*repositoryActivityDay, repositoryActivityDays)
	for i := range report.Days {
		day := &report.Days[i]
		day.Date = first.AddDate(0, 0, i).Format(time.DateOnly)
		if rows[0].IssuesEnabled {
			day.IssuesOpened = new(int64)
		}
		if rows[0].PullsEnabled {
			day.PullsOpened = new(int64)
		}
		buckets[day.Date] = day
	}
	for _, row := range rows {
		if row.ActivityDate == nil {
			continue
		}
		day := buckets[*row.ActivityDate]
		if day == nil || row.Metric == nil || row.Total == nil {
			return repositoryActivityReport{}, false, fmt.Errorf("invalid repository activity bucket")
		}
		switch *row.Metric {
		case "web_commits":
			day.WebCommits = *row.Total
		case "issues_opened":
			day.IssuesOpened = row.Total
		case "pulls_opened":
			day.PullsOpened = row.Total
		}
	}
	return report, true, nil
}

func (s *Server) getRepositoryActivity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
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
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	checkedWindow := time.Now()
	report, visible, err := loadRepositoryActivity(ctx, s.orm, repo.ID, caller, checkedWindow)
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "Unable to load repository activity. Try again shortly.")
		return
	}
	if !visible {
		fail(w, r, http.StatusNotFound, "repository activity not found")
		return
	}
	if repo.LoreRepositoryID != nil && s.remote != "" {
		key := commitActivityKey{repository: repo.ID, native: *repo.LoreRepositoryID, actor: caller}
		result := s.commitActivity.observe(key, checkedWindow, func(ctx context.Context, progress *commitActivityProgress, now time.Time) commitActivityResult {
			return s.calculateCommitActivity(ctx, key, progress, now)
		})
		report.CommitActivity = result.view
		if result.view.State == "observed" {
			if _, err := s.currentActivityRepository(ctx, key); err != nil {
				fail(w, r, http.StatusNotFound, "repository activity not found")
				return
			}
			for i := range report.Days {
				n := result.daily[report.Days[i].Date]
				report.Days[i].Commits = &n
			}
		}
	}
	writeJSON(w, http.StatusOK, report)
}
