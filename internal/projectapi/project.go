package projectapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/accountnamespace"
	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/repositoryacl"
	"github.com/Open-VCS/SourceLab/internal/teamcreation"
)

func (s *server) listProjects(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("team_id")
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid team ID"))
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
	projects, err := s.store.ListProjectsForTeamNamespace(r.Context(), orgID)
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
	orgID := r.PathValue("team_id")
	var body createProjectRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid team ID"))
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
	p := project{ID: newUUID(), TeamID: orgID, Slug: body.Slug, Name: body.Name, CreatedAt: nowUTC()}
	err := s.teamNamespaceWrite(ctx, orgID, callerID, permissionManageProject, "insufficient permissions to create projects",
		func(tx dataStore, _ *membership) error { return tx.CreateProject(ctx, p) })
	if writeTeamNamespaceError(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, p.response())
}

func (s *server) getProject(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("team_id")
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
	m, ok := s.callerMembership(w, r, p.TeamID, callerID)
	if !ok {
		return
	}
	if !m.Role.allows(permissionViewRepository) {
		writeError(w, errPermissionDenied("insufficient permissions"))
		return
	}
	if p.TeamID != orgID {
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
	orgID := r.PathValue("team_id")
	projectID := r.PathValue("project_id")
	var body updateProjectRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
		return
	}
	if !validUUID(orgID) || !validUUID(projectID) {
		writeError(w, errInvalidOperation("invalid team or project ID"))
		return
	}
	ctx := r.Context()
	var updated *project
	err := s.teamNamespaceWrite(ctx, orgID, callerID, permissionManageProject, "insufficient permissions to manage projects",
		func(tx dataStore, _ *membership) error {
			if err := checkTeamNamespaceProject(ctx, tx, orgID, projectID); err != nil {
				return err
			}
			var err error
			updated, err = tx.UpdateProject(ctx, projectID, body.Slug, body.Name)
			return err
		})
	if writeTeamNamespaceError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, updated.response())
}

func (s *server) deleteProject(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("team_id")
	projectID := r.PathValue("project_id")
	if !validUUID(orgID) || !validUUID(projectID) {
		writeError(w, errInvalidOperation("invalid team or project ID"))
		return
	}
	ctx := r.Context()
	err := s.teamNamespaceWrite(ctx, orgID, callerID, permissionManageProject, "insufficient permissions to manage projects",
		func(tx dataStore, _ *membership) error {
			if err := checkTeamNamespaceProject(ctx, tx, orgID, projectID); err != nil {
				return err
			}
			return tx.DeleteProject(ctx, projectID)
		})
	if writeTeamNamespaceError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func checkTeamNamespaceProject(ctx context.Context, tx dataStore, orgID, projectID string) error {
	p, err := tx.GetProject(ctx, projectID)
	if errors.Is(err, errStoreNotFound) || err == nil && p.TeamID != orgID {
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

	if s.configuration.ReadOnlyMode() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "This SourceLab instance is read-only."})
		return
	}

	p, _, err := s.createDefaultProject(r.Context(), callerID)
	if err != nil {
		writeInternal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p.response())
}

func (s *server) createDefaultProject(ctx context.Context, callerID string) (project, teamNamespace, error) {
	org := teamNamespace{
		ID:        newUUID(),
		Slug:      accountnamespace.DefaultNamespaceSlug(callerID),
		Name:      "Default TeamNamespace",
		CreatedAt: nowUTC(),
	}
	if err := s.store.CreateTeamNamespace(ctx, org, callerID); err != nil {
		return project{}, teamNamespace{}, err
	}
	p := project{
		ID:        newUUID(),
		TeamID:    org.ID,
		Slug:      "default",
		Name:      "Default Project",
		CreatedAt: nowUTC(),
	}
	if err := s.store.CreateProject(ctx, p); err != nil {
		return project{}, teamNamespace{}, err
	}
	return p, org, nil
}

// userProjects returns the projects across every teamNamespace the caller
// belongs to, ordered by membership creation then project slug.
func (s *server) userProjects(r *http.Request, callerID string) ([]project, error) {
	memberships, err := s.store.ListMembershipsForUser(r.Context(), callerID)
	if err != nil {
		return nil, err
	}
	var all []project
	for _, m := range memberships {
		projects, err := s.store.ListProjectsForTeamNamespace(r.Context(), m.TeamID)
		if err != nil {
			return nil, err
		}
		all = append(all, projects...)
	}
	return all, nil
}

