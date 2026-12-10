package projectapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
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
	OrganisationTransaction(ctx context.Context, orgID string, run func(dataStore) error) error
	ListOrganisationsForUser(ctx context.Context, userID string, ownerOnly bool) ([]organisation, error)
	GetOrganisation(ctx context.Context, id string) (*organisation, error)
	CreateOrganisation(ctx context.Context, org organisation, ownerID string) error
	UpdateOrganisation(ctx context.Context, id, slug, name string) (*organisation, error)
	DeleteOrganisation(ctx context.Context, id string) error

	ListMembershipsForOrganisation(ctx context.Context, orgID string) ([]membership, error)
	ListMembershipsForUser(ctx context.Context, userID string) ([]membership, error)
	FindMembershipByOrgAndUser(ctx context.Context, orgID, userID string) (*membership, error)
	FindMembershipByID(ctx context.Context, id string) (*membership, error)
	FindActiveAccount(ctx context.Context, id, username string) (idResult, nameResult string, err error)
	CreateMembership(ctx context.Context, m membership) error
	UpdateMembershipRole(ctx context.Context, id string, r role) (*membership, error)
	DeleteMembership(ctx context.Context, id string) error

	GetProject(ctx context.Context, id string) (*project, error)
	ListProjectsForOrganisation(ctx context.Context, orgID string) ([]project, error)
	CreateProject(ctx context.Context, p project) error
	UpdateProject(ctx context.Context, id, slug, name string) (*project, error)
	DeleteProject(ctx context.Context, id string) error
}

// The GORM row models use the shared table names. Timestamps stay as text
// because the portable schema stores RFC3339 strings, which keeps the same
// representation across SQLite, PostgreSQL, MySQL, and MariaDB. The
// surrounding record types still expose time.Time to the rest of the package.

type organisationRow struct {
	ID        string `gorm:"column:id;primaryKey"`
	Slug      string `gorm:"column:slug"`
	Name      string `gorm:"column:name"`
	CreatedAt string `gorm:"column:created_at"`
}

func (organisationRow) TableName() string { return "organisations" }

type membershipRow struct {
	ID             string `gorm:"column:id;primaryKey"`
	OrganisationID string `gorm:"column:organisation_id"`
	UserID         string `gorm:"column:user_id"`
	Username       string `gorm:"column:username;->"`
	Active         *bool  `gorm:"column:active;->"`
	Role           string `gorm:"column:role"`
	CreatedAt      string `gorm:"column:created_at"`
}

func (membershipRow) TableName() string { return "memberships" }

type projectRow struct {
	ID             string `gorm:"column:id;primaryKey"`
	OrganisationID string `gorm:"column:organisation_id"`
	Slug           string `gorm:"column:slug"`
	Name           string `gorm:"column:name"`
	CreatedAt      string `gorm:"column:created_at"`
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

// OrganisationTransaction serializes membership and organisation writes with team
// mutations. Start with a write on every engine: SQLite has no SELECT FOR UPDATE.
func (s *sqlStore) OrganisationTransaction(ctx context.Context, orgID string, run func(dataStore) error) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("UPDATE organisations SET id=id WHERE id=?", orgID).Error; err != nil {
			return err
		}
		return run(&sqlStore{db: s.db, orm: tx})
	})
}

func (s *sqlStore) ListOrganisationsForUser(ctx context.Context, userID string, ownerOnly bool) ([]organisation, error) {
	var rows []organisationRow
	query := s.orm.WithContext(ctx).
		Model(&organisationRow{}).
		Select("organisations.id, organisations.slug, organisations.name, organisations.created_at").
		Joins("INNER JOIN memberships ON memberships.organisation_id = organisations.id").
		Where("memberships.user_id = ?", userID)
	if ownerOnly {
		query = query.Where("memberships.role = ?", roleOwner)
	}
	err := query.Order("organisations.slug ASC").Find(&rows).Error
	if err != nil {
		return nil, err
	}

	out := make([]organisation, 0, len(rows))
	for _, row := range rows {
		out = append(out, organisationFromRow(row))
	}
	return out, nil
}

func (s *sqlStore) GetOrganisation(ctx context.Context, id string) (*organisation, error) {
	var row organisationRow
	err := s.orm.WithContext(ctx).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	org := organisationFromRow(row)
	return &org, nil
}

func (s *sqlStore) CreateOrganisation(ctx context.Context, org organisation, ownerID string) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&organisationRow{
			ID:        org.ID,
			Slug:      org.Slug,
			Name:      org.Name,
			CreatedAt: formatTime(org.CreatedAt),
		}).Error; err != nil {
			return err
		}
		return tx.Create(&membershipRow{
			ID:             newUUID(),
			OrganisationID: org.ID,
			UserID:         ownerID,
			Role:           string(roleOwner),
			CreatedAt:      formatTime(nowUTC()),
		}).Error
	})
}

