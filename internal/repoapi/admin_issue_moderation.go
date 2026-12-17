package repoapi

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/Open-VCS/SourceLab/internal/issueapi"
	"github.com/Open-VCS/SourceLab/internal/uuidutil"
)

func (s *Server) registerIssueModeration(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/admin/repositories/{repo_id}/issues/{issue_id}/close", s.moderateExactIssue)
	mux.HandleFunc("DELETE /api/v1/admin/repositories/{repo_id}/issues/{issue_id}", s.moderateExactIssue)
}

func (s *Server) moderateExactIssue(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.instanceAdminCaller(w, r)
	if !ok {
		return
	}
	repoID := strings.ToLower(r.PathValue("repo_id"))
	issueID := strings.ToLower(r.PathValue("issue_id"))
	if !uuidutil.ValidHyphenated(repoID) || !uuidutil.ValidHyphenated(issueID) {
		fail(w, r, http.StatusUnprocessableEntity, "a repository UUID and issue UUID are required")
		return
	}

	const unavailable = "Issue not found in the selected active repository with issues enabled."
	deleting := r.Method == http.MethodDelete
	action := "instance_admin_close_issue"
	if deleting {
		action = "instance_admin_delete_issue"
	}
	changed := false
	err := s.auditRepositoryMutation(r.Context(), actor, repoID, action,
		func(tx *Server, repo *repository) (bool, error) {
			if allowed, err := tx.lockInventoryAdministrator(r.Context(), actor); err != nil || !allowed {
				return allowed, err
			}
			if repo.Archived || !repo.IssuesEnabled {
				return false, &apiError{http.StatusNotFound, unavailable}
			}
			return true, nil
		}, func(tx *Server) error {
			var err error
			if deleting {
				err = issueapi.DeleteExactIssue(tx.orm, repoID, issueID)
				changed = err == nil
			} else {
				changed, err = issueapi.CloseExactIssue(tx.orm, repoID, issueID)
			}
			if errors.Is(err, issueapi.ErrExactIssueNotFound) {
				return &apiError{http.StatusNotFound, unavailable}
			}
			if errors.Is(err, issueapi.ErrIssueHasDuplicates) {
				return &apiError{http.StatusConflict, "Ask a repository writer to remove the duplicate links before deleting this issue."}
			}
			if err != nil {
				return err
			}
			if !changed {
				return errAuditNoChange
			}
			return nil
		})
	if err != nil {
		api := normalizeError(err)
		if api.status == http.StatusNotFound {
			api = &apiError{http.StatusNotFound, unavailable}
		}
		fail(w, r, api.status, api.message)
		return
	}
	if changed {
		log.Printf("sourcelab: instance_admin_audit actor=%s action=%s repo=%s issue=%s", actor, action, repoID, issueID)
	}
	w.WriteHeader(http.StatusNoContent)
}

// Serialize authority with account suspension and role changes, including
// SQLite, before an instance-admin inventory mutation can commit.
func (s *Server) lockInventoryAdministrator(ctx context.Context, actor string) (bool, error) {
	if err := s.orm.Exec("UPDATE users SET id=id WHERE id=?", actor).Error; err != nil {
		return false, err
	}
	return s.canAdministerRepositoryInventory(ctx, actor)
}
