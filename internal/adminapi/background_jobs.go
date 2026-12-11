package adminapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
)

const backgroundJobLimit = 25

// This is deliberately separate from worker models. Never serialize queue
// rows: leases, endpoints, actor identities, and payloads are not diagnostics.
type backgroundJob struct {
	ID           string `json:"id"`
	RepositoryID string `json:"repository_id"`
	Repository   string `json:"repository"`
	RunnerID     string `json:"runner_id"`
	State        string `json:"state"`
	ObservedUnix int64  `json:"time_unix"`
}

type backgroundQueue struct {
	Jobs      []backgroundJob `json:"jobs"`
	SampledAt time.Time       `json:"sampled_at"`
	HasMore   bool            `json:"has_more"`
}

func (s *server) getBackgroundJobs(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	now := s.now().UTC()
	query := s.orm.WithContext(ctx)
	// Each query has a fixed table, projection, and sort. The caller can
	// choose a queue but cannot request any additional fields.
	queue := r.URL.Query().Get("queue")
	switch queue {
	case "ci":
		query = query.Model(&cijob.PoolRun{}).
			Select("id, repository_id, runner_id, state, created AS observed_unix")
	case "revision_checks":
		query = query.Table((cijob.Job{}).TableName() + " AS jobs").
			Select("jobs.id, COALESCE(runners.repository_id, '') AS repository_id, jobs.runner_id, jobs.state, jobs.created AS observed_unix").
			Joins("LEFT JOIN " + (cijob.Runner{}).TableName() + " AS runners ON runners.id = jobs.runner_id")
	case "merges":
		query = query.Model(&mergejob.Job{}).
			Select("id, repository_id, '' AS runner_id, state, requested_at AS observed_unix")
	case "mirrors":
		query = query.Model(&mirrorjob.Job{}).
			Select("id, repository_id, '' AS runner_id, CASE WHEN enabled = ? THEN 'disabled' WHEN lease_until > ? THEN 'running' ELSE status END AS state, next_due AS observed_unix", false, now.Unix())
	case "webhooks":
		query = query.Model(&repositoryhook.Delivery{}).
			Select("id, source_repository_id AS repository_id, '' AS runner_id, state, created_at AS observed_unix")
	default:
		writeError(w, http.StatusBadRequest, "select a supported background queue")
		return
	}
	result := s.orm.WithContext(ctx).Table("(?) AS queue_jobs", query).
		Select("queue_jobs.*, COALESCE(repositories.slug, '') AS repository").
		Joins("LEFT JOIN repositories ON repositories.id = queue_jobs.repository_id")
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if len(search) > 255 || len(state) > 48 {
		writeError(w, http.StatusBadRequest, "background queue filters are too long")
		return
	}
	if search != "" {
		like := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(search))
		result = result.Where("(queue_jobs.id = ? OR queue_jobs.repository_id = ? OR queue_jobs.runner_id = ? OR LOWER(repositories.slug) LIKE ? ESCAPE '!')", search, search, search, "%"+like+"%")
	}
	if state != "" {
		result = result.Where("queue_jobs.state = ?", state)
	}
	if queue == "mirrors" {
		result = result.Order("queue_jobs.observed_unix ASC, queue_jobs.id ASC")
	} else {
		result = result.Order("queue_jobs.observed_unix DESC, queue_jobs.id DESC")
	}
	jobs := make([]backgroundJob, 0, backgroundJobLimit)
	if err := result.Limit(backgroundJobLimit + 1).Scan(&jobs).Error; err != nil {
		writeInternal(w, err)
		return
	}
	hasMore := len(jobs) > backgroundJobLimit
	if hasMore {
		jobs = jobs[:backgroundJobLimit]
	}
	writeJSON(w, http.StatusOK, backgroundQueue{Jobs: jobs, SampledAt: now, HasMore: hasMore})
}
