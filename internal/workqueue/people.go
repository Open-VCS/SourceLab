package workqueue

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
)

// pullRequestPerson records an actionable person-to-pull relationship, not a
// review result. The request timestamp separates consecutive review requests.
type pullRequestPerson struct {
	PullRequestID string `gorm:"type:varchar(36);primaryKey"`
	UserID        string `gorm:"type:varchar(36);primaryKey;index:idx_pull_people_user_kind,priority:1"`
	Kind          string `gorm:"type:varchar(16);primaryKey;index:idx_pull_people_user_kind,priority:2"`
	RequestedAt   string `gorm:"type:varchar(35);not null;default:''"`
}

func (pullRequestPerson) TableName() string { return "pull_request_people" }

// SchemaModels gives the application migration the pull request work tables.
func SchemaModels() []any {
	return []any{&pullRequestPerson{}, &discussionEventModel{}, &reviewThreadModel{}, &reviewReplyModel{}, &reviewedFileModel{}, &reviewDraftModel{}}
}

type person struct {
	ID       string `json:"id"`
	Username string `json:"username"`
}

type requestedReviewer struct {
	person
	Pending bool `json:"pending"`
}

// pendingReviewCheck is used wherever pending review requests appear. Neutral
// review submissions fulfill a request, but ordinary comments do not. The
// alias pp identifies the current relationship (not a historical request).
var pendingReviewCheck = `pp.user_id <> work.author_id AND EXISTS (
	SELECT 1 FROM users u
	WHERE u.id = pp.user_id AND u.suspended = FALSE AND ` + discussionParticipant + `
) AND NOT EXISTS (
	SELECT 1 FROM pull_request_discussion submitted
	WHERE submitted.pull_request_id = pp.pull_request_id
		AND submitted.author_id = pp.user_id AND submitted.kind = 'review'
		AND submitted.occurred_at >= pp.requested_at
)`

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func (h handler) canManagePeople(ctx context.Context, q queryer, repositoryID, userID string) (bool, error) {
	var exists bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (
		SELECT 1 FROM repositories r WHERE r.id = ? AND r.pulls_enabled = TRUE
			AND r.provisioning_state = 'active' AND (
			`+repositoryacl.Canonical.SQL(repositoryacl.PushRepository, "r", "?")+`
		))`, repositoryID, userID, userID, userID).Scan(&exists)
	return exists, err
}

var eligiblePeople = `
	FROM users u JOIN repositories r ON r.id = ?
	WHERE u.suspended = FALSE AND (
		(u.id = ? AND r.visibility = 'public') OR ` + repositoryacl.Canonical.SQL(repositoryacl.ViewRepository, "r", "u.id") + `
	)`

func (h handler) pullPeople(r *http.Request, pullID string) ([]person, []requestedReviewer, error) {
	rows, err := h.db.QueryContext(r.Context(), `
		SELECT u.id, u.username, pp.kind,
			CASE WHEN work.state = 'open' AND pp.kind = 'reviewer' AND `+pendingReviewCheck+` THEN TRUE ELSE FALSE END
		FROM pull_request_people pp JOIN users u ON u.id = pp.user_id
			JOIN pull_requests work ON work.id = pp.pull_request_id JOIN repositories r ON r.id = work.repository_id
		WHERE pp.pull_request_id = ? ORDER BY u.username, u.id`, pullID)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	assignees, reviewers := []person{}, []requestedReviewer{}
	for rows.Next() {
		var p person
		var kind string
		var pending bool
		if err := rows.Scan(&p.ID, &p.Username, &kind, &pending); err != nil {
			return nil, nil, err
		}
		switch kind {
		case "assignee":
			assignees = append(assignees, p)
		case "reviewer":
			reviewers = append(reviewers, requestedReviewer{person: p, Pending: pending})
		}
	}
	return assignees, reviewers, rows.Err()
}

type pullContext struct {
	repositoryID, authorID, baseRevision, headRevision string
}

func (h handler) manageablePull(w http.ResponseWriter, r *http.Request, q queryer, userID string) (pullContext, bool) {
	ctx := r.Context()
	var pull pullContext
	var state string
	err := q.QueryRowContext(ctx, "SELECT r.id, work.author_id, work.state, COALESCE(work.base_revision,''), COALESCE(work.head_revision,'')"+pullScope+" AND work.id = ?",
		userID, userID, userID, r.PathValue("id")).Scan(&pull.repositoryID, &pull.authorID, &state, &pull.baseRevision, &pull.headRevision)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "pull request not found")
		return pull, false
	}
	if err != nil {
		internalError(w, err)
		return pull, false
	}
	allowed, err := h.canManagePeople(ctx, q, pull.repositoryID, userID)
	if err != nil {
		internalError(w, err)
		return pull, false
	}
	if !allowed {
		writeError(w, http.StatusForbidden, "repository write access is required")
		return pull, false
	}
	if state != "open" {
		writeError(w, http.StatusConflict, "only open pull requests can be assigned")
		return pull, false
	}
	return pull, true
}

func (h handler) candidates(w http.ResponseWriter, r *http.Request) {
	userID := h.signedIn(w, r)
	if userID == "" {
		return
	}
	pull, ok := h.manageablePull(w, r, h.db, userID)
	if !ok {
		return
	}
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if len(query) > 255 {
		writeError(w, http.StatusBadRequest, "candidate search is too long")
		return
	}
	pattern := strings.NewReplacer("!", "!!", "_", "!_", "%", "!%").Replace(query) + "%"
	rows, err := h.db.QueryContext(r.Context(), "SELECT u.id, u.username"+eligiblePeople+
		" AND LOWER(u.username) LIKE ? ESCAPE '!' ORDER BY LOWER(u.username), u.id LIMIT 30",
		pull.repositoryID, pull.authorID, pattern)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	users := []person{}
	for rows.Next() {
		var p person
		if err := rows.Scan(&p.ID, &p.Username); err != nil {
			internalError(w, err)
			return
		}
		users = append(users, p)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string][]person{"users": users})
}

func (h handler) changePerson(w http.ResponseWriter, r *http.Request) {
	userID := h.signedIn(w, r)
	if userID == "" {
		return
	}
	pullID, kind, candidate := r.PathValue("id"), r.PathValue("kind"), r.PathValue("userID")
	if (kind != "assignee" && kind != "reviewer") || len(candidate) == 0 || len(candidate) > 36 {
		writeError(w, http.StatusBadRequest, "invalid pull request person")
		return
	}
	ctx := r.Context()
	var selection *pullContext
	if r.Method == http.MethodPut {
		q := r.URL.Query()
		if q.Has("base_revision") || q.Has("head_revision") {
			base, head := q.Get("base_revision"), q.Get("head_revision")
			if len(q["base_revision"]) != 1 || len(q["head_revision"]) != 1 || !validReviewRevision(base) || !validReviewRevision(head) {
				writeError(w, http.StatusBadRequest, "supply both exact pull request revisions")
				return
			}
			initial, ok := h.manageablePull(w, r, h.db, userID)
			if !ok {
				return
			}
			if !matchesPullPeopleSelection(w, initial, base, head) {
				return
			}
			selection = &initial
		}
	}
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	if selection != nil {
		// Acquire the same pull-row lock as prepared Code Owner approval,
		// before the first consistent read in this transaction. InnoDB may
		// otherwise retain an earlier snapshot after waiting for a refresh.
		if _, err := tx.ExecContext(ctx, "UPDATE pull_requests SET id=id WHERE id=? AND repository_id=? AND state='open'", pullID, selection.repositoryID); err != nil {
			internalError(w, err)
			return
		}
	}
	pull, ok := h.manageablePull(w, r, tx, userID)
	if !ok {
		return
	}
	if selection != nil && !matchesPullPeopleSelection(w, pull, selection.baseRevision, selection.headRevision) {
		return
	}
	if r.Method != http.MethodDelete && kind == "reviewer" && candidate == pull.authorID {
		writeError(w, http.StatusUnprocessableEntity, "pull request authors cannot review their own changes")
		return
	}
	if r.Method == http.MethodDelete {
		_, err = tx.ExecContext(ctx, "DELETE FROM pull_request_people WHERE pull_request_id = ? AND user_id = ? AND kind = ?", pullID, candidate, kind)
	} else {
		var allowed bool
		err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1"+eligiblePeople+" AND u.id = ?)",
			pull.repositoryID, pull.authorID, candidate).Scan(&allowed)
		if err == nil && !allowed {
			writeError(w, http.StatusUnprocessableEntity, "user is not eligible for this pull request")
			return
		}
		if err == nil {
			_, err = insertPullPerson(ctx, tx, pullID, candidate, kind, time.Now().UTC().Format(workTimestampFormat))
		}
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func insertPullPerson(ctx context.Context, tx *sql.Tx, pullID, candidate, kind, requestedAt string) (sql.Result, error) {
	return tx.ExecContext(ctx, `INSERT INTO pull_request_people (pull_request_id, user_id, kind, requested_at)
		SELECT ?, ?, ?, ? WHERE NOT EXISTS (
			SELECT 1 FROM pull_request_people WHERE pull_request_id = ? AND user_id = ? AND kind = ?
		)`, pullID, candidate, kind, requestedAt, pullID, candidate, kind)
}

// matchesPullPeopleSelection checks the comparison used to select somebody,
// not whether that person is a Code Owner. Normal reviewer ACLs still apply.
func matchesPullPeopleSelection(w http.ResponseWriter, pull pullContext, base, head string) bool {
	if pull.baseRevision == base && pull.headRevision == head {
		return true
	}
	writeError(w, http.StatusConflict, "the pull request revisions changed; reload before saving the assignment")
	return false
}
