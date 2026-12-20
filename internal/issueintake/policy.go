// Package issueintake resolves restrictions on creating, not editing, issues.
package issueintake

import (
	"database/sql"
	"errors"

	"gorm.io/gorm"
)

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

// AdmissionOptions applies only to issue creation. Its explicit write fences
// still serialize policy changes with admission, while each read on the
// MySQL family sees changes committed before the relevant fence was acquired.
func AdmissionOptions(db *gorm.DB) []*sql.TxOptions {
	if db.Dialector.Name() == "mysql" {
		return []*sql.TxOptions{{Isolation: sql.LevelReadCommitted}}
	}
	return nil
}

const admissionTeam = `SELECT p.team_id FROM repositories r JOIN projects p ON p.id=r.project_id WHERE r.id=?`

// ErrAdmissionTeamChanged means a repository changed Teams while its original
// Team fence was being acquired. This admission must not commit.
var ErrAdmissionTeamChanged = errors.New("repository's Team changed while creating the issue; try again")

func readAdmissionTeam(tx *gorm.DB, repositoryID string, lockAssociation bool) (sql.NullString, error) {
	query := admissionTeam
	if lockAssociation {
		query += " LOCK IN SHARE MODE"
	}
	var team sql.NullString
	err := tx.Raw(query, repositoryID).Row().Scan(&team)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return team, err
}

// LockAdmission serializes issue creation with changes to Team and repository
// policy. Take the Team fence first, then the repository fence.
func LockAdmission(tx *gorm.DB, repositoryID string) error {
	mysqlFamily := tx.Dialector.Name() == "mysql"
	var expectedTeam sql.NullString
	if mysqlFamily {
		// An InnoDB UPDATE with a subquery can lock repositories before
		// waiting for teams, reversing the intended order when another
		// transaction already owns the Team lock. Resolve the Team with a
		// non-locking read, then acquire both write fences explicitly.
		var err error
		expectedTeam, err = readAdmissionTeam(tx, repositoryID, false)
		if err != nil {
			return err
		}
		if expectedTeam.Valid {
			if err := tx.Exec("UPDATE teams SET id=id WHERE id=?", expectedTeam.String).Error; err != nil {
				return err
			}
		}
	} else if err := tx.Exec("UPDATE teams SET id=id WHERE id=("+admissionTeam+")", repositoryID).Error; err != nil {
		// Keep SQLite's first operation a write, so it does not have to
		// upgrade a read snapshot to obtain the database write fence.
		return err
	}
	if err := tx.Exec("UPDATE repositories SET id=id WHERE id=?", repositoryID).Error; err != nil {
		return err
	}
	if mysqlFamily {
		// The repository fence is already held. Also keep a shared lock
		// on the project's Team association until the admission commits,
		// so a move cannot invalidate the Team fence or policy decision.
		currentTeam, err := readAdmissionTeam(tx, repositoryID, true)
		if err != nil {
			return err
		}
		if currentTeam != expectedTeam {
			return ErrAdmissionTeamChanged
		}
	}
	return nil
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
