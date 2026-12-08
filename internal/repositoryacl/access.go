// Package repositoryacl describes existing owner, collaborator and project
// membership grants shared by repository web ACL and native authorization.
// Visibility, archive caps, account state and credential boundaries remain
// the caller's responsibility. This package does not enable team grants.
package repositoryacl

import (
	"context"
	"database/sql"
	"errors"
)

// Level is the common native/web repository capability hierarchy. Reporting
// and project-management checks are separate predicates below.
type Level int

const (
	None Level = iota
	Read
	Write
	Admin
	Owner
)

const (
	ViewRepository       = "view_repository"
	PushRepository       = "push_repository"
	AdministerRepository = "administer_repository"
	CreateIssue          = "create_issue"
	CommentOnIssue       = "comment_on_issue"
	ManageProject        = "manage_project"
)

type storedRole struct {
	name  string
	level Level
}

var directRoles = [...]storedRole{{"read", Read}, {"write", Write}, {"admin", Admin}}
var membershipRoles = [...]storedRole{{"guest", Read}, {"reporter", Read}, {"developer", Write}, {"maintainer", Admin}, {"owner", Owner}}

func roleLevel(roles []storedRole, name string) Level {
	for _, role := range roles {
		if role.name == name {
			return role.level
		}
	}
	return None
}

func DirectLevel(role string) Level { return roleLevel(directRoles[:], role) }

func MembershipLevel(role string) Level { return roleLevel(membershipRoles[:], role) }

func DirectAllows(role, permission string) bool {
	return Canonical.DirectAllows(role, permission)
}

func directLevelAllows(level Level, permission string) bool {
	switch permission {
	case ViewRepository:
		return level >= Read
	case PushRepository, CreateIssue, CommentOnIssue:
		return level >= Write
	case AdministerRepository:
		return level >= Admin
	default:
		return false
	}
}

func MembershipAllows(role, permission string) bool {
	level := MembershipLevel(role)
	if level == Owner {
		return true
	}
	switch permission {
	case ViewRepository:
		return level >= Read
	case PushRepository:
		return level >= Write
	case CreateIssue, CommentOnIssue:
		return role == "reporter" || level >= Write
	case AdministerRepository, ManageProject:
		return level >= Admin
	default:
		return false
	}
}

// RowQuery uses the caller's connection or current transaction, including the
// GORM dialect binding or the database/sql store wrapper as appropriate.
type RowQuery func(context.Context, string, ...any) *sql.Row

func one(ctx context.Context, q RowQuery, statement string, args ...any) (string, bool, error) {
	var picked string
	err := q(ctx, statement, args...).Scan(&picked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return picked, err == nil, err
}

func DirectRole(ctx context.Context, q RowQuery, repoID, userID string) (string, bool, error) {
	return one(ctx, q, `SELECT role FROM repository_collaborators WHERE repository_id = ? AND user_id = ? LIMIT 1`, repoID, userID)
}

func ProjectOrganisation(ctx context.Context, q RowQuery, projectID string) (string, bool, error) {
	return one(ctx, q, `SELECT organisation_id FROM projects WHERE id = ? LIMIT 1`, projectID)
}

func MembershipRole(ctx context.Context, q RowQuery, orgID, userID string) (string, bool, error) {
	return one(ctx, q, `SELECT role FROM memberships WHERE organisation_id = ? AND user_id = ? ORDER BY created_at LIMIT 1`, orgID, userID)
}
