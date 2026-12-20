package workqueue

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/paginate"
	"github.com/google/uuid"
)

type ReviewAnchor struct {
	Path  string `json:"path" gorm:"column:file_path;type:text;not null"`
	Side  string `json:"side" gorm:"type:varchar(4);not null"`
	Start int    `json:"start_line" gorm:"column:start_line;not null"`
	End   int    `json:"end_line" gorm:"column:end_line;not null"`
}

type ReviewAnchorValidator func(ctx context.Context, user, repo, base, head string, anchor ReviewAnchor) (bool, error)

type reviewThreadModel struct {
	ID         string       `gorm:"type:varchar(36);primaryKey"`
	PullID     string       `gorm:"type:varchar(36);not null;index:idx_review_thread_pull,priority:1"`
	AuthorID   string       `gorm:"type:varchar(36);not null"`
	Body       string       `gorm:"type:text;not null"`
	Base       string       `gorm:"type:varchar(64);not null"`
	Head       string       `gorm:"type:varchar(64);not null"`
	Anchor     ReviewAnchor `gorm:"embedded"`
	OccurredAt string       `gorm:"type:varchar(35);not null;index:idx_review_thread_pull,priority:2"`
	ResolvedBy *string      `gorm:"type:varchar(36)"`
	ResolvedAt *string      `gorm:"type:varchar(35)"`
}

func (reviewThreadModel) TableName() string { return "pull_review_threads" }

type reviewReplyModel struct {
	ID         string `gorm:"type:varchar(36);primaryKey"`
	ThreadID   string `gorm:"type:varchar(36);not null;index:idx_review_reply_thread,priority:1"`
	AuthorID   string `gorm:"type:varchar(36);not null"`
	Body       string `gorm:"type:text;not null"`
	OccurredAt string `gorm:"type:varchar(35);not null;index:idx_review_reply_thread,priority:2"`
}

func (reviewReplyModel) TableName() string { return "pull_review_replies" }

type reviewMessage struct {
	ID         string `json:"id"`
	AuthorID   string `json:"author_id,omitempty"`
	Author     string `json:"author"`
	Body       string `json:"body"`
	OccurredAt string `json:"occurred_at"`
}

type reviewThread struct {
	reviewMessage
	Anchor     ReviewAnchor `json:"anchor"`
	Base       string       `json:"base_revision"`
	Head       string       `json:"head_revision"`
	ResolvedAt *string      `json:"resolved_at"`
	ResolvedBy *string      `json:"resolved_by"`
	CanResolve bool         `json:"can_resolve"`
}

// reviewThreadRow and reviewMessageRow are persistence projections scanned
// from SQL. They carry no wire tags so API shape changes stay independent of
// column mapping.
type reviewThreadRow struct {
	ID         string
	AuthorID   string
	Author     string
	Body       string
	OccurredAt string
	Anchor     ReviewAnchor
	Base       string
	Head       string
	ResolvedAt *string
	ResolvedBy *string
}

func (row reviewThreadRow) thread() reviewThread {
	return reviewThread{
		reviewMessage: reviewMessage{
			ID:         row.ID,
			AuthorID:   row.AuthorID,
			Author:     row.Author,
			Body:       row.Body,
			OccurredAt: row.OccurredAt,
		},
		Anchor:     row.Anchor,
		Base:       row.Base,
		Head:       row.Head,
		ResolvedAt: row.ResolvedAt,
		ResolvedBy: row.ResolvedBy,
	}
}

type reviewMessageRow struct {
	ID         string
	AuthorID   string
	Author     string
	Body       string
	OccurredAt string
}

func (row reviewMessageRow) message() reviewMessage {
	return reviewMessage{
		ID:         row.ID,
		AuthorID:   row.AuthorID,
		Author:     row.Author,
		Body:       row.Body,
		OccurredAt: row.OccurredAt,
	}
}

type reviewThreadAccess struct {
	repo, username, base, head             string
	write, participant, resolve, preparing bool
}

func threadGrant(ctx context.Context, q queryer, user, pull string) (reviewThreadAccess, error) {
	var a reviewThreadAccess
	err := q.QueryRowContext(ctx, `
		SELECT r.id, u.username, COALESCE(work.base_revision, ''), COALESCE(work.head_revision, ''),
			(r.archived = FALSE AND work.state = 'open'
				AND (u.id = work.author_id OR `+discussionParticipant+`)),
			(u.id = work.author_id OR `+discussionWriteGrant+`),
			COALESCE(work.merge_revision, '') <> ''
		`+pullViewerScope+` AND work.id = ?`, user, user, user, user, pull).
		Scan(&a.repo, &a.username, &a.base, &a.head, &a.participant, &a.resolve, &a.preparing)
	a.write = a.participant && !a.preparing
	return a, err
}

