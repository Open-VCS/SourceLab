package projectapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"github.com/Open-VCS/SourceLab/internal/revisionstatus"
	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// errStoreNotFound is returned by the store when a lookup or mutation affects no row.
var errStoreNotFound = errors.New("projectapi: not found")

// dataStore is the persistence seam used by the HTTP handlers. Register wires a
// GORM-backed implementation; focused tests inject an in-memory fake.
type dataStore interface {
	TeamNamespaceTransaction(ctx context.Context, orgID string, run func(dataStore) error) error
	ListTeamNamespacesForUser(ctx context.Context, userID string, ownerOnly bool) ([]teamNamespace, error)
	GetTeamNamespace(ctx context.Context, id string) (*teamNamespace, error)
	CreateTeamNamespace(ctx context.Context, org teamNamespace, ownerID string) error
	UpdateTeamNamespace(ctx context.Context, id, slug, name string) (*teamNamespace, error)
	DeleteTeamNamespace(ctx context.Context, id string) error

	ListMembershipsForTeamNamespace(ctx context.Context, orgID string) ([]membership, error)
	ListMembershipsForUser(ctx context.Context, userID string) ([]membership, error)
	FindMembershipByOrgAndUser(ctx context.Context, orgID, userID string) (*membership, error)
	FindMembershipByID(ctx context.Context, id string) (*membership, error)
	FindActiveAccount(ctx context.Context, id, username string) (idResult, nameResult string, err error)
	CreateMembership(ctx context.Context, m membership) error
	UpdateMembershipRole(ctx context.Context, id string, r role) (*membership, error)
	DeleteMembership(ctx context.Context, id string) error

	GetProject(ctx context.Context, id string) (*project, error)
	ListProjectsForTeamNamespace(ctx context.Context, orgID string) ([]project, error)
	CreateProject(ctx context.Context, p project) error
	UpdateProject(ctx context.Context, id, slug, name string) (*project, error)
	DeleteProject(ctx context.Context, id string) error
}

// The GORM row models use the shared table names. Timestamps stay as text
// because the portable schema stores RFC3339 strings, which keeps the same
// representation across SQLite, PostgreSQL, MySQL, and MariaDB. The
// surrounding record types still expose time.Time to the rest of the package.

type teamNamespaceRow struct {
	ID        string `gorm:"column:id;primaryKey"`
	Slug      string `gorm:"column:slug"`
	Name      string `gorm:"column:name"`
	CreatedAt string `gorm:"column:created_at"`
}

func (teamNamespaceRow) TableName() string { return "teams" }

type membershipRow struct {
	ID        string `gorm:"column:id;primaryKey"`
	TeamID    string `gorm:"column:team_id"`
	UserID    string `gorm:"column:user_id"`
	Username  string `gorm:"column:username;->"`
	Active    *bool  `gorm:"column:active;->"`
	Role      string `gorm:"column:role"`
	CreatedAt string `gorm:"column:created_at"`
}

func (membershipRow) TableName() string { return "memberships" }

type projectRow struct {
	ID        string `gorm:"column:id;primaryKey"`
	TeamID    string `gorm:"column:team_id"`
	Slug      string `gorm:"column:slug"`
	Name      string `gorm:"column:name"`
	CreatedAt string `gorm:"column:created_at"`
}

func (projectRow) TableName() string { return "projects" }

type sqlStore struct {
	db  *sql.DB
	orm *gorm.DB
}

func newSQLStore(db *sql.DB) *sqlStore {
	if db == nil {
		// Some focused tests exercise authentication only and never reach the
		// store, matching the previous *sql.DB construction.
		return &sqlStore{}
	}
	orm, err := store.OpenGORMFromDB(db)
	if err != nil {
		panic(fmt.Errorf("projectapi: initialize gorm store: %w", err))
	}
	return &sqlStore{db: db, orm: orm}
}

