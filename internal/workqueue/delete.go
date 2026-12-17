package workqueue

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// Deleting a pull does not confer repository visibility or merge access.
// Unlike the existing close operation, generic writers cannot delete a pull
// created by someone else.
func pullDeleteGrant(pull string) string {
	return `(u.is_admin = TRUE OR u.id = r.owner_id OR (u.id = ` + pull + `.author_id AND ` + discussionParticipant + `)
		OR EXISTS (SELECT 1 FROM projects p JOIN memberships m ON m.team_id = p.team_id
			WHERE p.id = r.project_id AND m.user_id = u.id AND m.role = 'owner'))`
}

func pullDeleteBlock(pull string) string {
	return `CASE
		WHEN r.archived = TRUE THEN 'archived'
		WHEN ` + pull + `.state NOT IN ('open', 'closed', 'merged') THEN 'state'
		WHEN EXISTS (SELECT 1 FROM mirror_resolution_reviews mr WHERE mr.pull_id = ` + pull + `.id)
		  OR EXISTS (SELECT 1 FROM repository_mirror_jobs m
			WHERE m.repository_id = r.id AND (m.review_id = ` + pull + `.id OR m.intent_previous_review = ` + pull + `.id)) THEN 'mirror'
		WHEN COALESCE(` + pull + `.merge_revision, '') <> ''
		  OR EXISTS (SELECT 1 FROM web_merge_jobs j WHERE j.pull_id = ` + pull + `.id
			AND j.state IN ('queued', 'preparing', 'publishing', 'indeterminate', 'waiting_checks')) THEN 'merge'
		WHEN EXISTS (SELECT 1 FROM pull_review_threads t JOIN pull_review_suggestions g ON g.thread_id=t.id
			WHERE t.pull_id = ` + pull + `.id AND g.prepared_revision <> '' AND g.applied_revision = '') THEN 'suggestion'
		ELSE '' END`
}

func pullDeleteBlockMessage(reason string) string {
	switch reason {
	case "":
		return ""
	case "archived":
		return "This repository is archived. Unarchive it before deleting a pull request."
	case "mirror":
		return "This pull request is retained for mirror synchronization and cannot be deleted."
	case "merge":
		return "Cancel the queued merge, or wait for an active or unresolved merge to finish, before deleting this pull request."
	case "suggestion":
		return "A review suggestion has an unconfirmed native update. Retry applying the suggestion to reconcile it before deleting this pull request."
	default:
		return "This pull request cannot be deleted in its current state."
	}
}

func (h handler) deletePull(w http.ResponseWriter, r *http.Request) {
	actor := h.signedIn(w, r)
	if actor == "" {
		return
	}
	ctx, id := r.Context(), r.PathValue("id")
	// Conceal private and deleted pulls before attempting any row lock.
	before, err := readPullDelete(ctx, h.db, actor, id)
	if !writePullDeleteStatus(w, before, err) {
		return
	}

	tx, err := h.db.BeginTx(ctx, nil)
	if err != nil {
		internalError(w, err)
		return
	}
	defer tx.Rollback()
	// Acquire the same pull row fence used by the web merge queue/native
	// reservation before reading dependencies. The first transactional read
	// must happen after this write lock, including on repeatable-read DBs.
	if _, err := tx.ExecContext(ctx, "UPDATE pull_requests SET id=id WHERE id=? AND repository_id=?", id, before.repository); err != nil {
		internalError(w, err)
		return
	}
	live, err := readPullDelete(ctx, tx, actor, id)
	if !writePullDeleteStatus(w, live, err) {
		return
	}

	now := time.Now().UTC().Format(workTimestampFormat)
	result, err := tx.ExecContext(ctx, `
		UPDATE pull_requests SET state='deleted', deleted_from_state=?, deleted_at=?, deleted_by=?, updated_at=?
		WHERE id=? AND repository_id=? AND state=? AND EXISTS (
			SELECT 1 FROM repositories r JOIN users u ON u.id=? AND u.suspended=FALSE
			WHERE r.id=pull_requests.repository_id AND r.provisioning_state='active' AND r.pulls_enabled=TRUE
				AND (r.visibility='public' OR `+discussionParticipant+`)
				AND `+pullDeleteGrant("pull_requests")+`
				AND (`+pullDeleteBlock("pull_requests")+`)=''
		)
	`, live.state, now, actor, now, id, live.repository, live.state, actor)
	if err != nil {
		internalError(w, err)
		return
	}
	if affected, err := result.RowsAffected(); err != nil {
		internalError(w, err)
		return
	} else if affected != 1 {
		writeError(w, http.StatusConflict, "pull request or your access changed; reload and try again")
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO repository_audit_events (id, repository_id, actor_id, action, occurred_at)
		VALUES (?, ?, ?, 'delete_pull_request', ?)`, uuid.NewString(), live.repository, actor, now); err != nil {
		internalError(w, err)
		return
	}
	if err := tx.Commit(); err != nil {
		internalError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type pullDeleteScope struct {
	repository, state, blocked string
	allowed                    bool
}

func readPullDelete(ctx context.Context, q queryer, actor, id string) (pullDeleteScope, error) {
	var scope pullDeleteScope
	err := q.QueryRowContext(ctx, "SELECT r.id, work.state, "+pullDeleteGrant("work")+", "+pullDeleteBlock("work")+
		pullViewerScope+" AND work.id = ?", actor, actor, actor, actor, id).
		Scan(&scope.repository, &scope.state, &scope.allowed, &scope.blocked)
	return scope, err
}

func writePullDeleteStatus(w http.ResponseWriter, scope pullDeleteScope, err error) bool {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		writeError(w, http.StatusNotFound, "pull request not found")
	case err != nil:
		internalError(w, err)
	case !scope.allowed:
		writeError(w, http.StatusForbidden, "you cannot delete this pull request")
	case scope.blocked != "":
		writeError(w, http.StatusConflict, pullDeleteBlockMessage(scope.blocked))
	default:
		return true
	}
	return false
}
