package teamcreation

import (
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// RepositoryVisibility is owned by the Team namespace, not by a delegated
// access group. Private-only restricts new public visibility without rewriting
// a separately configured default or existing public repositories.
type RepositoryVisibility struct {
	DefaultRepositoryVisibility *string
	RequirePrivateRepositories  bool
}

func ReadRepositoryVisibility(db *gorm.DB, teamID string) (RepositoryVisibility, error) {
	var policy RepositoryVisibility
	err := db.Table("teams").Select("default_repository_visibility", "require_private_repositories").
		Where("id=?", teamID).Take(&policy).Error
	return policy, err
}

// LockRepositoryVisibility reads the current row, not a transaction's
// earlier consistent snapshot, on databases that support row locks.
func LockRepositoryVisibility(tx *gorm.DB, teamID string) (RepositoryVisibility, error) {
	return ReadRepositoryVisibility(tx.Clauses(clause.Locking{Strength: "UPDATE"}), teamID)
}

func (policy RepositoryVisibility) EffectiveDefault(instanceDefault string) string {
	if policy.RequirePrivateRepositories {
		return "private"
	}
	if policy.DefaultRepositoryVisibility != nil {
		return *policy.DefaultRepositoryVisibility
	}
	return instanceDefault
}
