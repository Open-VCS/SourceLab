package workfeed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/VersionLab/internal/accountnamespace"
	"github.com/Open-VCS/VersionLab/internal/repositoryacl"
	"gorm.io/gorm"
)

const contributionDays = 365
const monthActivityLimit = 50

type contributionDay struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

type contributionPage struct {
	From    string            `json:"from"`
	Through string            `json:"through"`
	Month   string            `json:"month"`
	Days    []contributionDay `json:"days"`
	Items   []item            `json:"items"`
	HasMore bool              `json:"has_more"`
}

func registerContributions(mux *http.ServeMux, db *gorm.DB, userID func(*http.Request) (string, error)) {
	handle := func(owner bool) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "private, no-store")
			var viewer string
			username := r.PathValue("username")
			if owner {
				if userID != nil {
					if caller, err := userID(r); err == nil {
						viewer = caller
					}
				}
				if viewer == "" {
					writeError(w, http.StatusUnauthorized, "authentication required")
					return
				}
			} else if username == "" || len(username) > 255 || strings.ContainsAny(username, "/\\") {
				writeError(w, http.StatusNotFound, "profile not found")
				return
			}
			if db == nil {
				writeError(w, http.StatusServiceUnavailable, "profile activity unavailable")
				return
			}
			if len(r.URL.Query()["month"]) > 1 {
				writeError(w, http.StatusBadRequest, "invalid month")
				return
			}
			now := time.Now().UTC()
			from, through := now.AddDate(0, 0, 1-contributionDays).Format(time.DateOnly), now.Format(time.DateOnly)
			month := r.URL.Query().Get("month")
			if month == "" {
				month = through[:7]
			}
			if t, err := time.Parse("2006-01", month); err != nil || t.Format("2006-01") != month || month < from[:7] || month > through[:7] {
				writeError(w, http.StatusBadRequest, "month is outside the activity calendar")
				return
			}

			result, err := loadContributions(r.Context(), db, username, viewer, from, through, month)
			if errors.Is(err, gorm.ErrRecordNotFound) {
				writeError(w, http.StatusNotFound, "profile not found")
			} else if err != nil {
				writeError(w, http.StatusInternalServerError, "unable to load profile activity")
			} else {
				writeJSON(w, http.StatusOK, result)
			}
		}
	}
	mux.HandleFunc("GET /api/v1/users/{username}/contributions", handle(false))
	mux.HandleFunc("GET /api/v1/user/profile/contributions", handle(true))
}

func loadContributions(ctx context.Context, db *gorm.DB, username, viewer, from, through, month string) (contributionPage, error) {
	db = db.WithContext(ctx)
	result := contributionPage{From: from, Through: through, Month: month, Days: []contributionDay{}, Items: []item{}}
	var target struct{ ID string }
	targetQuery := db.Table("users u").Select("u.id").Where("u.suspended = FALSE")
	if viewer != "" {
		targetQuery = targetQuery.Where("u.id = ?", viewer)
	} else {
		targetQuery = targetQuery.Where(accountnamespace.UsernameOrAliasSQL("u")+" AND EXISTS (SELECT 1 FROM personal_profiles pf WHERE pf.user_id = u.id AND pf.published = TRUE)", username, accountnamespace.AliasKey(username))
	}
	if err := targetQuery.Take(&target).Error; err != nil {
		return result, err
	}

	// One policy is reused for both aggregates and detail. A visitor with
	// private repository access still only sees the subject's public activity.
	// A current linked grant is required even when a private event is yours.
	policy := "r.visibility = 'public'"
	baseArgs := []any{}
	if target.ID == viewer {
		policy += " OR " + repositoryacl.Canonical.SQL(repositoryacl.ViewRepository, "r", "?")
		baseArgs = append(baseArgs, viewer, viewer, viewer)
	}
	baseArgs = append(baseArgs, target.ID, viewer)
	prefix := `WITH eligible_repositories AS (
 SELECT r.id, r.slug, r.issues_enabled, r.pulls_enabled, owners.username
 FROM repositories r JOIN users owners ON owners.id = r.owner_id
 WHERE r.provisioning_state = 'active' AND (` + policy + `)
), subject AS (
 SELECT u.id FROM users u
 WHERE u.id = ? AND u.suspended = FALSE AND (u.id = ? OR EXISTS
   (SELECT 1 FROM personal_profiles pf WHERE pf.user_id = u.id AND pf.published = TRUE))
), events AS (`
	query := func(first, lastExclusive string) (string, []any) {
		var q strings.Builder
		q.WriteString(prefix)
		args := append([]any(nil), baseArgs...)
		sources := []eventSource{recordedLoreRevisions, openedIssues, openedPulls, reviewedPulls}
		for i, source := range sources {
			if i != 0 {
				q.WriteString(" UNION ALL ")
			}
			// VersionLab stores timestamps in UTC. Date-string bounds retain
			// indexed timestamps and accept both ISO and legacy space delimiters.
			date := "SUBSTR(" + source.occurredAt + ", 1, 10)"
			fmt.Fprintf(&q, `SELECT '%s' AS kind, %s AS event_id, %s AS title,
 %s AS occurred_at, %s AS day, %s AS sort_time, %s AS subject_id,
 e.slug AS repository_slug, e.username AS owner_username
 FROM %s %s
 JOIN eligible_repositories e ON e.id = %s
 JOIN subject profile_user ON profile_user.id = %s
 WHERE %s >= ? AND %s < ?`, source.kind, source.eventID, source.title,
				source.occurredAt, date, sortTimestamp(source.occurredAt), source.subjectID, source.table,
				source.join, source.repositoryID, source.actorID, source.occurredAt, source.occurredAt)
			args = append(args, first, lastExclusive)
			if source.group == "issues" {
				q.WriteString(" AND e.issues_enabled = TRUE")
			}
			if source.condition != "" {
				q.WriteString(" AND " + source.condition)
			}
		}
		q.WriteString(")")
		return q.String(), args
	}
	last, err := time.Parse(time.DateOnly, through)
	if err != nil {
		return result, err
	}
	nextDay := last.AddDate(0, 0, 1).Format(time.DateOnly)
	summarySQL, summaryArgs := query(from, nextDay)
	if err := db.Raw(summarySQL+" SELECT day AS date, COUNT(*) AS count FROM events GROUP BY day ORDER BY day", summaryArgs...).Scan(&result.Days).Error; err != nil {
		return result, err
	}
	selected, err := time.Parse("2006-01", month)
	if err != nil {
		return result, err
	}
	detailSQL, detailArgs := query(max(from, selected.Format(time.DateOnly)), min(nextDay, selected.AddDate(0, 1, 0).Format(time.DateOnly)))
	var rows []activityRow
	if err := db.Raw(detailSQL+` SELECT kind, event_id, title, occurred_at, subject_id, repository_slug, owner_username
 FROM events ORDER BY sort_time DESC, kind, event_id LIMIT ?`, append(detailArgs, monthActivityLimit+1)...).Scan(&rows).Error; err != nil {
		return result, err
	}
	if len(rows) > monthActivityLimit {
		result.HasMore = true
		rows = rows[:monthActivityLimit]
	}
	for _, row := range rows {
		entry, err := row.asItem()
		if err != nil {
			return result, err
		}
		result.Items = append(result.Items, entry)
	}
	return result, nil
}
