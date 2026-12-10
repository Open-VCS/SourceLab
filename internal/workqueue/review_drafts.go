package workqueue

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

const maxReviewDrafts = 50

type reviewDraftModel struct {
	ID         string       `gorm:"type:varchar(36);primaryKey"`
	PullID     string       `gorm:"type:varchar(36);not null;index:idx_private_review_author,priority:1"`
	AuthorID   string       `gorm:"type:varchar(36);not null;index:idx_private_review_author,priority:2"`
	Version    string       `gorm:"type:varchar(36);not null"`
	Body       string       `gorm:"type:text;not null"`
	Base       string       `gorm:"type:varchar(64);not null"`
	Head       string       `gorm:"type:varchar(64);not null"`
	Anchor     ReviewAnchor `gorm:"embedded"`
	OccurredAt string       `gorm:"type:varchar(35);not null"`
}

func (reviewDraftModel) TableName() string { return "pull_review_drafts" }

type reviewDraftRef struct {
	ID      string `json:"id"`
	Version string `json:"version"`
}

type reviewDraft struct {
	reviewDraftRef
	Body   string       `json:"body"`
	Base   string       `json:"base_revision"`
	Head   string       `json:"head_revision"`
	Anchor ReviewAnchor `json:"anchor"`
}

func (h threadHandler) registerDrafts(mux *http.ServeMux) {
	const path = "/api/v1/user/work/pulls/{id}/review-drafts"
	mux.HandleFunc("GET "+path, h.listReviewDrafts)
	mux.HandleFunc("POST "+path, h.createReviewDraft)
	mux.HandleFunc("PATCH "+path+"/{draft}", h.editReviewDraft)
	mux.HandleFunc("DELETE "+path+"/{draft}", h.deleteReviewDraft)
	mux.HandleFunc("POST "+path+"/publish", h.publishReviewDrafts)
}

func (h threadHandler) listReviewDrafts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, access, ok := h.threadAccess(w, r)
	if !ok {
		return
	}
	pull := r.PathValue("id")
	pinned := access.write && validReviewRevision(access.base) && validReviewRevision(access.head)
	var discussion discussionAccess
	if pinned {
		var err error
		discussion, err = discussionGrant(r.Context(), h.db, user, pull)
		if err != nil {
			writeDiscussionLookupError(w, err)
			return
		}
	}
	rows, err := h.db.QueryContext(r.Context(), `
		SELECT id,version,body,base,head,file_path,side,start_line,end_line
		FROM pull_review_drafts WHERE author_id=? AND pull_id=? ORDER BY occurred_at,id`, user, pull)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	drafts := []reviewDraft{}
	for rows.Next() {
		var d reviewDraft
		if err := rows.Scan(&d.ID, &d.Version, &d.Body, &d.Base, &d.Head, &d.Anchor.Path, &d.Anchor.Side, &d.Anchor.Start, &d.Anchor.End); err != nil {
			internalError(w, err)
			return
		}
		drafts = append(drafts, d)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": drafts, "can_save": access.write && h.verify != nil,
		"can_comment": discussion.canComment, "can_review": discussion.canReview,
	})
}

var eligibleDraftPull = ` AND work.id=? AND r.archived=FALSE AND work.state='open'
	AND COALESCE(work.merge_revision,'')='' AND work.base_revision=? AND work.head_revision=?
	AND (u.id=work.author_id OR ` + discussionParticipant + `)`