type threadHandler struct {
	handler
	verify ReviewAnchorValidator
}

func RegisterReviewThreads(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), verify ReviewAnchorValidator, authError func(http.ResponseWriter, error)) {
	h := threadHandler{handler: handler{db: db, userID: userID, writeAuthError: authError}, verify: verify}
	const path = "/api/v1/user/work/pulls/{id}/review-threads"
	mux.HandleFunc("GET "+path, h.listThreads)
	const publicThreads = publicPullPath + "/review-threads"
	mux.HandleFunc("GET "+publicThreads, h.publicThreads)
	mux.HandleFunc("GET "+publicThreads+"/{thread}/replies", h.publicReplies)
	mux.HandleFunc("POST "+path, h.createThread)
	mux.HandleFunc("PATCH "+path+"/{thread}", h.resolveThread)
	mux.HandleFunc("GET "+path+"/{thread}/replies", h.listReplies)
	mux.HandleFunc("POST "+path+"/{thread}/replies", h.createReply)
	h.registerDrafts(mux)
}

func (h threadHandler) threadAccess(w http.ResponseWriter, r *http.Request) (string, reviewThreadAccess, bool) {
	user := h.signedIn(w, r)
	if user == "" {
		return "", reviewThreadAccess{}, false
	}
	a, err := threadGrant(r.Context(), h.db, user, r.PathValue("id"))
	if err != nil {
		writeDiscussionLookupError(w, err)
	}
	return user, a, err == nil
}

func reviewOffset(w http.ResponseWriter, r *http.Request) (int, bool) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err == nil && len(params["offset"]) < 2 {
		if value := params.Get("offset"); value == "" {
			return 0, true
		} else if n, err := strconv.Atoi(value); err == nil && n >= 0 && n <= maxOffset {
			return n, true
		}
	}
	writeError(w, http.StatusBadRequest, "invalid review discussion offset")
	return 0, false
}

func reviewPage[T any](items []T, offset int) ([]T, *int) {
	return paginate.Trim(items, offset, pageSize, maxOffset)
}

func (h threadHandler) listThreads(w http.ResponseWriter, r *http.Request) {
	user, access, ok := h.threadAccess(w, r)
	if !ok {
		return
	}
	h.readThreads(w, r, user, access, false)
}

func (h threadHandler) publicThreads(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if h.publicPullReadable(w, r) {
		h.readThreads(w, r, "", reviewThreadAccess{}, true)
	}
}

func (h threadHandler) readThreads(w http.ResponseWriter, r *http.Request, user string, access reviewThreadAccess, public bool) {
	offset, ok := reviewOffset(w, r)
	if !ok {
		return
	}
	threads := []reviewThread{}
	rows, err := h.db.QueryContext(r.Context(), `
		SELECT t.id, t.author_id, COALESCE(u.username, 'Deleted user'), t.body, t.occurred_at,
			t.file_path, t.side, t.start_line, t.end_line, t.base, t.head, t.resolved_at, t.resolved_by
		FROM pull_review_threads t LEFT JOIN users u ON u.id=t.author_id
		WHERE t.pull_id=? ORDER BY t.occurred_at, t.id LIMIT ? OFFSET ?`, r.PathValue("id"), pageSize+1, offset)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	for rows.Next() {
		var row reviewThreadRow
		if err := rows.Scan(&row.ID, &row.AuthorID, &row.Author, &row.Body, &row.OccurredAt, &row.Anchor.Path, &row.Anchor.Side,
			&row.Anchor.Start, &row.Anchor.End, &row.Base, &row.Head, &row.ResolvedAt, &row.ResolvedBy); err != nil {
			internalError(w, err)
			return
		}
		t := row.thread()
		t.CanResolve = access.participant && (access.resolve || t.AuthorID == user) && (!access.preparing || t.ResolvedAt == nil)
		if public {
			t.AuthorID = ""
			t.ResolvedBy = nil
		}
		threads = append(threads, t)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	if public && !h.publicPullReadable(w, r) {
		return
	}
	items, next := reviewPage(threads, offset)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_offset": next, "can_comment": access.write && h.verify != nil})
}

func decodeReview(w http.ResponseWriter, r *http.Request, in any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(in) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid review discussion input")
		return false
	}
	return true
}

func reviewBody(body string) (string, bool) {
	body = strings.TrimSpace(body)
	return body, body != "" && len(body) <= 16<<10 && !strings.ContainsRune(body, 0)
}

func insertedReview(w http.ResponseWriter, res sql.Result, err error) bool {
	if err != nil {
		internalError(w, err)
		return false
	}
	count, err := res.RowsAffected()
	if err != nil {
		internalError(w, err)
		return false
	}
	if count != 1 {
		writeError(w, http.StatusConflict, "the pull request changed; refresh your review")
		return false
	}
	return true
}

