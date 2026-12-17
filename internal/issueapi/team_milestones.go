package issueapi

import (
	"context"
	"errors"
	"fmt"

	slstore "github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"github.com/Open-VCS/SourceLab/internal/worksearch"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const teamMilestonePageSize = 20

type teamMilestoneSummary struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	State    string `json:"state"`
	Revision int64  `json:"revision"`
	Total    int    `json:"total"`
	Closed   int    `json:"closed"`
}
type teamMilestoneItem struct {
	WorkNumber      *int64 `json:"work_number"`
	IssueID         string `json:"issue_id"`
	Title           string `json:"title"`
	State           string `json:"state"`
	RepositoryOwner string `json:"repository_owner"`
	RepositorySlug  string `json:"repository_slug"`
	CanManage       bool   `json:"can_manage"`
}
type milestonePage[T any] struct {
	Items     []T  `json:"items"`
	HasMore   bool `json:"has_more"`
	CanManage bool `json:"can_manage"`
}

func pageOf[T any](items []T, owner bool) milestonePage[T] {
	more := len(items) > teamMilestonePageSize
	if more {
		items = items[:teamMilestonePageSize]
	}
	if items == nil {
		items = []T{}
	}
	return milestonePage[T]{items, more, owner}
}

// Team membership and the repository's current issue ACL are independent.
// Use this exact relation before counting, paginating, searching or associating.
func teamMilestoneIssues(db *gorm.DB, team, actor string, write bool) *gorm.DB {
	q := db.Table("issues i").Joins("JOIN repositories r ON r.id=i.repository_id").
		Joins("JOIN projects p ON p.id=r.project_id").Joins("JOIN users repo_owner ON repo_owner.id=r.owner_id").
		Where("p.team_id=? AND "+issueCardScope, team)
	if write {
		return q.Where("r.archived=FALSE AND EXISTS ("+teamBoardOwner+") AND "+boardGrant(permWriteRepository), actor, team, actor)
	}
	return q.Where("EXISTS ("+teamBoardMembership+") AND (r.visibility='public' OR "+boardGrant(permViewRepository)+")", actor, team, actor)
}
func teamMilestoneRole(db *gorm.DB, team, actor string) (bool, error) {
	var roles struct{ ActiveMember, ActiveOwner bool }
	if err := db.Raw("SELECT EXISTS ("+teamBoardMembership+") AS active_member, EXISTS ("+teamBoardOwner+") AS active_owner", actor, team, actor, team).Scan(&roles).Error; err != nil {
		return false, err
	}
	if !roles.ActiveMember {
		return false, errNotFound
	}
	return roles.ActiveOwner, nil
}
func visibleTeamMilestones(db *gorm.DB, team, actor string) *gorm.DB {
	return db.Table("team_milestones m").Where("m.team_id=? AND EXISTS ("+teamBoardMembership+")", team, actor, team)
}
func linkedMilestoneIssues(db *gorm.DB) *gorm.DB {
	return db.Joins("JOIN team_milestone_issues a ON a.issue_id=i.id AND a.repository_id=r.id").
		Joins("JOIN team_milestones linked ON linked.id=a.milestone_id AND linked.team_id=p.team_id")
}
func (s *sqlStore) listTeamMilestones(ctx context.Context, team, actor string, offset int) (milestonePage[teamMilestoneSummary], error) {
	db := s.orm.WithContext(ctx)
	owner, err := teamMilestoneRole(db, team, actor)
	if err != nil {
		return milestonePage[teamMilestoneSummary]{}, err
	}
	counts := linkedMilestoneIssues(teamMilestoneIssues(db, team, actor, false)).Select("a.milestone_id, COUNT(*) AS total, SUM(CASE WHEN i.state='closed' THEN 1 ELSE 0 END) AS closed").Group("a.milestone_id")
	var rows []teamMilestoneSummary
	err = visibleTeamMilestones(db, team, actor).Joins("LEFT JOIN (?) progress ON progress.milestone_id=m.id", counts).
		Select("m.id,m.title,m.state,m.revision,COALESCE(progress.total,0) AS total,COALESCE(progress.closed,0) AS closed").
		Order("m.title,m.id").Offset(offset).Limit(teamMilestonePageSize + 1).Scan(&rows).Error
	return pageOf(rows, owner), err
}
func (s *sqlStore) teamMilestoneItems(ctx context.Context, team, actor, id, query string, candidates bool, offset int) (milestonePage[teamMilestoneItem], error) {
	db := s.orm.WithContext(ctx)
	owner, err := teamMilestoneRole(db, team, actor)
	if err != nil {
		return milestonePage[teamMilestoneItem]{}, err
	}
	if candidates && !owner {
		return milestonePage[teamMilestoneItem]{}, errForbidden
	}
	var found int64
	if err = visibleTeamMilestones(db, team, actor).Where("m.id=?", id).Count(&found).Error; err != nil {
		return milestonePage[teamMilestoneItem]{}, err
	}
	if found == 0 {
		return milestonePage[teamMilestoneItem]{}, errNotFound
	}
	q := teamMilestoneIssues(db, team, actor, candidates)
	if candidates {
		q = q.Where("EXISTS (SELECT 1 FROM team_milestones m WHERE m.id=? AND m.team_id=p.team_id AND m.state='open')", id).
			Where("NOT EXISTS (SELECT 1 FROM team_milestone_issues x WHERE x.milestone_id=? AND x.issue_id=i.id)", id).
			Where("LOWER(i.title) LIKE ? ESCAPE '!'", worksearch.Pattern(query))
	} else {
		q = linkedMilestoneIssues(q).Where("a.milestone_id=?", id)
	}
	var rows []teamMilestoneItem
	err = q.Select("i.id AS issue_id,i.work_number,i.title,i.state,repo_owner.username AS repository_owner,r.slug AS repository_slug,(r.archived=FALSE AND EXISTS ("+teamBoardOwner+") AND "+boardGrant(permWriteRepository)+") AS can_manage", actor, team, actor).
		Order("i.title,i.id").Offset(offset).Limit(teamMilestonePageSize + 1).Scan(&rows).Error
	return pageOf(rows, owner), err
}
func (s *sqlStore) manageTeamMilestone(ctx context.Context, team, actor string, fn func(*gorm.DB) error) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := teamcreation.LockTeamNamespace(tx, team); err != nil {
			return err
		}
		owner, err := teamMilestoneRole(tx, team, actor)
		if err != nil {
			return err
		}
		if !owner {
			return errForbidden
		}
		return fn(tx)
	})
}
func (s *sqlStore) createTeamMilestone(ctx context.Context, team, actor, title string) (string, error) {
	id := uuid.NewString()
	err := s.manageTeamMilestone(ctx, team, actor, func(tx *gorm.DB) error {
		res := tx.Exec("INSERT INTO team_milestones (id,team_id,title,state,revision) SELECT ?,t.id,?,'open',1 FROM teams t WHERE t.id=? AND EXISTS ("+teamBoardOwner+")", id, title, team, actor, team)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errForbidden
		}
		return nil
	})
	return id, err
}
func (s *sqlStore) updateTeamMilestone(ctx context.Context, team, actor, id, title, state string, revision int64) error {
	return s.manageTeamMilestone(ctx, team, actor, func(tx *gorm.DB) error {
		r := tx.Model(&slstore.TeamMilestone{}).Where("team_id=? AND id=? AND revision=? AND EXISTS ("+teamBoardOwner+")", team, id, revision, actor, team).
			Updates(map[string]any{"title": title, "state": state, "revision": gorm.Expr("revision+1")})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			var n int64
			if err := visibleTeamMilestones(tx, team, actor).Where("m.id=?", id).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				return errNotFound
			}
			return fmt.Errorf("%w: milestone changed; reload and try again", errConflict)
		}
		return nil
	})
}
func (s *sqlStore) linkTeamMilestone(ctx context.Context, team, actor, id, issue string, attach bool) error {
	return s.manageTeamMilestone(ctx, team, actor, func(tx *gorm.DB) error {
		var m slstore.TeamMilestone
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND team_id=?", id, team).Take(&m).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		if m.State != "open" {
			return fmt.Errorf("%w: reopen this milestone before changing its issues", errConflict)
		}
		var row struct{ RepositoryID string }
		// Visibility, write authority, repository identity and current Team are checked
		// in the locking statement. An ownership transfer or issue deletion serializes here.
		err = teamMilestoneIssues(tx, team, actor, true).Clauses(clause.Locking{Strength: "UPDATE"}).Select("i.repository_id").Where("i.id=?", issue).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return errNotFound
		}
		if err != nil {
			return err
		}
		link := slstore.TeamMilestoneIssue{MilestoneID: id, IssueID: issue, RepositoryID: row.RepositoryID}
		if !attach {
			return tx.Where("milestone_id=? AND repository_id=? AND issue_id=?", id, row.RepositoryID, issue).Delete(&slstore.TeamMilestoneIssue{}).Error
		}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&link).Error
	})
}
