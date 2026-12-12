package workfeed

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/Open-VCS/VersionLab/internal/repositoryacl"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// These sources retain both the event and its actor. An unauthored state
// observation (for example a native Lore tip or an issue close) is not a
// notification. In particular this feed does not run the native observer.
var notificationSources = []eventSource{openedIssues, issueComments, openedPulls, mergedPulls, commentedPulls, reviewedPulls}

type notificationRow struct {
	Activity activityRow `gorm:"embedded"`
	WatchID  string
	IsRead   bool
}

type notification struct {
	item
	Read bool `json:"read"`
}

type notificationPage struct {
	Items      []notification `json:"items"`
	NextOffset *int           `json:"next_offset"`
}

func registerNotifications(mux *http.ServeMux, db *gorm.DB, userID func(*http.Request) (string, error)) {
	signedIn := func(w http.ResponseWriter, r *http.Request) string {
		w.Header().Set("Cache-Control", "private, no-store")
		if userID != nil {
			if caller, err := userID(r); caller != "" && err == nil {
				return caller
			}
		}
		writeError(w, http.StatusUnauthorized, "authentication required")
		return ""
	}
	registerNotificationPreferences(mux, db, signedIn)
	mux.HandleFunc("GET /api/v1/user/work/notifications", func(w http.ResponseWriter, r *http.Request) {
		caller := signedIn(w, r)
		if caller == "" {
			return
		}
		offset := 0
		if raw := r.URL.Query().Get("offset"); raw != "" {
			var err error
			offset, err = strconv.Atoi(raw)
			if err != nil || offset < 0 || offset > maxOffset {
				writeError(w, http.StatusBadRequest, "invalid notification offset")
				return
			}
		}
		rows, err := loadNotifications(r.Context(), db, caller, offset, "", "")
		if err != nil {
			writeError(w, http.StatusInternalServerError, "unable to load notifications")
			return
		}
		result := notificationPage{Items: make([]notification, 0, min(pageSize, len(rows)))}
		if len(rows) > pageSize {
			rows = rows[:pageSize]
			if next := offset + pageSize; next <= maxOffset {
				result.NextOffset = &next
			}
		}
		for _, row := range rows {
			event, err := row.Activity.asItem()
			if err != nil {
				writeError(w, http.StatusInternalServerError, "unable to load notifications")
				return
			}
			result.Items = append(result.Items, notification{item: event, Read: row.IsRead})
		}
		writeJSON(w, http.StatusOK, result)
	})
	mux.HandleFunc("PUT /api/v1/user/work/notifications/{kind}/{event_id}/read", func(w http.ResponseWriter, r *http.Request) {
		caller := signedIn(w, r)
		if caller == "" {
			return
		}
		kind, id := r.PathValue("kind"), r.PathValue("event_id")
		if _, err := uuid.Parse(id); err != nil {
			writeError(w, http.StatusNotFound, "notification not found")
			return
		}
		err := db.WithContext(r.Context()).Transaction(func(tx *gorm.DB) error {
			rows, err := loadNotifications(r.Context(), tx, caller, 0, kind, id)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return gorm.ErrRecordNotFound
			}
			row := rows[0]
			// Following a relational row lock serializes this write with
			// deletion on unwatch where the database supports row locks.
			// SQLite instead serializes writes for the entire transaction.
			var watch RepositoryWatch
			if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("id = ? AND user_id = ?", row.WatchID, caller).Take(&watch).Error; err != nil {
				return err
			}
			return tx.Clauses(clause.OnConflict{DoNothing: true}).
				Create(&notificationRead{WatchID: row.WatchID, Kind: row.Activity.Kind, EventID: row.Activity.EventID}).Error
		})
		if errors.Is(err, gorm.ErrRecordNotFound) {
			writeError(w, http.StatusNotFound, "notification not found")
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "unable to mark notification read")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func sortTimestamp(expression string) string {
	return "REPLACE(REPLACE(REPLACE(" + expression + ",'T',' '),'Z',''),'+00:00','')"
}

func loadNotifications(ctx context.Context, db *gorm.DB, caller string, offset int, kind, eventID string) ([]notificationRow, error) {
	linked, grantArgs := repositoryacl.LinkedRead(caller)
	var q strings.Builder
	q.WriteString(`WITH eligible_repositories AS (
 SELECT r.id, r.slug, r.pulls_enabled, r.issues_enabled, owners.username, w.id AS watch_id, w.started_at
 FROM repository_watches w JOIN repositories r ON r.id = w.repository_id
 JOIN users owners ON owners.id = r.owner_id
 WHERE w.user_id = ? AND r.provisioning_state = 'active'
   AND (r.visibility = 'public' OR ` + linked + `)
), events AS (`)
	args := append([]any{caller}, grantArgs...)
	numSources := 0
	for _, source := range notificationSources {
		category := notificationCategory(source)
		if category == "" || (kind != "" && source.kind != kind) {
			continue
		}
		if numSources > 0 {
			q.WriteString(" UNION ALL ")
		}
		sortTime := sortTimestamp(source.occurredAt)
		fmt.Fprintf(&q, `SELECT * FROM (
 SELECT '%s' AS kind, %s AS event_id, %s AS title, %s AS occurred_at, %s AS actor_id, %s AS subject_id,
        e.slug AS repository_slug, e.username AS owner_username, e.watch_id, %s AS sort_time
 FROM %s %s JOIN eligible_repositories e ON e.id = %s
 WHERE %s <> ? AND %s <> '' AND %s > %s`,
			source.kind, source.eventID, source.title, source.occurredAt, source.actorID, source.subjectID,
			sortTime, source.table, source.join, source.repositoryID, source.actorID, source.actorID, sortTime, sortTimestamp("e.started_at"))
		args = append(args, caller)
		q.WriteString(` AND NOT EXISTS (SELECT 1 FROM repository_notification_preferences np WHERE np.user_id = ? AND np.category = ?)`)
		args = append(args, caller, category)
		if source.kind == openedIssues.kind || source.kind == issueComments.kind {
			q.WriteString(" AND e.issues_enabled = TRUE")
		}
		if source.condition != "" {
			q.WriteString(" AND " + source.condition)
		}
		if eventID != "" {
			q.WriteString(" AND " + source.eventID + " = ?")
			args = append(args, eventID)
		}
		fmt.Fprintf(&q, " ORDER BY sort_time DESC, event_id ASC LIMIT ?) AS notification_source_%d", numSources)
		args = append(args, offset+pageSize+1)
		numSources++
	}
	if numSources == 0 {
		return nil, nil
	}
	q.WriteString(`) SELECT events.event_id, events.kind, events.title, events.occurred_at, events.subject_id, events.watch_id,
 events.owner_username, events.repository_slug, COALESCE(actors.username, '') AS actor_username,
 CASE WHEN marks.event_id IS NULL THEN FALSE ELSE TRUE END AS is_read
 FROM events LEFT JOIN users actors ON actors.id = events.actor_id
 LEFT JOIN repository_notification_reads marks ON marks.watch_id = events.watch_id
   AND marks.kind = events.kind AND marks.event_id = events.event_id
 ORDER BY events.sort_time DESC, events.kind ASC, events.event_id ASC
 LIMIT ? OFFSET ?`)
	args = append(args, pageSize+1, offset)
	rows := []notificationRow{}
	err := db.WithContext(ctx).Raw(q.String(), args...).Scan(&rows).Error
	return rows, err
}