type repositoryDestination struct {
	projectResponse
	TeamName               string `json:"team_name"`
	TeamSlug               string `json:"team_slug"`
	PersonalDefault        bool   `json:"personal_default"`
	DefaultVisibility      string `json:"default_visibility"`
	RequirePrivate         bool   `json:"require_private,omitempty"`
	GoverningAccessGroupID string `json:"governing_access_group_id,omitempty"`
	GoverningTeamName      string `json:"governing_access_group_name,omitempty"`
}

func (s *server) listRepositoryDestinations(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	// First-time destination discovery can provision a personal project.
	// Apply live instance policy before listing or creating destinations.
	if s.configuration.ReadOnlyMode() {
		writeError(w, errPermissionDenied("This SourceLab instance is read-only."))
		return
	}
	if storage, ok := s.store.(*sqlStore); ok {
		allowed, err := instance.CanCreate(ctx, storage.orm, s.configuration, instanceconfig.AllowUserRepositoryCreationKey, callerID)
		if err != nil {
			writeInternal(w, err)
			return
		}
		if !allowed {
			writeError(w, errPermissionDenied("Only instance administrators can create repositories on this instance."))
			return
		}
	}
	memberships, err := s.store.ListMembershipsForUser(ctx, callerID)
	if err != nil {
		writeInternal(w, err)
		return
	}
	out := make([]repositoryDestination, 0)
	hasProjects := false
	defaultOrgSlug := accountnamespace.DefaultNamespaceSlug(callerID)
	instanceDefault := instance.DefaultSettings().DefaultRepositoryVisibility
	if storage, ok := s.store.(*sqlStore); ok {
		if s.configuration == nil {
			instanceDefault = instance.DefaultRepositoryVisibility(ctx, storage.orm)
		} else {
			settings, err := instance.Policy(ctx, storage.orm, s.configuration)
			if err != nil {
				writeInternal(w, err)
				return
			}
			instanceDefault = settings.DefaultRepositoryVisibility
		}
	}
	add := func(p project, org teamNamespace, d teamcreation.Destination, policy teamcreation.RepositoryVisibility) {
		out = append(out, repositoryDestination{projectResponse: p.response(), TeamName: org.Name, TeamSlug: org.Slug, PersonalDefault: org.Slug == defaultOrgSlug && p.Slug == "default",
			GoverningAccessGroupID: d.AccessGroupID, GoverningTeamName: d.AccessGroupName, DefaultVisibility: policy.EffectiveDefault(instanceDefault), RequirePrivate: policy.RequirePrivateRepositories})
	}
	for _, m := range memberships {
		canCreate := repositoryacl.MembershipAllows(string(m.Role), repositoryacl.ManageProject)
		var scoped map[string]teamcreation.Destination
		if sql, ok := s.store.(*sqlStore); ok {
			scoped, err = teamcreation.Destinations(sql.orm.WithContext(ctx), m.TeamID, callerID)
			if err != nil {
				writeInternal(w, err)
				return
			}
		}
		if hasProjects && !canCreate && len(scoped) == 0 {
			continue
		}
		projects, err := s.store.ListProjectsForTeamNamespace(ctx, m.TeamID)
		if err != nil {
			writeInternal(w, err)
			return
		}
		if len(projects) == 0 {
			continue
		}
		hasProjects = true
		var org *teamNamespace
		var visibilityPolicy teamcreation.RepositoryVisibility
		for _, p := range projects {
			d, governed := scoped[p.ID]
			if (governed && !d.Allowed) || (!governed && !canCreate) {
				continue
			}
			if org == nil {
				org, err = s.store.GetTeamNamespace(ctx, m.TeamID)
				if err != nil {
					writeInternal(w, err)
					return
				}
				if storage, ok := s.store.(*sqlStore); ok {
					visibilityPolicy, err = teamcreation.ReadRepositoryVisibility(storage.orm.WithContext(ctx), org.ID)
					if err != nil {
						writeInternal(w, err)
						return
					}
				}
			}
			add(p, *org, d, visibilityPolicy)
		}
	}
	// Preserve the existing first-time setup when no project exists.
	if !hasProjects {
		p, org, err := s.createDefaultProject(ctx, callerID)
		if err != nil {
			writeInternal(w, err)
			return
		}
		add(p, org, teamcreation.Destination{}, teamcreation.RepositoryVisibility{})
	}
	writeJSON(w, http.StatusOK, out)
}
