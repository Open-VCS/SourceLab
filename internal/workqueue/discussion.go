package workqueue

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/paginate"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/google/uuid"
)

// A fixed-width RFC 3339 timestamp retains chronological order in text
// columns across the supported database engines.
const workTimestampFormat = "2006-01-02T15:04:05.000000000Z"

type discussionEventModel struct {
	ID            string  `gorm:"type:varchar(36);primaryKey"`
	PullRequestID string  `gorm:"type:varchar(36);not null;index:idx_pull_discussion_timeline,priority:1;index:idx_pull_discussion_reviewer,priority:1"`
	AuthorID      string  `gorm:"type:varchar(36);not null;index:idx_pull_discussion_reviewer,priority:2"`
	Body          string  `gorm:"type:text;not null"`
	Kind          string  `gorm:"type:varchar(16);not null"`
	Verdict       string  `gorm:"type:varchar(20);not null"`
	HeadRevision  *string `gorm:"type:varchar(64)"`
	OccurredAt    string  `gorm:"type:varchar(35);not null;index:idx_pull_discussion_timeline,priority:2;index:idx_pull_discussion_reviewer,priority:3"`
}

func (discussionEventModel) TableName() string { return "pull_request_discussion" }

type discussionEvent struct {
	ID         string `json:"id"`
	AuthorID   string `json:"author_id,omitempty"`
	Author     string `json:"author"`
	Body       string `json:"body"`
	Kind       string `json:"kind"`
	Verdict    string `json:"verdict"`
	OccurredAt string `json:"occurred_at"`
}

type reviewSummary struct {
	Approved         int `json:"approved"`
	ChangesRequested int `json:"changes_requested"`
}

type discussionPage struct {
	PreparedOwnerUnavailable bool              `json:"prepared_owner_unavailable,omitempty"`
	PreparedOwnerApproval    *preparedOwnerPin `json:"prepared_owner_approval,omitempty"`
	Items                    []discussionEvent `json:"items"`
	NextOffset               *int              `json:"next_offset"`
	CanComment               bool              `json:"can_comment"`
	CanReview                bool              `json:"can_review"`
	Summary                  reviewSummary     `json:"summary"`
}

type discussionAccess struct {
	username              string
	canComment, canReview bool
}

// These predicates share aliases with discussionGrant and discussionSummary.
// Public read access alone does not grant participation.
var discussionParticipant = repositoryacl.Canonical.SQL(repositoryacl.ViewRepository, "r", "u.id")
var discussionWriteGrant = repositoryacl.Canonical.SQL(repositoryacl.PushRepository, "r", "u.id")

var discussionReviewGrant = `(` + discussionWriteGrant + `
	OR (` + discussionParticipant + ` AND EXISTS (
		SELECT 1 FROM pull_request_people pp
		WHERE pp.pull_request_id = work.id AND pp.user_id = u.id AND pp.kind = 'reviewer'
	))
)`

var pullViewerScope = " FROM pull_requests work " + repositoryJoins +
	" JOIN users u ON u.id = ? " + repositoryVisibility + " AND r.pulls_enabled = TRUE AND u.suspended = FALSE AND work.state <> 'deleted'"

func discussionGrant(ctx context.Context, q queryer, userID, pullID string) (discussionAccess, error) {
	var allowed discussionAccess
	err := q.QueryRowContext(ctx, `
		SELECT u.username,
			(u.id = work.author_id OR `+discussionParticipant+`),
			(work.state = 'open' AND COALESCE(work.merge_revision, '') = '' AND u.id <> work.author_id AND `+discussionReviewGrant+`)
	`+pullViewerScope+" AND work.id = ?", userID, userID, userID, userID, pullID).
		Scan(&allowed.username, &allowed.canComment, &allowed.canReview)
	return allowed, err
}

func discussionOffset(r *http.Request) (int, bool) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query["offset"]) > 1 {
		return 0, false
	}
	offset := 0
	if raw := query.Get("offset"); raw != "" {
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > maxOffset {
			return 0, false
		}
	}
	return offset, true
}

