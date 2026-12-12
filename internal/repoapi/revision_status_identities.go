package repoapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Open-VCS/VersionLab/internal/revisionstatus"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const maxCIServiceIdentities = 64

func (s *Server) registerCIServiceIdentities(mux *http.ServeMux) {
	const endpoint = "/api/v1/repos/{repo_id}/revision-status-identities"
	mux.HandleFunc("GET "+endpoint, s.listCIServiceIdentities)
	mux.HandleFunc("POST "+endpoint, s.createCIServiceIdentity)
	mux.HandleFunc("POST "+endpoint+"/{identity_id}/disable", s.disableCIServiceIdentity)
	s.registerInstanceServiceAccounts(mux)
}

func (s *Server) listCIServiceIdentities(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	rows := make([]revisionstatus.ServiceIdentity, 0)
	if err := statusDB(s.orm, r.Context()).Where("repository_id=?", repo.ID).
		Order("disabled_at ASC, name ASC").Limit(maxCIServiceIdentities).Find(&rows).Error; err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not load CI service identities")
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) createCIServiceIdentity(w http.ResponseWriter, r *http.Request) {
	s.createScopedCIServiceIdentity(w, r, false)
}

func (s *Server) createScopedCIServiceIdentity(w http.ResponseWriter, r *http.Request, instanceAdmin bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.serviceIdentityRepository(w, r, instanceAdmin)
	if !ok {
		return
	}
	if !s.validStatusRepository(repo) || !s.hasCIServiceReader() {
		fail(w, r, http.StatusConflict, "CI service identities require an active managed Lore repository")
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	if !revisionstatus.ValidIdentityName(in.Name) {
		fail(w, r, http.StatusUnprocessableEntity, "use 1 to 48 lowercase letters, digits, hyphens or underscores, beginning with a letter or digit")
		return
	}
	bot := revisionstatus.ServiceIdentity{ID: uuid.NewString(), RepositoryID: repo.ID, Name: in.Name, CreatedAt: time.Now().Unix()}
	err := s.auditServiceIdentityMutation(r.Context(), actor, repo.ID, "create_ci_service_identity", instanceAdmin, func(tx *Server) error {
		var active int64
		if err := tx.orm.Model(&repositoryRow{}).Where("id=? AND archived=FALSE AND provisioning_state='active'", repo.ID).Count(&active).Error; err != nil {
			return err
		}
		if active != 1 {
			return &apiError{http.StatusConflict, "repository is no longer active"}
		}
		var count int64
		if err := tx.orm.Model(&revisionstatus.ServiceIdentity{}).Where("repository_id=?", repo.ID).Count(&count).Error; err != nil {
			return err
		}
		if count >= maxCIServiceIdentities {
			return &apiError{http.StatusConflict, "repository has reached its limit of 64 CI service identities, including disabled identities"}
		}
		if err := tx.orm.Model(&revisionstatus.ServiceIdentity{}).Where("repository_id=? AND name=?", repo.ID, bot.Name).Count(&count).Error; err != nil {
			return err
		}
		if count != 0 {
			return &apiError{http.StatusConflict, "that CI service identity name is already reserved"}
		}
		if err := tx.orm.Create(&bot).Error; errors.Is(err, gorm.ErrDuplicatedKey) {
			return &apiError{http.StatusConflict, "that CI service identity name is already reserved"}
		} else {
			return err
		}
	})
	if err != nil {
		statusMutationError(w, r, err, "could not create CI service identity")
		return
	}
	writeJSON(w, http.StatusCreated, bot)
}

func (s *Server) disableCIServiceIdentity(w http.ResponseWriter, r *http.Request) {
	s.disableScopedCIServiceIdentity(w, r, false)
}

func (s *Server) disableScopedCIServiceIdentity(w http.ResponseWriter, r *http.Request, instanceAdmin bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.serviceIdentityRepository(w, r, instanceAdmin)
	if !ok {
		return
	}
	id := r.PathValue("identity_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "CI service identity not found")
		return
	}
	err := s.auditServiceIdentityMutation(r.Context(), actor, repo.ID, "disable_ci_service_identity", instanceAdmin, func(tx *Server) error {
		var bot revisionstatus.ServiceIdentity
		err := tx.orm.Where("id=? AND repository_id=?", id, repo.ID).Take(&bot).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &apiError{http.StatusNotFound, "CI service identity not found"}
		}
		if err != nil {
			return err
		}
		if bot.DisabledAt != 0 {
			return errAuditNoChange
		}
		now := time.Now().Unix()
		if err := tx.orm.Model(&bot).UpdateColumn("disabled_at", now).Error; err != nil {
			return err
		}
		return tx.orm.Model(&revisionstatus.Credential{}).
			Where("repository_id=? AND service_identity_id=? AND revoked_at=0", repo.ID, id).
			UpdateColumn("revoked_at", now).Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not disable CI service identity")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) hasCIServiceReader() bool {
	_, ok := s.tokens.(branchReadTokens)
	return ok
}

func activeCIServiceName(db *gorm.DB, repo, id string) (string, error) {
	if id == "" {
		return "", nil // pre-existing status credentials continue to work
	}
	var bot revisionstatus.ServiceIdentity
	if err := db.Select("name").Where("id=? AND repository_id=? AND disabled_at=0", id, repo).Take(&bot).Error; err != nil {
		return "", err
	}
	return bot.Name, nil
}

func (s *Server) auditServiceIdentityMutation(ctx context.Context, actor, repoID, action string, instanceAdmin bool, mutate func(*Server) error) error {
	if !instanceAdmin {
		return s.auditMutation(ctx, actor, repoID, action, mutate)
	}
	return s.auditRepositoryMutation(ctx, actor, repoID, action, func(tx *Server, _ *repository) (bool, error) {
		// Recheck the administrator under the same lock as suspension and role changes.
		if err := tx.orm.Exec("UPDATE users SET id=id WHERE id=?", actor).Error; err != nil {
			return false, err
		}
		return tx.canAdministerRepositoryInventory(ctx, actor)
	}, mutate)
}
