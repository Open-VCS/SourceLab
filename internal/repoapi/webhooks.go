package repoapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/Open-VCS/SourceLab/internal/instanceconfig"
	"github.com/Open-VCS/SourceLab/internal/repositoryhook"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func (s *Server) registerWebhooks(mux *http.ServeMux) {
	s.registerTeamNamespaceWebhooks(mux)
	const route = "/api/v1/repos/{repo_id}/webhooks"
	mux.HandleFunc("GET "+route, s.listWebhooks)
	mux.HandleFunc("POST "+route, s.createWebhook)
	mux.HandleFunc("PATCH "+route+"/{hook}", s.updateWebhookEvents)
	mux.HandleFunc("DELETE "+route+"/{hook}", s.deleteWebhook)
	mux.HandleFunc("GET "+route+"/{hook}/deliveries", s.listWebhookDeliveries)
	mux.HandleFunc("POST "+route+"/{hook}/ping", s.pingWebhook)
	mux.HandleFunc("POST "+route+"/{hook}/deliveries/{delivery}/retry", s.retryWebhookDelivery)
}

func (s *Server) webhookAdmin(w http.ResponseWriter, r *http.Request) (string, *repository, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.caller(w, r, true)
	if !ok {
		return "", nil, false
	}
	id := r.PathValue("repo_id")
	if !isUUID(id) {
		fail(w, r, 404, "repository not found")
		return "", nil, false
	}
	repo, err := s.repositoryForView(r.Context(), id, actor)
	if err != nil {
		e := normalizeError(err)
		fail(w, r, e.status, e.message)
		return "", nil, false
	}
	admin, err := s.canAdmin(r.Context(), repo, actor)
	if err != nil || !admin {
		fail(w, r, 403, "repository administration permission required")
		return "", nil, false
	}
	if s.hooks == nil {
		fail(w, r, 503, "webhook signing key is unavailable")
		return "", nil, false
	}
	return actor, repo, true
}

func (s *Server) webhookWrite(ctx context.Context, actor, repo string, f func(*gorm.DB) error) error {
	return s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		var row repositoryRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", repo).Take(&row).Error; err != nil {
			return err
		}
		current := repositoryFromRow(row)
		var active int64
		if err := tx.Table("users").Where("id=? AND suspended=FALSE", actor).Count(&active).Error; err != nil {
			return err
		}
		if ok, err := (&Server{orm: tx}).canAdmin(ctx, &current, actor); err != nil || !ok || active != 1 ||
			current.Archived || current.ProvisioningState != "active" {
			return &apiError{http.StatusForbidden, "repository administration permission and an active repository are required"}
		}
		return f(tx)
	})
}

func (s *Server) webhookEndpoint(ctx context.Context, repo, id string, tx *gorm.DB) (repositoryhook.Endpoint, error) {
	var hook repositoryhook.Endpoint
	if !isUUID(id) {
		return hook, gorm.ErrRecordNotFound
	}
	err := tx.WithContext(ctx).Where("id=? AND repository_id=?", id, repo).Take(&hook).Error
	return hook, err
}

// webhookEndpointView is the HTTP representation of a webhook endpoint. It is
// deliberately separate from repositoryhook.Endpoint so that persistence
// changes cannot alter the wire contract.
type webhookEndpointView struct {
	Paused  bool     `json:"paused,omitempty"`
	ID      string   `json:"id"`
	URL     string   `json:"url"`
	Events  []string `json:"events"`
	Dropped uint64   `json:"dropped"`
}

func webhookEndpointFrom(endpoint repositoryhook.Endpoint) webhookEndpointView {
	return webhookEndpointView{
		Paused: endpoint.Paused, ID: endpoint.ID, URL: endpoint.URL,
		Events: endpoint.Events, Dropped: endpoint.Dropped,
	}
}

