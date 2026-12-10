package projectapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
)

func (s *server) listProjects(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid organisation ID"))
		return
	}
	m, ok := s.callerMembership(w, r, orgID, callerID)
	if !ok {
		return
	}
	if !m.Role.allows(permissionViewRepository) {
		writeError(w, errPermissionDenied("insufficient permissions"))
		return
	}
	projects, err := s.store.ListProjectsForOrganisation(r.Context(), orgID)
	if err != nil {
		writeInternal(w, err)
		return
	}
	out := make([]projectResponse, 0, len(projects))
	for _, p := range projects {
		out = append(out, p.response())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createProject(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	var body createProjectRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid organisation ID"))
		return
	}
	if !validName(body.Slug) {
		writeError(w, errInvalidOperation("slug must be between 1 and 255 characters"))
		return
	}
	if !validName(body.Name) {
		writeError(w, errInvalidOperation("name must be between 1 and 255 characters"))
		return
	}
	ctx := r.Context()
	p := project{ID: newUUID(), OrganisationID: orgID, Slug: body.Slug, Name: body.Name, CreatedAt: nowUTC()}
	err := s.organisationWrite(ctx, orgID, callerID, permissionManageProject, "insufficient permissions to create projects",
		func(tx dataStore, _ *membership) error { return tx.CreateProject(ctx, p) })
	if writeOrganisationError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, p.response())
}

func (s *server) getProject(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	projectID := r.PathValue("project_id")
	if !validUUID(projectID) {
		writeError(w, errInvalidOperation("invalid project ID"))
		return
	}
	p, err := s.store.GetProject(r.Context(), projectID)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("project "+projectID))
		} else {
			writeInternal(w, err)
		}
		return
	}
	m, ok := s.callerMembership(w, r, p.OrganisationID, callerID)
	if !ok {
		return
	}
	if !m.Role.allows(permissionViewRepository) {
		writeError(w, errPermissionDenied("insufficient permissions"))
		return
	}
	if p.OrganisationID != orgID {
		writeError(w, errNotFound("project "+projectID))
		return
	}
	writeJSON(w, http.StatusOK, p.response())
}

func (s *server) updateProject(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	projectID := r.PathValue("project_id")
	var body updateProjectRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !validUUID(orgID) || !validUUID(projectID) {
		writeError(w, errInvalidOperation("invalid organisation or project ID"))
		return
	}
	ctx := r.Context()
	var updated *project
	err := s.organisationWrite(ctx, orgID, callerID, permissionManageProject, "insufficient permissions to manage projects",
		func(tx dataStore, _ *membership) error {
			if err := checkOrganisationProject(ctx, tx, orgID, projectID); err != nil {
				return err
			}
			var err error
			updated, err = tx.UpdateProject(ctx, projectID, body.Slug, body.Name)
			return err
		})
	if writeOrganisationError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, updated.response())
}

