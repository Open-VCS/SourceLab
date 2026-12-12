package repoapi

import (
	"net/http"

	"github.com/Open-VCS/VersionLab/internal/workfeed"
)

func (s *Server) repositoryWatch(w http.ResponseWriter, r *http.Request) {
	user, repo, ok := s.workbenchRepo(w, r)
	if !ok {
		return
	}
	if r.Method != http.MethodGet && user == "" {
		fail(w, r, http.StatusUnauthorized, "authentication required")
		return
	}
	if repo.ProvisioningState != "active" {
		fail(w, r, http.StatusConflict, "Repository provisioning is not complete.")
		return
	}
	if r.Method != http.MethodGet {
		if err := workfeed.SetRepositoryWatch(r.Context(), s.orm, repo.ID, user, r.Method == http.MethodPut); err != nil {
			fail(w, r, http.StatusInternalServerError, "Unable to update repository watch.")
			return
		}
	}
	status, err := workfeed.ReadWatchStatus(r.Context(), s.orm, repo.ID, user)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "Unable to load repository watch.")
		return
	}
	writeJSON(w, http.StatusOK, status)
}