func (h handler) discussion(w http.ResponseWriter, r *http.Request) {
	userID := h.signedIn(w, r)
	if userID == "" {
		return
	}
	offset, ok := discussionOffset(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid discussion offset")
		return
	}
	pullID := r.PathValue("id")
	access, err := discussionGrant(r.Context(), h.db, userID, pullID)
	if err != nil {
		writeDiscussionLookupError(w, err)
		return
	}

	events, err := h.discussionEvents(r.Context(), pullID, offset)
	if err != nil {
		internalError(w, err)
		return
	}
	result := discussionPage{Items: events, CanComment: access.canComment, CanReview: access.canReview}
	if !access.canReview && h.preparedOwner != nil {
		scope, err := h.readPreparedOwnerScope(r.Context(), h.db, userID, pullID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			internalError(w, err)
			return
		}
		if err == nil && !scope.AlreadyApproved && validReviewRevision(scope.Base) && validReviewRevision(scope.Head) && validReviewRevision(scope.Candidate) {
			// A repository writer or assigned reviewer is not necessarily a Code
			// Owner. Match only this prepared comparison, and recheck its SQL scope
			// after the native read just as we do for pinned reviewer suggestions.
			checkCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			eligible, matchErr := scope.matches(checkCtx, userID, h.preparedOwner)
			if checkCtx.Err() != nil {
				matchErr = checkCtx.Err()
			}
			cancel()
			current, err := h.readPreparedOwnerScope(r.Context(), h.db, userID, pullID)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				internalError(w, err)
				return
			}
			if err == nil && current == scope {
				result.PreparedOwnerUnavailable = matchErr != nil
				if eligible && matchErr == nil {
					result.PreparedOwnerApproval = &scope.preparedOwnerPin
				}
			}
		}
	}

	events, result.NextOffset = paginate.Trim(events, offset, pageSize, maxOffset)
	result.Items = events
	result.Summary, err = h.discussionSummary(r.Context(), pullID)
	if err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h handler) discussionEvents(ctx context.Context, pullID string, offset int) ([]discussionEvent, error) {
	rows, err := h.db.QueryContext(ctx, `
		SELECT e.id, e.author_id, COALESCE(u.username, 'Deleted user'), e.body, e.kind, e.verdict, e.occurred_at
		FROM pull_request_discussion e LEFT JOIN users u ON u.id = e.author_id
		WHERE e.pull_request_id = ?
		ORDER BY e.occurred_at ASC, e.id ASC LIMIT ? OFFSET ?`, pullID, pageSize+1, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]discussionEvent, 0, pageSize)
	for rows.Next() {
		var e discussionEvent
		if err := rows.Scan(&e.ID, &e.AuthorID, &e.Author, &e.Body, &e.Kind, &e.Verdict, &e.OccurredAt); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func (h handler) discussionSummary(ctx context.Context, pullID string) (reviewSummary, error) {
	// Neutral reviews are discussion, not revocations of an existing verdict.
	// A decisive review remains in the audit trail if its author loses access,
	// but only current repository participants affect effective review state.
	// Adding/removing a request changes pending work, not an existing verdict.
	var result reviewSummary
	err := h.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(CASE WHEN e.verdict = 'approve' AND (
			COALESCE(e.head_revision,'') = COALESCE(work.head_revision,'')
			OR (NOT EXISTS (SELECT 1 FROM mirror_resolution_reviews mr WHERE mr.pull_id=work.id)
				AND (NOT work.source_refreshed OR NOT r.invalidate_approvals_on_source_refresh))
		) THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN e.verdict = 'request_changes' THEN 1 ELSE 0 END), 0)
		FROM pull_request_discussion e
			JOIN pull_requests work ON work.id = e.pull_request_id
			JOIN repositories r ON r.id = work.repository_id
			JOIN users u ON u.id = e.author_id
		WHERE work.id = ? AND u.suspended = FALSE AND work.author_id <> u.id
			AND e.kind = 'review' AND e.verdict IN ('approve', 'request_changes')
			AND `+discussionParticipant+`
			AND NOT EXISTS (
				SELECT 1 FROM pull_request_discussion later
				WHERE later.pull_request_id = e.pull_request_id AND later.author_id = e.author_id
					AND later.kind = 'review' AND later.verdict IN ('approve', 'request_changes')
					AND (later.occurred_at > e.occurred_at OR (later.occurred_at = e.occurred_at AND later.id > e.id))
			)
	`, pullID).Scan(&result.Approved, &result.ChangesRequested)
	return result, err
}

const maxDiscussionBodyBytes = 16 * 1024

type discussionSubmission struct {
	Kind         string `json:"kind"`
	Body         string `json:"body"`
	Verdict      string `json:"verdict"`
	HeadRevision string `json:"head_revision"`
}

func validReviewRevision(revision string) bool {
	if len(revision) != 64 {
		return false
	}
	_, err := hex.DecodeString(revision)
	return err == nil
}

func validateDiscussionSubmission(w http.ResponseWriter, submission *discussionSubmission) bool {
	if submission.HeadRevision != "" && !validReviewRevision(submission.HeadRevision) {
		writeError(w, http.StatusUnprocessableEntity, "invalid review revision")
		return false
	}

	submission.Body = strings.TrimSpace(submission.Body)
	isReview := submission.Kind == "review"
	if (submission.Kind != "comment" && !isReview) || len(submission.Body) > maxDiscussionBodyBytes || strings.ContainsRune(submission.Body, '\x00') {
		writeError(w, http.StatusUnprocessableEntity, "invalid discussion kind or body")
		return false
	}
	switch submission.Verdict {
	case "comment":
		if submission.Body == "" {
			writeError(w, http.StatusUnprocessableEntity, "discussion comment must not be empty")
			return false
		}
	case "approve", "request_changes":
		if isReview {
			break
		}
		fallthrough
	default:
		writeError(w, http.StatusUnprocessableEntity, "invalid discussion verdict")
		return false
	}

	return true
}

// writeDiscussionEvent writes through the caller’s transaction. In a submitted
// review, the caller also holds the pull row lock and verifies both diff pins.
func writeDiscussionEvent(w http.ResponseWriter, ctx context.Context, tx *sql.Tx, userID, pullID string, submission discussionSubmission, now time.Time) (discussionEvent, bool) {
	isReview := submission.Kind == "review"
	access, err := discussionGrant(ctx, tx, userID, pullID)
	if err != nil {
		writeDiscussionLookupError(w, err)
		return discussionEvent{}, false
	}
	if (isReview && !access.canReview) || (!isReview && !access.canComment) {
		writeError(w, http.StatusForbidden, "you cannot submit this discussion event")
		return discussionEvent{}, false
	}

	eventID, err := uuid.NewRandom()
	if err != nil {
		internalError(w, err)
		return discussionEvent{}, false
	}
	event := discussionEvent{ID: eventID.String(), AuthorID: userID, Author: access.username,
		Body: submission.Body, Kind: submission.Kind, Verdict: submission.Verdict,
		OccurredAt: now.UTC().Format(workTimestampFormat),
	}
	// Decisive reviews for refreshed ordinary PRs and any mirror resolution
	// must identify the exact observed pin. Older ordinary, pre-refresh
	// clients can still submit a review without a pin. The stored pin also
	// preserves the policy if a native refresh races a review transaction.
	decisive := submission.Verdict == "approve" || submission.Verdict == "request_changes"
	result, err := tx.ExecContext(ctx, `
		INSERT INTO pull_request_discussion (id, pull_request_id, author_id, body, kind, verdict, occurred_at, head_revision)
		SELECT ?, p.id, ?, ?, ?, ?, ?, NULLIF(?, '')
		FROM pull_requests p WHERE p.id=? AND p.state <> 'deleted' AND (? = FALSE OR (p.state='open' AND COALESCE(p.merge_revision,'')='')) AND (? = FALSE OR
			(? <> '' AND ? = p.head_revision) OR
			(? = '' AND NOT p.source_refreshed AND NOT EXISTS (SELECT 1 FROM mirror_resolution_reviews mr WHERE mr.pull_id=p.id)))`, event.ID, event.AuthorID, event.Body, event.Kind, event.Verdict, event.OccurredAt,
		submission.HeadRevision, pullID, isReview, decisive, submission.HeadRevision, submission.HeadRevision, submission.HeadRevision)
	if err == nil {
		count, countErr := result.RowsAffected()
		if countErr == nil && count == 0 {
			writeError(w, http.StatusConflict, "the pull request changed; reload and review the current revision")
			return discussionEvent{}, false
		}
		err = countErr
	}
	if err != nil {
		internalError(w, err)
		return discussionEvent{}, false
	}
	return event, true
}

func (h handler) addDiscussionEvent(w http.ResponseWriter, r *http.Request) {
	userID := h.signedIn(w, r)
	if userID == "" {
		return
	}
	var submission discussionSubmission
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 6*maxDiscussionBodyBytes+256))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&submission); err != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid discussion event")
		return
	}
	if !validateDiscussionSubmission(w, &submission) {
		return
	}
	ctx := r.Context()
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	event, ok := writeDiscussionEvent(w, ctx, tx, userID, r.PathValue("id"), submission, time.Now())
	if !ok {
		return
	}
	if err := tx.Commit(); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, event)
}

func writeDiscussionLookupError(w http.ResponseWriter, err error) {
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "pull request not found")
		return
	}
	internalError(w, err)
}
