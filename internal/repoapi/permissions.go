package repoapi

import "context"

// permission names mirror sourcelab_organisations::Permission.
const (
	permViewRepository       = "view_repository"
	permPushRepository       = "push_repository"
	permAdministerRepository = "administer_repository"
)

func membershipAllows(role, permission string) bool {
	switch role {
	case "guest":
		return permission == permViewRepository
	case "reporter":
		return permission == permViewRepository ||
			permission == "create_issue" ||
			permission == "comment_on_issue"
	case "developer":
		return permission == permViewRepository ||
			permission == "create_issue" ||
			permission == "comment_on_issue" ||
			permission == permPushRepository
	case "maintainer":
		return permission == permViewRepository ||
			permission == "create_issue" ||
			permission == "comment_on_issue" ||
			permission == permPushRepository ||
			permission == "manage_project" ||
			permission == permAdministerRepository
	case "owner":
		return true
	default:
		return false
	}
}

func collaboratorSatisfies(actual, required string) bool {
	switch required {
	case "read":
		return actual == "read" || actual == "write" || actual == "admin"
	case "write":
		return actual == "write" || actual == "admin"
	case "admin":
		return actual == "admin"
	default:
		return false
	}
}

func minimumCollaboratorRole(permission string) (string, bool) {
	switch permission {
	case permViewRepository:
		return "read", true
	case "create_issue", "comment_on_issue":
		// Match internal/issueapi: collaborator write/admin roles may create
		// issues and comment, while read-only collaborators may not.
		return "write", true
	case permPushRepository:
		return "write", true
	case permAdministerRepository:
		return "admin", true
	default:
		return "", false
	}
}

// hasRepositoryPermission applies the same precedence as the Rust service:
// owner, then explicit collaborator, then organisation membership.
func (s *Server) hasRepositoryPermission(
	ctx context.Context,
	repo *repository,
	userID, permission string,
) (bool, error) {
	if userID == "" {
		return false, nil
	}
	if repo.OwnerID == userID {
		return true, nil
	}

	if minimum, ok := minimumCollaboratorRole(permission); ok {
		role, found, err := s.collaboratorRole(ctx, repo.ID, userID)
		if err != nil {
			return false, err
		}
		if found && collaboratorSatisfies(role, minimum) {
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
	return found && membershipAllows(role, permission), nil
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
// organisation membership. Non-browsable provisioning states are never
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
// owner, a suitable collaborator, or an organisation membership.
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
