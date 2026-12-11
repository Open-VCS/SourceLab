package teamcreation

import (
	"errors"
	"time"

	"gorm.io/gorm"
)

var (
	ErrManagedRepos       = errors.New("delete the governed team repositories before continuing")
	ErrGovernsProject     = errors.New("remove this team's project creation policies before deleting the team")
	ErrCreationInProgress = errors.New("a governed repository creation must complete or be resolved before continuing")
)

type Scope struct{ TeamID, ProjectID, AccessGroupID string }

// BlockDeletion is evaluated with the same teamNamespace lock as acquisition,
// native admission and publication. Ordinary ACL links are intentionally absent.
func BlockDeletion(db *gorm.DB, scope Scope, now time.Time) error {
	if scope.TeamID == "" {
		return ErrProjectNotFound
	}
	lineage := db.Model(&Lineage{}).Where("team_id=?", scope.TeamID)
	claims := db.Table("repository_creations").Where("governing_team_id=?", scope.TeamID)
	if scope.AccessGroupID != "" {
		lineage = lineage.Where("access_group_id=?", scope.AccessGroupID)
		claims = claims.Where("governing_access_group_id=?", scope.AccessGroupID)
	}
	if scope.ProjectID != "" {
		lineage = lineage.Where("project_id=?", scope.ProjectID)
		claims = claims.Where("project_id=?", scope.ProjectID)
	}
	var repos int64
	if err := lineage.Count(&repos).Error; err != nil {
		return err
	}
	if repos != 0 {
		return ErrManagedRepos
	}
	var pending int64
	// An expired record is not evidence of native absence. Count it if native
	// creation could have occurred. An expired, pre-admission lease can never
	// later start native provisioning.
	if err := claims.Where("(native_attempted=TRUE OR lease_until>?)", now.Unix()).Count(&pending).Error; err != nil {
		return err
	}
	if pending != 0 {
		return ErrCreationInProgress
	}
	if scope.AccessGroupID != "" {
		var policies int64
		if err := db.Model(&Policy{}).Where("team_id=? AND access_group_id=?", scope.TeamID, scope.AccessGroupID).Count(&policies).Error; err != nil {
			return err
		}
		if policies != 0 {
			return ErrGovernsProject
		}
	}
	return nil
}