// webhookDeliveryView is the HTTP representation of a delivery attempt.
type webhookDeliveryView struct {
	CanRetry        bool   `json:"can_retry"`
	ID              string `json:"id"`
	Event           string `json:"event"`
	State           string `json:"state"`
	Attempts        int    `json:"attempts"`
	NextAttemptUnix int64  `json:"next_attempt_unix"`
	CreatedUnix     int64  `json:"created_unix"`
	StatusCode      int    `json:"status_code"`
	Error           string `json:"error"`
}

func webhookDeliveryFrom(delivery repositoryhook.Delivery) webhookDeliveryView {
	return webhookDeliveryView{
		CanRetry: delivery.CanRetry, ID: delivery.ID, Event: delivery.Event,
		State: delivery.State, Attempts: delivery.Attempts,
		NextAttemptUnix: delivery.DueAt, CreatedUnix: delivery.CreatedAt,
		StatusCode: delivery.StatusCode, Error: delivery.Error,
	}
}

func webhookFailure(w http.ResponseWriter, r *http.Request, err error) {
	var own *apiError
	switch {
	case errors.As(err, &own):
		fail(w, r, own.status, own.message)
	case errors.Is(err, gorm.ErrRecordNotFound):
		fail(w, r, 404, "webhook not found")
	case errors.Is(err, repositoryhook.ErrBranchUnavailable):
		fail(w, r, 409, "native branch observation is unavailable for this repository")
	case errors.Is(err, repositoryhook.ErrCapacity):
		fail(w, r, 409, "webhook capacity reached")
	default:
		fail(w, r, 503, "webhook operation unavailable")
	}
}

func (s *Server) listWebhooks(w http.ResponseWriter, r *http.Request) {
	_, repo, ok := s.webhookAdmin(w, r)
	if !ok {
		return
	}
	items, err := s.hooks.Endpoints(r.Context(), repo.ID)
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	s.writeWebhookEndpoints(w, items, s.hooks.AvailableEvents())
}

func (s *Server) writeWebhookEndpoints(w http.ResponseWriter, items []repositoryhook.Endpoint, events []string) {
	views := make([]webhookEndpointView, len(items))
	for i, item := range items {
		views[i] = webhookEndpointFrom(item)
	}
	writeJSON(w, 200, map[string]any{"items": views, "events": events, "delivery_pause_reason": instanceconfig.WebhookDeliveryPauseReason(s.configuration)})
}

type createWebhookInput struct {
	URL    string   `json:"url"`
	Secret string   `json:"secret"`
	Events []string `json:"events"`
}

func readCreateWebhook(w http.ResponseWriter, r *http.Request) (createWebhookInput, bool) {
	var input createWebhookInput
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) {
		fail(w, r, 400, "invalid webhook configuration")
		return input, false
	}
	if _, err := repositoryhook.ValidateURL(input.URL); err != nil {
		fail(w, r, 422, repositoryhook.ErrEndpoint.Error())
		return input, false
	}
	if !repositoryhook.ValidSecret(input.Secret) {
		fail(w, r, 422, "supply a webhook signing secret of 32–256 bytes")
		return input, false
	}
	return input, true
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.webhookAdmin(w, r)
	if !ok {
		return
	}
	input, ok := readCreateWebhook(w, r)
	if !ok {
		return
	}
	events, validation := repositoryhook.NormalizeEvents(input.Events)
	if validation != nil {
		fail(w, r, 422, validation.Error())
		return
	}
	var hook repositoryhook.Endpoint
	err := s.webhookWrite(r.Context(), actor, repo.ID, func(tx *gorm.DB) error {
		var err error
		hook, err = s.hooks.Create(tx, repo.ID, input.URL, input.Secret, events...)
		if err != nil {
			return err
		}
		return s.setBranchHook(tx, hook, repo, actor, events)
	})
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	writeJSON(w, 201, webhookEndpointFrom(hook))
}

