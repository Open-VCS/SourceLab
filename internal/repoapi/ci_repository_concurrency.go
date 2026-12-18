package repoapi

import (
	"errors"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/cijob"
	"gorm.io/gorm"
)

func (s *Server) registerCIRepositoryConcurrency(mux *http.ServeMux) {
	const path = "/api/v1/repos/{repo_id}/ci-concurrency"
	mux.HandleFunc("GET "+path, s.readCIRepositoryConcurrency)
	mux.HandleFunc("PUT "+path, s.saveCIRepositoryConcurrency)
}

func (s *Server) readCIRepositoryConcurrency(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "an active managed Lore repository is required")
		return
	}
	var row cijob.RepositoryConcurrency
	err := statusDB(s.orm, r.Context()).Where("repository_id=?", repo.ID).Take(&row).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		statusMutationError(w, r, err, "could not read repository CI concurrency")
		return
	}
	writeJSON(w, http.StatusOK, row)
}

func (s *Server) saveCIRepositoryConcurrency(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) {
		fail(w, r, http.StatusConflict, "an active managed Lore repository is required")
		return
	}
	var body struct {
		MaxActive         *int `json:"max_active"`
		ExpectedMaxActive *int `json:"expected_max_active"`
	}
	if !decodeStatusRequest(w, r, &body) {
		return
	}
	if body.MaxActive == nil || *body.MaxActive < 0 || *body.MaxActive > cijob.MaxRepositoryCILimit {
		fail(w, r, http.StatusUnprocessableEntity, "choose 0 (no repository limit) or a maximum of 1 to 64 active jobs")
		return
	}
	if body.ExpectedMaxActive != nil && (*body.ExpectedMaxActive < 0 || *body.ExpectedMaxActive > cijob.MaxRepositoryCILimit) {
		fail(w, r, http.StatusUnprocessableEntity, "expected_max_active must be the previously read limit from 0 to 64")
		return
	}
	var row cijob.RepositoryConcurrency
	err := s.auditMutation(r.Context(), actor, repo.ID, "save_ci_repository_concurrency", func(tx *Server) error {
		if err := s.ciPoolScope(r.Context(), tx.orm, repo.ID, *repo.LoreRepositoryID, actor, false); err != nil {
			return ciPoolAdminError(err)
		}
		var err error
		row, err = cijob.LockRepositoryConcurrency(tx.orm, repo.ID)
		if err != nil {
			return err
		}
		if body.ExpectedMaxActive != nil && row.MaxActive != *body.ExpectedMaxActive {
			return &apiError{http.StatusConflict, "The CI concurrency limit changed since you loaded it. Reload the current limit before saving."}
		}
		if row.MaxActive == *body.MaxActive {
			return errAuditNoChange
		}
		row.MaxActive = *body.MaxActive
		return tx.orm.Model(&row).Update("max_active", row.MaxActive).Error
	}, cijob.RepositoryAdmissionOptions(s.orm, true)...)
	if err != nil {
		statusMutationError(w, r, err, "could not save repository CI concurrency")
		return
	}
	writeJSON(w, http.StatusOK, row)
}
