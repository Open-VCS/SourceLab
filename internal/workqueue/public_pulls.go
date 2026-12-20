package workqueue

import (
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/paginate"
)

const publicPullPath = "/api/v1/public/repositories/{repo_id}/pulls/{id}"

// Scope both IDs on every request. A PR's ownership is its single repository;
// there is no source-fork grant. Never join mirror credentials, private review
// drafts, CI jobs, or merge preparation for these read-only views.
const publicPullScope = ` FROM pull_requests work
	JOIN repositories r ON r.id = work.repository_id
	WHERE r.id = ? AND work.id = ? AND r.visibility = 'public'
	AND r.provisioning_state = 'active' AND r.pulls_enabled = TRUE AND work.state <> 'deleted'`

func (h handler) publicPull(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var row struct {
		ID           string  `json:"id"`
		Number       *int64  `json:"number,omitempty"`
		Title        string  `json:"title"`
		Description  string  `json:"description"`
		State        string  `json:"state"`
		Draft        bool    `json:"draft"`
		UpdatedAt    string  `json:"occurred_at"`
		SourceBranch string  `json:"source_branch"`
		TargetBranch string  `json:"target_branch"`
		BaseRevision *string `json:"base_revision,omitempty"`
		HeadRevision *string `json:"head_revision,omitempty"`
	}
	err := h.db.QueryRowContext(r.Context(), `SELECT work.id, work.work_number, work.title, work.description,
		work.state, work.draft, work.updated_at, work.source_branch, work.target_branch,
		work.base_revision, work.head_revision`+publicPullScope, r.PathValue("repo_id"), r.PathValue("id")).
		Scan(&row.ID, &row.Number, &row.Title, &row.Description, &row.State, &row.Draft, &row.UpdatedAt,
			&row.SourceBranch, &row.TargetBranch, &row.BaseRevision, &row.HeadRevision)
	if err != nil {
		writeDiscussionLookupError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, row)
}

// Recheck scope just before sending a multipart read. A concurrent visibility,
// feature or lifecycle change must not disclose previously loaded rows.
func (h handler) publicPullReadable(w http.ResponseWriter, r *http.Request) bool {
	var exists int
	if err := h.db.QueryRowContext(r.Context(), "SELECT 1"+publicPullScope, r.PathValue("repo_id"), r.PathValue("id")).Scan(&exists); err != nil {
		writeDiscussionLookupError(w, err)
		return false
	}
	return true
}

func (h handler) publicDiscussion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	id := r.PathValue("id")
	if !h.publicPullReadable(w, r) {
		return
	}
	offset, ok := discussionOffset(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid discussion offset")
		return
	}
	events, err := h.discussionEvents(r.Context(), id, offset)
	if err != nil {
		internalError(w, err)
		return
	}
	events, next := paginate.Trim(events, offset, pageSize, maxOffset)
	// Only published comments and reviews are stored in this timeline. Omit
	// internal account identifiers: the displayed username is sufficient.
	for i := range events {
		events[i].AuthorID = ""
	}
	summary, err := h.discussionSummary(r.Context(), id)
	if err != nil {
		internalError(w, err)
		return
	}
	if !h.publicPullReadable(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, discussionPage{Items: events, NextOffset: next, Summary: summary})
}