// TeamNamespaceTransaction serializes membership and teamNamespace writes with team
// mutations. Start with a write on every engine: SQLite has no SELECT FOR UPDATE.
func (s *sqlStore) TeamNamespaceTransaction(ctx context.Context, orgID string, run func(dataStore) error) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE teams SET id=id WHERE id=?", orgID).Error; err != nil {
			return err
		}
		return run(&sqlStore{db: s.db, orm: tx})
	})
}

func (s *sqlStore) ListTeamNamespacesForUser(ctx context.Context, userID string, ownerOnly bool) ([]teamNamespace, error) {
	var rows []teamNamespaceRow
	query := s.orm.WithContext(ctx).
		Model(&teamNamespaceRow{}).
		Select("teams.id, teams.slug, teams.name, teams.created_at").
		Joins("INNER JOIN memberships ON memberships.team_id = teams.id").
		Where("memberships.user_id = ?", userID)
	if ownerOnly {
		query = query.Where("memberships.role = ?", roleOwner)
	}
	err := query.Order("teams.slug ASC").Find(&rows).Error
	if err != nil {
		return nil, err
	}

	out := make([]teamNamespace, 0, len(rows))
	for _, row := range rows {
		out = append(out, teamNamespaceFromRow(row))
	}
	return out, nil
}

func (s *sqlStore) GetTeamNamespace(ctx context.Context, id string) (*teamNamespace, error) {
	var row teamNamespaceRow
	err := s.orm.WithContext(ctx).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	org := teamNamespaceFromRow(row)
	return &org, nil
}

func (s *sqlStore) CreateTeamNamespace(ctx context.Context, org teamNamespace, ownerID string) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&teamNamespaceRow{
			ID:        org.ID,
			Slug:      org.Slug,
			Name:      org.Name,
			CreatedAt: formatTime(org.CreatedAt),
		}).Error; err != nil {
			return err
		}
		return tx.Create(&membershipRow{
			ID:        newUUID(),
			TeamID:    org.ID,
			UserID:    ownerID,
			Role:      string(roleOwner),
			CreatedAt: formatTime(nowUTC()),
		}).Error
	})
}

func (s *sqlStore) UpdateTeamNamespace(ctx context.Context, id, slug, name string) (*teamNamespace, error) {
	res := s.orm.WithContext(ctx).
		Model(&teamNamespaceRow{}).
		Where("id = ?", id).
		Updates(map[string]any{"slug": slug, "name": name})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, errStoreNotFound
	}
	return s.GetTeamNamespace(ctx, id)
}

func (s *sqlStore) DeleteTeamNamespace(ctx context.Context, id string) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := teamcreation.BlockDeletion(tx, teamcreation.Scope{TeamID: id}, time.Now()); err != nil {
			return teamDeletionError(err)
		}
		if err := tx.Exec("DELETE FROM team_milestone_issues WHERE milestone_id IN (SELECT id FROM team_milestones WHERE team_id=?)", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM team_milestones WHERE team_id=?", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM team_project_board_cards WHERE team_id=?", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM team_project_boards WHERE team_id=?", id).Error; err != nil {
			return err
		}

		if err := store.DeleteTeamReadTokensForTeam(tx, id); err != nil {
			return err
		}
		if err := repositoryhook.DeleteTeamNamespace(tx, id); err != nil {
			return err
		}
		if err := tx.Where("team_id=?", id).Delete(&revisionstatus.TeamRequiredCheck{}).Error; err != nil {
			return err
		}
		res := tx.Where("id = ?", id).Delete(&teamNamespaceRow{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errStoreNotFound
		}
		if err := tx.Exec("DELETE FROM access_group_members WHERE access_group_id IN (SELECT id FROM access_groups WHERE team_id=?)", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM access_group_repositories WHERE access_group_id IN (SELECT id FROM access_groups WHERE team_id=?)", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM access_group_repository_creation_members WHERE project_id IN (SELECT project_id FROM access_group_repository_creation_policies WHERE team_id=?)", id).Error; err != nil {
			return err
		}
		if err := tx.Delete(&teamcreation.Policy{}, "team_id=?", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM access_groups WHERE team_id=?", id).Error; err != nil {
			return err
		}
		if err := tx.Where("team_id=?", id).Delete(&store.TeamInvitation{}).Error; err != nil {
			return err
		}
		return nil
	})
}

