// Package workqueue serves cross-repository work for the signed-in user.
package workqueue

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/paginate"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
)

const (
	pageSize  = 25
	maxOffset = 10000
)

const repositoryJoins = `
	JOIN repositories r ON r.id = work.repository_id
	JOIN users owner ON owner.id = r.owner_id
`

var repositoryVisibility = ` WHERE r.provisioning_state = 'active' AND (r.visibility = 'public' OR ` + repositoryacl.Canonical.SQL(repositoryacl.ViewRepository, "r", "?") + `)`

var (
	issueScope = " FROM issues work " + repositoryJoins + repositoryVisibility + " AND r.issues_enabled = TRUE"
	pullScope  = " FROM pull_requests work " + repositoryJoins + repositoryVisibility + " AND r.pulls_enabled = TRUE AND work.state <> 'deleted'"
	assignee   = "EXISTS (SELECT 1 FROM issue_assignees a WHERE a.issue_id = work.id AND a.user_id = ?)"
)

type handler struct {
	instanceCodeOwners func() bool
	db                 *sql.DB
	userID             func(*http.Request) (string, error)
	writeAuthError     func(http.ResponseWriter, error)
	managedMerge       bool
	verifyMergedSource MergedSourceArchiveVerifier
	preparedOwner      PreparedCodeOwnerMatcher
}

