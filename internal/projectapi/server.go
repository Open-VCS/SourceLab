// Package projectapi ports SourceLab's organisation, membership, and project
// HTTP routes. It preserves the authorization rules, DTO shapes, status codes,
// and {"error": ...} envelope of the Rust server.
package projectapi

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"gorm.io/gorm"
)

// Register mounts the organisation, membership, project, and user-project
// routes on mux. userID authenticates a request; a returned error produces a
// 401 response and no handler work is performed.
func Register(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error)) {
	store := newSQLStore(db)
	s := newServer(store, userID)
	s.register(mux)
	teamAPI{server: s, db: store.orm}.register(mux)
}

type server struct {
	store  dataStore
	userID func(*http.Request) (string, error)
}

func newServer(store dataStore, userID func(*http.Request) (string, error)) *server {
	return &server{store: store, userID: userID}
}

func (s *server) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/organisations", s.listOrganisations)
	mux.HandleFunc("POST /api/v1/organisations", s.createOrganisation)
	mux.HandleFunc("GET /api/v1/organisations/{org_id}", s.getOrganisation)
	mux.HandleFunc("PUT /api/v1/organisations/{org_id}", s.updateOrganisation)
	mux.HandleFunc("DELETE /api/v1/organisations/{org_id}", s.deleteOrganisation)

	mux.HandleFunc("GET /api/v1/organisations/{org_id}/members", s.listMemberships)
	mux.HandleFunc("POST /api/v1/organisations/{org_id}/members", s.addMembership)
	mux.HandleFunc("PUT /api/v1/organisations/{org_id}/members/{membership_id}", s.updateMembershipRole)
	mux.HandleFunc("DELETE /api/v1/organisations/{org_id}/members/{membership_id}", s.removeMembership)

	mux.HandleFunc("GET /api/v1/organisations/{org_id}/projects", s.listProjects)
	mux.HandleFunc("POST /api/v1/organisations/{org_id}/projects", s.createProject)
	mux.HandleFunc("GET /api/v1/organisations/{org_id}/projects/{project_id}", s.getProject)
	mux.HandleFunc("PUT /api/v1/organisations/{org_id}/projects/{project_id}", s.updateProject)
	mux.HandleFunc("DELETE /api/v1/organisations/{org_id}/projects/{project_id}", s.deleteProject)

	mux.HandleFunc("GET /api/v1/user/projects", s.listUserProjects)
	mux.HandleFunc("GET /api/v1/user/default-project", s.getOrCreateDefaultProject)
}

// caller resolves the authenticated user. It writes a 401 when no valid session
// is available.
func (s *server) caller(w http.ResponseWriter, r *http.Request) (string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	userID, err := s.userID(r)
	if err != nil || userID == "" {
		writeError(w, errAuthenticationRequired())
		return "", false
	}
	return userID, true
}

// callerMembership resolves the caller's membership in an organisation. It
// writes a 403 when the caller is not a member and a 500 for storage failures.
func (s *server) callerMembership(w http.ResponseWriter, r *http.Request, orgID, callerID string) (*membership, bool) {
	m, err := s.store.FindMembershipByOrgAndUser(r.Context(), orgID, callerID)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errPermissionDenied("not a member of this organisation"))
		} else {
			writeInternal(w, err)
		}
		return nil, false
	}
	return m, true
}

func (s *server) listOrganisations(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgs, err := s.store.ListOrganisationsForUser(r.Context(), callerID, r.URL.Query().Get("ownership") == "owned")
	if err != nil {
		writeInternal(w, err)
		return
	}
	out := make([]organisationResponse, 0, len(orgs))
	for _, org := range orgs {
		out = append(out, org.response())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createOrganisation(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	var body createOrganisationRequest
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, err)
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
	org := organisation{ID: newUUID(), Slug: body.Slug, Name: body.Name, CreatedAt: nowUTC()}
	if err := s.store.CreateOrganisation(r.Context(), org, callerID); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			writeError(w, errConflict("organisation slug is already in use"))
		} else {
			writeInternal(w, err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, org.response())
}

func (s *server) getOrganisation(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid organisation ID"))
		return
	}
	org, err := s.store.GetOrganisation(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("organisation "+orgID))
		} else {
			writeInternal(w, err)
		}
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
	writeJSON(w, http.StatusOK, org.response())
}

func (s *server) updateOrganisation(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("org_id")
	var body updateOrganisationRequest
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
	if !m.Role.allows(permissionManageOrganisation) {
		writeError(w, errPermissionDenied("insufficient permissions to manage organisation"))
		return
	}
	org, err := s.store.UpdateOrganisation(r.Context(), orgID, body.Slug, body.Name)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("organisation "+orgID))
		} else {
			writeInternal(w, err)
		}
		return
	}
	writeJSON(w, http.StatusOK, org.response())
}

func (s *server) deleteOrganisation(w http.ResponseWriter, r *http.Request) {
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
	if !m.Role.allows(permissionManageOrganisation) {
		writeError(w, errPermissionDenied("insufficient permissions to delete organisation"))
		return
	}
	if err := s.store.DeleteOrganisation(r.Context(), orgID); err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("organisation "+orgID))
		} else {
			writeInternal(w, err)
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func nowUTC() time.Time {
	return time.Now().UTC()
}
