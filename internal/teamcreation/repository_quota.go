package teamcreation

import (
	"time"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/Open-VCS/SourceLab/internal/teamprofile"
	"gorm.io/gorm"
)

// SharedNamespacePredicate excludes only the automatic namespace whose slug
// matches a member's ID. A shared Team can still use the prefix alone.
const SharedNamespacePredicate = `NOT (
	SUBSTR(teams.slug, 1, ?) = ? AND EXISTS (
		SELECT 1 FROM memberships
		WHERE memberships.team_id = teams.id
		AND SUBSTR(teams.slug, ?) = REPLACE(memberships.user_id, '-', '')
	))`

func SharedNamespaceArguments() []any {
	prefix := accountnamespace.DefaultNamespaceSlugPrefix
	return []any{len(prefix), prefix, len(prefix) + 1}
}

func SharedNamespace(db *gorm.DB) *gorm.DB {
	return db.Where(SharedNamespacePredicate, SharedNamespaceArguments()...)
}

type RepositoryQuota struct {
	Local int64 `gorm:"column:repository_limit" json:"local"`
}

// Effective gives the stricter cap. Zero at either scope is unbounded.
func (q RepositoryQuota) Effective(instance int64) int64 {
	if q.Local == 0 {
		return instance
	}
	if instance == 0 {
		return q.Local
	}
	return min(instance, q.Local)
}

// RepositoryQuotaUsage counts the Team's managed repositories and claims
// across its projects. A retained governed native attempt can still publish
// after expiry, so it occupies a slot until recovered or explicitly resolved.
func RepositoryQuotaUsage(db *gorm.DB, team, exclude string, now time.Time) (int64, error) {
	profiles := []string{teamprofile.PublicRepository, teamprofile.PrivateRepository}
	var repositories, reserved int64
	err := db.Table("repositories r").Joins("JOIN projects p ON p.id=r.project_id").
		Where("p.team_id=? AND r.id<>? AND r.slug NOT IN ?", team, exclude, profiles).Count(&repositories).Error
	if err != nil {
		return 0, err
	}
	err = db.Table("repository_creations c").Joins("JOIN projects p ON p.id=c.project_id").
		Where("p.team_id=? AND c.repository_id<>? AND c.slug NOT IN ?", team, exclude, profiles).
		Where("(c.lease_until>? OR c.native_attempted=TRUE)", now.Unix()).
		Where("NOT EXISTS (SELECT 1 FROM repositories r WHERE r.id=c.repository_id)").Count(&reserved).Error
	return repositories + reserved, err
}
