package store

import (
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrTeamMembershipRequired means a removal would leave a team ownerless or
// without members. Teams can be transferred, given another member, or deleted
// deliberately before removing the teamNamespace membership or user account.
var ErrTeamMembershipRequired = errors.New("transfer team ownership, or add another member to any team without an assigned owner, before removing this account")

// GuardTeamMembershipRemoval locks the affected teamNamespaces in the same
// transaction as a membership/account deletion. It accepts either a single
// teamNamespace membership ID or, for account deletion, a user ID.
func GuardTeamMembershipRemoval(tx *gorm.DB, membershipID, userID string) error {
	key, value := "id", membershipID
	if userID != "" {
		key, value = "user_id", userID
	}
	if err := tx.Exec("UPDATE teams SET id=id WHERE id IN (SELECT team_id FROM memberships WHERE "+key+"=?)", value).Error; err != nil {
		return err
	}
	query := tx.Table("access_groups t").Select("t.id").
		Joins("JOIN access_group_members tm ON tm.access_group_id=t.id").
		Joins("JOIN memberships m ON m.id=tm.membership_id AND m.team_id=t.team_id").
		Where("m."+key+"=?", value).
		Where(`t.owner_membership_id=m.id OR NOT EXISTS (
			SELECT 1 FROM access_group_members sibling
			JOIN memberships other ON other.id=sibling.membership_id AND other.team_id=t.team_id
			WHERE sibling.access_group_id=t.id AND other.id<>m.id)`)
	if tx.Dialector.Name() != "sqlite" {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var blocked struct{ ID string }
	err := query.Take(&blocked).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return ErrTeamMembershipRequired
}
