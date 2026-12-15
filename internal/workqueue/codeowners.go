package workqueue

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
)

// CodeOwnerMatcher returns individual usernames from the pinned comparison.
// It does not authorize assigning those accounts to review.
type CodeOwnerMatcher func(ctx context.Context, user, repository, base, head string) ([]string, bool, error)

func RegisterCodeOwnerSuggestions(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), match CodeOwnerMatcher, authError func(http.ResponseWriter, error), prepared ...PreparedCodeOwnerMatcher) {
	RegisterCodeOwnerSuggestionsWithConfiguration(mux, db, userID, match, authError, nil, prepared...)
}

func RegisterCodeOwnerSuggestionsWithConfiguration(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), match CodeOwnerMatcher, authError func(http.ResponseWriter, error), instanceCodeOwners func() bool, prepared ...PreparedCodeOwnerMatcher) {
	h := handler{db: db, userID: userID, writeAuthError: authError, instanceCodeOwners: instanceCodeOwners}
	if len(prepared) > 0 && prepared[0] != nil {
		registerPreparedOwnerApproval(mux, h, prepared[0])
	}
	mux.HandleFunc("GET /api/v1/user/work/pulls/{id}/people/code-owner-suggestions", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		user := h.signedIn(w, r)
		if user == "" {
			return
		}
		current, ok := h.manageablePull(w, r, db, user)
		if !ok {
			return
		}
		base, head := r.URL.Query().Get("base_revision"), r.URL.Query().Get("head_revision")
		if base == "" || head == "" || current.baseRevision != base || current.headRevision != head {
			writeError(w, http.StatusConflict, "the pull request revisions changed; reload before finding code owners")
			return
		}
		names, present, err := match(r.Context(), user, current.repositoryID, base, head)
		if err != nil || len(names) > 30 {
			writeError(w, http.StatusServiceUnavailable, "Unable to verify Code Owners for the pinned comparison. Check the repository’s root CODEOWNERS file and comparison availability.")
			return
		}
		// Repeat admission after the native read so stale pins and revoked
		// rights cannot return candidates for the wrong comparison.
		fresh, ok := h.manageablePull(w, r, db, user)
		if !ok {
			return
		}
		if fresh != current {
			writeError(w, http.StatusConflict, "the pull request revisions changed; reload before finding code owners")
			return
		}
		users, err := h.eligibleCodeOwners(r.Context(), fresh, r.PathValue("id"), names)
		if err != nil {
			internalError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, struct {
			Configured bool     `json:"configured"`
			Users      []person `json:"users"`
		}{present, users})
	})
}

func (h handler) eligibleCodeOwners(ctx context.Context, pull pullContext, pullID string, names []string) ([]person, error) {
	users := []person{}
	if len(names) == 0 {
		return users, nil
	}
	args := []any{pull.repositoryID, pull.authorID, pull.authorID, pullID}
	for _, name := range names {
		args = append(args, name)
	}
	parameters := strings.TrimSuffix(strings.Repeat("?,", len(names)), ",")
	rows, err := h.db.QueryContext(ctx, "SELECT u.id, u.username"+eligiblePeople+`
	 AND u.id <> ? AND NOT EXISTS (SELECT 1 FROM pull_request_people pp
	 WHERE pp.pull_request_id = ? AND pp.user_id=u.id AND pp.kind='reviewer')
	 AND LOWER(u.username) IN (`+parameters+") ORDER BY LOWER(u.username), u.id", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p person
		if err := rows.Scan(&p.ID, &p.Username); err != nil {
			return nil, err
		}
		users = append(users, p)
	}
	return users, rows.Err()
}
