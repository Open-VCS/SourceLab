package workqueue

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/Open-VCS/SourceLab/internal/mergepolicy"
	"github.com/google/uuid"
)

type preparedOwnerPin struct {
	Base      string `json:"base_revision"`
	Head      string `json:"head_revision"`
	Candidate string `json:"merge_revision"`
}

type preparedOwnerScope struct {
	preparedOwnerPin
	Repository                 string
	Username                   string
	AlreadyApproved            bool
	SourceBranch, TargetBranch string
}

var preparedOwnerOnly = `
 AND work.state='open' AND work.draft=FALSE AND r.archived=FALSE AND ` + mergepolicy.CodeOwnerRequiredSQL("r.id") + `
 AND COALESCE(work.merge_revision,'')<>''
 AND u.id<>work.author_id
 AND NOT EXISTS (SELECT 1 FROM web_merge_jobs job WHERE job.pull_id=work.id
   AND job.state IN ('queued','preparing','publishing','indeterminate','merged'))
 AND `

const preparedOwnerAlreadyApproved = `EXISTS (SELECT 1 FROM pull_request_discussion prior
 WHERE prior.pull_request_id=work.id AND prior.author_id=u.id AND prior.kind='review'
 AND prior.verdict='approve' AND prior.head_revision=work.head_revision
 AND NOT EXISTS (SELECT 1 FROM pull_request_discussion later
 WHERE later.pull_request_id=work.id AND later.author_id=u.id AND later.kind='review' AND later.verdict IN ('approve','request_changes')
 AND (later.occurred_at>prior.occurred_at OR (later.occurred_at=prior.occurred_at AND later.id>prior.id))))`

func (h handler) requireInstanceCodeOwners() bool {
	return h.instanceCodeOwners != nil && h.instanceCodeOwners()
}

func (h handler) readPreparedOwnerScope(ctx context.Context, q queryer, actor, pullID string) (preparedOwnerScope, error) {
	var scope preparedOwnerScope
	err := q.QueryRowContext(ctx, `SELECT r.id, u.username,work.base_revision,work.head_revision,work.merge_revision,COALESCE(work.source_branch_id,''),COALESCE(work.target_branch_id,''),`+preparedOwnerAlreadyApproved+
		pullViewerScope+" AND work.id=? "+preparedOwnerOnly+discussionReviewGrant, actor, actor, actor, actor, pullID, h.requireInstanceCodeOwners()).
		Scan(&scope.Repository, &scope.Username, &scope.Base, &scope.Head, &scope.Candidate, &scope.SourceBranch, &scope.TargetBranch, &scope.AlreadyApproved)
	return scope, err
}

type PreparedCodeOwnerMatcher func(context.Context, string, string, string, string, string, string) ([]string, bool, error)

// matches verifies the actual live branch pins and target CODEOWNERS as the
// current viewer. The list of names is never exposed to the caller.
func (s preparedOwnerScope) matches(ctx context.Context, actor string, match PreparedCodeOwnerMatcher) (bool, error) {
	names, present, err := match(ctx, actor, s.Repository, s.Base, s.Head, s.SourceBranch, s.TargetBranch)
	if err != nil || !present {
		return false, errors.New("could not verify the pinned CODEOWNERS rules")
	}
	return slices.Contains(names, strings.ToLower(s.Username)), nil
}

func registerPreparedOwnerApproval(mux *http.ServeMux, h handler, match PreparedCodeOwnerMatcher) {
	const route = "/api/v1/user/work/pulls/{id}/prepared-code-owner-approval"
	mux.HandleFunc("POST "+route, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		actor := h.signedIn(w, r)
		if actor == "" {
			return
		}
		var input preparedOwnerPin
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
		dec.DisallowUnknownFields()
		if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || !validReviewRevision(input.Base) || !validReviewRevision(input.Head) || !validReviewRevision(input.Candidate) {
			writeError(w, http.StatusBadRequest, "supply only the exact prepared merge revisions")
			return
		}
		ctx, pullID := r.Context(), r.PathValue("id")
		scope, err := h.readPreparedOwnerScope(ctx, h.db, actor, pullID)
		if err != nil {
			writeDiscussionLookupError(w, err)
			return
		}
		if scope.preparedOwnerPin != input || scope.AlreadyApproved {
			writeError(w, http.StatusConflict, "prepared merge changed; reload before approving")
			return
		}
		eligible, err := scope.matches(ctx, actor, match)
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "could not verify the pinned CODEOWNERS rules")
			return
		}
		if !eligible {
			writeError(w, http.StatusForbidden, "you are not an applicable Code Owner")
			return
		}
		// Same frozen PR, live permissions and same username that matched native rules.
		// This is an approval only: no caller body, verdict, discussion or candidate write.
		tx, err := h.db.BeginTx(ctx, nil)
		if err != nil {
			internalError(w, err)
			return
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, "UPDATE pull_requests SET id=id WHERE id=? AND repository_id=? AND state='open' AND merge_revision=? AND head_revision=? AND base_revision=?", pullID, scope.Repository, input.Candidate, input.Head, input.Base); err != nil {
			internalError(w, err)
			return
		}
		now := time.Now().UTC().Format(workTimestampFormat)
		result, err := tx.ExecContext(ctx, `
 INSERT INTO pull_request_discussion(id,pull_request_id,author_id,body,kind,verdict,occurred_at,head_revision)
 SELECT ?,work.id,u.id,'','review','approve',?,work.head_revision
 `+pullViewerScope+` AND work.id=? AND r.id=? AND LOWER(u.username)=?
 AND work.base_revision=? AND work.head_revision=? AND work.merge_revision=? AND work.source_branch_id=? AND work.target_branch_id=? `+preparedOwnerOnly+discussionReviewGrant+
			` AND NOT `+preparedOwnerAlreadyApproved,
			uuid.NewString(), now, actor, actor, actor, actor, pullID, scope.Repository, strings.ToLower(scope.Username), input.Base, input.Head, input.Candidate, scope.SourceBranch, scope.TargetBranch, h.requireInstanceCodeOwners())
		if err != nil {
			internalError(w, err)
			return
		}
		affected, err := result.RowsAffected()
		if err != nil {
			internalError(w, err)
			return
		}
		if affected != 1 {
			writeError(w, http.StatusConflict, "prepared merge, review access or approval changed; reload")
			return
		}
		if err := tx.Commit(); err != nil {
			internalError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
