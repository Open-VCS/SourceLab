package personalapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/httpjson"
	"github.com/Open-VCS/SourceLab/internal/opaquebearer"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	maxActiveTokens   = 32
	maxRetainedTokens = 128
)

var (
	errInactive = errors.New("account is not active")
	errNoAccess = errors.New("repository is not readable")
	errLimit    = errors.New("personal API token limit reached")
)

type Server struct {
	db *gorm.DB
	// BrowserUser uses the normal origin, CSRF and session validation. It
	// never resolves a PAT.
	browserUser       func(*http.Request) (string, error)
	writeAuthError    func(http.ResponseWriter, error)
	canReadRepository func(context.Context, *gorm.DB, string, string) (bool, error)
	audit             func(*gorm.DB, string, string, string) error
}

func Register(mux *http.ServeMux, db *gorm.DB, user func(*http.Request) (string, error), authError func(http.ResponseWriter, error), canRead func(context.Context, *gorm.DB, string, string) (bool, error), audit func(*gorm.DB, string, string, string) error) *Server {
	s := &Server{db: db, browserUser: user, writeAuthError: authError, canReadRepository: canRead, audit: audit}
	const root = "/api/v1/auth/personal-api-tokens"
	mux.HandleFunc("GET "+root, s.list)
	mux.HandleFunc("POST "+root, s.create)
	mux.HandleFunc("DELETE "+root+"/{token_id}", s.revoke)
	return s
}

type summary struct {
	ID           string   `json:"id"`
	RepositoryID string   `json:"repository_id"`
	Name         string   `json:"name"`
	Scopes       []string `json:"scopes"`
	CreatedAt    int64    `json:"created_at"`
	ExpiresAt    int64    `json:"expires_at"`
	RevokedAt    int64    `json:"revoked_at"`
}

func (t Credential) summary() summary {
	return summary{t.ID, t.RepositoryID, t.Name, t.Grants.names(), t.CreatedAt, t.ExpiresAt, t.RevokedAt}
}

func (s *Server) managementUser(w http.ResponseWriter, r *http.Request) (string, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	id, err := s.browserUser(r)
	if err != nil {
		s.writeAuthError(w, err)
		return "", false
	}
	if id == "" {
		httpjson.WriteError(w, http.StatusUnauthorized, "Sign in to manage personal API tokens.")
		return "", false
	}
	if s.db == nil {
		unavailable(w)
		return "", false
	}
	return id, true
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.managementUser(w, r)
	if !ok {
		return
	}
	var rows []Credential
	err := quiet(s.db, r.Context()).Where("user_id=?", actor).
		Select("id", "repository_id", "name", "grants", "created_at", "expires_at", "revoked_at").
		Order("revoked_at ASC, expires_at DESC, id ASC").Limit(maxRetainedTokens).Find(&rows).Error
	if err != nil {
		unavailable(w)
		return
	}
	items := make([]summary, 0, len(rows))
	for _, row := range rows {
		items = append(items, row.summary())
	}
	httpjson.WriteJSON(w, http.StatusOK, items)
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.managementUser(w, r)
	if !ok {
		return
	}
	var req struct {
		Name   string   `json:"name"`
		Repo   string   `json:"repository_id"`
		Scopes []string `json:"scopes"`
		Days   int      `json:"expires_in_days"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF {
		httpjson.WriteError(w, http.StatusBadRequest, "Invalid request body.")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) ||
		!opaquebearer.ValidID(req.Repo) || req.Days < 1 || req.Days > 90 {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, "Provide a name of up to 100 characters, a repository, and a lifetime from 1 to 90 days.")
		return
	}
	grants, err := parseScopes(req.Scopes)
	if err != nil {
		httpjson.WriteError(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	id, secret, digest, err := opaquebearer.Issue(Prefix)
	if err != nil {
		unavailable(w)
		return
	}
	now := time.Now().UTC()
	record := Credential{ID: id, UserID: actor, RepositoryID: req.Repo, Name: name, Grants: grants, Digest: digest,
		CreatedAt: now.Unix(), ExpiresAt: now.AddDate(0, 0, req.Days).Unix()}
	ctx := r.Context()
	err = quiet(s.db, ctx).Transaction(func(tx *gorm.DB) error {
		var account struct {
			ID        string
			Suspended bool
		}
		err := tx.Table("users").Select("id", "suspended").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", actor).Take(&account).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && account.Suspended {
			return errInactive
		}
		if err != nil {
			return err
		}
		allowed, err := s.canReadRepository(ctx, tx, actor, record.RepositoryID)
		if err != nil {
			return err
		}
		if !allowed {
			return errNoAccess
		}
		var count int64
		if err := tx.Model(&Credential{}).Where("user_id=? AND revoked_at=0 AND expires_at>?", actor, now.Unix()).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxActiveTokens {
			return errLimit
		}
		if err := pruneTokenHistory(tx, actor, now.Unix()); err != nil {
			return err
		}
		if err := tx.Create(&record).Error; err != nil {
			return err
		}
		return s.audit(tx, actor, record.RepositoryID, "create_personal_api_token")
	})
	switch {
	case errors.Is(err, errInactive):
		httpjson.WriteError(w, http.StatusUnauthorized, "Sign in to manage personal API tokens.")
	case errors.Is(err, errNoAccess):
		httpjson.WriteError(w, http.StatusNotFound, "Repository not found.")
	case errors.Is(err, errLimit):
		httpjson.WriteError(w, http.StatusConflict, "Revoke an existing token before creating another. You can have 32 active tokens.")
	case err != nil:
		unavailable(w)
	default:
		httpjson.WriteJSON(w, http.StatusCreated, struct {
			summary
			Token string `json:"token"`
		}{record.summary(), secret})
	}
}

func pruneTokenHistory(tx *gorm.DB, user string, now int64) error {
	var count int64
	if err := tx.Model(&Credential{}).Where("user_id=?", user).Count(&count).Error; err != nil {
		return err
	}
	if count < maxRetainedTokens {
		return nil
	}
	var ids []string
	err := tx.Model(&Credential{}).
		Where("user_id=? AND (revoked_at>0 OR expires_at<=?)", user, now).
		Order("created_at, id").Limit(int(count)-maxRetainedTokens+1).Pluck("id", &ids).Error
	if err != nil {
		return err
	}
	return tx.Where("user_id=? AND id IN ?", user, ids).Delete(&Credential{}).Error
}

func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	actor, ok := s.managementUser(w, r)
	if !ok {
		return
	}
	id := r.PathValue("token_id")
	if !opaquebearer.ValidID(id) {
		httpjson.WriteError(w, http.StatusNotFound, "Personal API token not found.")
		return
	}
	err := quiet(s.db, r.Context()).Transaction(func(tx *gorm.DB) error {
		var record Credential
		if err := tx.Select("repository_id").Where("id=? AND user_id=?", id, actor).Take(&record).Error; err != nil {
			return err
		}
		result := tx.Model(&Credential{}).Where("id=? AND user_id=? AND revoked_at=0", id, actor).
			Update("revoked_at", time.Now().UTC().Unix())
		if result.Error != nil || result.RowsAffected == 0 {
			return result.Error
		}
		return s.audit(tx, actor, record.RepositoryID, "revoke_personal_api_token")
	})
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		httpjson.WriteError(w, http.StatusNotFound, "Personal API token not found.")
	case err != nil:
		unavailable(w)
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}
