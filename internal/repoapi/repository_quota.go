package repoapi

import (
	"fmt"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/organisationprofile"
	"gorm.io/gorm"
)

var profileRepositorySlugs = []string{organisationprofile.PublicRepository, organisationprofile.PrivateRepository}

func (s *Server) userOwnedRepositoryLimit() int64 {
	return instanceconfig.UserOwnedRepositoryLimit(s.configuration)
}

func countsUserOwnedRepository(slug, governingTeamID string) bool {
	_, profile := organisationprofile.RequiredVisibility(slug)
	return governingTeamID == "" && !profile
}

// An update, rather than an application lock or a bare SELECT FOR UPDATE,
// also serializes writers on SQLite. Acquire this before reading anything
// that could establish a stale InnoDB repeatable-read snapshot. The lock
// covers all additions for this owner, including across organisations.
func lockRepositoryQuotaOwner(tx *gorm.DB, owner string) error {
	return tx.Exec("UPDATE users SET id=id WHERE id=?", owner).Error
}

func checkRepositoryQuota(tx *gorm.DB, owner, exclude string, limit int64) error {
	if limit == 0 {
		return nil
	}
	var owned int64
	if err := tx.Table("repositories r").
		Where("r.owner_id=? AND r.id<>? AND r.slug NOT IN ?", owner, exclude, profileRepositorySlugs).
		Where("NOT EXISTS (SELECT 1 FROM team_repository_lineage t WHERE t.repository_id=r.id)").
		Count(&owned).Error; err != nil {
		return err
	}
	if owned < limit {
		var reserved int64
		if err := tx.Table("repository_creations c").
			Where("c.owner_id=? AND c.repository_id<>? AND c.governing_team_id IS NULL AND c.lease_until>? AND c.slug NOT IN ?",
				owner, exclude, time.Now().Unix(), profileRepositorySlugs).
			Where("NOT EXISTS (SELECT 1 FROM repositories r WHERE r.id=c.repository_id)").
			Count(&reserved).Error; err != nil {
			return err
		}
		owned += reserved
	}
	if owned >= limit {
		return &apiError{http.StatusConflict,
			fmt.Sprintf("The account has reached the user-owned managed repository limit (%d). Wait for a pending creation, delete or transfer an owned repository, or ask an instance administrator to change the limit. Archiving does not free a slot.", limit)}
	}
	return nil
}

func isUserOwnedRepository(tx *gorm.DB, repo *repository) (bool, error) {
	if !countsUserOwnedRepository(repo.Slug, "") {
		return false, nil
	}
	var governed int64
	err := tx.Table("team_repository_lineage").Where("repository_id=?", repo.ID).Count(&governed).Error
	return governed == 0, err
}
