// Package mergepolicy holds policy expressions shared by pull request
// publication and review operations.
package mergepolicy

// CodeOwnerRequiredSQL resolves the enforceable union of three scopes. The
// caller supplies the live instance flag as the first parameter, and supplies
// a static SQL expression for the target repository's ID.
func CodeOwnerRequiredSQL(repositoryID string) string {
	return `(? OR EXISTS (SELECT 1 FROM repositories co
 LEFT JOIN projects cop ON cop.id=co.project_id LEFT JOIN teams cot ON cot.id=cop.team_id
 WHERE co.id=` + repositoryID + ` AND (co.require_code_owner_approval=TRUE OR cot.require_code_owner_approval=TRUE)))`
}
