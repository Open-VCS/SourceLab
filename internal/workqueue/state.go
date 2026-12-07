package workqueue

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

const pullStateGrant = discussionWriteGrant + " OR (u.id = work.author_id AND " + discussionParticipant + ")"

func (h handler) changePullState(w http.ResponseWriter, r *http.Request) {
	userID := h.signedIn(w, r)
	if userID == "" {
		return
	}
	var input struct {
		State string `json:"state"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid pull request state")
		return
	}
	if input.State != "open" && input.State != "closed" {
		writeError(w, http.StatusUnprocessableEntity, "state must be open or closed")
		return
	}

	pullID := r.PathValue("id")
	ctx := r.Context()
	var current, authorID, previousUpdate, mergeRevision string
	var allowed bool
	err := h.db.QueryRowContext(ctx, "SELECT work.state, work.author_id, work.updated_at, COALESCE(work.merge_revision,''), ("+pullStateGrant+")"+pullViewerScope+
		" AND work.id = ?", userID, userID, userID, userID, pullID).Scan(&current, &authorID, &previousUpdate, &mergeRevision, &allowed)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	if err != nil {
		internalError(w, err)
		return
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "you cannot change this pull request's state")
		return
	}
	if mergeRevision != "" || (current != "open" && current != "closed") {
		writeError(w, http.StatusConflict, "this pull request's state cannot be changed")
		return
	}
	if current == input.State {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	// Compare the state and check permissions again at the write itself: a
	// concurrent transition or revoked grant must not be overwritten.
	result, err := h.db.ExecContext(ctx, `
		UPDATE pull_requests
		SET state = ?, updated_at = ?
		WHERE id = ? AND state = ? AND author_id = ? AND updated_at = ? AND COALESCE(merge_revision, '') = ''
			AND EXISTS (
				SELECT 1 FROM repositories r JOIN users u ON u.id = ? AND u.suspended = FALSE
				WHERE r.id = pull_requests.repository_id AND r.pulls_enabled = TRUE
					AND r.provisioning_state NOT IN ('failed', 'deleting')
					AND (`+discussionWriteGrant+` OR (u.id = ? AND `+discussionParticipant+`))
			)
	`, input.State, time.Now().UTC().Format(time.RFC3339Nano), pullID, current, authorID, previousUpdate, userID, authorID)
	if err != nil {
		internalError(w, err)
		return
	}
	affected, err := result.RowsAffected()
	if err != nil {
		internalError(w, err)
		return
	}
	if affected == 0 {
		writeError(w, http.StatusConflict, "pull request or your access changed; reload and try again")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
