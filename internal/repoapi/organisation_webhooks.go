package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func (s *Server) registerOrganisationWebhooks(mux *http.ServeMux) {
	const route = "/api/v1/organisations/{org}/webhooks"
	mux.HandleFunc("GET "+route, s.organisationWebhooks)
	mux.HandleFunc("POST "+route, s.createOrganisationWebhook)
	mux.HandleFunc("DELETE "+route+"/{hook}", func(w http.ResponseWriter, r *http.Request) {
		s.mutateOrganisationWebhook(w, r, "remove")
	})
	mux.HandleFunc("GET "+route+"/{hook}/deliveries", s.organisationWebhookDeliveries)
	mux.HandleFunc("POST "+route+"/{hook}/ping", func(w http.ResponseWriter, r *http.Request) {
		s.mutateOrganisationWebhook(w, r, "ping")
	})
	mux.HandleFunc("POST "+route+"/{hook}/deliveries/{delivery}/retry", func(w http.ResponseWriter, r *http.Request) {
		s.mutateOrganisationWebhook(w, r, "retry")
	})
}

func (s *Server) organisationWebhookUser(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.caller(w, r, true)
	if !ok {
		return "", "", false
	}
	org := r.PathValue("org")
	if !isUUID(org) {
		fail(w, r, 404, "organisation not found")
		return "", "", false
	}
	allowed, err := repositoryhook.OrganisationOwner(s.orm.WithContext(r.Context()), org, actor)
	if err != nil {
		webhookFailure(w, r, err)
		return "", "", false
	}
	if !allowed {
		fail(w, r, 404, "organisation webhook management unavailable")
		return "", "", false
	}
	if s.hooks == nil {
		fail(w, r, 503, "webhook signing key is unavailable")
		return "", "", false
	}
	return actor, org, true
}

func (s *Server) organisationWebhookWrite(ctx context.Context, actor, org string, mutate func(*gorm.DB) error) error {
	return s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// The organisation row is the same fence used by ownership transfer.
		var row struct{ ID string }
		if err := tx.Table("organisations").Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", org).Take(&row).Error; err != nil {
			return err
		}
		allowed, err := repositoryhook.OrganisationOwner(tx, org, actor)
		if err != nil {
			return err
		}
		if !allowed {
			return gorm.ErrRecordNotFound
		}
		return mutate(tx)
	})
}

func organisationWebhookEndpoint(tx *gorm.DB, org, id string) (repositoryhook.Endpoint, error) {
	var hook repositoryhook.Endpoint
	if !isUUID(id) {
		return hook, gorm.ErrRecordNotFound
	}
	err := tx.Where("id=? AND organisation_id=?", id, org).Take(&hook).Error
	return hook, err
}

func (s *Server) organisationWebhooks(w http.ResponseWriter, r *http.Request) {
	_, org, ok := s.organisationWebhookUser(w, r)
	if !ok {
		return
	}
	items, err := s.hooks.OrganisationEndpoints(r.Context(), org)
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "events": []string{repositoryhook.ReleasePublished}})
}

func (s *Server) createOrganisationWebhook(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := s.organisationWebhookUser(w, r)
	if !ok {
		return
	}
	var input struct {
		URL    string   `json:"url"`
		Secret string   `json:"secret"`
		Events []string `json:"events"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, 400, "invalid webhook configuration")
		return
	}
	if _, err := repositoryhook.ValidateURL(input.URL); err != nil {
		fail(w, r, 422, repositoryhook.ErrEndpoint.Error())
		return
	}
	if !repositoryhook.ValidSecret(input.Secret) || (input.Events != nil && (len(input.Events) != 1 || input.Events[0] != repositoryhook.ReleasePublished)) {
		fail(w, r, 422, "supply a signing secret of 32–256 bytes and choose release.published")
		return
	}
	var hook repositoryhook.Endpoint
	err := s.organisationWebhookWrite(r.Context(), actor, org, func(tx *gorm.DB) error {
		var err error
		hook, err = s.hooks.CreateOrganisation(tx, org, actor, input.URL, input.Secret)
		return err
	})
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	writeJSON(w, 201, hook)
}

func (s *Server) organisationWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	_, org, ok := s.organisationWebhookUser(w, r)
	if !ok {
		return
	}
	hook, err := organisationWebhookEndpoint(s.orm.WithContext(r.Context()), org, r.PathValue("hook"))
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	items, err := s.hooks.List(r.Context(), hook.ID)
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	s.hooks.MarkRetryable(r.Context(), hook, items)
	writeJSON(w, 200, map[string]any{"items": items})
}

func (s *Server) mutateOrganisationWebhook(w http.ResponseWriter, r *http.Request, action string) {
	actor, org, ok := s.organisationWebhookUser(w, r)
	if !ok {
		return
	}
	err := s.organisationWebhookWrite(r.Context(), actor, org, func(tx *gorm.DB) error {
		hook, err := organisationWebhookEndpoint(tx, org, r.PathValue("hook"))
		if err != nil {
			return err
		}
		if action == "remove" {
			return s.hooks.Delete(tx, hook)
		}
		active, err := repositoryhook.OrganisationOwner(tx, org, hook.OwnerID)
		if err != nil {
			return err
		}
		if !active {
			return &apiError{409, "webhook paused because the owner who configured it no longer has access; remove it and create a new endpoint"}
		}
		if action == "ping" {
			return s.hooks.Enqueue(tx, repositoryhook.Payload{Event: repositoryhook.Ping, OrganisationID: org}, hook.ID)
		}
		delivery := r.PathValue("delivery")
		if !isUUID(delivery) {
			return gorm.ErrRecordNotFound
		}
		return s.hooks.Retry(r.Context(), tx, hook, delivery)
	})
	switch {
	case errors.Is(err, repositoryhook.ErrRetryUnavailable):
		fail(w, r, 409, repositoryhook.ErrRetryUnavailable.Error())
	case err != nil:
		webhookFailure(w, r, err)
	case action == "remove":
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, http.StatusAccepted, map[string]bool{"queued": true})
	}
}
