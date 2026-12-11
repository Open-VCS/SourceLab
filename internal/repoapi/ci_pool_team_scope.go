package repoapi

import (
	"context"
	"errors"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type ciTeamRunnerAuthority struct {
	ActorID, TeamID, AccessGroupID, MembershipID string
}

// ciTeamRepoConsent is the current, server-loaded repository administrator
// opt-in. Generation is captured from the team assignment when giving consent.
// An absent opt-in must be passed as nil. This is not request input.
type ciTeamRepoConsent struct {
	AccessGroupID, RepositoryID string
	Generation                  int64
	AssignmentEpoch             string
}

func ciTeamRunnerOwnerQuery(ctx context.Context, db *gorm.DB, authority ciTeamRunnerAuthority) *gorm.DB {
	q := statusDB(db, ctx).Table("access_groups t").
		Joins("JOIN teams o ON o.id=t.team_id").
		Joins("JOIN memberships m ON m.team_id=o.id AND m.role='owner'").
		Joins("JOIN users u ON u.id=m.user_id AND u.suspended=FALSE").
		Where("t.id=? AND o.id=? AND u.id=?", authority.AccessGroupID, authority.TeamID, authority.ActorID)
	if authority.MembershipID != "" {
		q = q.Where("m.id=?", authority.MembershipID)
	}
	return q
}

// ciTeamRunnerOwner confirms the team's current teamNamespace owner, without
// requiring any repository assignment. Used for registration and management.
func ciTeamRunnerOwner(ctx context.Context, db *gorm.DB, authority ciTeamRunnerAuthority, lock bool) error {
	if authority.ActorID == "" || authority.TeamID == "" || authority.AccessGroupID == "" {
		return errStatusScope
	}
	q := ciTeamRunnerOwnerQuery(ctx, db, authority)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var row struct{ ID string }
	if err := q.Select("t.id").Take(&row).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return errStatusScope
	} else {
		return err
	}
}

// ciTeamRunnerScope revalidates the issuer, repo lifecycle, native ID and team
// link together. Before mutating a lease or minting a credential, the caller
// must load consent and call this check inside the same guarded transaction.
// Repository generation alone cannot distinguish an unlink/relink, so callers
// must revoke consent when a link is removed, including concurrent removals.
func (s *Server) ciTeamRunnerScope(ctx context.Context, db *gorm.DB, authority ciTeamRunnerAuthority, repoID, nativeID string, consent *ciTeamRepoConsent, lock bool) error {
	if authority.ActorID == "" || authority.TeamID == "" || authority.AccessGroupID == "" ||
		repoID == "" || nativeID == "" || consent == nil || consent.AccessGroupID != authority.AccessGroupID ||
		consent.RepositoryID != repoID || consent.Generation < 0 {
		return errStatusScope
	}

	q := ciTeamRunnerOwnerQuery(ctx, db, authority).
		Joins("JOIN access_group_repositories tr ON tr.access_group_id=t.id").
		Joins("JOIN repositories r ON r.id=tr.repository_id AND r.access_group_grant_generation=tr.generation").
		Joins("JOIN projects p ON p.id=r.project_id AND p.team_id=o.id").
		Where("r.id=? AND tr.generation=? AND tr.assignment_epoch=? AND r.archived=FALSE AND r.provisioning_state='active'", repoID, consent.Generation, consent.AssignmentEpoch)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}

	var row repositoryRow
	if err := q.Select("r.*").Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errStatusScope
		}
		return err
	}
	repo := repositoryFromRow(row)
	if !s.validStatusRepository(&repo) || *repo.LoreRepositoryID != nativeID {
		return errStatusScope
	}
	return nil
}
