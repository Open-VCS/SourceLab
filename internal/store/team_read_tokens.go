package store

import (
	"time"

	"gorm.io/gorm"
)

// TeamReadToken is a reporting credential, not a user or a Lore identity.
type TeamReadToken struct {
	ID           string `gorm:"type:varchar(36);primaryKey"`
	TeamID       string `gorm:"type:varchar(36);not null;index:idx_team_reads_team,priority:1"`
	UserID       string `gorm:"type:varchar(36);not null;index"`
	MembershipID string `gorm:"type:varchar(36);not null;index"`
	Name         string `gorm:"type:varchar(100);not null"`
	Digest       string `gorm:"type:varchar(64);not null" json:"-"`
	ScopeBits    uint8  `gorm:"not null"`
	CreatedAt    int64  `gorm:"not null;index:idx_team_reads_team,priority:2;autoCreateTime:false"`
	ExpiresAt    int64  `gorm:"not null"`
	RevokedAt    int64  `gorm:"not null;default:0"`
}

func (TeamReadToken) TableName() string { return "team_read_tokens" }

// TeamReadGrant is fresh explicit consent for one token, not a reused policy
// generation. A transfer, archive or revoke deletes the row permanently.
type TeamReadGrant struct {
	TokenID      string `gorm:"type:varchar(36);primaryKey"`
	RepositoryID string `gorm:"type:varchar(36);primaryKey;index"`
	ProjectID    string `gorm:"type:varchar(36);not null"`
	NativeID     string `gorm:"type:varchar(64);not null"`
}

func (TeamReadGrant) TableName() string { return "team_read_grants" }

func RevokeTeamReadTokensForUser(tx *gorm.DB, user string, now time.Time) error {
	return tx.Model(&TeamReadToken{}).Where("user_id=? AND revoked_at=0", user).Update("revoked_at", now.Unix()).Error
}

func RevokeTeamReadTokensForMembership(tx *gorm.DB, membership string, now time.Time) error {
	return tx.Model(&TeamReadToken{}).Where("membership_id=? AND revoked_at=0", membership).Update("revoked_at", now.Unix()).Error
}

func DeleteTeamReadRepositoryGrants(tx *gorm.DB, repo string) error {
	return tx.Where("repository_id=?", repo).Delete(&TeamReadGrant{}).Error
}

func DeleteTeamReadTokensForTeam(tx *gorm.DB, team string) error {
	return deleteTeamReadTokens(tx, "team_id=?", team)
}

func DeleteTeamReadTokensForUser(tx *gorm.DB, user string) error {
	return deleteTeamReadTokens(tx, "user_id=?", user)
}

func DeleteTeamReadTokenHistory(tx *gorm.DB, team string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	return deleteTeamReadTokens(tx, "team_id=? AND id IN ?", team, ids)
}

func deleteTeamReadTokens(tx *gorm.DB, predicate string, args ...any) error {
	ids := tx.Model(&TeamReadToken{}).Select("id").Where(predicate, args...)
	if err := tx.Where("token_id IN (?)", ids).Delete(&TeamReadGrant{}).Error; err != nil {
		return err
	}
	return tx.Where(predicate, args...).Delete(&TeamReadToken{}).Error
}