func (s *sqlStore) ListMembershipsForTeamNamespace(ctx context.Context, orgID string) ([]membership, error) {
	var rows []membershipRow
	if err := s.orm.WithContext(ctx).
		Model(&membershipRow{}).
		Select("memberships.*, COALESCE(users.username, '') AS username, CASE WHEN users.id IS NOT NULL AND users.suspended=FALSE THEN TRUE ELSE FALSE END AS active").
		Joins("LEFT JOIN users ON users.id = memberships.user_id").
		Where("memberships.team_id = ?", orgID).
		Order("memberships.role ASC, users.username ASC, memberships.id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return membershipsFromRows(rows)
}

func (s *sqlStore) ListMembershipsForUser(ctx context.Context, userID string) ([]membership, error) {
	var rows []membershipRow
	if err := s.orm.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("created_at ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return membershipsFromRows(rows)
}

func (s *sqlStore) FindMembershipByOrgAndUser(ctx context.Context, orgID, userID string) (*membership, error) {
	var row membershipRow
	err := s.orm.WithContext(ctx).
		Where("team_id = ? AND user_id = ?", orgID, userID).
		Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	m, err := membershipFromRow(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *sqlStore) FindMembershipByID(ctx context.Context, id string) (*membership, error) {
	var row membershipRow
	err := s.orm.WithContext(ctx).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	m, err := membershipFromRow(row)
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// FindActiveAccount resolves a known account without exposing a user directory.
func (s *sqlStore) FindActiveAccount(ctx context.Context, id, username string) (string, string, error) {
	var account struct{ ID, Username string }
	query := s.orm.WithContext(ctx).Table("users").Clauses(clause.Locking{Strength: "UPDATE"}).Select("id, username").Where("suspended = FALSE")
	if id != "" {
		query = query.Where("id = ?", id)
	} else {
		query = query.Where("username = ?", username)
	}
	result := query.Take(&account)
	if errors.Is(result.Error, gorm.ErrRecordNotFound) || (result.Error == nil && id == "" && account.Username != username) {
		return "", "", errStoreNotFound
	}
	return account.ID, account.Username, result.Error
}

func (s *sqlStore) CreateMembership(ctx context.Context, m membership) error {
	return s.orm.WithContext(ctx).Create(&membershipRow{
		ID:        m.ID,
		TeamID:    m.TeamID,
		UserID:    m.UserID,
		Role:      string(m.Role),
		CreatedAt: formatTime(m.CreatedAt),
	}).Error
}

func (s *sqlStore) UpdateMembershipRole(ctx context.Context, id string, r role) (*membership, error) {
	var out *membership
	err := s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		current := &sqlStore{db: s.db, orm: tx}
		member, err := current.FindMembershipByID(ctx, id)
		if err != nil {
			return err
		}
		if member.Role != r {
			res := tx.Model(&membershipRow{}).Where("id=?", id).Update("role", string(r))
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected == 0 {
				return errStoreNotFound
			}
			if member.Role == roleOwner {
				if err := store.RevokeTeamReadTokensForMembership(tx, id, time.Now().UTC()); err != nil {
					return err
				}
				if err := tx.Where("inviter_membership_id=?", id).Delete(&store.TeamInvitation{}).Error; err != nil {
					return err
				}
			}
		}
		member.Role = r
		out = member
		return nil
	})
	return out, err
}

func (s *sqlStore) DeleteMembership(ctx context.Context, id string) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := store.GuardTeamMembershipRemoval(tx, id, ""); err != nil {
			if errors.Is(err, store.ErrTeamMembershipRequired) {
				return errConflict(err.Error())
			}
			return err
		}
		if err := store.RevokeTeamReadTokensForMembership(tx, id, time.Now().UTC()); err != nil {
			return err
		}
		res := tx.Where("id = ?", id).Delete(&membershipRow{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errStoreNotFound
		}
		if err := tx.Exec("DELETE FROM access_group_members WHERE membership_id=?", id).Error; err != nil {
			return err
		}
		return tx.Where("inviter_membership_id=? OR existing_membership_id=?", id, id).Delete(&store.TeamInvitation{}).Error
	})
}

