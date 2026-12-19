// Package projectapi ports SourceLab's teamNamespace, membership, and project
// HTTP routes. It preserves the authorization rules, DTO shapes, status codes,
// and {"error": ...} envelope of the Rust server.
package projectapi

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/Open-VCS/SourceLab/internal/instance"
	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"gorm.io/gorm"
)

// Register mounts the teamNamespace, membership, project, and user-project
// routes on mux. userID authenticates a request; a returned error produces a
// 401 response and no handler work is performed.
func Register(mux *http.ServeMux, db *sql.DB, userID func(*http.Request) (string, error), managers ...*instanceconfig.Manager) {
	var manager *instanceconfig.Manager
	if len(managers) != 0 {
		manager = managers[0]
	}
	store := newSQLStore(db)
	s := newServer(store, userID)
	s.configuration = manager
	s.register(mux)
	teamAPI{server: s, db: store.orm, configuration: manager}.register(mux)
	invitationAPI{server: s, store: store}.register(mux)
	teamProfileAPI{server: s, db: store.orm}.register(mux)
	teamRepositoryQuotaAPI{server: s, db: store.orm}.register(mux)
	mergeGovernanceAPI{server: s, db: store.orm, config: manager}.register(mux)
	teamIssueDefaultsAPI{server: s, db: store.orm}.register(mux)
	teamVisibilityDefaultsAPI{server: s, db: store.orm}.register(mux)
	teamPauseAPI{server: s, db: store.orm}.register(mux.HandleFunc)
}

type server struct {
	configuration *instanceconfig.Manager
	store         dataStore
	userID        func(*http.Request) (string, error)
}

func newServer(store dataStore, userID func(*http.Request) (string, error)) *server {
	return &server{store: store, userID: userID}
}

func (s *server) register(mux *http.ServeMux) {
	if storage, ok := s.store.(*sqlStore); ok {
		projectTeamPolicyAPI{server: s, db: storage.orm}.register(mux)
	}
	mux.HandleFunc("GET /api/v1/teams", s.listTeamNamespaces)
	mux.HandleFunc("POST /api/v1/teams", s.createTeamNamespace)
	mux.HandleFunc("GET /api/v1/teams/{team_id}", s.getTeamNamespace)
	mux.HandleFunc("PUT /api/v1/teams/{team_id}", s.updateTeamNamespace)
	mux.HandleFunc("DELETE /api/v1/teams/{team_id}", s.deleteTeamNamespace)
	mux.HandleFunc("POST /api/v1/teams/{team_id}/ownership-transfer", s.transferOwnership)

	mux.HandleFunc("GET /api/v1/teams/{team_id}/members", s.listMemberships)
	mux.HandleFunc("POST /api/v1/teams/{team_id}/members", s.addMembership)
	mux.HandleFunc("PUT /api/v1/teams/{team_id}/members/{membership_id}", s.updateMembershipRole)
	mux.HandleFunc("DELETE /api/v1/teams/{team_id}/members/{membership_id}", s.removeMembership)

	mux.HandleFunc("GET /api/v1/teams/{team_id}/projects", s.listProjects)
	mux.HandleFunc("POST /api/v1/teams/{team_id}/projects", s.createProject)
	mux.HandleFunc("GET /api/v1/teams/{team_id}/projects/{project_id}", s.getProject)
	mux.HandleFunc("PUT /api/v1/teams/{team_id}/projects/{project_id}", s.updateProject)
	mux.HandleFunc("DELETE /api/v1/teams/{team_id}/projects/{project_id}", s.deleteProject)

	mux.HandleFunc("GET /api/v1/user/projects", s.listUserProjects)
	mux.HandleFunc("GET /api/v1/user/repository-destinations", s.listRepositoryDestinations)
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

// callerMembership resolves the caller's membership in an teamNamespace. It
// writes a 403 when the caller is not a member and a 500 for storage failures.
func (s *server) callerMembership(w http.ResponseWriter, r *http.Request, orgID, callerID string) (*membership, bool) {
	m, err := s.store.FindMembershipByOrgAndUser(r.Context(), orgID, callerID)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errPermissionDenied("not a member of this team"))
		} else {
			writeInternal(w, err)
		}
		return nil, false
	}
	return m, true
}

