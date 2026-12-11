// Package teamcreation models explicit project-scoped repository creation
// delegation. It never grants workspace/repository access or a project role.
package teamcreation

import (
	"errors"

	"gorm.io/gorm"
)

type Policy struct {
	ProjectID     string `gorm:"type:varchar(36);primaryKey"`
	TeamID        string `gorm:"type:varchar(36);not null;index"`
	AccessGroupID string `gorm:"type:varchar(36);not null;index"`
	Revision      string `gorm:"type:varchar(36);not null"`
}

func (Policy) TableName() string { return "access_group_repository_creation_policies" }

type AllowedCreator struct {
	ProjectID    string `gorm:"type:varchar(36);primaryKey"`
	MembershipID string `gorm:"type:varchar(36);primaryKey;index"`
}

func (AllowedCreator) TableName() string { return "access_group_repository_creation_members" }

type Lineage struct {
	AccessGroupID string `gorm:"type:varchar(36);not null;index"`
	RepositoryID  string `gorm:"type:varchar(36);primaryKey"`
	TeamID        string `gorm:"type:varchar(36);not null;index"`
	ProjectID     string `gorm:"type:varchar(36);not null;index"`
}

func (Lineage) TableName() string { return "access_group_repository_lineage" }

type Decision struct {
	// Governed false leaves the ordinary project role policy unchanged.
	Governed      bool
	Allowed       bool
	AccessGroupID string
	Revision      string
}

// Check uses the same current transaction when used as a mutation fence. The
// caller must independently require the instance creation policy, then either
// this allowlisted permission (governed) or the ordinary role (ungoverned).
func Check(db *gorm.DB, projectID, teamNamespaceID, actorID string) (Decision, error) {
	var policy Policy
	err := db.Where("project_id=?", projectID).Take(&policy).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return Decision{}, nil
	}
	if err != nil {
		return Decision{}, err
	}
	out := Decision{Governed: true, AccessGroupID: policy.AccessGroupID, Revision: policy.Revision}
	// A dangling, transferred, or mismatched project must fail closed.
	if policy.TeamID != teamNamespaceID {
		return out, nil
	}
	err = db.Raw(`SELECT EXISTS (
	SELECT 1 FROM access_group_repository_creation_members a
	  JOIN access_group_repository_creation_policies pol ON pol.project_id=a.project_id
	  JOIN projects p ON p.id=pol.project_id AND p.team_id=pol.team_id
	  JOIN teams o ON o.id=pol.team_id
	  JOIN access_groups t ON t.id=pol.access_group_id AND t.team_id=o.id
	  JOIN access_group_members tm ON tm.access_group_id=t.id AND tm.membership_id=a.membership_id
	  JOIN memberships m ON m.id=tm.membership_id AND m.team_id=o.id
	  JOIN users u ON u.id=m.user_id AND u.suspended=FALSE
	WHERE a.project_id=? AND pol.revision=? AND pol.access_group_id=? AND u.id=?
	  AND m.role IN ('developer','maintainer','owner')
	)`, projectID, policy.Revision, policy.AccessGroupID, actorID).Row().Scan(&out.Allowed)
	return out, err
}

// PruneOnTeamChange is called in the existing teamNamespace mutation
// transaction after replacing membership links. Losing a team assignment
// removes that exact delegation; re-adding it never silently restores it.
func PruneOnTeamChange(db *gorm.DB, teamID string) error {
	return db.Exec(`DELETE FROM access_group_repository_creation_members
		WHERE project_id IN (SELECT project_id FROM access_group_repository_creation_policies WHERE access_group_id=?)
		AND NOT EXISTS (SELECT 1 FROM access_group_members tm
			WHERE tm.access_group_id=? AND tm.membership_id=access_group_repository_creation_members.membership_id)`, teamID, teamID).Error
}

type Destination struct {
	ProjectID, AccessGroupID, AccessGroupName string
	Allowed                                   bool
}

// Destinations returns a governed record even when the actor is denied, so
// older role-based eligibility cannot accidentally fall through.
func Destinations(db *gorm.DB, org, actor string) (map[string]Destination, error) {
	var rows []Destination
	err := db.Raw(`SELECT pol.project_id,pol.access_group_id,COALESCE(t.name,'') AS access_group_name,
	EXISTS (SELECT 1 FROM access_group_repository_creation_members a
	  JOIN access_group_members tm ON tm.access_group_id=t.id AND tm.membership_id=a.membership_id
	  JOIN memberships m ON m.id=tm.membership_id AND m.team_id=pol.team_id
	  JOIN users u ON u.id=m.user_id AND u.suspended=FALSE
	  WHERE a.project_id=pol.project_id AND u.id=? AND m.role IN ('developer','maintainer','owner')) AS allowed
	FROM access_group_repository_creation_policies pol JOIN projects p ON p.id=pol.project_id AND p.team_id=pol.team_id
	LEFT JOIN access_groups t ON t.id=pol.access_group_id AND t.team_id=pol.team_id
	WHERE pol.team_id=?`, actor, org).Scan(&rows).Error
	out := make(map[string]Destination, len(rows))
	for _, row := range rows {
		out[row.ProjectID] = row
	}
	return out, err
}
