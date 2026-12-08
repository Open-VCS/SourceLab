package workqueue

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
)

type reviewedFileModel struct {
	ID       string `gorm:"type:varchar(64);primaryKey"`
	PullID   string `gorm:"type:varchar(36);not null;index:idx_reviewed_file_scope,priority:1"`
	UserID   string `gorm:"type:varchar(36);not null;index:idx_reviewed_file_scope,priority:2"`
	Base     string `gorm:"type:varchar(64);not null;index:idx_reviewed_file_scope,priority:3"`
	Head     string `gorm:"type:varchar(64);not null;index:idx_reviewed_file_scope,priority:4"`
	FilePath string `gorm:"type:text;not null"`
}

func (reviewedFileModel) TableName() string { return "pull_reviewed_files" }

type ReviewFileValidator func(ctx context.Context, user, repo, base, head, path string) (bool, error)

type reviewedFilesHandler struct {
	threadHandler
	fileExists ReviewFileValidator
}

func RegisterReviewedFiles(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), verify ReviewFileValidator, authError func(http.ResponseWriter, error)) {
	h := reviewedFilesHandler{threadHandler: threadHandler{handler: handler{db: db, userID: userID, writeAuthError: authError}}, fileExists: verify}
	const path = "/api/v1/user/work/pulls/{id}/reviewed-files"
	mux.HandleFunc("GET "+path, h.list)
	mux.HandleFunc("PUT "+path, h.save)
}

func (h reviewedFilesHandler) stillCurrent(w http.ResponseWriter, r *http.Request, user, base, head string, write bool) bool {
	current, err := threadGrant(r.Context(), h.db, user, r.PathValue("id"))
	if err != nil {
		writeDiscussionLookupError(w, err)
		return false
	}
	if current.base != base || current.head != head {
		writeError(w, http.StatusConflict, "the pull request revisions changed; reload Changes")
		return false
	}
	if write && !current.write {
		writeError(w, http.StatusForbidden, "you cannot mark files in this review")
		return false
	}
	return true
}

func (h reviewedFilesHandler) list(w http.ResponseWriter, r *http.Request) {
	user, access, ok := h.threadAccess(w, r)
	if !ok {
		return
	}
	base, head := r.URL.Query().Get("base_revision"), r.URL.Query().Get("head_revision")
	if base == "" || head == "" || base != access.base || head != access.head {
		writeError(w, http.StatusConflict, "the pull request revisions changed; reload Changes")
		return
	}
	rows, err := h.db.QueryContext(r.Context(), `
		SELECT file_path FROM pull_reviewed_files WHERE pull_id=? AND user_id=? AND base=? AND head=? ORDER BY id
	`, r.PathValue("id"), user, base, head)
	if err != nil {
		internalError(w, err)
		return
	}
	defer rows.Close()
	files := []string{}
	for rows.Next() {
		var file string
		if err := rows.Scan(&file); err != nil {
			internalError(w, err)
			return
		}
		files = append(files, file)
	}
	if err := rows.Err(); err != nil {
		internalError(w, err)
		return
	}
	if err := rows.Close(); err != nil {
		internalError(w, err)
		return
	}
	if !h.stillCurrent(w, r, user, base, head, false) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reviewed": files, "can_mark": access.write && h.fileExists != nil})
}

func (h reviewedFilesHandler) save(w http.ResponseWriter, r *http.Request) {
	user, access, ok := h.threadAccess(w, r)
	if !ok {
		return
	}
	if !access.write || h.fileExists == nil {
		writeError(w, http.StatusForbidden, "you cannot mark files in this review")
		return
	}
	var in struct {
		Base string `json:"base_revision"`
		Head string `json:"head_revision"`
		Path string `json:"path"`
		Done *bool  `json:"reviewed"`
	}
	if !decodeReview(w, r, &in) {
		return
	}
	if in.Done == nil || in.Path == "" || len(in.Path) > 4096 || strings.ContainsRune(in.Path, 0) {
		writeError(w, http.StatusUnprocessableEntity, "choose a changed file and its reviewed state")
		return
	}
	if in.Base == "" || in.Head == "" || in.Base != access.base || in.Head != access.head {
		writeError(w, http.StatusConflict, "the pull request revisions changed; reload Changes")
		return
	}
	ctx, pull := r.Context(), r.PathValue("id")
	ok, err := h.fileExists(ctx, user, access.repo, in.Base, in.Head, in.Path)
	if err != nil {
		writeError(w, http.StatusConflict, "could not verify the pinned file; reopen Changes and retry")
		return
	}
	if !ok {
		writeError(w, http.StatusUnprocessableEntity, "the file is not in this comparison")
		return
	}
	encoded, _ := json.Marshal([5]string{pull, user, in.Base, in.Head, in.Path})
	sum := sha256.Sum256(encoded)
	id := hex.EncodeToString(sum[:])
	// Repeat the live permissions and pin test in the same statement that
	// writes the private marker. Never move a marker to a newer revision.
	const guard = pullViewerScope + ` AND work.id=? AND work.base_revision=? AND work.head_revision=?
		AND r.archived=FALSE AND work.state='open' AND COALESCE(work.merge_revision,'')=''
		AND (u.id=work.author_id OR ` + discussionParticipant + `)`
	if *in.Done {
		_, err = h.db.ExecContext(ctx, `
			INSERT INTO pull_reviewed_files (id,pull_id,user_id,base,head,file_path)
			SELECT ?,work.id,?,?,?,? `+guard+` AND NOT EXISTS (SELECT 1 FROM pull_reviewed_files WHERE id=?)`,
			id, user, in.Base, in.Head, in.Path, user, user, user, user, pull, in.Base, in.Head, id)
	} else {
		_, err = h.db.ExecContext(ctx, "DELETE FROM pull_reviewed_files WHERE id=? AND EXISTS (SELECT 1 "+guard+")",
			id, user, user, user, user, pull, in.Base, in.Head)
	}
	if !h.stillCurrent(w, r, user, in.Base, in.Head, true) {
		return
	}
	if err != nil {
		// Two identical marks may race a unique insert. The desired state
		// already exists in that case, so the request remains idempotent.
		if !*in.Done || h.db.QueryRowContext(ctx, "SELECT id FROM pull_reviewed_files WHERE id=?", id).Scan(new(string)) != nil {
			internalError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": in.Path, "reviewed": *in.Done})
}
