package repoapi

import (
	"context"

	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
)

const (
	permViewRepository       = repositoryacl.ViewRepository
	permPushRepository       = repositoryacl.PushRepository
	permAdministerRepository = repositoryacl.AdministerRepository
)

// hasRepositoryPermission applies the same precedence as the Rust service:
// owner, then explicit collaborator, then teamNamespace membership.
func (s *Server) hasRepositoryPermission(
	ctx context.Context,
	repo *repository,
	userID, permission string,
) (bool, error) {
	return s.hasRepositoryPermissionWithPolicy(ctx, repo, userID, permission, repositoryacl.Canonical)
}

func (s *Server) hasRepositoryPermissionWithPolicy(
	ctx context.Context,
	repo *repository,
	userID, permission string,
	policy repositoryacl.Policy,
) (bool, error) {
	if userID == "" {
		return false, nil
	}
	if repo.OwnerID == userID {
		return true, nil
	}

	switch permission {
	case repositoryacl.ViewRepository, repositoryacl.PushRepository, repositoryacl.AdministerRepository,
		repositoryacl.CreateIssue, repositoryacl.CommentOnIssue:
		role, found, err := s.collaboratorRole(ctx, repo.ID, userID)
		if err != nil {
			return false, err
		}
		if found && policy.DirectAllows(role, permission) {
			return true, nil
		}
	}

	orgID, err := s.projectOrg(ctx, repo.ProjectID)
	if err != nil {
		return false, err
	}
	role, found, err := s.membershipRole(ctx, orgID, userID)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	if repositoryacl.MembershipAllows(role, permission) {
		return true, nil
	}
	if repositoryacl.TeamAllows(permission) {
		return repositoryacl.TeamWrite(ctx, s.readACLRow, repo.ID, userID)
	}
	return false, nil
}

func (s *Server) canView(ctx context.Context, repo *repository, userID string) (bool, error) {
	if userID == "" {
		return false, nil
	}
	return s.hasRepositoryPermission(ctx, repo, userID, permViewRepository)
}

func (s *Server) canAdmin(ctx context.Context, repo *repository, userID string) (bool, error) {
	if userID == "" {
		return false, nil
	}
	return s.hasRepositoryPermission(ctx, repo, userID, permAdministerRepository)
}

// repositoryReadableBy reports whether a caller may read a repository. Public
// active repositories are readable by anyone, including anonymous visitors;
// private repositories require the owner, a suitable collaborator, or an
// teamNamespace membership. Non-browsable provisioning states are never
// readable. Listing endpoints use this to keep the visibility decision in one
// place while still filtering internal recovery states from their rows.
func (s *Server) repositoryReadableBy(ctx context.Context, repo *repository, userID string) (bool, error) {
	if !repo.isUserVisible() {
		return false, nil
	}
	if repo.isPublic() {
		return true, nil
	}
	return s.canView(ctx, repo, userID)
}

// repositoryForView loads a repository if the caller may see it. Public
// repositories are visible to any caller; private repositories require the
// owner, a suitable collaborator, or an teamNamespace membership.
func (s *Server) repositoryForView(ctx context.Context, repoID, userID string) (*repository, error) {
	repo, err := s.findRepository(ctx, repoID)
	if err != nil {
		return nil, err
	}
	if repo == nil {
		return nil, &apiError{status: 404, message: "repository not found"}
	}
	allowed, err := s.repositoryReadableBy(ctx, repo, userID)
	if err != nil {
		return nil, err
	}
	if !allowed {
		// Match the Rust service: conceal private repositories and internal
		// recovery states.
		return nil, &apiError{status: 404, message: "repository not found"}
	}
	return repo, nil
}