func (s *Server) updateWebhookEvents(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.webhookAdmin(w, r)
	if !ok {
		return
	}
	var input struct {
		Events []string `json:"events"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || !errors.Is(dec.Decode(new(any)), io.EOF) || input.Events == nil {
		fail(w, r, 400, "supply webhook events")
		return
	}
	events, validation := repositoryhook.NormalizeEvents(input.Events)
	if validation != nil {
		fail(w, r, 422, validation.Error())
		return
	}
	var updated repositoryhook.Endpoint
	err := s.webhookWrite(r.Context(), actor, repo.ID, func(tx *gorm.DB) error {
		hook, err := s.webhookEndpoint(r.Context(), repo.ID, r.PathValue("hook"), tx)
		if err != nil {
			return err
		}
		updated, err = s.hooks.SetEvents(tx, hook, events)
		if err != nil {
			return err
		}
		return s.setBranchHook(tx, hook, repo, actor, events)
	})
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	writeJSON(w, 200, webhookEndpointFrom(updated))
}

func (s *Server) deleteWebhook(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.webhookAdmin(w, r)
	if !ok {
		return
	}
	err := s.webhookWrite(r.Context(), actor, repo.ID, func(tx *gorm.DB) error {
		hook, err := s.webhookEndpoint(r.Context(), repo.ID, r.PathValue("hook"), tx)
		if err != nil {
			return err
		}
		return s.hooks.Delete(tx, hook)
	})
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listWebhookDeliveries(w http.ResponseWriter, r *http.Request) {
	_, repo, ok := s.webhookAdmin(w, r)
	if !ok {
		return
	}
	hook, err := s.webhookEndpoint(r.Context(), repo.ID, r.PathValue("hook"), s.orm)
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	items, err := s.hooks.List(r.Context(), hook.ID)
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	if !repo.Archived {
		s.hooks.MarkRetryable(r.Context(), hook, items)
	}
	s.writeWebhookDeliveries(w, items)
}

func (s *Server) writeWebhookDeliveries(w http.ResponseWriter, items []repositoryhook.Delivery) {
	views := make([]webhookDeliveryView, len(items))
	for i, item := range items {
		views[i] = webhookDeliveryFrom(item)
	}
	writeJSON(w, 200, map[string]any{"items": views, "delivery_pause_reason": instanceconfig.WebhookDeliveryPauseReason(s.configuration)})
}

func (s *Server) pingWebhook(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.webhookAdmin(w, r)
	if !ok {
		return
	}
	err := s.webhookWrite(r.Context(), actor, repo.ID, func(tx *gorm.DB) error {
		hook, err := s.webhookEndpoint(r.Context(), repo.ID, r.PathValue("hook"), tx)
		if err != nil {
			return err
		}
		return s.hooks.Enqueue(tx, repositoryhook.Payload{Event: repositoryhook.Ping,
			RepositoryID: repo.ID, RepositorySlug: repo.Slug}, hook.ID)
	})
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"queued": true})
}

func (s *Server) retryWebhookDelivery(w http.ResponseWriter, r *http.Request) {
	actor, repo, ok := s.webhookAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("delivery")
	if !isUUID(id) {
		fail(w, r, 404, "webhook delivery not found")
		return
	}
	err := s.webhookWrite(r.Context(), actor, repo.ID, func(tx *gorm.DB) error {
		hook, err := s.webhookEndpoint(r.Context(), repo.ID, r.PathValue("hook"), tx)
		if err != nil {
			return err
		}
		if err := s.hooks.Retry(r.Context(), tx, hook, id); err != nil {
			return err
		}
		return appendRepositoryAudit(tx, actor, repo.ID, "retry_webhook_delivery")
	})
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		fail(w, r, 404, "webhook delivery not found")
	case errors.Is(err, repositoryhook.ErrRetryUnavailable):
		fail(w, r, 409, repositoryhook.ErrRetryUnavailable.Error())
	case err != nil:
		webhookFailure(w, r, err)
	default:
		s.audit(r.Context(), actor, repo.ID, "retry_webhook_delivery")
		writeJSON(w, http.StatusAccepted, map[string]bool{"queued": true})
	}
}