func (s *sqlStore) UpdateOrganisation(ctx context.Context, id, slug, name string) (*organisation, error) {
	res := s.orm.WithContext(ctx).
		Model(&organisationRow{}).
		Where("id = ?", id).
		Updates(map[string]any{"slug": slug, "name": name})
	if res.Error != nil {
		return nil, res.Error
	}
	if res.RowsAffected == 0 {
		return nil, errStoreNotFound
	}
	return s.GetOrganisation(ctx, id)
}

func (s *sqlStore) DeleteOrganisation(ctx context.Context, id string) error {
	return s.orm.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := teamcreation.BlockDeletion(tx, teamcreation.Scope{OrganisationID: id}, time.Now()); err != nil {
			return teamDeletionError(err)
		}
		if err := repositoryhook.DeleteOrganisation(tx, id); err != nil {
			return err
		}
		res := tx.Where("id = ?", id).Delete(&organisationRow{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errStoreNotFound
		}
		if err := tx.Exec("DELETE FROM organisation_team_members WHERE team_id IN (SELECT id FROM organisation_teams WHERE organisation_id=?)", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM organisation_team_repositories WHERE team_id IN (SELECT id FROM organisation_teams WHERE organisation_id=?)", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM team_repository_creation_members WHERE project_id IN (SELECT project_id FROM team_repository_creation_policies WHERE organisation_id=?)", id).Error; err != nil {
			return err
		}
		if err := tx.Delete(&teamcreation.Policy{}, "organisation_id=?", id).Error; err != nil {
			return err
		}
		if err := tx.Exec("DELETE FROM organisation_teams WHERE organisation_id=?", id).Error; err != nil {
			return err
		}
		if err := tx.Where("organisation_id=?", id).Delete(&store.OrganisationInvitation{}).Error; err != nil {
			return err
		}
		return nil
	})
}

func (s *sqlStore) ListMembershipsForOrganisation(ctx context.Context, orgID string) ([]membership, error) {
	var rows []membershipRow
	if err := s.orm.WithContext(ctx).
		Model(&membershipRow{}).
		Select("memberships.*, COALESCE(users.username, '') AS username, CASE WHEN users.id IS NOT NULL AND users.suspended=FALSE THEN TRUE ELSE FALSE END AS active").
		Joins("LEFT JOIN users ON users.id = memberships.user_id").
		Where("memberships.organisation_id = ?", orgID).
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
		Where("organisation_id = ? AND user_id = ?", orgID, userID).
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
		ID:             m.ID,
		OrganisationID: m.OrganisationID,
		UserID:         m.UserID,
		Role:           string(m.Role),
		CreatedAt:      formatTime(m.CreatedAt),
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
				if err := tx.Where("inviter_membership_id=?", id).Delete(&store.OrganisationInvitation{}).Error; err != nil {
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
		res := tx.Where("id = ?", id).Delete(&membershipRow{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errStoreNotFound
		}
		if err := tx.Exec("DELETE FROM organisation_team_members WHERE membership_id=?", id).Error; err != nil {
			return err
		}
		return tx.Where("inviter_membership_id=? OR existing_membership_id=?", id, id).Delete(&store.OrganisationInvitation{}).Error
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

func (s *sqlStore) ListProjectsForOrganisation(ctx context.Context, orgID string) ([]project, error) {
	var rows []projectRow
	if err := s.orm.WithContext(ctx).
		Where("organisation_id = ?", orgID).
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
		ID:             p.ID,
		OrganisationID: p.OrganisationID,
		Slug:           p.Slug,
		Name:           p.Name,
		CreatedAt:      formatTime(p.CreatedAt),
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
		if err := teamcreation.BlockDeletion(tx, teamcreation.Scope{OrganisationID: project.OrganisationID, ProjectID: id}, time.Now()); err != nil {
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
		if err := tx.Exec("DELETE FROM organisation_team_repositories WHERE repository_id IN (SELECT id FROM repositories WHERE project_id=?)", id).Error; err != nil {
			return err
		}
		return nil
	})
}

func organisationFromRow(row organisationRow) organisation {
	return organisation{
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
		ID:             row.ID,
		OrganisationID: row.OrganisationID,
		UserID:         row.UserID,
		Username:       row.Username,
		Active:         row.Active,
		Role:           r,
		CreatedAt:      parseTimeValue(row.CreatedAt),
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
		ID:             row.ID,
		OrganisationID: row.OrganisationID,
		Slug:           row.Slug,
		Name:           row.Name,
		CreatedAt:      parseTimeValue(row.CreatedAt),
	}
}
