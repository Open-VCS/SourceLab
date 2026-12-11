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
	ErrProjectNotFound = errors.New("project not found in this team")
	ErrPermissions     = errors.New("team owner or designated active access group owner required")
	ErrRevision        = errors.New("creation policy changed; reload before saving")
	ErrAssignment      = errors.New("select active contributor assignments in the governing team")
	ErrTeam            = errors.New("governing team must belong to this team")
)

type Audit struct {
	ID                  string `gorm:"type:varchar(36);primaryKey"`
	TeamID              string `gorm:"type:varchar(36);not null;index"`
	ProjectID           string `gorm:"type:varchar(36);not null;index"`
	ActorID             string `gorm:"type:varchar(36);not null"`
	PreviousAccessGroup string `gorm:"type:varchar(36);not null"`
	NextAccessGroup     string `gorm:"type:varchar(36);not null"`
	Revision            string `gorm:"type:varchar(36);not null"`
	OccurredAt          string `gorm:"type:varchar(35);not null"`
}

func (Audit) TableName() string { return "access_group_repository_creation_audit" }

type Change struct {
	AccessGroupID    string
	ExpectedRevision string
	Allow            []string
}

func LockTeamNamespace(tx *gorm.DB, org string) error {
	return tx.Exec("UPDATE teams SET id=id WHERE id=?", org).Error
}

// SavePolicy changes only this project's creation policy. An teamNamespace
// owner can designate/recover governance, and an active designated team
// owner can edit the constrained list without rebinding the project.
func SavePolicy(db *gorm.DB, org, project, actor string, change Change, now time.Time) (*Policy, error) {
	var out *Policy
	if len(change.Allow) > 500 || (change.AccessGroupID == "" && len(change.Allow) > 0) {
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
		if err := LockTeamNamespace(tx, org); err != nil {
			return err
		}
		var exists bool
		err := tx.Raw("SELECT EXISTS(SELECT 1 FROM projects WHERE id=? AND team_id=?)", project, org).Row().Scan(&exists)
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
		if old.AccessGroupID != "" && old.TeamID != org {
			return ErrProjectNotFound
		}
		owner, teamOwner, err := ManagementAuthority(tx, org, actor, old.AccessGroupID)
		if err != nil {
			return err
		}
		if !owner && (!teamOwner || change.AccessGroupID != old.AccessGroupID) {
			return ErrPermissions
		}
		if old.Revision != change.ExpectedRevision {
			return ErrRevision
		}
		if change.AccessGroupID == "" && old.AccessGroupID == "" {
			return nil
		}
		audit := Audit{ID: uuid.NewString(), ActorID: actor, TeamID: org, ProjectID: project, PreviousAccessGroup: old.AccessGroupID,
			NextAccessGroup: change.AccessGroupID, Revision: uuid.NewString(), OccurredAt: now.UTC().Format(time.RFC3339Nano)}
		if change.AccessGroupID != "" {
			var team bool
			if err := tx.Raw("SELECT EXISTS(SELECT 1 FROM access_groups WHERE id=? AND team_id=?)", change.AccessGroupID, org).Row().Scan(&team); err != nil {
				return err
			}
			if !team {
				return ErrTeam
			}
			if len(ids) > 0 {
				candidates := tx.Table("access_group_members tm").Select("m.id").
					Joins("JOIN memberships m ON m.id=tm.membership_id AND m.team_id=?", org).
					Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
					Where("tm.access_group_id=? AND m.id IN ? AND m.role IN ('developer','maintainer','owner')", change.AccessGroupID, ids).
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
			out = &Policy{ProjectID: project, TeamID: org, AccessGroupID: change.AccessGroupID, Revision: audit.Revision}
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
	EXISTS (SELECT 1 FROM access_groups t JOIN access_group_members tm
	    ON tm.access_group_id=t.id AND tm.membership_id=m.id
	  WHERE t.id=? AND t.team_id=m.team_id AND t.owner_membership_id=m.id
	    AND m.role IN ('developer','maintainer','owner')) AS team_owner
	FROM memberships m JOIN users u ON u.id=m.user_id AND u.suspended=FALSE
	WHERE m.team_id=? AND m.user_id=?`, governingTeam, org, actor).Scan(&flags).Error
	return flags.OrgOwner, flags.TeamOwner, err
}
