package repoapi

import (
	"context"
	"net/http"

	"gorm.io/gorm"
)

// CanIssuePersonalAPIRead checks the same metadata ACL as the read routes at
// issuance. tx belongs to the credential creation transaction.
func CanIssuePersonalAPIRead(ctx context.Context, tx *gorm.DB, actor, id string) (bool, error) {
	s := &Server{orm: tx}
	repo, err := s.findRepository(ctx, id)
	if err != nil || repo == nil {
		return false, err
	}
	return s.repositoryReadableBy(ctx, repo, actor)
}

// ReadPersonalAPIRepository is an explicit, read-only entry point. Its caller
// must have authenticated a credential bound to the exact requested ID.
func (s *Server) ReadPersonalAPIRepository(w http.ResponseWriter, r *http.Request, actor string) {
	s.readRepositoryOverview(w, r, actor)
}

// ReadPersonalAPIPulls wraps the same search, policy and pagination as the web list.
func (s *Server) ReadPersonalAPIPulls(w http.ResponseWriter, r *http.Request, actor string) {
	s.readRepositoryPulls(w, r, actor)
}
