package teamcreation

import (
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrProjectNotFound = errors.New("project not found in this organisation")
	ErrPermissions     = errors.New("organisation owner or designated active team owner required")
	ErrRevision        = errors.New("creation policy changed; reload before saving")
	ErrAssignment      = errors.New("select active contributor assignments in the governing team")
	ErrTeam            = errors.New("governing team must belong to this organisation")
)

type Audit struct {
	ID             string `gorm:"type:varchar(36);primaryKey"`
	OrganisationID string `gorm:"type:varchar(36);not null;index"`
	ProjectID      string `gorm:"type:varchar(36);not null;index"`
	ActorID        string `gorm:"type:varchar(36);not null"`
	PreviousTeam   string `gorm:"type:varchar(36);not null"`
	NextTeam       string `gorm:"type:varchar(36);not null"`
	Revision       string `gorm:"type:varchar(36);not null"`
	OccurredAt     string `gorm:"type:varchar(35);not null"`
}

func (Audit) TableName() string { return "team_repository_creation_audit" }

type Change struct {
	TeamID           string
	ExpectedRevision string
	Allow            []string
}

func LockOrganisation(tx *gorm.DB, org string) error {
	return tx.Exec("UPDATE organisations SET id=id WHERE id=?", org).Error
}

// SavePolicy changes only this project's creation policy. An organisation
// owner can designate/recover governance, and an active designated team
// owner can edit the constrained list without rebinding the project.
func SavePolicy(db *gorm.DB, org, project, actor string, change Change, now time.Time) (*Policy, error) {
	var out *Policy
	if len(change.Allow) > 500 || (change.TeamID == "" && len(change.Allow) > 0) {
		return nil, ErrAssignment
	}
	ids := append([]string(nil), change.Allow...)
	slices.Sort(ids)
	for i, id := range ids {
		if _, err := uuid.Parse(id); err != nil || len(id) != 36 || id != strings.ToLower(id) || (i > 0 && ids[i-1] == id) {
			return nil, ErrAssignment
		}
	}
	err := db.Transaction(func(tx *gorm.DB) error {
		if err := LockOrganisation(tx, org); err != nil {
			return err
		}
		var exists bool
		err := tx.Raw("SELECT EXISTS(SELECT 1 FROM projects WHERE id=? AND organisation_id=?)", project, org).Row().Scan(&exists)
		if err != nil {
			return err
		}
		if !exists {
			return ErrProjectNotFound
		}
		var old Policy
		err = tx.Where("project_id=?", project).Take(&old).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if old.TeamID != "" && old.OrganisationID != org {
			return ErrProjectNotFound
		}
		owner, teamOwner, err := ManagementAuthority(tx, org, actor, old.TeamID)
		if err != nil {
			return err
		}
		if !owner && (!teamOwner || change.TeamID != old.TeamID) {
			return ErrPermissions
		}
		if old.Revision != change.ExpectedRevision {
			return ErrRevision
		}
		if change.TeamID == "" && old.TeamID == "" {
			return nil
		}
		audit := Audit{ID: uuid.NewString(), ActorID: actor, OrganisationID: org, ProjectID: project, PreviousTeam: old.TeamID,
			NextTeam: change.TeamID, Revision: uuid.NewString(), OccurredAt: now.UTC().Format(time.RFC3339Nano)}
		if change.TeamID != "" {
			var team bool
			if err := tx.Raw("SELECT EXISTS(SELECT 1 FROM organisation_teams WHERE id=? AND organisation_id=?)", change.TeamID, org).Row().Scan(&team); err != nil {
				return err
			}
			if !team {
				return ErrTeam
			}
			if len(ids) > 0 {
				candidates := tx.Table("organisation_team_members tm").Select("m.id").
					Joins("JOIN memberships m ON m.id=tm.membership_id AND m.organisation_id=?", org).
					Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
					Where("tm.team_id=? AND m.id IN ? AND m.role IN ('developer','maintainer','owner')", change.TeamID, ids).
					Order("m.id")
				if tx.Dialector.Name() != "sqlite" {
					candidates = candidates.Clauses(clause.Locking{Strength: "UPDATE"})
				}
				var eligible []string
				if err := candidates.Pluck("m.id", &eligible).Error; err != nil {
					return err
				}
				if !slices.Equal(ids, eligible) {
					return ErrAssignment
				}
			}
			out = &Policy{ProjectID: project, OrganisationID: org, TeamID: change.TeamID, Revision: audit.Revision}
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "project_id"}}, UpdateAll: true}).Create(out).Error; err != nil {
				return err
			}
		} else if err := tx.Delete(&Policy{}, "project_id=?", project).Error; err != nil {
			return err
		}
		if err := tx.Delete(&AllowedCreator{}, "project_id=?", project).Error; err != nil {
			return err
		}
		if len(ids) > 0 {
			rows := make([]AllowedCreator, len(ids))
			for i, id := range ids {
				rows[i] = AllowedCreator{ProjectID: project, MembershipID: id}
			}
			if err := tx.CreateInBatches(&rows, 100).Error; err != nil {
				return err
			}
		}
		return tx.Create(&audit).Error
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func ManagementAuthority(db *gorm.DB, org, actor, governingTeam string) (bool, bool, error) {
	var flags struct {
		OrgOwner  bool
		TeamOwner bool
	}
	err := db.Raw(`SELECT CASE WHEN m.role='owner' THEN TRUE ELSE FALSE END AS org_owner,
	EXISTS (SELECT 1 FROM organisation_teams t JOIN organisation_team_members tm
	    ON tm.team_id=t.id AND tm.membership_id=m.id
	  WHERE t.id=? AND t.organisation_id=m.organisation_id AND t.owner_membership_id=m.id
	    AND m.role IN ('developer','maintainer','owner')) AS team_owner
	FROM memberships m JOIN users u ON u.id=m.user_id AND u.suspended=FALSE
	WHERE m.organisation_id=? AND m.user_id=?`, governingTeam, org, actor).Scan(&flags).Error
	return flags.OrgOwner, flags.TeamOwner, err
}
