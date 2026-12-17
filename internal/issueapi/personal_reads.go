package issueapi

import (
	"context"
	"fmt"
	"net/http"
)

// RepositoryReads are the specific read-only API ports. The caller must verify
// the bearer on the exact repository before calling either port.
type RepositoryReads struct {
	handler *handler
	store   *sqlStore
}

func (s *RepositoryReads) List(w http.ResponseWriter, r *http.Request, actor string) {
	s.handler.listRepositoryIssuesAs(w, r, actor, s.requireIssuesRead)
}

func (s *RepositoryReads) Get(w http.ResponseWriter, r *http.Request, actor string) {
	repo := r.PathValue("repo_id")
	if err := s.requireIssuesRead(r.Context(), repo, actor); err != nil {
		writeStoreError(w, err)
		return
	}
	item, err := s.store.queryOneIssueInRepository(r.Context(), r.PathValue("issue_id"), repo)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	// queryOneIssueInRepository has no edit, close or delete affordances.
	writeJSON(w, http.StatusOK, item)
}

func (s *RepositoryReads) requireIssuesRead(ctx context.Context, repo, actor string) error {
	grant, err := s.store.resolveRepositoryGrant(ctx, repo, actor)
	if err != nil {
		return err
	}
	if !grant.allows(permViewRepository) || !grant.issuesEnabled {
		return fmt.Errorf("%w: repository issues", errNotFound)
	}
	return nil
}
