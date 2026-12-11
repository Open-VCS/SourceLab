package projectapi

import (
	"encoding/json"
	"fmt"
)

// role is an teamNamespace membership role.
type role string

const (
	roleGuest      role = "guest"
	roleReporter   role = "reporter"
	roleDeveloper  role = "developer"
	roleMaintainer role = "maintainer"
	roleOwner      role = "owner"
)

// permission is an action a membership role may allow.
type permission int

const (
	permissionViewRepository permission = iota
	permissionCreateIssue
	permissionCommentOnIssue
	permissionPushRepository
	permissionManageProject
	permissionAdministerRepository
	permissionManageMemberships
	permissionManageTeamNamespace
)

func parseRole(s string) (role, bool) {
	switch role(s) {
	case roleGuest, roleReporter, roleDeveloper, roleMaintainer, roleOwner:
		return role(s), true
	default:
		return "", false
	}
}

// UnmarshalJSON mirrors the Rust MembershipRole enum: unknown variants are a
// JSON decoding error and therefore a 400 Bad Request.
func (r *role) UnmarshalJSON(data []byte) error {
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	parsed, ok := parseRole(value)
	if !ok {
		return fmt.Errorf("unknown membership role %q", value)
	}
	*r = parsed
	return nil
}

// allows reports whether the role grants the permission. The matrix mirrors the
// Rust domain role policy exactly.
func (r role) allows(p permission) bool {
	switch r {
	case roleGuest:
		return p == permissionViewRepository
	case roleReporter:
		switch p {
		case permissionViewRepository, permissionCreateIssue, permissionCommentOnIssue:
			return true
		default:
			return false
		}
	case roleDeveloper:
		switch p {
		case permissionViewRepository, permissionCreateIssue, permissionCommentOnIssue,
			permissionPushRepository:
			return true
		default:
			return false
		}
	case roleMaintainer:
		switch p {
		case permissionViewRepository, permissionCreateIssue, permissionCommentOnIssue,
			permissionPushRepository, permissionManageProject,
			permissionAdministerRepository:
			return true
		default:
			return false
		}
	case roleOwner:
		return true
	default:
		return false
	}
}
