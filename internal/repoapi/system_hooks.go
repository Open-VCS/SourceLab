package repoapi

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/Open-VCS/VersionLab/internal/repositoryhook"
	"github.com/Open-VCS/VersionLab/internal/store"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

func (s *Server) registerSystemHooks(mux *http.ServeMux) {
	const route = "/api/v1/admin/system-hooks"
	mux.HandleFunc("GET "+route, s.listSystemHooks)
	mux.HandleFunc("POST "+route, s.createSystemHook)
	mux.HandleFunc("DELETE "+route+"/{hook}", s.deleteSystemHook)
	mux.HandleFunc("GET "+route+"/{hook}/deliveries", s.systemHookDeliveries)
	mux.HandleFunc("POST "+route+"/{hook}/ping", s.pingSystemHook)
	mux.HandleFunc("POST "+route+"/{hook}/deliveries/{delivery}/retry", s.retrySystemHook)
}

func (s *Server) systemHookAdmin(w http.ResponseWriter, r *http.Request) (string, bool) {
	actor, ok := s.instanceAdminCaller(w, r)
	if !ok {
		return "", false
	}
	if s.hooks == nil {
		fail(w, r, 503, "webhook signing key is unavailable")
		return "", false
	}
	return actor, true
}

func (s *Server) systemHookWrite(ctx context.Context, actor string, mutate func(*gorm.DB) error) error {
	return s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// Serialize instance endpoint limits and re-check actor authority after
		// obtaining the same fence governing promotion and suspension.
		if err := store.LockInstanceAdminLifecycle(tx); err != nil {
			return err
		}
		var count int64
		if err := tx.Table("users").Where("id=? AND is_admin=TRUE AND suspended=FALSE", actor).Count(&count).Error; err != nil {
			return err
		}
		if count != 1 {
			return &apiError{403, "instance administrator access required"}
		}
		return mutate(tx)
	})
}

func systemHookEndpoint(tx *gorm.DB, id string) (repositoryhook.Endpoint, error) {
	var hook repositoryhook.Endpoint
	if !isUUID(id) {
		return hook, gorm.ErrRecordNotFound
	}
	err := repositoryhook.SystemEndpointScope(tx).Where("id=?", id).Take(&hook).Error
	return hook, err
}

func (s *Server) listSystemHooks(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.systemHookAdmin(w, r); !ok {
		return
	}
	items, err := s.hooks.SystemEndpoints(r.Context())
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "events": []string{repositoryhook.ReleasePublished}})
}

func (s *Server) createSystemHook(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.systemHookAdmin(w, r)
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
	err := s.systemHookWrite(r.Context(), actor, func(tx *gorm.DB) error {
		var err error
		hook, err = s.hooks.CreateSystem(tx, actor, input.URL, input.Secret)
		return err
	})
	if err != nil {
		webhookFailure(w, r, err)
		return
	}
	log.Printf("versionlab: instance_admin_audit actor=%s action=create_system_hook hook=%s", actor, hook.ID)
	writeJSON(w, 201, hook)
}

func (s *Server) systemHookDeliveries(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.systemHookAdmin(w, r); !ok {
		return
	}
	hook, err := systemHookEndpoint(s.orm.WithContext(r.Context()), r.PathValue("hook"))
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

func (s *Server) deleteSystemHook(w http.ResponseWriter, r *http.Request) {
	s.mutateSystemHook(w, r, "delete_system_hook", func(tx *gorm.DB, hook repositoryhook.Endpoint) error {
		return s.hooks.Delete(tx, hook)
	}, http.StatusNoContent)
}

func (s *Server) pingSystemHook(w http.ResponseWriter, r *http.Request) {
	s.mutateSystemHook(w, r, "ping_system_hook", func(tx *gorm.DB, hook repositoryhook.Endpoint) error {
		return s.hooks.EnqueueSystemPing(tx, hook)
	}, http.StatusAccepted)
}

func (s *Server) retrySystemHook(w http.ResponseWriter, r *http.Request) {
	s.mutateSystemHook(w, r, "retry_system_hook", func(tx *gorm.DB, hook repositoryhook.Endpoint) error {
		delivery := r.PathValue("delivery")
		if !isUUID(delivery) {
			return gorm.ErrRecordNotFound
		}
		return s.hooks.Retry(r.Context(), tx, hook, delivery)
	}, http.StatusAccepted)
}

func (s *Server) mutateSystemHook(w http.ResponseWriter, r *http.Request, action string, mutate func(*gorm.DB, repositoryhook.Endpoint) error, status int) {
	actor, ok := s.systemHookAdmin(w, r)
	if !ok {
		return
	}
	id := r.PathValue("hook")
	err := s.systemHookWrite(r.Context(), actor, func(tx *gorm.DB) error {
		hook, err := systemHookEndpoint(tx.Clauses(clause.Locking{Strength: "UPDATE"}), id)
		if err != nil {
			return err
		}
		if status != http.StatusNoContent {
			active, err := repositoryhook.ActiveSystemHookOwner(tx, hook)
			if err != nil {
				return err
			}
			if !active {
				return repositoryhook.ErrSystemOwner
			}
		}
		return mutate(tx, hook)
	})
	switch {
	case errors.Is(err, repositoryhook.ErrRetryUnavailable), errors.Is(err, repositoryhook.ErrSystemOwner):
		fail(w, r, 409, err.Error())
	case err != nil:
		webhookFailure(w, r, err)
	default:
		log.Printf("versionlab: instance_admin_audit actor=%s action=%s hook=%s", actor, action, id)
		if status == http.StatusAccepted {
			writeJSON(w, status, map[string]bool{"queued": true})
		} else {
			w.WriteHeader(status)
		}
	}
}
