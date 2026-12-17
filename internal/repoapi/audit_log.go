package repoapi

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/Open-VCS/SourceLab/internal/store"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

const auditPageSize = 25
const auditMaxOffset = 10000

var errAuditNoChange = errors.New("repository state is unchanged")

type repositoryAuditItem struct {
	ID         string  `json:"id"`
	Action     string  `json:"action"`
	ActorID    string  `json:"actor_id"`
	ActorKind  string  `json:"actor_kind"`
	IssueID    *string `json:"issue_id,omitempty"`
	LabelID    *string `json:"label_id,omitempty"`
	Actor      string  `json:"actor"`
	OccurredAt string  `json:"occurred_at"`
}

func (s *Server) repositoryAuditLog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actor, ok := s.caller(w, r, true)
	if !ok {
		return
	}
	id := r.PathValue("repo_id")
	if !isUUID(id) {
		fail(w, r, http.StatusUnprocessableEntity, "invalid repository ID")
		return
	}
	repo, err := s.repositoryForView(r.Context(), id, actor)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	allowed, err := s.canAdmin(r.Context(), repo, actor)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to check repository administration permissions")
		return
	}
	if !allowed {
		fail(w, r, http.StatusForbidden, "repository administration permission required")
		return
	}

	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(params["offset"]) > 1 {
		fail(w, r, http.StatusBadRequest, "invalid audit page offset")
		return
	}
	offset := 0
	if raw := params.Get("offset"); raw != "" {
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > auditMaxOffset {
			fail(w, r, http.StatusBadRequest, "invalid audit page offset")
			return
		}
	}
	items := make([]repositoryAuditItem, 0)
	if err := s.orm.WithContext(r.Context()).Table("repository_audit_events AS e").
		Select("e.id, e.action, e.actor_id, e.actor_kind, e.issue_id, e.label_id, CASE WHEN e.actor_kind = 'bot' THEN e.actor_label ELSE COALESCE(u.username, '') END AS actor, e.occurred_at").
		Joins("LEFT JOIN users u ON u.id = e.actor_id AND e.actor_kind = 'user'").Where("e.repository_id = ?", id).
		Order("e.occurred_at DESC, e.id DESC").Limit(auditPageSize + 1).Offset(offset).Scan(&items).Error; err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to load repository audit log")
		return
	}
	var next *int
	if len(items) > auditPageSize {
		items = items[:auditPageSize]
		if val := offset + auditPageSize; val <= auditMaxOffset {
			next = &val
		}
	}
	writeJSON(w, http.StatusOK, struct {
		Items []repositoryAuditItem `json:"items"`
		Next  *int                  `json:"next_offset"`
	}{items, next})
}

// auditMutation commits an admin mutation and its minimal audit event as one
// SQL transaction. A failure appending the event rolls the change back.
// Request validation and any native interaction must happen before calling it.
func (s *Server) auditMutation(ctx context.Context, actor, repoID, action string, mutate func(*Server) error, options ...*sql.TxOptions) error {
	return s.auditRepositoryMutation(ctx, actor, repoID, action,
		func(tx *Server, repo *repository) (bool, error) { return tx.canAdmin(ctx, repo, actor) }, mutate, options...)
}

func (s *Server) auditRepositoryMutation(ctx context.Context, actor, repoID, action string, authorize func(*Server, *repository) (bool, error), mutate func(*Server) error, options ...*sql.TxOptions) error {
	// GORM can interpolate attempted update values in its default error log.
	// Keep the audit trail and its companion process line payload-free.
	db := s.orm.WithContext(ctx).Session(&gorm.Session{Logger: logger.Default.LogMode(logger.Silent)})
	err := db.Transaction(func(tx *gorm.DB) error {
		var row repositoryRow
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", repoID).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return &apiError{http.StatusNotFound, "repository not found"}
			}
			return err
		}
		repo := repositoryFromRow(row)
		if !repo.isUserVisible() {
			return &apiError{http.StatusNotFound, "repository not found"}
		}
		store := &Server{orm: tx}
		ok, err := authorize(store, &repo)
		if err != nil {
			return err
		}
		if !ok {
			return &apiError{http.StatusForbidden, "repository administration permission required"}
		}
		if err := mutate(store); err != nil {
			return err
		}
		return appendRepositoryAudit(tx, actor, repoID, action)
	}, options...)
	if errors.Is(err, errAuditNoChange) {
		return nil
	}
	if err == nil {
		s.audit(ctx, actor, repoID, action)
	}
	return err
}

func appendRepositoryAudit(tx *gorm.DB, actor, repoID, action string) error {
	return writeRepositoryAudit(tx, store.RepositoryAuditEvent{RepositoryID: repoID, ActorID: actor, ActorKind: "user", Action: action})
}

func writeRepositoryAudit(tx *gorm.DB, event store.RepositoryAuditEvent) error {
	event.ID = uuid.NewString()
	event.OccurredAt = time.Now().UTC().Format("2006-01-02T15:04:05.000000000Z")
	return tx.Create(&event).Error
}
