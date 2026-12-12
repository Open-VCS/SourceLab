package authapi

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/Open-VCS/VersionLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const WebPolicyPath = "/api/v1/auth/terms"

func (s *server) registerWebPolicy(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/auth/terms", s.readWebPolicy)
	mux.HandleFunc("POST /api/v1/auth/terms", s.acceptWebPolicy)
}

// HasWebPolicyAcceptance checks an exact revision for one validated session user.
func HasWebPolicyAcceptance(ctx context.Context, db *gorm.DB, user, revision string) (bool, error) {
	var row store.WebPolicyAcceptance
	err := db.WithContext(ctx).Select("accepted_at").Where("user_id=? AND revision=?", user, revision).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return false, nil
	}
	return err == nil, err
}

func (s *server) readWebPolicy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	published := s.instanceManager.WebPolicy()
	full := r.URL.Query().Get("status") != "1"
	out := struct {
		Required bool   `json:"required"`
		Revision string `json:"revision"`
		Markdown string `json:"markdown"`
		SignedIn bool   `json:"signed_in"`
		Accepted bool   `json:"accepted"`
	}{Required: published.Required, Revision: published.Revision}
	if full {
		out.Markdown = published.Markdown
	}
	if sess, err := s.authenticatedSession(r); err == nil {
		out.SignedIn = true
		if published.Required {
			out.Accepted, err = HasWebPolicyAcceptance(r.Context(), s.sessionStore(r.Context()), sess.userID, published.Revision)
			if err != nil {
				WriteError(w, newError(http.StatusServiceUnavailable, "Could not read policy acceptance. Please try again."))
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) acceptWebPolicy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	user, err := s.userID(r)
	if err != nil {
		WriteError(w, err)
		return
	}
	var input struct {
		Revision string `json:"revision"`
		Accepted bool   `json:"accepted"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&input); err != nil || dec.Decode(new(any)) != io.EOF || !input.Accepted || len(input.Revision) != 64 {
		WriteError(w, newError(http.StatusBadRequest, "Explicitly accept the displayed policy version."))
		return
	}
	if _, err := hex.DecodeString(input.Revision); err != nil {
		WriteError(w, newError(http.StatusBadRequest, "Invalid policy version."))
		return
	}
	current := s.instanceManager.WebPolicy()
	if !current.Required || current.Revision != input.Revision {
		WriteError(w, newError(http.StatusConflict, "The policy changed. Read the current document before accepting."))
		return
	}
	row := store.WebPolicyAcceptance{UserID: user, Revision: current.Revision, AcceptedAt: time.Now().UTC().Unix()}
	if err := s.sessionStore(r.Context()).Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
		WriteError(w, newError(http.StatusServiceUnavailable, "Could not save policy acceptance. Please try again."))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
