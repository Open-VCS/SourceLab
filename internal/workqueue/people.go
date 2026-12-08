package workqueue

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"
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
const pendingReviewCheck = `pp.user_id <> work.author_id AND EXISTS (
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
			r.owner_id = ?
			OR EXISTS (SELECT 1 FROM repository_collaborators c WHERE c.repository_id = r.id
				AND c.user_id = ? AND c.role IN ('write', 'admin'))
			OR EXISTS (SELECT 1 FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id
				WHERE p.id = r.project_id AND m.user_id = ? AND m.role IN ('developer', 'maintainer', 'owner'))
		))`, repositoryID, userID, userID, userID).Scan(&exists)
	return exists, err
}

const eligiblePeople = `
	FROM users u JOIN repositories r ON r.id = ?
	WHERE u.suspended = FALSE AND (
		u.id = r.owner_id OR
		(u.id = ? AND r.visibility = 'public') OR
		EXISTS (SELECT 1 FROM repository_collaborators c WHERE c.repository_id = r.id
			AND c.user_id = u.id AND c.role IN ('read', 'write', 'admin')) OR
		EXISTS (SELECT 1 FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id
			WHERE p.id = r.project_id AND m.user_id = u.id
				AND m.role IN ('guest', 'reporter', 'developer', 'maintainer', 'owner'))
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
	repositoryID, authorID string
}

func (h handler) manageablePull(w http.ResponseWriter, r *http.Request, q queryer, userID string) (pullContext, bool) {
	ctx := r.Context()
	var pull pullContext
	var state string
	err := q.QueryRowContext(ctx, "SELECT r.id, work.author_id, work.state"+pullScope+" AND work.id = ?",
		userID, userID, userID, r.PathValue("id")).Scan(&pull.repositoryID, &pull.authorID, &state)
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
	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	pull, ok := h.manageablePull(w, r, tx, userID)
	if !ok {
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
			_, err = tx.ExecContext(ctx, `INSERT INTO pull_request_people (pull_request_id, user_id, kind, requested_at)
				SELECT ?, ?, ?, ? WHERE NOT EXISTS (
					SELECT 1 FROM pull_request_people WHERE pull_request_id = ? AND user_id = ? AND kind = ?
				)`, pullID, candidate, kind, time.Now().UTC().Format(workTimestampFormat), pullID, candidate, kind)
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
