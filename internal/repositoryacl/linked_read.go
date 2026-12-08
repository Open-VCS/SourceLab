package repositoryacl

const linkedReadSQL = `(r.owner_id = ? OR
 EXISTS (SELECT 1 FROM repository_collaborators rc
   WHERE rc.repository_id = r.id AND rc.user_id = ? AND rc.role IN ?) OR
 EXISTS (SELECT 1 FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id
   WHERE p.id = r.project_id AND m.user_id = ? AND m.role IN ?))`

// LinkedRead matches ownership, a direct collaborator grant, or the
// repository project's organisation membership. The outer repository table
// must be aliased r. Bind the returned values through GORM, which expands the
// role lists for the configured dialect. EXISTS keeps multiple grants from
// duplicating rows before a LIMIT, pagination, or an aggregate.
//
// The caller separately decides whether public visibility counts, filters
// provisioning state, and ensures actorID is the current authenticated user.
func LinkedRead(actorID string) (string, []any) {
	return linkedReadSQL, []any{actorID, actorID, rolesAtLeast(directRoles[:], Read),
		actorID, rolesAtLeast(membershipRoles[:], Read)}
}

func rolesAtLeast(roles []storedRole, minimum Level) []string {
	out := make([]string, 0, len(roles))
	for _, role := range roles {
		if role.level >= minimum {
			out = append(out, role.name)
		}
	}
	return out
}