func (s *server) listTeamNamespaces(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgs, err := s.store.ListTeamNamespacesForUser(r.Context(), callerID, r.URL.Query().Get("ownership") == "owned")
	if err != nil {
		writeInternal(w, err)
		return
	}
	out := make([]teamNamespaceResponse, 0, len(orgs))
	for _, org := range orgs {
		out = append(out, org.response())
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) createTeamNamespace(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	var body createTeamNamespaceRequest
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
	org := teamNamespace{ID: newUUID(), Slug: body.Slug, Name: body.Name, CreatedAt: nowUTC()}
	if sqlStore, ok := s.store.(*sqlStore); ok {
		allowed, err := instance.CanCreate(r.Context(), sqlStore.orm, s.configuration, instanceconfig.AllowUserTeamCreationKey, callerID)
		if err != nil {
			writeInternal(w, err)
			return
		}
		if !allowed {
			writeError(w, errPermissionDenied("Creating a team is restricted by instance policy."))
			return
		}
	}
	if err := s.store.CreateTeamNamespace(r.Context(), org, callerID); err != nil {
		if errors.Is(err, gorm.ErrDuplicatedKey) {
			writeError(w, errConflict("team slug is already in use"))
		} else {
			writeInternal(w, err)
		}
		return
	}
	writeJSON(w, http.StatusCreated, org.response())
}

func (s *server) getTeamNamespace(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("team_id")
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid team ID"))
		return
	}
	org, err := s.store.GetTeamNamespace(r.Context(), orgID)
	if err != nil {
		if errors.Is(err, errStoreNotFound) {
			writeError(w, errNotFound("team "+orgID))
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

func (s *server) updateTeamNamespace(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("team_id")
	var body updateTeamNamespaceRequest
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
	var org *teamNamespace
	err := s.teamNamespaceWrite(r.Context(), orgID, callerID, permissionManageTeamNamespace, "insufficient permissions to manage team",
		func(tx dataStore, _ *membership) error {
			var err error
			org, err = tx.UpdateTeamNamespace(r.Context(), orgID, body.Slug, body.Name)
			if errors.Is(err, errStoreNotFound) {
				return errNotFound("team " + orgID)
			}
			if errors.Is(err, gorm.ErrDuplicatedKey) {
				return errConflict("team slug is already in use")
			}
			return err
		})
	if writeTeamNamespaceError(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, org.response())
}

func (s *server) deleteTeamNamespace(w http.ResponseWriter, r *http.Request) {
	callerID, ok := s.caller(w, r)
	if !ok {
		return
	}
	orgID := r.PathValue("team_id")
	if !validUUID(orgID) {
		writeError(w, errInvalidOperation("invalid team ID"))
		return
	}
	err := s.teamNamespaceWrite(r.Context(), orgID, callerID, permissionManageTeamNamespace, "insufficient permissions to delete team",
		func(tx dataStore, _ *membership) error {
			err := tx.DeleteTeamNamespace(r.Context(), orgID)
			if errors.Is(err, errStoreNotFound) {
				return errNotFound("team " + orgID)
			}
			return err
		})
	if writeTeamNamespaceError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// teamNamespaceWrite couples current authority with the mutation. In particular,
// an old ownership view cannot race a transfer, member deletion, or demotion.
func (s *server) teamNamespaceWrite(ctx context.Context, orgID, actor string, allowed permission, denied string, run func(dataStore, *membership) error) error {
	return s.store.TeamNamespaceTransaction(ctx, orgID, func(tx dataStore) error {
		member, err := tx.FindMembershipByOrgAndUser(ctx, orgID, actor)
		if errors.Is(err, errStoreNotFound) {
			return errPermissionDenied("not a member of this team")
		}
		if err != nil {
			return err
		}
		if !member.Role.allows(allowed) {
			return errPermissionDenied(denied)
		}
		_, username, err := tx.FindActiveAccount(ctx, actor, "")
		if err != nil {
			if errors.Is(err, errStoreNotFound) {
				return errPermissionDenied(denied)
			}
			return err
		}
		if _, err := tx.GetTeamNamespace(ctx, orgID); err != nil {
			if errors.Is(err, errStoreNotFound) {
				return errNotFound("team")
			}
			return err
		}
		member.Username = username
		return run(tx, member)
	})
}

func writeTeamNamespaceError(w http.ResponseWriter, err error) bool {
	var expected *apiError
	if err == nil {
		return false
	}
	if errors.As(err, &expected) {
		writeError(w, expected)
	} else {
		log.Printf("sourcelab: team mutation failed: %v", err)
		writeError(w, errInternal("could not update the team"))
	}
	return true
}

func nowUTC() time.Time {
	return time.Now().UTC()
}
