// Package issueintake resolves restrictions on creating, not editing, issues.
package issueintake

import "gorm.io/gorm"

const (
	PausedByTeam       = "A team owner has paused new issues for this repository. Existing issues remain available."
	PausedByRepository = "A repository administrator has paused new issues for this repository. Existing issues remain available."
)

// Policy keeps the stored repository choice distinct from higher-level policy.
type Policy struct {
	RepositoryPaused     bool   `json:"repository_paused"`
	InheritedRestriction string `json:"inherited_restriction,omitempty"`
	EffectiveRestriction string `json:"effective_restriction,omitempty"`
}

// LockAdmission serializes issue creation with changes to Team and repository
// policy. Take the Team fence first (the existing cross-engine ordering).
func LockAdmission(tx *gorm.DB, repositoryID string) error {
	if err := tx.Exec(`UPDATE teams SET id=id WHERE id=(
		SELECT p.team_id FROM repositories r JOIN projects p ON p.id=r.project_id WHERE r.id=?
	)`, repositoryID).Error; err != nil {
		return err
	}
	return tx.Exec("UPDATE repositories SET id=id WHERE id=?", repositoryID).Error
}

// Inspect uses the instance restriction first, then the owning Team, then
// the repository. Clearing the repository pause can only restore inheritance.
func Inspect(db *gorm.DB, repositoryID, instanceReason string) (Policy, error) {
	view := Policy{InheritedRestriction: instanceReason}
	var teamPaused bool
	err := db.Raw(`SELECT r.pause_new_issues, COALESCE(t.pause_new_issues, FALSE)
		FROM repositories r LEFT JOIN projects p ON p.id=r.project_id
		LEFT JOIN teams t ON t.id=p.team_id WHERE r.id=?`, repositoryID).Row().Scan(&view.RepositoryPaused, &teamPaused)
	if err != nil {
		return Policy{}, err
	}
	if view.InheritedRestriction == "" && teamPaused {
		view.InheritedRestriction = PausedByTeam
	}
	view.EffectiveRestriction = view.InheritedRestriction
	if view.EffectiveRestriction == "" && view.RepositoryPaused {
		view.EffectiveRestriction = PausedByRepository
	}
	return view, nil
}

func Restriction(db *gorm.DB, repositoryID, instanceReason string) (string, error) {
	if instanceReason != "" {
		return instanceReason, nil
	}
	view, err := Inspect(db, repositoryID, instanceReason)
	return view.EffectiveRestriction, err
}