func (s *sqlStore) GetProject(ctx context.Context, id string) (*project, error) {
	var row projectRow
	err := s.orm.WithContext(ctx).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	p := projectFromRow(row)
	return &p, nil
}

func (s *sqlStore) ListProjectsForTeamNamespace(ctx context.Context, orgID string) ([]project, error) {
	var rows []projectRow
	if err := s.orm.WithContext(ctx).
		Where("team_id = ?", orgID).
		Order("slug ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	out := make([]project, 0, len(rows))
	for _, row := range rows {
		out = append(out, projectFromRow(row))
	}
	return out, nil
}

func (s *sqlStore) CreateProject(ctx context.Context, p project) error {
	return s.orm.WithContext(ctx).Create(&projectRow{
		ID:        p.ID,
		TeamID:    p.TeamID,
		Slug:      p.Slug,
		Name:      p.Name,
		CreatedAt: formatTime(p.CreatedAt),
	}).Error
}

func (s *sqlStore) UpdateProject(ctx context.Context, id, slug, name string) (*project, error) {
	res := s.orm.WithContext(ctx).
		Model(&projectRow{}).
		Where("id = ?", id).
		Updates(map[string]any{"slug": slug, "name": name})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, errStoreNotFound
	}
	return s.GetProject(ctx, id)
}

func (s *sqlStore) DeleteProject(ctx context.Context, id string) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var project projectRow
		if err := tx.Where("id=?", id).Take(&project).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return errStoreNotFound
			}
			return err
		}
		if err := teamcreation.BlockDeletion(tx, teamcreation.Scope{TeamID: project.TeamID, ProjectID: id}, time.Now()); err != nil {
			return teamDeletionError(err)
		}
		if err := tx.Delete(&teamcreation.AllowedCreator{}, "project_id=?", id).Error; err != nil {
			return err
		}
		if err := tx.Delete(&teamcreation.Policy{}, "project_id=?", id).Error; err != nil {
			return err
		}
		res := tx.Where("id = ?", id).Delete(&projectRow{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errStoreNotFound
		}
		if err := tx.Exec("DELETE FROM access_group_repositories WHERE repository_id IN (SELECT id FROM repositories WHERE project_id=?)", id).Error; err != nil {
			return err
		}
		return nil
	})
}

func teamNamespaceFromRow(row teamNamespaceRow) teamNamespace {
	return teamNamespace{
		ID:        row.ID,
		Slug:      row.Slug,
		Name:      row.Name,
		CreatedAt: parseTimeValue(row.CreatedAt),
	}
}

func membershipFromRow(row membershipRow) (membership, error) {
	r, ok := parseRole(row.Role)
	if !ok {
		return membership{}, fmt.Errorf("unknown membership role %q", row.Role)
	}
	return membership{
		ID:        row.ID,
		TeamID:    row.TeamID,
		UserID:    row.UserID,
		Username:  row.Username,
		Active:    row.Active,
		Role:      r,
		CreatedAt: parseTimeValue(row.CreatedAt),
	}, nil
}

func membershipsFromRows(rows []membershipRow) ([]membership, error) {
	out := make([]membership, 0, len(rows))
	for _, row := range rows {
		m, err := membershipFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, nil
}

func projectFromRow(row projectRow) project {
	return project{
		ID:        row.ID,
		TeamID:    row.TeamID,
		Slug:      row.Slug,
		Name:      row.Name,
		CreatedAt: parseTimeValue(row.CreatedAt),
	}
}
