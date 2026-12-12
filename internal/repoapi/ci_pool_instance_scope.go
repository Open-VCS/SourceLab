package repoapi

import (
	"context"
	"errors"

	"github.com/Open-VCS/VersionLab/internal/cijob"
	"gorm.io/gorm"
)

const (
	ciSharedInstance = "instance"
	ciSharedTeam     = "access_group"
)

// requireCIInstanceRunnerIssuer checks the authority to operate an instance
// runner, not authority to read its next job's repository. The latter is
// subject to an independent repository grant and the queued actor's live ACL.
func requireCIInstanceRunnerIssuer(ctx context.Context, tx *gorm.DB, issuer string) error {
	var live int64
	if err := tx.WithContext(ctx).Table("users").
		Where("id=? AND is_admin=TRUE AND suspended=FALSE", issuer).Count(&live).Error; err != nil {
		return err
	}
	if live != 1 {
		return errStatusScope
	}
	return nil
}

// lookupCIPoolShareGrant is used inside the dispatch transaction, with the
// repository held stable by the caller. Always pass the original grant ID
// when rechecking an active lease, including when minting native credentials.
func lookupCIPoolShareGrant(ctx context.Context, tx *gorm.DB, repoID, nativeID, scope, scopeID, leaseGrantID string) (cijob.PoolShareGrant, error) {
	if repoID == "" || nativeID == "" ||
		!(scope == ciSharedInstance && scopeID == "" || scope == ciSharedTeam && scopeID != "") {
		return cijob.PoolShareGrant{}, errStatusScope
	}
	var grant cijob.PoolShareGrant
	q := tx.WithContext(ctx).
		Table("ci_pool_share_grants AS grant_row").
		Select("grant_row.*").
		Joins("JOIN repositories AS repo_row ON repo_row.id=grant_row.repository_id").
		Where("grant_row.repository_id=? AND grant_row.scope=? AND grant_row.scope_id=? AND grant_row.native_id=?", repoID, scope, scopeID, nativeID).
		Where("repo_row.lore_repository_id=grant_row.native_id AND repo_row.access_group_grant_generation=grant_row.generation").
		Where("repo_row.archived=FALSE AND repo_row.provisioning_state='active'")
	if leaseGrantID != "" {
		q = q.Where("grant_row.id=?", leaseGrantID)
	}
	if err := q.Take(&grant).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return cijob.PoolShareGrant{}, errStatusScope
		}
		return cijob.PoolShareGrant{}, err
	}
	return grant, nil
}
