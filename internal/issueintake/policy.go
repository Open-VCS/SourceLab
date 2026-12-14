// Package issueintake resolves restrictions on creating, not editing, issues.
package issueintake

import "gorm.io/gorm"

const PausedByTeam = "A team owner has paused new issues for this repository. Existing issues remain available."

// LockTeam serializes an issue's admission with a change to the owning Team
// policy. No row is changed. SQLite and the server databases all honor the
// write lock for the remainder of the caller's transaction.
func LockTeam(tx *gorm.DB, repositoryID string) error {
	return tx.Exec(`UPDATE teams SET id=id WHERE id=(
		SELECT p.team_id FROM repositories r JOIN projects p ON p.id=r.project_id WHERE r.id=?
	)`, repositoryID).Error
}

// Restriction uses the current instance restriction first; a Team may pause
// intake, but cannot re-enable it when an instance administrator paused it.
func Restriction(db *gorm.DB, repositoryID, instanceReason string) (string, error) {
	if instanceReason != "" {
		return instanceReason, nil
	}
	var paused bool
	err := db.Raw(`SELECT EXISTS(SELECT 1 FROM repositories r JOIN projects p ON p.id=r.project_id
		JOIN teams t ON t.id=p.team_id WHERE r.id=? AND t.pause_new_issues=TRUE)`, repositoryID).Row().Scan(&paused)
	if err != nil {
		return "", err
	}
	if paused {
		return PausedByTeam, nil
	}
	return "", nil
}
