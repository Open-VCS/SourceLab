package repoapi

import (
	"errors"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/ociregistry"
)

func (s *Server) inspectRegistryManifest(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	metadata, err := s.registryIssuer.InspectManifest(r.Context(), actor, repo.ID, query.Get("image"), query.Get("reference"))
	switch {
	case errors.Is(err, ociregistry.ErrManifestInput):
		fail(w, r, http.StatusUnprocessableEntity, "enter an image name and a valid tag or manifest digest")
	case errors.Is(err, ociregistry.ErrManifestAbsent):
		fail(w, r, http.StatusNotFound, "the registry does not have that image reference")
	case errors.Is(err, ociregistry.ErrCredentialDenied):
		fail(w, r, http.StatusForbidden, "the repository is not available for registry inspection")
	case err != nil:
		fail(w, r, http.StatusBadGateway, "could not read manifest metadata from the configured registry")
	default:
		writeJSON(w, http.StatusOK, metadata)
	}
}