type pinnedReviewComment struct {
	Anchor ReviewAnchor `json:"anchor"`
	Base   string       `json:"base_revision"`
	Head   string       `json:"head_revision"`
	Body   string       `json:"body"`
}

// readPinnedReviewComment validates the submitted diff and anchor before either
// write path performs its own database check against the current pull request.
func (h threadHandler) readPinnedReviewComment(w http.ResponseWriter, r *http.Request, user string, access reviewThreadAccess) (pinnedReviewComment, bool) {
	var in pinnedReviewComment
	if !decodeReview(w, r, &in) {
		return pinnedReviewComment{}, false
	}
	body, ok := reviewBody(in.Body)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "enter a review comment of up to 16 KiB")
		return pinnedReviewComment{}, false
	}
	if in.Base == "" || in.Head == "" || in.Base != access.base || in.Head != access.head {
		writeError(w, http.StatusConflict, "the pull request revisions changed; reopen the diff")
		return pinnedReviewComment{}, false
	}
	valid, err := h.verify(r.Context(), user, access.repo, in.Base, in.Head, in.Anchor)
	if err != nil {
		writeError(w, http.StatusConflict, "could not verify the pinned Lore diff; reopen the diff and retry")
		return pinnedReviewComment{}, false
	}
	if !valid {
		writeError(w, http.StatusUnprocessableEntity, "select a visible line or range on one side of the diff")
		return pinnedReviewComment{}, false
	}
	in.Body = body
	return in, true
}

func (h threadHandler) createThread(w http.ResponseWriter, r *http.Request) {
	user, access, ok := h.threadAccess(w, r)
	if !ok {
		return
	}
	if !access.write || h.verify == nil {
		writeError(w, http.StatusForbidden, "this pull request does not accept inline comments")
		return
	}
	in, ok := h.readPinnedReviewComment(w, r, user, access)
	if !ok {
		return
	}
	t := reviewThread{reviewMessage: reviewMessage{ID: uuid.NewString(), AuthorID: user, Author: access.username, Body: in.Body, OccurredAt: time.Now().UTC().Format(workTimestampFormat)},
		Anchor: in.Anchor, Base: in.Base, Head: in.Head, CanResolve: true}
	res, err := h.db.ExecContext(r.Context(), `
		INSERT INTO pull_review_threads (id, pull_id, author_id, body, base, head, file_path, side, start_line, end_line, occurred_at)
		SELECT ?, work.id, ?, ?, ?, ?, ?, ?, ?, ?, ?
		`+pullViewerScope+` AND work.id=? AND r.archived=FALSE AND work.state='open'
		AND COALESCE(work.merge_revision,'')='' AND work.base_revision=? AND work.head_revision=?
		AND (u.id=work.author_id OR `+discussionParticipant+`)`,
		t.ID, user, t.Body, t.Base, t.Head, t.Anchor.Path, t.Anchor.Side, t.Anchor.Start, t.Anchor.End, t.OccurredAt,
		user, user, user, user, r.PathValue("id"), t.Base, t.Head)
	if insertedReview(w, res, err) {
		writeJSON(w, http.StatusCreated, t)
	}
}

func (h threadHandler) findThread(w http.ResponseWriter, r *http.Request) (string, string, reviewThreadAccess, bool) {
	user, access, ok := h.threadAccess(w, r)
	if !ok {
		return "", "", access, false
	}
	var author string
	err := h.db.QueryRowContext(r.Context(), "SELECT author_id FROM pull_review_threads WHERE pull_id=? AND id=?",
		r.PathValue("id"), r.PathValue("thread")).Scan(&author)
	if err != nil {
		writeDiscussionLookupError(w, err)
	}
	return user, author, access, err == nil
}

func (h threadHandler) listReplies(w http.ResponseWriter, r *http.Request) {
	_, _, _, ok := h.findThread(w, r)
	if !ok {
		return
	}
	h.readReplies(w, r, false)
}

func (h threadHandler) publicReplies(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	var found int
	err := h.db.QueryRowContext(r.Context(), "SELECT 1"+publicPullScope+
		" AND EXISTS (SELECT 1 FROM pull_review_threads t WHERE t.pull_id=work.id AND t.id=?)",
		r.PathValue("repo_id"), r.PathValue("id"), r.PathValue("thread")).Scan(&found)
	if err != nil {
		writeDiscussionLookupError(w, err)
		return
	}
	h.readReplies(w, r, true)
}