func (s *server) deleteProject(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	projectID := r.PathValue("project_id")
	if !validUUID(orgID) || !validUUID(projectID) {
		writeError(w, errInvalidOperation("invalid organisation or project ID"))
		return
	}
	ctx := r.Context()
	err := s.organisationWrite(ctx, orgID, callerID, permissionManageProject, "insufficient permissions to manage projects",
		func(tx dataStore, _ *membership) error {
			if err := checkOrganisationProject(ctx, tx, orgID, projectID); err != nil {
				return err
			}
			return tx.DeleteProject(ctx, projectID)
		})
	if writeOrganisationError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func checkOrganisationProject(ctx context.Context, tx dataStore, orgID, projectID string) error {
	p, err := tx.GetProject(ctx, projectID)
	if errors.Is(err, errStoreNotFound) || err == nil && p.OrganisationID != orgID {
		return errNotFound("project " + projectID)
	}
	return err
}

func (s *server) listUserProjects(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	projects, err := s.userProjects(r, callerID)
	if err != nil {
		writeInternal(w, err)
		return
	}
	out := make([]projectResponse, 0, len(projects))
	for _, p := range projects {
		out = append(out, p.response())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) getOrCreateDefaultProject(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	projects, err := s.userProjects(r, callerID)
	if err != nil {
		writeInternal(w, err)
		return
	}
	if len(projects) > 0 {
		writeJSON(w, http.StatusOK, projects[0].response())
		return
	}

	p, _, err := s.createDefaultProject(r.Context(), callerID)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p.response())
}

func (s *server) createDefaultProject(ctx context.Context, callerID string) (project, organisation, error) {
	org := organisation{
		ID:        newUUID(),
		Slug:      "default-" + simpleUUID(callerID),
		Name:      "Default Organisation",
		CreatedAt: nowUTC(),
	}
	if err := s.store.CreateOrganisation(ctx, org, callerID); err != nil {
		return project{}, organisation{}, err
	}
	p := project{
		ID:             newUUID(),
		OrganisationID: org.ID,
		Slug:           "default",
		Name:           "Default Project",
		CreatedAt:      nowUTC(),
	}
	if err := s.store.CreateProject(ctx, p); err != nil {
		return project{}, organisation{}, err
	}
	return p, org, nil
}

// userProjects returns the projects across every organisation the caller
// belongs to, ordered by membership creation then project slug.
func (s *server) userProjects(r *http.Request, callerID string) ([]project, error) {
	memberships, err := s.store.ListMembershipsForUser(r.Context(), callerID)
	if err != nil {
		return nil, err
	}
	var all []project
	for _, m := range memberships {
		projects, err := s.store.ListProjectsForOrganisation(r.Context(), m.OrganisationID)
		if err != nil {
			return nil, err
		}
		all = append(all, projects...)
	}
	return all, nil
}

type repositoryDestination struct {
	projectResponse
	OrganisationName  string `json:"organisation_name"`
	OrganisationSlug  string `json:"organisation_slug"`
	PersonalDefault   bool   `json:"personal_default"`
	GoverningTeamID   string `json:"governing_team_id,omitempty"`
	GoverningTeamName string `json:"governing_team_name,omitempty"`
}

func (s *server) listRepositoryDestinations(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	memberships, err := s.store.ListMembershipsForUser(ctx, callerID)
	if err != nil {
		writeInternal(w, err)
		return
	}
	out := make([]repositoryDestination, 0)
	hasProjects := false
	defaultOrgSlug := "default-" + simpleUUID(callerID)
	add := func(p project, org organisation, d teamcreation.Destination) {
		out = append(out, repositoryDestination{projectResponse: p.response(), OrganisationName: org.Name, OrganisationSlug: org.Slug, PersonalDefault: org.Slug == defaultOrgSlug && p.Slug == "default",
			GoverningTeamID: d.TeamID, GoverningTeamName: d.TeamName})
	}
	for _, m := range memberships {
		canCreate := repositoryacl.MembershipAllows(string(m.Role), repositoryacl.ManageProject)
		var scoped map[string]teamcreation.Destination
		if sql, ok := s.store.(*sqlStore); ok {
			scoped, err = teamcreation.Destinations(sql.orm.WithContext(ctx), m.OrganisationID, callerID)
			if err != nil {
				writeInternal(w, err)
				return
			}
		}
		if hasProjects && !canCreate && len(scoped) == 0 {
			continue
		}
		projects, err := s.store.ListProjectsForOrganisation(ctx, m.OrganisationID)
		if err != nil {
			writeInternal(w, err)
			return
		}
		if len(projects) == 0 {
			continue
		}
		hasProjects = true
		var org *organisation
		for _, p := range projects {
			d, governed := scoped[p.ID]
			if (governed && !d.Allowed) || (!governed && !canCreate) {
				continue
			}
			if org == nil {
				org, err = s.store.GetOrganisation(ctx, m.OrganisationID)
				if err != nil {
					writeInternal(w, err)
					return
				}
			}
			add(p, *org, d)
		}
	}
	// Preserve the existing first-time setup when no project exists.
	if !hasProjects {
		p, org, err := s.createDefaultProject(ctx, callerID)
		if err != nil {
			writeInternal(w, err)
			return
		}
		add(p, org, teamcreation.Destination{})
	}
	writeJSON(w, http.StatusOK, out)
}
