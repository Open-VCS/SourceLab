package workqueue

import (
	"net/http"
	"time"
)

// Draft readiness is independent of native revision pins and does not clear
// comments, review decisions or assignments.
const draftTransitionScope = `work.state = 'open' AND r.archived = FALSE
	AND COALESCE(work.merge_revision,'') = ''
	AND NOT EXISTS (SELECT 1 FROM mirror_resolution_reviews mr WHERE mr.pull_id=work.id)`

func (h handler) changePullDraft(w http.ResponseWriter, r *http.Request) {
	userID := h.signedIn(w, r)
	if userID == "" {
		return
	}
	var input struct {
		Draft *bool `json:"draft"`
	}
	if !decodeReview(w, r, &input) {
		return
	}
	if input.Draft == nil {
		writeError(w, http.StatusUnprocessableEntity, "choose whether the pull request is a draft")
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	var current, allowed, changeable bool
	var before string
	err := h.db.QueryRowContext(ctx, `
		SELECT work.draft, work.updated_at, (`+pullStateGrant+`), (`+draftTransitionScope+`)
	`+pullViewerScope+` AND work.id=?`, userID, userID, userID, userID, id).Scan(&current, &before, &allowed, &changeable)
	if err != nil {
		writeDiscussionLookupError(w, err)
		return
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "you cannot change this pull request’s readiness")
		return
	}
	if !changeable {
		writeError(w, http.StatusConflict, "only an open ordinary pull request with no pending merge can change readiness")
		return
	}
	if current == *input.Draft {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// A merge claim and a return to draft cannot both succeed. This checks
	// the exact observed SQL row as well as current repository permissions.
	result, err := h.db.ExecContext(ctx, `
		UPDATE pull_requests SET draft=?, updated_at=?
		WHERE id=? AND draft=? AND updated_at=? AND state='open' AND COALESCE(merge_revision,'')=''
		AND NOT EXISTS (SELECT 1 FROM mirror_resolution_reviews mr WHERE mr.pull_id=pull_requests.id)
		AND EXISTS (
			SELECT 1 FROM repositories r JOIN users u ON u.id=? AND u.suspended=FALSE
			WHERE r.id=pull_requests.repository_id AND r.archived=FALSE AND r.pulls_enabled=TRUE AND r.provisioning_state='active'
			AND (`+discussionWriteGrant+` OR (u.id=pull_requests.author_id AND `+discussionParticipant+`))
		)
	`, *input.Draft, time.Now().UTC().Format(workTimestampFormat), id, current, before, userID)
	if insertedReview(w, result, err) {
		w.WriteHeader(http.StatusNoContent)
	}
}
