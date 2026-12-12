package adminapi

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"

	"github.com/Open-VCS/VersionLab/internal/plugincatalog"
)

func (s *server) registerPreviewCatalog(mux *http.ServeMux) {
	const root = "/api/v1/admin/preview-catalog"
	mux.HandleFunc("GET "+root, s.listPreviewCatalog)
	mux.HandleFunc("POST "+root+"/publishers", s.trustPreviewPublisher)
	mux.HandleFunc("DELETE "+root+"/publishers/{fingerprint}", s.revokePreviewPublisher)
	mux.HandleFunc("DELETE "+root+"/publishers/{fingerprint}/record", s.forgetPreviewPublisher)
	mux.HandleFunc("POST "+root+"/packages", s.importPreviewPackage)
	mux.HandleFunc("POST /api/v1/admin/preview-catalog/packages/import-url", s.importRemotePreviewPackage)
	mux.HandleFunc("PATCH "+root+"/packages/{id}", s.changePreviewPackage)
	mux.HandleFunc("POST "+root+"/packages/{id}/switch-version", s.switchPreviewPackageVersion)
}

func decodePreviewCatalog(w http.ResponseWriter, r *http.Request, body any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, plugincatalog.MaxEnvelope))
	dec.DisallowUnknownFields()
	if dec.Decode(body) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid or oversized preview catalog request")
		return false
	}
	return true
}

func previewCatalogError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, plugincatalog.ErrInvalid):
		writeError(w, http.StatusUnprocessableEntity, "invalid plugin manifest, signature, publisher or action")
	case errors.Is(err, plugincatalog.ErrUntrusted):
		writeError(w, http.StatusForbidden, "the publisher key must be trusted explicitly")
	case errors.Is(err, plugincatalog.ErrConflict):
		writeError(w, http.StatusConflict, "conflicts with a package version, installation state or active filename extension")
	case errors.Is(err, plugincatalog.ErrCapacity):
		writeError(w, http.StatusConflict, "the preview catalog is full")
	case errors.Is(err, plugincatalog.ErrMissing):
		writeError(w, http.StatusNotFound, "plugin package or publisher not found")
	default:
		writeError(w, http.StatusServiceUnavailable, "the preview catalog is temporarily unavailable")
	}
}

func (s *server) listPreviewCatalog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := s.requireAdmin(w, r); !ok {
		return
	}
	result, err := plugincatalog.New(s.orm).List(r.Context())
	if err != nil {
		previewCatalogError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *server) trustPreviewPublisher(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var body struct {
		PublicKey string `json:"public_key"`
		Name      string `json:"name"`
	}
	if !decodePreviewCatalog(w, r, &body) {
		return
	}
	if err := plugincatalog.New(s.orm).Trust(r.Context(), body.PublicKey, body.Name); err != nil {
		previewCatalogError(w, err)
		return
	}
	log.Printf("versionlab: preview_catalog actor=%s action=trust_publisher", actor)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) revokePreviewPublisher(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := plugincatalog.New(s.orm).Revoke(r.Context(), r.PathValue("fingerprint")); err != nil {
		previewCatalogError(w, err)
		return
	}
	log.Printf("versionlab: preview_catalog actor=%s action=revoke_publisher", actor)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) forgetPreviewPublisher(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	if err := plugincatalog.New(s.orm).ForgetPublisher(r.Context(), r.PathValue("fingerprint")); err != nil {
		previewCatalogError(w, err)
		return
	}
	log.Printf("versionlab: preview_catalog actor=%s action=forget_publisher", actor)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) importPreviewPackage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var input plugincatalog.Envelope
	if !decodePreviewCatalog(w, r, &input) {
		return
	}
	if err := plugincatalog.New(s.orm).Import(r.Context(), input); err != nil {
		previewCatalogError(w, err)
		return
	}
	log.Printf("versionlab: preview_catalog actor=%s action=import_package", actor)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) changePreviewPackage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var body struct {
		Action string `json:"action"`
	}
	if !decodePreviewCatalog(w, r, &body) {
		return
	}
	if err := plugincatalog.New(s.orm).Apply(r.Context(), r.PathValue("id"), body.Action); err != nil {
		previewCatalogError(w, err)
		return
	}
	log.Printf("versionlab: preview_catalog actor=%s action=%s", actor, body.Action)
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) switchPreviewPackageVersion(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.requireAdmin(w, r)
	if !ok {
		return
	}
	var review plugincatalog.VersionReview
	if !decodePreviewCatalog(w, r, &review) {
		return
	}
	id := r.PathValue("id")
	if err := plugincatalog.New(s.orm).SwitchVersion(r.Context(), id, review); err != nil {
		previewCatalogError(w, err)
		return
	}
	log.Printf("versionlab: preview_catalog actor=%s action=switch_version from=%s to=%s", actor, review.CurrentID, id)
	w.WriteHeader(http.StatusNoContent)
}
