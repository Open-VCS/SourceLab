package store

import (
	"github.com/Open-VCS/VersionLab/internal/accountnamespace"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// UsernameAlias permanently reserves a former account namespace. It holds
// the stable UUID, not a mutable string pointer, and deliberately survives
// account deletion so old links cannot later resolve to a different person.
type UsernameAlias struct {
	NameKey string `gorm:"type:varchar(255);primaryKey"`
	UserID  string `gorm:"type:varchar(36);not null;index"`
}

func (UsernameAlias) TableName() string { return "username_aliases" }

// RememberUsernameAlias is called after checking the old name and taking the
// shared namespace lock in the same transaction. An existing alias owned by
// this account is fine (an administrator can return to a previous name).
func RememberUsernameAlias(tx *gorm.DB, name, userID string) error {
	return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&UsernameAlias{NameKey: accountnamespace.AliasKey(name), UserID: userID}).Error
}
