package repositoryacl

import "strings"

// Policy names existing interpretations of stored collaborator roles.
// Historical issue APIs accepted more aliases than the canonical repository
// and native Lore APIs. Preserve that difference explicitly.
type Policy uint8

const (
	Canonical Policy = iota
	IssueCompatibility
)

var legacyIssueRoles = [...]storedRole{{"viewer", Read}, {"developer", Write}, {"maintainer", Admin}, {"owner", Admin}}

func (p Policy) DirectAllows(role, permission string) bool {
	level := DirectLevel(role)
	if level == None && p == IssueCompatibility {
		level = roleLevel(legacyIssueRoles[:], role)
	}
	return directLevelAllows(level, permission)
}

func (p Policy) roles(permission string) (direct, membership []string) {
	for _, role := range directRoles {
		if p.DirectAllows(role.name, permission) {
			direct = append(direct, role.name)
		}
	}
	if p == IssueCompatibility {
		for _, role := range legacyIssueRoles {
			if p.DirectAllows(role.name, permission) {
				direct = append(direct, role.name)
			}
		}
	}
	for _, role := range membershipRoles {
		if MembershipAllows(role.name, permission) {
			membership = append(membership, role.name)
		}
	}
	return
}

// SQL returns the linked grant predicate for a repository row and an actor.
// repo and actor are trusted, fixed SQL identifiers/expressions from Go source,
// never request values. Pass "?" for bound actor IDs and bind the same ID once
// for each generated occurrence; a correlated expression (e.g. "u.id")
// requires no bind. Roles are fixed policy literals, not request values. The
// predicate works with database/sql and GORM across supported engines.
//
// Public visibility, archive and feature state, user suspension, and transport
// token/scope ceilings are separate decisions made by the caller.
func (p Policy) SQL(permission, repo, actor string) string {
	direct, membership := p.roles(permission)
	quoted := func(roles []string) string { return "('" + strings.Join(roles, "','") + "')" }
	if len(direct) == 0 || len(membership) == 0 {
		// This helper serves repository permissions, not organisation-level
		// project management. An unsupported permission is denied.
		return "(1 = 0)"
	}
	return grantSQL(repo, actor, quoted(direct), quoted(membership), TeamAllows(permission))
}

func grantSQL(repo, actor, direct, membership string, team bool) string {
	orgGrant := "acl_member.role IN " + membership
	if team {
		orgGrant = "(" + orgGrant + " OR (acl_member.role IN ('guest','reporter','developer','maintainer','owner') AND " + teamRepositorySQL(repo, "acl_member") + "))"
	}
	return "(" + repo + ".owner_id = " + actor + `
 OR EXISTS (SELECT 1 FROM repository_collaborators acl_collaborator
   WHERE acl_collaborator.repository_id = ` + repo + `.id AND acl_collaborator.user_id = ` + actor + ` AND acl_collaborator.role IN ` + direct + `)
 OR EXISTS (SELECT 1 FROM projects acl_project JOIN memberships acl_member
   ON acl_member.organisation_id = acl_project.organisation_id
   WHERE acl_project.id = ` + repo + `.project_id AND acl_member.user_id = ` + actor + ` AND ` + orgGrant + `))`
}
