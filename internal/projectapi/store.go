package projectapi

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// errStoreNotFound is returned by the store when a lookup or mutation affects no row.
var errStoreNotFound = errors.New("projectapi: not found")

// dataStore is the persistence seam used by the HTTP handlers. Register wires a
// SQL-backed implementation; focused tests inject an in-memory fake.
type dataStore interface {
	ListOrganisationsForUser(ctx context.Context, userID string) ([]organisation, error)
	GetOrganisation(ctx context.Context, id string) (*organisation, error)
	CreateOrganisation(ctx context.Context, org organisation, ownerID string) error
	UpdateOrganisation(ctx context.Context, id, slug, name string) (*organisation, error)
	DeleteOrganisation(ctx context.Context, id string) error

	ListMembershipsForOrganisation(ctx context.Context, orgID string) ([]membership, error)
	ListMembershipsForUser(ctx context.Context, userID string) ([]membership, error)
	FindMembershipByOrgAndUser(ctx context.Context, orgID, userID string) (*membership, error)
	FindMembershipByID(ctx context.Context, id string) (*membership, error)
	CreateMembership(ctx context.Context, m membership) error
	UpdateMembershipRole(ctx context.Context, id string, r role) (*membership, error)
	DeleteMembership(ctx context.Context, id string) error

	GetProject(ctx context.Context, id string) (*project, error)
	ListProjectsForOrganisation(ctx context.Context, orgID string) ([]project, error)
	CreateProject(ctx context.Context, p project) error
	UpdateProject(ctx context.Context, id, slug, name string) (*project, error)
	DeleteProject(ctx context.Context, id string) error
}

type sqlStore struct {
	db *sql.DB
}

func newSQLStore(db *sql.DB) *sqlStore {
	return &sqlStore{db: db}
}

func (s *sqlStore) ListOrganisationsForUser(ctx context.Context, userID string) ([]organisation, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT o.id, o.slug, o.name, o.created_at
		FROM organisations o
		INNER JOIN memberships m ON m.organisation_id = o.id
		WHERE m.user_id = ?
		ORDER BY o.slug ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []organisation
	for rows.Next() {
		org, err := scanOrganisation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, org)
	}
	return out, rows.Err()
}

func (s *sqlStore) GetOrganisation(ctx context.Context, id string) (*organisation, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, slug, name, created_at FROM organisations WHERE id = ?`, id)
	org, err := scanOrganisation(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	return &org, nil
}

func (s *sqlStore) CreateOrganisation(ctx context.Context, org organisation, ownerID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO organisations (id, slug, name, created_at) VALUES (?, ?, ?, ?)`,
		org.ID, org.Slug, org.Name, org.CreatedAt); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO memberships (id, organisation_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		newUUID(), org.ID, ownerID, string(roleOwner), time.Now().UTC()); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *sqlStore) UpdateOrganisation(ctx context.Context, id, slug, name string) (*organisation, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE organisations SET slug = ?, name = ? WHERE id = ?`, slug, name, id)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, errStoreNotFound
	}
	return s.GetOrganisation(ctx, id)
}

func (s *sqlStore) DeleteOrganisation(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM organisations WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errStoreNotFound
	}
	return nil
}

const membershipColumns = `id, organisation_id, user_id, role, created_at`

func (s *sqlStore) ListMembershipsForOrganisation(ctx context.Context, orgID string) ([]membership, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+membershipColumns+` FROM memberships WHERE organisation_id = ? ORDER BY role ASC`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMemberships(rows)
}

func (s *sqlStore) ListMembershipsForUser(ctx context.Context, userID string) ([]membership, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+membershipColumns+` FROM memberships WHERE user_id = ? ORDER BY created_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMemberships(rows)
}

func (s *sqlStore) FindMembershipByOrgAndUser(ctx context.Context, orgID, userID string) (*membership, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+membershipColumns+` FROM memberships WHERE organisation_id = ? AND user_id = ?`,
		orgID, userID)
	m, err := scanMembership(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *sqlStore) FindMembershipByID(ctx context.Context, id string) (*membership, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+membershipColumns+` FROM memberships WHERE id = ?`, id)
	m, err := scanMembership(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *sqlStore) CreateMembership(ctx context.Context, m membership) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO memberships (id, organisation_id, user_id, role, created_at) VALUES (?, ?, ?, ?, ?)`,
		m.ID, m.OrganisationID, m.UserID, string(m.Role), m.CreatedAt)
	return err
}

func (s *sqlStore) UpdateMembershipRole(ctx context.Context, id string, r role) (*membership, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE memberships SET role = ? WHERE id = ?`, string(r), id)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, errStoreNotFound
	}
	return s.FindMembershipByID(ctx, id)
}

func (s *sqlStore) DeleteMembership(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM memberships WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errStoreNotFound
	}
	return nil
}

const projectColumns = `id, organisation_id, slug, name, created_at`

func (s *sqlStore) GetProject(ctx context.Context, id string) (*project, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT `+projectColumns+` FROM projects WHERE id = ?`, id)
	p, err := scanProject(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errStoreNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *sqlStore) ListProjectsForOrganisation(ctx context.Context, orgID string) ([]project, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+projectColumns+` FROM projects WHERE organisation_id = ? ORDER BY slug ASC`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *sqlStore) CreateProject(ctx context.Context, p project) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO projects (id, organisation_id, slug, name, created_at) VALUES (?, ?, ?, ?, ?)`,
		p.ID, p.OrganisationID, p.Slug, p.Name, p.CreatedAt)
	return err
}

func (s *sqlStore) UpdateProject(ctx context.Context, id, slug, name string) (*project, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE projects SET slug = ?, name = ? WHERE id = ?`, slug, name, id)
	if err != nil {
		return nil, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return nil, err
	} else if n == 0 {
		return nil, errStoreNotFound
	}
	return s.GetProject(ctx, id)
}

func (s *sqlStore) DeleteProject(ctx context.Context, id string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return errStoreNotFound
	}
	return nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanOrganisation(s scanner) (organisation, error) {
	var o organisation
	var createdAt any
	if err := s.Scan(&o.ID, &o.Slug, &o.Name, &createdAt); err != nil {
		return o, err
	}
	o.CreatedAt = parseTimeValue(createdAt)
	return o, nil
}

func scanMembership(s scanner) (membership, error) {
	var m membership
	var roleValue string
	var createdAt any
	if err := s.Scan(&m.ID, &m.OrganisationID, &m.UserID, &roleValue, &createdAt); err != nil {
		return m, err
	}
	r, ok := parseRole(roleValue)
	if !ok {
		return m, fmt.Errorf("unknown membership role %q", roleValue)
	}
	m.Role = r
	m.CreatedAt = parseTimeValue(createdAt)
	return m, nil
}

func scanProject(s scanner) (project, error) {
	var p project
	var createdAt any
	if err := s.Scan(&p.ID, &p.OrganisationID, &p.Slug, &p.Name, &createdAt); err != nil {
		return p, err
	}
	p.CreatedAt = parseTimeValue(createdAt)
	return p, nil
}

func scanMemberships(rows *sql.Rows) ([]membership, error) {
	var out []membership
	for rows.Next() {
		m, err := scanMembership(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