func (h threadHandler) createReviewDraft(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, access, ok := h.threadAccess(w, r)
	if !ok {
		return
	}
	if !access.write || h.verify == nil {
		writeError(w, http.StatusForbidden, "this pull request does not accept pending inline comments")
		return
	}
	var in struct {
		Anchor ReviewAnchor `json:"anchor"`
		Base   string       `json:"base_revision"`
		Head   string       `json:"head_revision"`
		Body   string       `json:"body"`
	}
	if !decodeReview(w, r, &in) {
		return
	}
	body, valid := reviewBody(in.Body)
	if !valid {
		writeError(w, http.StatusUnprocessableEntity, "enter a review comment of up to 16 KiB")
		return
	}
	if in.Base == "" || in.Head == "" || in.Base != access.base || in.Head != access.head {
		writeError(w, http.StatusConflict, "the pull request revisions changed; reopen the diff")
		return
	}
	valid, err := h.verify(r.Context(), user, access.repo, in.Base, in.Head, in.Anchor)
	if err != nil {
		writeError(w, http.StatusConflict, "could not verify the pinned Lore diff; reopen the diff and retry")
		return
	}
	if !valid {
		writeError(w, http.StatusUnprocessableEntity, "select a visible line or range on one side of the diff")
		return
	}
	pull := r.PathValue("id")
	d := reviewDraft{reviewDraftRef: reviewDraftRef{ID: uuid.NewString(), Version: uuid.NewString()}, Body: body, Base: in.Base, Head: in.Head, Anchor: in.Anchor}
	tx, err := beginPinnedReview(r.Context(), h.db, pull)
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	var count int
	if err := tx.QueryRowContext(r.Context(), "SELECT COUNT(*) FROM pull_review_drafts WHERE author_id=? AND pull_id=?", user, pull).Scan(&count); err != nil {
		internalError(w, err)
		return
	}
	if count >= maxReviewDrafts {
		writeError(w, http.StatusUnprocessableEntity, "you can save up to 50 pending comments per pull request; publish or discard some first")
		return
	}
	res, err := tx.ExecContext(r.Context(), `
		INSERT INTO pull_review_drafts (id, pull_id, author_id, version, body, base, head, file_path, side, start_line, end_line, occurred_at)
		SELECT ?, work.id, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		`+pullViewerScope+eligibleDraftPull,
		d.ID, user, d.Version, d.Body, d.Base, d.Head, d.Anchor.Path, d.Anchor.Side, d.Anchor.Start, d.Anchor.End, time.Now().UTC().Format(workTimestampFormat),
		user, user, user, user, pull, d.Base, d.Head)
	if !insertedReview(w, res, err) {
		return
	}
	if err := tx.Commit(); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func ownedReviewDraft(ctx context.Context, q queryer, user, pull, id string) (reviewDraft, error) {
	d := reviewDraft{reviewDraftRef: reviewDraftRef{ID: id}}
	err := q.QueryRowContext(ctx, `SELECT version,body,base,head,file_path,side,start_line,end_line
		FROM pull_review_drafts WHERE id=? AND author_id=? AND pull_id=?`, id, user, pull).
		Scan(&d.Version, &d.Body, &d.Base, &d.Head, &d.Anchor.Path, &d.Anchor.Side, &d.Anchor.Start, &d.Anchor.End)
	return d, err
}

func (h threadHandler) editReviewDraft(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, access, ok := h.threadAccess(w, r)
	if !ok {
		return
	}
	pull := r.PathValue("id")
	d, err := ownedReviewDraft(r.Context(), h.db, user, pull, r.PathValue("draft"))
	if err != nil {
		writeDiscussionLookupError(w, err)
		return
	}
	if !access.write {
		writeError(w, http.StatusForbidden, "you cannot edit pending comments on this pull request")
		return
	}
	var in struct {
		Version string `json:"version"`
		Body    string `json:"body"`
	}
	if !decodeReview(w, r, &in) {
		return
	}
	body, valid := reviewBody(in.Body)
	if !valid {
		writeError(w, http.StatusUnprocessableEntity, "enter a review comment of up to 16 KiB")
		return
	}
	next := uuid.NewString()
	res, err := h.db.ExecContext(r.Context(), `UPDATE pull_review_drafts SET body=?,version=?
		WHERE id=? AND author_id=? AND pull_id=? AND version=? AND EXISTS (SELECT 1 `+pullViewerScope+eligibleDraftPull+`)`,
		body, next, d.ID, user, pull, in.Version, user, user, user, user, pull, d.Base, d.Head)
	if insertedReview(w, res, err) {
		d.Body, d.Version = body, next
		writeJSON(w, http.StatusOK, d)
	}
}

func (h threadHandler) deleteReviewDraft(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, _, ok := h.threadAccess(w, r)
	if !ok {
		return
	}
	id, pull := r.PathValue("draft"), r.PathValue("id")
	res, err := h.db.ExecContext(r.Context(), "DELETE FROM pull_review_drafts WHERE id=? AND author_id=? AND pull_id=?", id, user, pull)
	if err != nil {
		internalError(w, err)
		return
	}
	n, err := res.RowsAffected()
	if err != nil {
		internalError(w, err)
		return
	}
	if n == 0 {
		writeError(w, http.StatusNotFound, "pending comment not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Lock the PR before reading or moving a batch so it cannot be repinned,
// reserved by a merge, or closed underneath publication. A no-op UPDATE
// locks the row on PostgreSQL/MySQL and the writer on SQLite. Its affected
// count is deliberately not used since MySQL counts only changed values.
func beginPinnedReview(ctx context.Context, db *sql.DB, pull string) (*sql.Tx, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE pull_requests SET updated_at=updated_at WHERE id=?", pull); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (h threadHandler) publishReviewDrafts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, access, ok := h.threadAccess(w, r)
	if !ok {
		return
	}
	if !access.write {
		writeError(w, http.StatusForbidden, "you cannot publish pending comments on this pull request")
		return
	}
	var in struct {
		Drafts []reviewDraftRef `json:"drafts"`
		Review *struct {
			Body    string `json:"body"`
			Verdict string `json:"verdict"`
			Base    string `json:"base_revision"`
			Head    string `json:"head_revision"`
		} `json:"review"`
	}
	if !decodeReview(w, r, &in) {
		return
	}
	if len(in.Drafts) > maxReviewDrafts || (len(in.Drafts) == 0 && in.Review == nil) {
		writeError(w, http.StatusUnprocessableEntity, "submit up to 50 pending comments, a review, or both")
		return
	}
	var submission discussionSubmission
	if in.Review != nil {
		if !validReviewRevision(in.Review.Base) || !validReviewRevision(in.Review.Head) {
			writeError(w, http.StatusUnprocessableEntity, "submit both reviewed revisions")
			return
		}
		kind := "review"
		if in.Review.Verdict == "comment" {
			kind = "comment"
		}
		submission = discussionSubmission{Kind: kind, Body: in.Review.Body, Verdict: in.Review.Verdict, HeadRevision: in.Review.Head}
		if !validateDiscussionSubmission(w, &submission) {
			return
		}
	}
	seen := make(map[string]bool, len(in.Drafts))
	for _, d := range in.Drafts {
		if _, err := uuid.Parse(d.ID); err != nil || seen[d.ID] {
			writeError(w, http.StatusUnprocessableEntity, "invalid or duplicate pending comment")
			return
		}
		if _, err := uuid.Parse(d.Version); err != nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid pending comment version")
			return
		}
		seen[d.ID] = true
	}
	ctx, pull := r.Context(), r.PathValue("id")
	tx, err := beginPinnedReview(ctx, h.db, pull)
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	// Re-read after taking the lock, not from the preflight authorization
	// snapshot. Closure, repins and merge reservations serialize with this write.
	access, err = threadGrant(ctx, tx, user, pull)
	if err != nil {
		writeDiscussionLookupError(w, err)
		return
	}
	if !access.write || (in.Review != nil && (in.Review.Base != access.base || in.Review.Head != access.head)) {
		writeError(w, http.StatusConflict, "the pull request changed; reload and review the current revisions")
		return
	}
	threads := make([]reviewThread, 0, len(in.Drafts))
	now := time.Now().UTC()
	for i, ref := range in.Drafts {
		d, err := ownedReviewDraft(ctx, tx, user, pull, ref.ID)
		if errors.Is(err, sql.ErrNoRows) || (err == nil && d.Version != ref.Version) {
			writeError(w, http.StatusConflict, "pending comments changed; reload before publishing")
			return
		}
		if err != nil {
			internalError(w, err)
			return
		}
		if d.Base != access.base || d.Head != access.head {
			writeError(w, http.StatusConflict, "a pending comment belongs to an older revision; copy or discard it before publishing")
			return
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM pull_review_drafts WHERE id=? AND author_id=? AND pull_id=? AND version=?", d.ID, user, pull, d.Version)
		if !insertedReview(w, res, err) {
			return
		}
		t := reviewThread{reviewMessage: reviewMessage{ID: uuid.NewString(), AuthorID: user, Author: access.username, Body: d.Body, OccurredAt: now.Add(time.Duration(i) * time.Nanosecond).Format(workTimestampFormat)},
			Anchor: d.Anchor, Base: d.Base, Head: d.Head, CanResolve: true}
		res, err = tx.ExecContext(ctx, `
			INSERT INTO pull_review_threads (id, pull_id, author_id, body, base, head, file_path, side, start_line, end_line, occurred_at)
			SELECT ?, work.id, ?, ?, ?, ?, ?, ?, ?, ?, ? `+pullViewerScope+eligibleDraftPull,
			t.ID, user, t.Body, t.Base, t.Head, t.Anchor.Path, t.Anchor.Side, t.Anchor.Start, t.Anchor.End, t.OccurredAt,
			user, user, user, user, pull, t.Base, t.Head)
		if !insertedReview(w, res, err) {
			return
		}
		threads = append(threads, t)
	}
	response := map[string]any{"items": threads}
	if in.Review != nil {
		event, saved := writeDiscussionEvent(w, ctx, tx, user, pull, submission, now.Add(time.Duration(len(threads))*time.Nanosecond))
		if !saved {
			return
		}
		response["review"] = event
	}
	if err := tx.Commit(); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, response)
}
