// Package workfeed projects persisted collaboration activity without claiming
// to be a complete event log. Remote observations never infer push actors or
// exact push times from repository metadata.
package workfeed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"
)

const pageSize = 20
const maxOffset = 5000

type item struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Repository string `json:"repository"`
	Actor      string `json:"actor"`
	OccurredAt string `json:"occurred_at"`
	Href       string `json:"href"`
}

type page struct {
	Items      []item `json:"items"`
	NextOffset *int   `json:"next_offset"`
}

type activityRow struct {
	EventID        string
	Kind           string
	Title          string
	OccurredAt     string
	SubjectID      string
	OwnerUsername  string
	RepositorySlug string
	ActorUsername  string
}

// Register exposes activity to authenticated users. Repository visibility is
// decided inside the query before event selection and paging.
func Register(mux *http.ServeMux, db *gorm.DB, userID func(*http.Request) (string, error), readers ...RemoteHeadReader) {
	observer := nativeObserver{active: make(chan struct{}, 1)}
	if len(readers) != 0 {
		observer.reader = readers[0]
	}
	mux.HandleFunc("GET /api/v1/user/work/activity", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if userID == nil {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		caller, err := userID(r)
		if err != nil || caller == "" {
			writeError(w, http.StatusUnauthorized, "authentication required")
			return
		}
		query, err := parseQuery(r.URL.RawQuery)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if db == nil {
			writeError(w, http.StatusServiceUnavailable, "work activity unavailable")
			return
		}
		if query.scope != "mine" && query.offset == 0 && (query.kind == "all" || query.kind == "revisions") {
			observer.refresh(r.Context(), db, caller, time.Now())
		}
		result, err := load(r.Context(), db, caller, query)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "unable to load work activity")
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}

type activityQuery struct {
	scope, kind string
	offset      int
}

func parseQuery(rawQuery string) (activityQuery, error) {
	var result activityQuery
	q, err := url.ParseQuery(rawQuery)
	if err != nil || len(q["scope"]) > 1 || len(q["kind"]) > 1 || len(q["offset"]) > 1 {
		return result, errors.New("invalid activity query")
	}
	result.scope = q.Get("scope")
	switch result.scope {
	case "":
		result.scope = "all"
	case "all", "mine", "repositories", "starred":
	default:
		return result, errors.New("invalid activity scope")
	}
	result.kind = q.Get("kind")
	switch result.kind {
	case "":
		result.kind = "all"
	case "all", "revisions", "pulls", "issues", "comments", "reviews", "repositories":
	default:
		return result, errors.New("invalid activity kind")
	}
	if raw := q.Get("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > maxOffset {
			return result, errors.New("invalid activity offset")
		}
		result.offset = n
	}
	return result, nil
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// Existing repository pages allow the owner, known repository collaborators,
// valid organisation members, and readers of public repositories. The
// repositories tab intentionally excludes public repos without a caller grant.
// EXISTS avoids multiplying events when the caller has more than one grant.
const linkedRepository = `(r.owner_id = ? OR
 EXISTS (SELECT 1 FROM repository_collaborators rc
   WHERE rc.repository_id = r.id AND rc.user_id = ?
     AND rc.role IN ('read','write','admin')) OR
 EXISTS (SELECT 1 FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id
   WHERE p.id = r.project_id AND m.user_id = ?
     AND m.role IN ('guest','reporter','developer','maintainer','owner')))`

type eventSource struct {
	kind, group, table, join, eventID, repositoryID, actorID, title, occurredAt, subjectID, condition string
}

var openedIssues = eventSource{
	kind: "issue_opened", group: "issues", table: "issues i", eventID: "i.id", repositoryID: "i.repository_id",
	actorID: "i.author_id", title: "i.title", occurredAt: "i.created_at", subjectID: "i.id",
}
var issueComments = eventSource{
	kind: "issue_commented", group: "comments", table: "issue_comments c", join: "JOIN issues i ON i.id = c.issue_id",
	eventID: "c.id", repositoryID: "i.repository_id", actorID: "c.author_id", title: "i.title",
	occurredAt: "c.created_at", subjectID: "i.id",
}
var openedPulls = eventSource{
	kind: "pull_request_opened", group: "pulls", table: "pull_requests p", eventID: "p.id", repositoryID: "p.repository_id",
	actorID: "p.author_id", title: "p.title", occurredAt: "p.created_at", subjectID: "p.id",
	condition: "e.pulls_enabled = TRUE",
}
var mergedPulls = eventSource{
	kind: "pull_request_merged", group: "pulls", table: "pull_requests p", eventID: "p.id", repositoryID: "p.repository_id",
	actorID: "COALESCE(p.merged_by, '')", title: "p.title", occurredAt: "p.merged_at", subjectID: "p.id",
	condition: "e.pulls_enabled = TRUE AND p.state = 'merged' AND p.merged_at IS NOT NULL AND p.merged_at <> ''",
}
var commentedPulls = pullDiscussionSource("pull_request_commented", "comments", "d.kind = 'comment' AND d.verdict = 'comment'")
var reviewedPulls = pullDiscussionSource("pull_request_reviewed", "reviews", "d.kind = 'review' AND d.verdict IN ('comment', 'approve', 'request_changes')")

// Join through the pull rather than trusting a repository field from the
// discussion event. Expose the pull title without reading discussion bodies.
func pullDiscussionSource(kind, group, condition string) eventSource {
	return eventSource{
		kind: kind, group: group, table: "pull_request_discussion d", join: "JOIN pull_requests p ON p.id = d.pull_request_id",
		eventID: "d.id", repositoryID: "p.repository_id", actorID: "d.author_id", title: "p.title",
		occurredAt: "d.occurred_at", subjectID: "p.id", condition: "e.pulls_enabled = TRUE AND " + condition,
	}
}

var recordedLoreRevisions = eventSource{
	kind: "lore_revision", group: "revisions", table: "work_lore_revisions l", eventID: "l.id", repositoryID: "l.repository_id",
	actorID: "l.actor_id", title: "l.title", occurredAt: "l.occurred_at", subjectID: "l.revision", condition: "l.origin = 'web'",
}
var observedLoreRevisions = eventSource{
	kind: "lore_revision_observed", group: "revisions", table: "work_lore_revisions l", eventID: "l.id", repositoryID: "l.repository_id",
	actorID: "''", title: "l.title", occurredAt: "l.occurred_at", subjectID: "l.revision", condition: "l.origin = 'observed'",
}
var closedIssues = eventSource{
	kind: "issue_closed", group: "issues", table: "issues i", eventID: "i.id", repositoryID: "i.repository_id",
	actorID: "''", title: "i.title", occurredAt: "i.closed_at", subjectID: "i.id",
	condition: "i.state = 'closed' AND i.closed_at IS NOT NULL",
}
var createdRepositories = eventSource{
	kind: "repository_created", group: "repositories", table: "repositories r", eventID: "r.id", repositoryID: "r.id",
	actorID: "''", title: "r.slug", occurredAt: "r.created_at", subjectID: "''",
}

func load(ctx context.Context, db *gorm.DB, caller string, query activityQuery) (page, error) {
	scope, offset := query.scope, query.offset
	predicate := linkedRepository
	if scope != "repositories" {
		predicate = "(r.visibility = 'public' OR " + predicate + ")"
	}
	args := []any{caller, caller, caller}
	if scope == "starred" {
		// A star selects from repositories the caller can read now; it does not
		// retain a grant when a private repository's membership changes.
		predicate += " AND EXISTS (SELECT 1 FROM user_work_stars s WHERE s.repository_id = r.id AND s.user_id = ?)"
		args = append(args, caller)
	}
	sources := []eventSource{openedIssues, issueComments, openedPulls, mergedPulls, commentedPulls, reviewedPulls, recordedLoreRevisions}
	// Existing storage does not retain repository creators or issue closers.
	// Those events are still real, but cannot be attributed to the current user.
	if scope != "mine" {
		sources = append(sources, observedLoreRevisions, closedIssues, createdRepositories)
	}
	if query.kind != "all" {
		matching := sources[:0]
		for _, source := range sources {
			if source.group == query.kind {
				matching = append(matching, source)
			}
		}
		sources = matching
	}
	if len(sources) == 0 {
		return page{Items: []item{}}, nil
	}

	var q strings.Builder
	q.WriteString(`WITH eligible_repositories AS (
 SELECT r.id, r.slug, r.pulls_enabled, owners.username
 FROM repositories r JOIN users owners ON owners.id = r.owner_id
 WHERE r.provisioning_state NOT IN ('failed','deleting') AND ` + predicate + `
), events AS (`)
	for i, source := range sources {
		if i > 0 {
			q.WriteString(" UNION ALL ")
		}
		// All repository, issue and pull writers store UTC RFC3339 timestamps.
		// Remove the terminal Z before comparing so .1s sorts after the same
		// exact second rather than before it. Also handle the previously
		// accepted SQL-style space delimiter and UTC +00:00 suffix.
		fmt.Fprintf(&q, `SELECT * FROM (
 SELECT '%s' AS kind, %s AS event_id, %s AS title, %s AS occurred_at,
        %s AS actor_id, %s AS subject_id, e.slug AS repository_slug, e.username AS owner_username,
        REPLACE(REPLACE(REPLACE(%s,'T',' '),'Z',''),'+00:00','') AS sort_time
 FROM %s %s JOIN eligible_repositories e ON e.id = %s`, source.kind, source.eventID, source.title,
			source.occurredAt, source.actorID, source.subjectID, source.occurredAt, source.table, source.join, source.repositoryID)
		var conditions []string
		if source.condition != "" {
			conditions = append(conditions, source.condition)
		}
		if scope == "mine" {
			conditions = append(conditions, source.actorID+" = ?")
			args = append(args, caller)
		}
		if len(conditions) > 0 {
			q.WriteString(" WHERE " + strings.Join(conditions, " AND "))
		}
		// Each source can contribute at most offset+limit+1 rows to the global
		// page. Filter before taking that prefix; never load private rows or
		// unbounded event lists to filter in application memory.
		fmt.Fprintf(&q, " ORDER BY sort_time DESC, event_id ASC LIMIT ?) AS event_source_%d", i)
		args = append(args, offset+pageSize+1)
	}
	q.WriteString(`) SELECT events.event_id, events.kind, events.title, events.occurred_at, events.subject_id,
 events.owner_username, events.repository_slug, COALESCE(actors.username, '') AS actor_username
 FROM events LEFT JOIN users actors ON actors.id = events.actor_id
 ORDER BY events.sort_time DESC, events.kind ASC, events.event_id ASC
 LIMIT ? OFFSET ?`)
	args = append(args, pageSize+1, offset)
	rows := []activityRow{}
	if err := db.WithContext(ctx).Raw(q.String(), args...).Scan(&rows).Error; err != nil {
		return page{}, err
	}
	result := page{Items: make([]item, 0, min(pageSize, len(rows)))}
	if len(rows) > pageSize {
		rows = rows[:pageSize]
		if next := offset + pageSize; next <= maxOffset {
			result.NextOffset = &next
		}
	}
	for _, row := range rows {
		event, err := row.asItem()
		if err != nil {
			return page{}, err
		}
		result.Items = append(result.Items, event)
	}
	return result, nil
}

func (row activityRow) asItem() (item, error) {
	timestamp, err := normalizeTimestamp(row.OccurredAt)
	if err != nil {
		return item{}, err
	}
	owner, slug := pathSegment(row.OwnerUsername), pathSegment(row.RepositorySlug)
	if owner == "" || slug == "" {
		return item{}, errors.New("activity row has no safe repository path")
	}
	href := "/" + owner + "/" + slug
	switch row.Kind {
	case "issue_opened", "issue_commented", "issue_closed":
		if id := pathSegment(row.SubjectID); id != "" {
			href += "/issues/" + id
		}
	case "lore_revision", "lore_revision_observed":
		if validRevision(row.SubjectID) {
			href += "/commits?revision=" + url.QueryEscape(row.SubjectID)
		}
	case "pull_request_opened", "pull_request_merged", "pull_request_commented", "pull_request_reviewed":
		if id := pathSegment(row.SubjectID); id != "" {
			href = "/dashboard/pulls/" + id
		}
	}
	return item{
		ID: row.Kind + ":" + row.EventID, Kind: row.Kind, Title: row.Title,
		Repository: row.OwnerUsername + "/" + row.RepositorySlug, Actor: row.ActorUsername,
		OccurredAt: timestamp, Href: href,
	}, nil
}

func pathSegment(value string) string {
	if value == "" || value == "." || value == ".." || strings.ContainsAny(value, "/\\") {
		return ""
	}
	return url.PathEscape(value)
}

func normalizeTimestamp(value string) (string, error) {
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999999999-07:00", "2006-01-02 15:04:05.999999999 -07:00",
		"2006-01-02 15:04:05.999999999", "2006-01-02T15:04:05.999999999", "2006-01-02",
	} {
		if t, err := time.Parse(layout, value); err == nil {
			return t.UTC().Format(time.RFC3339Nano), nil
		}
	}
	return "", errors.New("invalid activity timestamp")
}