func (h threadHandler) readReplies(w http.ResponseWriter, r *http.Request, public bool) {
	offset, ok := reviewOffset(w, r)
	if !ok {
		return
	}
	rows, err := h.db.QueryContext(r.Context(), `
		SELECT p.id, p.author_id, COALESCE(u.username, 'Deleted user'), p.body, p.occurred_at
		FROM pull_review_replies p LEFT JOIN users u ON u.id=p.author_id
		JOIN pull_review_threads t ON t.id=p.thread_id
		WHERE t.pull_id=? AND p.thread_id=? ORDER BY p.occurred_at, p.id LIMIT ? OFFSET ?`, r.PathValue("id"), r.PathValue("thread"), pageSize+1, offset)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	replies := []reviewMessage{}
	for rows.Next() {
		var row reviewMessageRow
		if err := rows.Scan(&row.ID, &row.AuthorID, &row.Author, &row.Body, &row.OccurredAt); err != nil {
			internalError(w, err)
			return
		}
		if public {
			row.AuthorID = ""
		}
		replies = append(replies, row.message())
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	if public && !h.publicPullReadable(w, r) {
		return
	}
	items, next := reviewPage(replies, offset)
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_offset": next})
}

func (h threadHandler) createReply(w http.ResponseWriter, r *http.Request) {
	user, _, access, ok := h.findThread(w, r)
	if !ok {
		return
	}
	if !access.write {
		writeError(w, http.StatusForbidden, "you cannot reply to this thread")
		return
	}
	var in struct {
		Body string `json:"body"`
	}
	if !decodeReview(w, r, &in) {
		return
	}
	body, ok := reviewBody(in.Body)
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "enter a reply of up to 16 KiB")
		return
	}
	reply := reviewMessage{ID: uuid.NewString(), AuthorID: user, Author: access.username, Body: body, OccurredAt: time.Now().UTC().Format(workTimestampFormat)}
	res, err := h.db.ExecContext(r.Context(), `
		INSERT INTO pull_review_replies (id, thread_id, author_id, body, occurred_at)
		SELECT ?, ?, ?, ?, ? `+pullViewerScope+` AND work.id=? AND r.archived=FALSE AND work.state='open'
		AND COALESCE(work.merge_revision,'')='' AND (u.id=work.author_id OR `+discussionParticipant+`)
		AND EXISTS (SELECT 1 FROM pull_review_threads t WHERE t.id=? AND t.pull_id=work.id)`,
		reply.ID, r.PathValue("thread"), user, body, reply.OccurredAt,
		user, user, user, user, r.PathValue("id"), r.PathValue("thread"))
	if insertedReview(w, res, err) {
		writeJSON(w, http.StatusCreated, reply)
	}
}

func (h threadHandler) resolveThread(w http.ResponseWriter, r *http.Request) {
	user, author, access, ok := h.findThread(w, r)
	if !ok {
		return
	}
	if !access.participant || (!access.resolve && user != author) {
		writeError(w, http.StatusForbidden, "you cannot resolve this thread")
		return
	}
	var in struct {
		Resolved *bool `json:"resolved"`
	}
	if !decodeReview(w, r, &in) {
		return
	}
	if in.Resolved == nil {
		writeError(w, http.StatusUnprocessableEntity, "choose whether to resolve the thread")
		return
	}
	// A stricter policy can block an already prepared candidate. Let a
	// participant resolve an existing discussion to resume, but never reopen
	// one or add a discussion while publication is reserved.
	if access.preparing && !*in.Resolved {
		writeError(w, http.StatusConflict, "a merge is already prepared; this discussion cannot be reopened")
		return
	}
	var at, by *string
	if *in.Resolved {
		now := time.Now().UTC().Format(workTimestampFormat)
		at, by = &now, &user
	}
	// Set a desired state (not a toggle); repeat requests are harmless,
	// including on database engines reporting changed rather than matched rows.
	_, err := h.db.ExecContext(r.Context(), `
		UPDATE pull_review_threads SET resolved_at=?, resolved_by=?
		WHERE id=? AND pull_id=? AND EXISTS (SELECT 1 `+pullViewerScope+`
			AND work.id=? AND r.archived=FALSE AND work.state='open' AND (COALESCE(work.merge_revision,'')='' OR ?)
			AND (u.id=work.author_id OR `+discussionParticipant+`)
			AND (u.id=work.author_id OR `+discussionWriteGrant+` OR u.id=?))`,
		at, by, r.PathValue("thread"), r.PathValue("id"), user, user, user, user, r.PathValue("id"), *in.Resolved, author)
	if err != nil {
		internalError(w, err)
		return
	}
	var currentAt, currentBy *string
	err = h.db.QueryRowContext(r.Context(), "SELECT resolved_at, resolved_by FROM pull_review_threads WHERE id=? AND pull_id=?", r.PathValue("thread"), r.PathValue("id")).Scan(&currentAt, &currentBy)
	if err != nil {
		writeDiscussionLookupError(w, err)
		return
	}
	if (currentAt != nil) != *in.Resolved {
		writeError(w, http.StatusConflict, "the pull request changed; refresh your review")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"resolved_at": currentAt, "resolved_by": currentBy})
}
