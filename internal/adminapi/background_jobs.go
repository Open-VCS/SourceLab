package adminapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/mergejob"
	"github.com/Open-VCS/SourceLab/internal/mirrorjob"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/workmail"
)

const backgroundJobLimit = 25

// This is deliberately separate from worker models. Never serialize queue
// rows: leases, endpoints, actor identities, and payloads are not diagnostics.
type backgroundJob struct {
	ID              string `json:"id"`
	RepositoryID    string `json:"repository_id"`
	Repository      string `json:"repository"`
	RunnerID        string `json:"runner_id"`
	State           string `json:"state"`
	ObservedUnix    int64  `json:"time_unix"`
	LastDecision    *int64 `json:"last_decision_unix,omitempty"`
	NextAttemptUnix *int64 `json:"next_attempt_unix,omitempty"`
	SchedulePaused  *bool  `json:"schedule_paused,omitempty"`
}

type backgroundQueue struct {
	Jobs             []backgroundJob        `json:"jobs"`
	SampledAt        time.Time              `json:"sampled_at"`
	HasMore          bool                   `json:"has_more"`
	NextAfter        *string                `json:"next_after"`
	InstanceReadOnly bool                   `json:"instance_read_only,omitempty"`
	SchedulingPaused bool                   `json:"scheduling_paused,omitempty"`
	Email            *workmail.QueueSummary `json:"email_summary,omitempty"`
}

type backgroundCursor struct {
	Queue string `json:"queue"`
	Time  int64  `json:"time"`
	ID    string `json:"id"`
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
	if queue == "issue_email" {
		view, err := workmail.Summarize(query, s.opts.Configuration)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "could not inspect email queue")
			return
		}
		writeJSON(w, http.StatusOK, backgroundQueue{Jobs: []backgroundJob{}, SampledAt: now, Email: &view})
		return
	}
	switch queue {
	case "ci":
		query = s.orm.WithContext(ctx).
			Table("(?) AS pipelines", cijob.PoolRunListing(query, now.Unix())).
			Select("id, repository_id, runner_id, state, created AS observed_unix")
	case "pipeline_schedules":
		// Schedule records use the repository ID as their stable identifier.
		// Preserve the last outcome and saved cursor even when this repository
		// has paused future occurrences.
		query = query.Model(&cijob.PipelineSchedule{}).
			Select("repository_id AS id, repository_id, '' AS runner_id, COALESCE(NULLIF(last_result, ''), 'not_run') AS state, next_at AS observed_unix, NULLIF(last_at, 0) AS last_decision, paused AS schedule_paused")
	case "revision_checks":
		query = s.orm.WithContext(ctx).Table("(?) AS jobs", cijob.RevisionCheckListing(query, now.Unix())).
			Select("jobs.id, COALESCE(runners.repository_id, '') AS repository_id, jobs.runner_id, jobs.state, jobs.created AS observed_unix").
			Joins("LEFT JOIN " + (cijob.Runner{}).TableName() + " AS runners ON runners.id = jobs.runner_id")
	case "merges":
		// The worker stops expired preparation instead of restarting it.
		// Publishing may already have reached Lore and still needs verification.
		query = query.Model(&mergejob.Job{}).
			Select("id, repository_id, '' AS runner_id, CASE WHEN state = 'preparing' AND next_at <= ? THEN 'preparation_expired' ELSE state END AS state, requested_at AS observed_unix", now.Unix())
	case "mirrors":
		query = query.Model(&mirrorjob.Job{}).
			Select("id, repository_id, '' AS runner_id, CASE WHEN enabled = ? THEN 'disabled' WHEN lease_until > ? THEN 'running' ELSE status END AS state, next_due AS observed_unix", false, now.Unix())
	case "webhooks":
		query = s.orm.WithContext(ctx).Table("(?) AS deliveries", repositoryhook.DeliveryListing(query, now.Unix())).
			Select("id, repository_id, '' AS runner_id, state, created_at AS observed_unix, next_attempt_unix")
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
	// Queues with future due times are ordered from earliest to latest.
	// Include the ID so many jobs sharing one second still page correctly.
	op, direction := "<", "DESC"
	if queue == "mirrors" || queue == "pipeline_schedules" {
		op, direction = ">", "ASC"
	}
	if after := r.URL.Query().Get("after"); after != "" {
		if len(after) > 256 {
			writeError(w, http.StatusBadRequest, "invalid background queue cursor")
			return
		}
		raw, err := base64.RawURLEncoding.DecodeString(after)
		var cursor backgroundCursor
		if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.Queue != queue || cursor.Time < 0 || cursor.ID == "" || len(cursor.ID) > 36 {
			writeError(w, http.StatusBadRequest, "invalid background queue cursor")
			return
		}
		result = result.Where("(queue_jobs.observed_unix "+op+" ? OR (queue_jobs.observed_unix = ? AND queue_jobs.id "+op+" ?))", cursor.Time, cursor.Time, cursor.ID)
	}
	result = result.Order("queue_jobs.observed_unix " + direction + ", queue_jobs.id " + direction)
	jobs := make([]backgroundJob, 0, backgroundJobLimit)
	if err := result.Limit(backgroundJobLimit + 1).Scan(&jobs).Error; err != nil {
		writeInternal(w, err)
		return
	}
	hasMore := len(jobs) > backgroundJobLimit
	var nextAfter *string
	if hasMore {
		jobs = jobs[:backgroundJobLimit]
		last := jobs[len(jobs)-1]
		raw, _ := json.Marshal(backgroundCursor{Queue: queue, Time: last.ObservedUnix, ID: last.ID})
		next := base64.RawURLEncoding.EncodeToString(raw)
		nextAfter = &next
	}
	writeJSON(w, http.StatusOK, backgroundQueue{Jobs: jobs, SampledAt: now, HasMore: hasMore, NextAfter: nextAfter,
		InstanceReadOnly: s.opts.Configuration.ReadOnlyMode(),
		SchedulingPaused: queue == "webhooks" && instanceconfig.WebhookDeliveryPaused(s.opts.Configuration) ||
			queue == "mirrors" && instanceconfig.ManagedMirrorsPaused(s.opts.Configuration) ||
			(queue == "ci" || queue == "revision_checks" || queue == "pipeline_schedules") && instanceconfig.CIRunnerClaimsPaused(s.opts.Configuration)})
}
