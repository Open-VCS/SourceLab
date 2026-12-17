package workqueue

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/google/uuid"
)

type codeOwnerRequests struct {
	Base      string   `json:"base_revision"`
	Head      string   `json:"head_revision"`
	Reviewers []string `json:"reviewer_ids"`
}

func (input codeOwnerRequests) valid() bool {
	if !validReviewRevision(input.Base) || !validReviewRevision(input.Head) ||
		len(input.Reviewers) == 0 || len(input.Reviewers) > maxSuggestedCodeOwners {
		return false
	}
	seen := make(map[string]bool, len(input.Reviewers))
	for _, reviewer := range input.Reviewers {
		id, err := uuid.Parse(reviewer)
		if err != nil || id == uuid.Nil || id.String() != reviewer || seen[reviewer] {
			return false
		}
		seen[reviewer] = true
	}
	return true
}

func (h handler) requestCodeOwnerReviews(match CodeOwnerMatcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := h.signedIn(w, r)
		if actor == "" {
			return
		}
		var input codeOwnerRequests
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || !input.valid() {
			writeError(w, http.StatusBadRequest, "supply exact comparison revisions and 1–30 distinct Code Owner accounts")
			return
		}
		before, ok := h.codeOwnerPull(w, r, h.db, actor)
		if !ok || !matchesPullPeopleSelection(w, before, input.Base, input.Head) {
			return
		}
		names, configured, ok := matchCodeOwnerNames(w, r, match, actor, before)
		if !ok {
			return
		}
		if !configured || len(names) == 0 {
			writeError(w, http.StatusConflict, "no matching Code Owners can be requested; find Code Owners again")
			return
		}

		ctx, pullID := r.Context(), r.PathValue("id")
		tx, err := h.db.BeginTx(ctx, nil)
		if err != nil {
			internalError(w, err)
			return
		}
		defer tx.Rollback()
		// Acquire the same row fence as a pinned single assignment or source
		// refresh, before the first consistent read on repeatable-read engines.
		if _, err := tx.ExecContext(ctx, "UPDATE pull_requests SET id=id WHERE id=? AND repository_id=? AND state='open'", pullID, before.repositoryID); err != nil {
			internalError(w, err)
			return
		}
		current, ok := h.codeOwnerPull(w, r, tx, actor)
		if !ok || !matchesPullPeopleSelection(w, current, input.Base, input.Head) {
			return
		}
		if before != current {
			writeError(w, http.StatusConflict, "the pull request changed; find Code Owners again")
			return
		}
		// Include existing requests so safe retries and simultaneous requests
		// do not refresh request timestamps or add duplicate audit records.
		eligible, err := eligibleCodeOwners(ctx, tx, current, pullID, names, true)
		if err != nil {
			internalError(w, err)
			return
		}
		allowed := make(map[string]bool, len(eligible))
		for _, reviewer := range eligible {
			allowed[reviewer.ID] = true
		}
		for _, reviewer := range input.Reviewers {
			if !allowed[reviewer] {
				writeError(w, http.StatusConflict, "a selected reviewer is no longer eligible; find Code Owners again")
				return
			}
		}

		now := time.Now().UTC().Format(workTimestampFormat)
		var added int64
		for _, reviewer := range input.Reviewers {
			result, err := insertPullPerson(ctx, tx, pullID, reviewer, "reviewer", now)
			if err != nil {
				internalError(w, err)
				return
			}
			inserted, err := result.RowsAffected()
			if err != nil {
				internalError(w, err)
				return
			}
			if inserted == 0 {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO repository_audit_events
				(id, repository_id, actor_id, action, occurred_at)
				VALUES (?, ?, ?, 'request_code_owner_review', ?)`, uuid.NewString(), current.repositoryID, actor, now); err != nil {
				internalError(w, err)
				return
			}
			added += inserted
		}
		if err := tx.Commit(); err != nil {
			internalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, struct {
			Added int64 `json:"added"`
		}{added})
	}
}
