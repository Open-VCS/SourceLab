package projectapi

import (
	"context"
	"sort"
)

type fakeStore struct {
	orgs        map[string]*organisation
	memberships map[string]*membership
	projects    map[string]*project
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		orgs:        map[string]*organisation{},
		memberships: map[string]*membership{},
		projects:    map[string]*project{},
	}
}

func copyOrganisation(o organisation) *organisation { return &o }
func copyMembership(m membership) *membership       { return &m }
func copyProject(p project) *project                { return &p }

func (f *fakeStore) OrganisationTransaction(_ context.Context, _ string, run func(dataStore) error) error {
	return run(f)
}

func (f *fakeStore) ListOrganisationsForUser(_ context.Context, userID string, ownerOnly bool) ([]organisation, error) {
	var out []organisation
	for _, m := range f.memberships {
		if m.UserID != userID || ownerOnly && m.Role != roleOwner {
			continue
		}
		if org, ok := f.orgs[m.OrganisationID]; ok {
			out = append(out, *org)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

func (f *fakeStore) GetOrganisation(_ context.Context, id string) (*organisation, error) {
	org, ok := f.orgs[id]
	if !ok {
		return nil, errStoreNotFound
	}
	return copyOrganisation(*org), nil
}

func (f *fakeStore) CreateOrganisation(_ context.Context, org organisation, ownerID string) error {
	f.orgs[org.ID] = copyOrganisation(org)
	m := membership{
		ID:             newUUID(),
		OrganisationID: org.ID,
		UserID:         ownerID,
		Role:           roleOwner,
		CreatedAt:      nowUTC(),
	}
	f.memberships[m.ID] = copyMembership(m)
	return nil
}

func (f *fakeStore) UpdateOrganisation(_ context.Context, id, slug, name string) (*organisation, error) {
	org, ok := f.orgs[id]
	if !ok {
		return nil, errStoreNotFound
	}
	org.Slug, org.Name = slug, name
	return copyOrganisation(*org), nil
}

func (f *fakeStore) DeleteOrganisation(_ context.Context, id string) error {
	if _, ok := f.orgs[id]; !ok {
		return errStoreNotFound
	}
	delete(f.orgs, id)
	return nil
}

func (f *fakeStore) ListMembershipsForOrganisation(_ context.Context, orgID string) ([]membership, error) {
	var out []membership
	for _, m := range f.memberships {
		if m.OrganisationID == orgID {
			out = append(out, *m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Role < out[j].Role })
	return out, nil
}

func (f *fakeStore) ListMembershipsForUser(_ context.Context, userID string) ([]membership, error) {
	var out []membership
	for _, m := range f.memberships {
		if m.UserID == userID {
			out = append(out, *m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt.Before(out[j].CreatedAt)
	})
	return out, nil
}

func (f *fakeStore) FindMembershipByOrgAndUser(_ context.Context, orgID, userID string) (*membership, error) {
	for _, m := range f.memberships {
		if m.OrganisationID == orgID && m.UserID == userID {
			return copyMembership(*m), nil
		}
	}
	return nil, errStoreNotFound
}

func (f *fakeStore) FindMembershipByID(_ context.Context, id string) (*membership, error) {
	m, ok := f.memberships[id]
	if !ok {
		return nil, errStoreNotFound
	}
	return copyMembership(*m), nil
}

func (f *fakeStore) FindActiveAccount(_ context.Context, id, username string) (string, string, error) {
	for accountID, name := range map[string]string{userA: "alice", userB: "bob", userC: "charlie"} {
		if (id != "" && accountID == id) || (id == "" && name == username) {
			return accountID, name, nil
		}
	}
	return "", "", errStoreNotFound
}

func (f *fakeStore) CreateMembership(_ context.Context, m membership) error {
	f.memberships[m.ID] = copyMembership(m)
	return nil
}

func (f *fakeStore) UpdateMembershipRole(_ context.Context, id string, r role) (*membership, error) {
	m, ok := f.memberships[id]
	if !ok {
		return nil, errStoreNotFound
	}
	m.Role = r
	return copyMembership(*m), nil
}

func (f *fakeStore) DeleteMembership(_ context.Context, id string) error {
	if _, ok := f.memberships[id]; !ok {
		return errStoreNotFound
	}
	delete(f.memberships, id)
	return nil
}

func (f *fakeStore) GetProject(_ context.Context, id string) (*project, error) {
	p, ok := f.projects[id]
	if !ok {
		return nil, errStoreNotFound
	}
	return copyProject(*p), nil
}

func (f *fakeStore) ListProjectsForOrganisation(_ context.Context, orgID string) ([]project, error) {
	var out []project
	for _, p := range f.projects {
		if p.OrganisationID == orgID {
			out = append(out, *p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Slug < out[j].Slug })
	return out, nil
}

func (f *fakeStore) CreateProject(_ context.Context, p project) error {
	f.projects[p.ID] = copyProject(p)
	return nil
}

func (f *fakeStore) UpdateProject(_ context.Context, id, slug, name string) (*project, error) {
	p, ok := f.projects[id]
	if !ok {
		return nil, errStoreNotFound
	}
	p.Slug, p.Name = slug, name
	return copyProject(*p), nil
}

func (f *fakeStore) DeleteProject(_ context.Context, id string) error {
	if _, ok := f.projects[id]; !ok {
		return errStoreNotFound
	}
	delete(f.projects, id)
	return nil
}
