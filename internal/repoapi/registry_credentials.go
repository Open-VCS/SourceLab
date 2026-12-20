package repoapi

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/Open-VCS/SourceLab/internal/ociregistry"
	"github.com/Open-VCS/SourceLab/internal/paginate"
)

func (s *Server) registerRegistryCredentials(mux *http.ServeMux) {
	if s.registryIssuer == nil {
		return
	}
	const path = "/api/v1/repos/{repo_id}/registry-credentials"
	mux.HandleFunc("GET /api/v1/repos/{repo_id}/registry-manifest", s.inspectRegistryManifest)
	mux.HandleFunc("GET "+path, s.listRegistryCredentials)
	mux.HandleFunc("POST "+path, s.createRegistryCredential)
	mux.HandleFunc("DELETE "+path+"/{credential_id}", s.revokeRegistryCredential)
}

func (s *Server) listRegistryCredentials(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	const limit, maxOffset = 50, 10000
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		var err error
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > maxOffset {
			fail(w, r, http.StatusBadRequest, "invalid credential page offset")
			return
		}
	}
	items, err := ociregistry.ListCredentials(r.Context(), s.orm, repo.ID, limit+1, offset)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not list registry credentials")
		return
	}
	items, next := paginate.Trim(items, offset, limit, maxOffset)
	writeJSON(w, http.StatusOK, struct {
		Items      []ociregistry.CredentialInfo `json:"items"`
		NextOffset *int                         `json:"next_offset"`
		Origin     string                       `json:"origin"`
		Namespace  string                       `json:"namespace"`
		CanPush    bool                         `json:"can_push"`
		MaxDays    int                          `json:"max_expiry_days"`
	}{items, next, s.registryIssuer.Origin(), "r/" + repo.ID + "/", !repo.Archived, ociregistry.MaxCredentialDays})
}

func (s *Server) createRegistryCredential(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var request ociregistry.NewCredential
	if err := decodeJSON(r, &request); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid registry credential request")
		return
	}
	ctx := r.Context()
	var output ociregistry.IssuedCredential
	err := s.auditMutation(ctx, actor, repo.ID, "create_registry_credential", func(tx *Server) error {
		var err error
		output, err = ociregistry.CreateCredential(ctx, tx.orm, repo.ID, actor, request, time.Now())
		return err
	})
	switch {
	case errors.Is(err, ociregistry.ErrCredentialInput):
		fail(w, r, http.StatusUnprocessableEntity, "enter a name of up to 100 characters and an expiry of 1 to 30 days")
	case errors.Is(err, ociregistry.ErrCredentialDenied):
		fail(w, r, http.StatusConflict, "the current repository state does not allow these registry permissions")
	case err != nil:
		writeRegistryCredentialError(w, r, err)
	default:
		writeJSON(w, http.StatusCreated, output)
	}
}

func (s *Server) revokeRegistryCredential(w http.ResponseWriter, r *http.Request) {
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("credential_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "credential not found")
		return
	}
	ctx := r.Context()
	err := s.auditMutation(ctx, actor, repo.ID, "revoke_registry_credential", func(tx *Server) error {
		found, err := ociregistry.RevokeCredential(ctx, tx.orm, repo.ID, id, time.Now())
		if err == nil && !found {
			return &apiError{http.StatusNotFound, "active registry credential not found"}
		}
		return err
	})
	if err != nil {
		writeRegistryCredentialError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeRegistryCredentialError(w http.ResponseWriter, r *http.Request, err error) {
	var problem *apiError
	if errors.As(err, &problem) {
		fail(w, r, problem.status, problem.message)
		return
	}
	fail(w, r, http.StatusInternalServerError, "could not change registry credential")
}
