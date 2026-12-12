package adminapi

import (
	"errors"
	"log"
	"net/http"

	"github.com/Open-VCS/VersionLab/internal/plugincatalog"
	"github.com/Open-VCS/VersionLab/internal/pluginfetch"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var errPreviewImportForbidden = errors.New("administrator access required")

func (s *server) importRemotePreviewPackage(w http.ResponseWriter, r *http.Request) {
	s.fetchAndImportPreviewPackage(w, r, pluginfetch.FetchPublic)
}

func (s *server) fetchAndImportPreviewPackage(w http.ResponseWriter, r *http.Request, fetch pluginfetch.Fetcher) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var input struct {
		URL         string `json:"url"`
		Fingerprint string `json:"publisher_fingerprint"`
	}
	if !decodePreviewCatalog(w, r, &input) {
		return
	}
	u, err := pluginfetch.ValidateURL(input.URL)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, pluginfetch.ErrURL.Error())
		return
	}
	ctx := r.Context()
	catalog := plugincatalog.New(s.orm)
	if err := catalog.RequireTrustedPublisher(ctx, input.Fingerprint); err != nil {
		previewCatalogError(w, err)
		return
	}
	envelope, err := fetch(ctx, u)
	switch {
	case errors.Is(err, pluginfetch.ErrURL):
		writeError(w, http.StatusUnprocessableEntity, pluginfetch.ErrURL.Error())
		return
	case errors.Is(err, pluginfetch.ErrBusy):
		w.Header().Set("Retry-After", "2")
		writeError(w, http.StatusServiceUnavailable, pluginfetch.ErrBusy.Error())
		return
	case errors.Is(err, pluginfetch.ErrFetch):
		writeError(w, http.StatusBadGateway, pluginfetch.ErrFetch.Error())
		return
	case err != nil:
		previewCatalogError(w, err)
		return
	}

	// The request may have spent several seconds in DNS or receiving bytes.
	// Re-read its current session and check the role inside catalog admission.
	current, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if current != actor {
		writeError(w, http.StatusForbidden, errPreviewImportForbidden.Error())
		return
	}
	err = catalog.ImportForPublisher(ctx, envelope, input.Fingerprint, func(tx *gorm.DB) error {
		var account adminUserRow
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id, is_admin, suspended").Where("id=?", actor).Take(&account).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && (!account.IsAdmin || account.Suspended) {
			return errPreviewImportForbidden
		}
		return err
	})
	if errors.Is(err, plugincatalog.ErrUnexpectedPublisher) {
		writeError(w, http.StatusUnprocessableEntity, "the signed package does not match the selected publisher")
		return
	}
	if errors.Is(err, errPreviewImportForbidden) {
		writeError(w, http.StatusForbidden, errPreviewImportForbidden.Error())
		return
	}
	if err != nil {
		previewCatalogError(w, err)
		return
	}
	// Do not record a user-provided destination or raw signed material.
	log.Printf("versionlab: preview_catalog actor=%s action=import_package_url", actor)
	w.WriteHeader(http.StatusNoContent)
}
