package projectapi

import (
	"errors"
	"net/http"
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
	m, ok := s.callerMembership(w, r, orgID, callerID)
	if !ok {
		return
	}
	if !m.Role.allows(permissionManageProject) {
		writeError(w, errPermissionDenied("insufficient permissions to create projects"))
		return
	}
	p := project{ID: newUUID(), OrganisationID: orgID, Slug: body.Slug, Name: body.Name, CreatedAt: nowUTC()}
	if err := s.store.CreateProject(r.Context(), p); err != nil {
		writeInternal(w, err)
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
	if !m.Role.allows(permissionManageProject) {
		writeError(w, errPermissionDenied("insufficient permissions to manage projects"))
		return
	}
	if p.OrganisationID != orgID {
		writeError(w, errNotFound("project "+projectID))
		return
	}
	updated, err := s.store.UpdateProject(r.Context(), projectID, body.Slug, body.Name)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("project "+projectID))
		} else {
			writeInternal(w, err)
		}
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
	if !m.Role.allows(permissionManageProject) {
		writeError(w, errPermissionDenied("insufficient permissions to manage projects"))
		return
	}
	if p.OrganisationID != orgID {
		writeError(w, errNotFound("project "+projectID))
		return
	}
	if err := s.store.DeleteProject(r.Context(), projectID); err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("project "+projectID))
		} else {
			writeInternal(w, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

	org := organisation{
		ID:        newUUID(),
		Slug:      "default-" + simpleUUID(callerID),
		Name:      "Default Organisation",
		CreatedAt: nowUTC(),
	}
	if err := s.store.CreateOrganisation(r.Context(), org, callerID); err != nil {
		writeInternal(w, err)
		return
	}
	p := project{
		ID:             newUUID(),
		OrganisationID: org.ID,
		Slug:           "default",
		Name:           "Default Project",
		CreatedAt:      nowUTC(),
	}
	if err := s.store.CreateProject(r.Context(), p); err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p.response())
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
