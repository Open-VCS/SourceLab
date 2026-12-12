package repoapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func (s *Server) registerTeamNamespaceWebhooks(mux *http.ServeMux) {
	const route = "/api/v1/teams/{org}/webhooks"
	mux.HandleFunc("GET "+route, s.teamNamespaceWebhooks)
	mux.HandleFunc("POST "+route, s.createTeamNamespaceWebhook)
	mux.HandleFunc("DELETE "+route+"/{hook}", func(w http.ResponseWriter, r *http.Request) {
		s.mutateTeamNamespaceWebhook(w, r, "remove")
	})
	mux.HandleFunc("GET "+route+"/{hook}/deliveries", s.teamNamespaceWebhookDeliveries)
	mux.HandleFunc("POST "+route+"/{hook}/ping", func(w http.ResponseWriter, r *http.Request) {
		s.mutateTeamNamespaceWebhook(w, r, "ping")
	})
	mux.HandleFunc("POST "+route+"/{hook}/deliveries/{delivery}/retry", func(w http.ResponseWriter, r *http.Request) {
		s.mutateTeamNamespaceWebhook(w, r, "retry")
	})
}

func (s *Server) teamNamespaceWebhookUser(w http.ResponseWriter, r *http.Request) (string, string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.caller(w, r, true)
	if !ok {
		return "", "", false
	}
	org := r.PathValue("org")
	if !isUUID(org) {
		fail(w, r, 404, "team not found")
		return "", "", false
	}
	allowed, err := repositoryhook.TeamNamespaceOwner(s.orm.WithContext(r.Context()), org, actor)
	if err != nil {
		webhookFailure(w, r, err)
		return "", "", false
	}
	if !allowed {
		fail(w, r, 404, "team webhook management unavailable")
		return "", "", false
	}
	if s.hooks == nil {
		fail(w, r, 503, "webhook signing key is unavailable")
		return "", "", false
	}
	return actor, org, true
}

func (s *Server) teamNamespaceWebhookWrite(ctx context.Context, actor, org string, mutate func(*gorm.DB) error) error {
	return s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// The teamNamespace row is the same fence used by ownership transfer.
		var row struct{ ID string }
		if err := tx.Table("teams").Select("id").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", org).Take(&row).Error; err != nil {
			return err
		}
		allowed, err := repositoryhook.TeamNamespaceOwner(tx, org, actor)
		if err != nil {
			return err
		}
		if !allowed {
			return gorm.ErrRecordNotFound
		}
		return mutate(tx)
	})
}

func teamNamespaceWebhookEndpoint(tx *gorm.DB, org, id string) (repositoryhook.Endpoint, error) {
	var hook repositoryhook.Endpoint
	if !isUUID(id) {
		return hook, gorm.ErrRecordNotFound
	}
	err := tx.Where("id=? AND team_id=?", id, org).Take(&hook).Error
	return hook, err
}

func (s *Server) teamNamespaceWebhooks(w http.ResponseWriter, r *http.Request) {
	_, org, ok := s.teamNamespaceWebhookUser(w, r)
	if !ok {
		return
	}
	items, err := s.hooks.TeamNamespaceEndpoints(r.Context(), org)
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "events": []string{repositoryhook.ReleasePublished}})
}

func (s *Server) createTeamNamespaceWebhook(w http.ResponseWriter, r *http.Request) {
	actor, org, ok := s.teamNamespaceWebhookUser(w, r)
	if !ok {
		return
	}
	input, ok := readCreateWebhook(w, r)
	if !ok {
		return
	}
	if input.Events != nil && (len(input.Events) != 1 || input.Events[0] != repositoryhook.ReleasePublished) {
		fail(w, r, 422, "choose release.published")
		return
	}
	var hook repositoryhook.Endpoint
	err := s.teamNamespaceWebhookWrite(r.Context(), actor, org, func(tx *gorm.DB) error {
		var err error
		hook, err = s.hooks.CreateTeamNamespace(tx, org, actor, input.URL, input.Secret)
		return err
	})
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	writeJSON(w, 201, hook)
}

func (s *Server) teamNamespaceWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	_, org, ok := s.teamNamespaceWebhookUser(w, r)
	if !ok {
		return
	}
	hook, err := teamNamespaceWebhookEndpoint(s.orm.WithContext(r.Context()), org, r.PathValue("hook"))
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

func (s *Server) mutateTeamNamespaceWebhook(w http.ResponseWriter, r *http.Request, action string) {
	actor, org, ok := s.teamNamespaceWebhookUser(w, r)
	if !ok {
		return
	}
	err := s.teamNamespaceWebhookWrite(r.Context(), actor, org, func(tx *gorm.DB) error {
		hook, err := teamNamespaceWebhookEndpoint(tx, org, r.PathValue("hook"))
		if err != nil {
			return err
		}
		if action == "remove" {
			return s.hooks.Delete(tx, hook)
		}
		active, err := repositoryhook.TeamNamespaceOwner(tx, org, hook.OwnerID)
		if err != nil {
			return err
		}
		if !active {
			return &apiError{409, "webhook paused because the owner who configured it no longer has access; remove it and create a new endpoint"}
		}
		if action == "ping" {
			return s.hooks.Enqueue(tx, repositoryhook.Payload{Event: repositoryhook.Ping, TeamID: org}, hook.ID)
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