type item struct {
	ID         string `json:"id"`
	Number     *int64 `json:"number,omitempty"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Repository string `json:"repository"`
	State      string `json:"state"`
	Draft      bool   `json:"draft,omitempty"`
	OccurredAt string `json:"occurred_at"`
	Href       string `json:"href"`
}

type itemList struct {
	Items      []item         `json:"items"`
	NextOffset *int           `json:"next_offset"`
	Counts     map[string]int `json:"counts"`
}

type pullDetail struct {
	item
	Description           string              `json:"description"`
	SourceBranch          string              `json:"source_branch"`
	TargetBranch          string              `json:"target_branch"`
	RepositoryHref        string              `json:"repository_href"`
	RepositoryID          string              `json:"repository_id"`
	BaseRevision          string              `json:"base_revision,omitempty"`
	HeadRevision          string              `json:"head_revision,omitempty"`
	SourceBranchID        string              `json:"source_branch_id,omitempty"`
	CanManagePeople       bool                `json:"can_manage_people"`
	CanChangeDraft        bool                `json:"can_change_draft"`
	CanChangeState        bool                `json:"can_change_state"`
	CanMerge              bool                `json:"can_merge"`
	CanDeleteSourceBranch bool                `json:"can_delete_source_branch"`
	CanDelete             bool                `json:"can_delete"`
	DeleteBlockedReason   string              `json:"delete_blocked_reason,omitempty"`
	MergedRevision        string              `json:"merged_revision,omitempty"`
	Assignees             []person            `json:"assignees"`
	Reviewers             []requestedReviewer `json:"reviewers"`
}

// Register adds signed-in routes for the work dashboard. userID should
// be the same session authorization function that protects the other user APIs.
func Register(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), writeAuthError ...func(http.ResponseWriter, error)) {
	RegisterManaged(mux, db, userID, false, writeAuthError...)
}

// RegisterManaged enables the merge affordance only when the repository
// service has a managed Lore remote and per-user native credentials.
func RegisterManaged(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), managedMerge bool, writeAuthError ...func(http.ResponseWriter, error)) {
	RegisterManagedWithConfiguration(mux, db, userID, managedMerge, nil, writeAuthError...)
}

func RegisterManagedWithConfiguration(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), managedMerge bool, instanceCodeOwners func() bool, writeAuthError ...func(http.ResponseWriter, error)) {
	RegisterManagedWithMergeActions(mux, db, userID, managedMerge, instanceCodeOwners, nil, nil, writeAuthError...)
}

// MergedSourceArchiveVerifier checks the exact pinned source on the native
// service. A missing verifier, stale source or uncertain observation must not
// grant a destructive action from historical pull-request data.
type MergedSourceArchiveVerifier func(ctx context.Context, actor, repositoryID, branchID, revision string) bool

func RegisterManagedWithMergeActions(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), managedMerge bool, instanceCodeOwners func() bool, verifyMergedSource MergedSourceArchiveVerifier, preparedOwner PreparedCodeOwnerMatcher, writeAuthError ...func(http.ResponseWriter, error)) {
	h := handler{db: db, userID: userID, managedMerge: managedMerge, instanceCodeOwners: instanceCodeOwners, verifyMergedSource: verifyMergedSource, preparedOwner: preparedOwner}
	if len(writeAuthError) > 0 {
		h.writeAuthError = writeAuthError[0]
	}
	// Public projections are deliberately separate from the signed-in work queue.
	mux.HandleFunc("GET /api/v1/public/repositories/{repo_id}/pulls/{id}", h.publicPull)
	mux.HandleFunc("GET /api/v1/public/repositories/{repo_id}/pulls/{id}/discussion", h.publicDiscussion)
	mux.HandleFunc("GET /api/v1/user/work/items", h.items)
	mux.HandleFunc("GET /api/v1/user/work/pulls/{id}", h.pull)
	mux.HandleFunc("DELETE /api/v1/user/work/pulls/{id}", h.deletePull)
	mux.HandleFunc("GET /api/v1/user/work/pulls/{id}/comparison-versions", h.comparisonVersions)
	mux.HandleFunc("PATCH /api/v1/user/work/pulls/{id}/state", h.changePullState)
	mux.HandleFunc("PATCH /api/v1/user/work/pulls/{id}/draft", h.changePullDraft)
	mux.HandleFunc("GET /api/v1/user/work/pulls/{id}/discussion", h.discussion)
	mux.HandleFunc("POST /api/v1/user/work/pulls/{id}/discussion", h.addDiscussionEvent)
	mux.HandleFunc("GET /api/v1/user/work/pulls/{id}/people", h.candidates)
	mux.HandleFunc("PUT /api/v1/user/work/pulls/{id}/people/{kind}/{userID}", h.changePerson)
	mux.HandleFunc("DELETE /api/v1/user/work/pulls/{id}/people/{kind}/{userID}", h.changePerson)
}

func (h handler) signedIn(w http.ResponseWriter, r *http.Request) string {
	w.Header().Set("Cache-Control", "private, no-store")
	if h.userID == nil {
		writeError(w, http.StatusUnauthorized, "authentication required")
		return ""
	}
	id, err := h.userID(r)
	if err != nil {
		if h.writeAuthError != nil {
			h.writeAuthError(w, err)
		} else {
			writeError(w, http.StatusUnauthorized, "authentication required")
		}
		return ""
	}
	if id == "" {
		writeError(w, http.StatusUnauthorized, "authentication required")
	}
	return id
}

func (h handler) items(w http.ResponseWriter, r *http.Request) {
	id := h.signedIn(w, r)
	if id == "" {
		return
	}
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["filter"]) > 1 || len(query["offset"]) > 1 {
		writeError(w, http.StatusBadRequest, "invalid query parameters")
		return
	}
	offset := 0
	if raw := query.Get("offset"); raw != "" {
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > maxOffset {
			writeError(w, http.StatusBadRequest, "offset must be an integer between 0 and 10000")
			return
		}
	}

	filter := query.Get("filter")
	var selections []selection
	switch filter {
	case "", "attention":
		selections = []selection{assignedIssues(id), assignedPulls(id, "assignee"), assignedPulls(id, "reviewer")}
	case "assigned_issues":
		selections = []selection{assignedIssues(id)}
	case "all_issues":
		selections = []selection{visibleIssues(id)}
	case "created_pulls":
		selections = []selection{createdPulls(id)}
	case "all_pulls":
		selections = []selection{visiblePulls(id)}
	case "assigned_pulls":
		selections = []selection{assignedPulls(id, "assignee")}
	case "review_requested":
		selections = []selection{assignedPulls(id, "reviewer")}
	default:
		writeError(w, http.StatusBadRequest, "invalid work filter")
		return
	}
	items, err := h.list(r, selections, offset)
	if err != nil {
		internalError(w, err)
		return
	}
	counts, err := h.counts(r, id)
	if err != nil {
		internalError(w, err)
		return
	}
	result := itemList{Items: items, Counts: counts}
	items, result.NextOffset = paginate.Trim(items, offset, pageSize, maxOffset)
	result.Items = items
	writeJSON(w, http.StatusOK, result)
}

// A selection couples a permission scope and arguments, keeping the list
// and aggregates in agreement across the supported SQL engines.
type selection struct {
	kind, timestamp, scope string
	args                   []any
}

func visibleIssues(id string) selection {
	return selection{"issue", "work.created_at", issueScope, []any{id, id, id}}
}

func visiblePulls(id string) selection {
	return selection{"pull", "work.updated_at", pullScope, []any{id, id, id}}
}

func assignedIssues(id string) selection {
	s := visibleIssues(id)
	s.scope += " AND work.state = 'open' AND " + assignee
	s.args = append(s.args, id)
	return s
}

func assignedPulls(id, kind string) selection {
	s := visiblePulls(id)
	s.scope += " AND work.state = 'open' AND EXISTS (SELECT 1 FROM pull_request_people pp WHERE pp.pull_request_id = work.id AND pp.kind = ? AND pp.user_id = ?"
	if kind == "reviewer" {
		s.scope += " AND " + pendingReviewCheck
	}
	s.scope += ")"
	s.args = append(s.args, kind, id)
	return s
}

func createdPulls(id string) selection {
	s := visiblePulls(id)
	s.scope += " AND work.state = 'open' AND work.author_id = ?"
	s.args = append(s.args, id)
	return s
}

func (h handler) list(r *http.Request, selections []selection, offset int) ([]item, error) {
	var queries []string
	var args []any
	for _, s := range selections {
		draft := "FALSE"
		if s.kind == "pull" {
			draft = "work.draft"
		}
		queries = append(queries, "SELECT '"+s.kind+"' AS kind, work.id AS item_id, work.work_number, work.title, work.state, "+
			s.timestamp+" AS occurred_at, owner.username, r.slug, "+draft+" AS draft"+s.scope)
		args = append(args, s.args...)
	}
	// UNION deduplicates pulls assigned and requested from the same person.
	query := strings.Join(queries, " UNION ") + " ORDER BY occurred_at DESC, item_id DESC, kind LIMIT ? OFFSET ?"
	rows, err := h.db.QueryContext(r.Context(), query, append(args, pageSize+1, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]item, 0, pageSize)
	for rows.Next() {
		var entry item
		var kind, owner, slug string
		if err := rows.Scan(&kind, &entry.ID, &entry.Number, &entry.Title, &entry.State, &entry.OccurredAt, &owner, &slug, &entry.Draft); err != nil {
			return nil, err
		}
		entry.setLink(kind, owner, slug)
		items = append(items, entry)
	}
	return items, rows.Err()
}

func (h handler) counts(r *http.Request, id string) (map[string]int, error) {
	// Scan each accessible work table once. Each relationship join matches at
	// most one row; the last sum counts a pull once when both relations exist.
	issueCounts := `
		SELECT COUNT(*) AS total,
			COALESCE(SUM(CASE WHEN work.state = 'open' AND a.user_id IS NOT NULL THEN 1 ELSE 0 END), 0) AS assigned
		FROM issues work
	` + repositoryJoins + `
		LEFT JOIN issue_assignees a ON a.issue_id = work.id AND a.user_id = ?
	` + repositoryVisibility + " AND r.issues_enabled = TRUE"
	pullCounts := `
		SELECT COUNT(*) AS total,
			COALESCE(SUM(CASE WHEN work.state = 'open' AND work.author_id = ? THEN 1 ELSE 0 END), 0) AS created,
			COALESCE(SUM(CASE WHEN work.state = 'open' AND a.user_id IS NOT NULL THEN 1 ELSE 0 END), 0) AS assigned,
			COALESCE(SUM(CASE WHEN work.state = 'open' AND pp.user_id IS NOT NULL THEN 1 ELSE 0 END), 0) AS review_requested,
			COALESCE(SUM(CASE WHEN work.state = 'open' AND (a.user_id IS NOT NULL OR pp.user_id IS NOT NULL) THEN 1 ELSE 0 END), 0) AS attention
		FROM pull_requests work
	` + repositoryJoins + `
		LEFT JOIN pull_request_people a ON a.pull_request_id = work.id AND a.kind = 'assignee' AND a.user_id = ?
		LEFT JOIN pull_request_people pp ON pp.pull_request_id = work.id AND pp.kind = 'reviewer' AND pp.user_id = ?
		AND ` + pendingReviewCheck + `
	` + repositoryVisibility + " AND r.pulls_enabled = TRUE AND work.state <> 'deleted'"
	var allIssues, assigned, allPulls, created, assignedPull, review, attention int
	err := h.db.QueryRowContext(r.Context(), `
		SELECT i.total, i.assigned, p.total, p.created, p.assigned, p.review_requested, p.attention
		FROM (`+issueCounts+`) i CROSS JOIN (`+pullCounts+`) p
	`, id, id, id, id, id, id, id, id, id, id).
		Scan(&allIssues, &assigned, &allPulls, &created, &assignedPull, &review, &attention)
	return map[string]int{
		"all_issues": allIssues, "assigned_issues": assigned, "attention": assigned + attention,
		"all_pulls": allPulls, "created_pulls": created, "assigned_pulls": assignedPull, "review_requested": review,
	}, err
}

func (h handler) pull(w http.ResponseWriter, r *http.Request) {
	id := h.signedIn(w, r)
	if id == "" {
		return
	}
	pullID := r.PathValue("id")
	var result pullDetail
	var owner, slug, deleteBlock string
	err := h.db.QueryRowContext(r.Context(), `
		SELECT work.id, work.work_number, work.title, work.state, work.updated_at, owner.username, r.slug,
			work.description, work.source_branch, work.target_branch, r.id,
			COALESCE(work.base_revision, ''), COALESCE(work.head_revision, ''),
			(r.archived = FALSE AND work.state IN ('open', 'closed') AND COALESCE(work.merge_revision,'') = '' AND (`+pullStateGrant+` OR (work.state = 'open' AND u.is_admin = TRUE))),
			(work.state = 'open' AND r.archived = FALSE AND r.provisioning_state = 'active'
			  AND COALESCE(work.base_revision,'') <> '' AND COALESCE(work.head_revision,'') <> ''
			  AND (`+discussionWriteGrant+`)),
			COALESCE(work.merged_revision,''), work.draft,
			(`+draftTransitionScope+` AND (`+pullStateGrant+`)),
			COALESCE(work.source_branch_id,''),
			(r.archived = FALSE AND r.provisioning_state = 'active' AND `+repositoryacl.Canonical.SQL(repositoryacl.AdministerRepository, "r", "u.id")+`),
			`+pullDeleteGrant("work")+`, `+pullDeleteBlock("work")+`
	`+pullViewerScope+" AND work.id = ?", id, id, id, id, pullID).Scan(
		&result.ID, &result.Number, &result.Title, &result.State, &result.OccurredAt, &owner, &slug,
		&result.Description, &result.SourceBranch, &result.TargetBranch, &result.RepositoryID, &result.BaseRevision, &result.HeadRevision, &result.CanChangeState, &result.CanMerge, &result.MergedRevision, &result.Draft, &result.CanChangeDraft,
		&result.SourceBranchID, &result.CanDeleteSourceBranch, &result.CanDelete, &deleteBlock,
	)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "pull request not found")
	case err != nil:
		internalError(w, err)
	default:
		result.RepositoryHref = result.setLink("pull", owner, slug)
		result.CanMerge = result.CanMerge && h.managedMerge
		result.CanDeleteSourceBranch = result.CanDeleteSourceBranch && h.managedMerge
		if result.State == "merged" {
			result.CanDeleteSourceBranch = result.CanDeleteSourceBranch && h.verifyMergedSource != nil &&
				h.verifyMergedSource(r.Context(), id, result.RepositoryID, result.SourceBranchID, result.HeadRevision)
		}
		if result.CanDelete {
			result.DeleteBlockedReason = pullDeleteBlockMessage(deleteBlock)
			result.CanDelete = deleteBlock == ""
		}
		if result.State == "open" {
			result.CanManagePeople, err = h.canManagePeople(r.Context(), h.db, result.RepositoryID, id)
		}
		if err != nil {
			internalError(w, err)
			return
		}
		result.Assignees, result.Reviewers, err = h.pullPeople(r, pullID)
		if err != nil {
			internalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
	}
}

func (entry *item) setLink(kind, owner, slug string) string {
	repoPath := "/" + url.PathEscape(owner) + "/" + url.PathEscape(slug)
	entry.Kind = kind
	entry.Repository = strings.Join([]string{owner, slug}, "/")
	if kind == "issue" {
		entry.Href = repoPath + "/issues/" + url.PathEscape(entry.ID)
	} else {
		entry.Href = "/dashboard/pulls/" + url.PathEscape(entry.ID)
	}
	return repoPath
}

func internalError(w http.ResponseWriter, err error) {
	log.Printf("workqueue: read failed: %v", err)
	writeError(w, http.StatusInternalServerError, "unable to load work")
}

func writeError(w http.ResponseWriter, status int, message string) {
	httpjson.WriteError(w, status, message)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	httpjson.WriteJSON(w, status, value)
}
