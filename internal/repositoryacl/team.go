package repositoryacl

import "context"

// TeamAllows exhaustively lists capabilities added by a team assignment.
// Membership already supplies Read, and Admin/Owner are never delegated.
func TeamAllows(permission string) bool {
	switch permission {
	case PushRepository, CreateIssue, CommentOnIssue:
		return true
	default:
		return false
	}
}

func teamRepositorySQL(repo, member string) string {
	return "(" + repo + ".archived = FALSE AND " + repo + ".provisioning_state = 'active' AND EXISTS (" + `
		SELECT 1 FROM access_group_members tm
		JOIN access_groups t ON t.id = tm.access_group_id
		JOIN teams o ON o.id = t.team_id
		JOIN access_group_repositories tr ON tr.access_group_id = t.id
		JOIN users team_account ON team_account.id = ` + member + `.user_id AND team_account.suspended = FALSE
		WHERE tm.membership_id = ` + member + `.id
			AND t.team_id = ` + member + `.team_id
			AND tr.repository_id = ` + repo + `.id AND tr.generation = ` + repo + `.access_group_grant_generation))`
}

// TeamWrite resolves the same current team predicate used by guarded SQL.
func TeamWrite(ctx context.Context, q RowQuery, repoID, userID string) (bool, error) {
	_, found, err := one(ctx, q, `SELECT r.id FROM repositories r
		JOIN projects p ON p.id = r.project_id
		JOIN memberships m ON m.team_id = p.team_id
		WHERE r.id = ? AND m.user_id = ? AND m.role IN ('guest','reporter','developer','maintainer','owner')
		AND `+teamRepositorySQL("r", "m")+` LIMIT 1`, repoID, userID)
	return found, err
}
