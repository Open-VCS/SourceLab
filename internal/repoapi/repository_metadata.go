package repoapi

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/VersionLab/internal/repometadata"
	"gorm.io/gorm"
)

const (
	maxActiveMetadataTokens = 32
	maxMetadataTokens       = 128
)

// RepositoryMetadataCapabilityRoute gives the instance authentication gate
// an exact exception. The handler still requires its own scoped bearer.
func RepositoryMetadataCapabilityRoute(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	path, ok := strings.CutPrefix(r.URL.Path, "/api/v1/repos/")
	id, exact := strings.CutSuffix(path, "/metadata")
	return ok && exact && repometadata.IsID(id)
}

func (s *Server) registerRepositoryMetadata(mux *http.ServeMux) {
	const root = "/api/v1/repos/{repo_id}"
	mux.HandleFunc("GET "+root+"/metadata", s.readScopedRepositoryMetadata)
	mux.HandleFunc("GET "+root+"/metadata-tokens", s.listMetadataTokens)
	mux.HandleFunc("POST "+root+"/metadata-tokens", s.createMetadataToken)
	mux.HandleFunc("DELETE "+root+"/metadata-tokens/{token_id}", s.revokeMetadataToken)
}

type metadataTokenView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Scope     string `json:"scope"`
	CreatedAt int64  `json:"created_at"`
	ExpiresAt int64  `json:"expires_at"`
	RevokedAt int64  `json:"revoked_at"`
}

func metadataToken(t repometadata.Credential) metadataTokenView {
	return metadataTokenView{ID: t.ID, Name: t.Name, Scope: repometadata.Scope, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, RevokedAt: t.RevokedAt}
}

func (s *Server) listMetadataTokens(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var records []repometadata.Credential
	if err := s.orm.WithContext(r.Context()).Select("id", "name", "created_at", "expires_at", "revoked_at").
		Where("repository_id = ?", repo.ID).Order("created_at DESC, id DESC").Limit(maxMetadataTokens).Find(&records).Error; err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not list repository metadata tokens")
		return
	}
	items := make([]metadataTokenView, 0, len(records))
	for _, t := range records {
		items = append(items, metadataToken(t))
	}
	writeJSON(w, http.StatusOK, struct {
		Tokens    []metadataTokenView `json:"tokens"`
		CanCreate bool                `json:"can_create"`
	}{items, !repo.Archived})
}

func (s *Server) createMetadataToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	var in struct {
		Name    string `json:"name"`
		Expires int    `json:"expires_in_days"`
	}
	if !decodeStatusRequest(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, func(c rune) bool {
		return unicode.IsControl(c) || unicode.In(c, unicode.Cf)
	}) || in.Expires < 1 || in.Expires > 365 {
		fail(w, r, http.StatusUnprocessableEntity, "provide a name of up to 100 characters and an expiry of 1–365 days")
		return
	}
	id, secret, digest, err := repometadata.Issue()
	if err != nil {
		fail(w, r, http.StatusServiceUnavailable, "could not generate repository metadata token")
		return
	}
	now := time.Now().Unix()
	record := repometadata.Credential{ID: id, RepositoryID: repo.ID, ActorID: actor, Name: name, Digest: digest, CreatedAt: now, ExpiresAt: now + int64(in.Expires)*86400}
	err = s.auditMutation(r.Context(), actor, repo.ID, "create_metadata_token", func(scoped *Server) error {
		tx := scoped.orm
		var active, total, account, repository int64
		if err := tx.Table("users").Where("id=? AND suspended=FALSE", actor).Count(&account).Error; err != nil {
			return err
		}
		if account != 1 {
			return &apiError{http.StatusForbidden, "an active repository administrator is required"}
		}
		if err := tx.Model(&repositoryRow{}).Where("id=? AND archived=FALSE AND provisioning_state='active'", repo.ID).Count(&repository).Error; err != nil {
			return err
		}
		if repository != 1 {
			return &apiError{http.StatusConflict, "an active, unarchived repository is required"}
		}
		if err := tx.Model(&repometadata.Credential{}).Where("repository_id=? AND revoked_at=0 AND expires_at>?", repo.ID, now).Count(&active).Error; err != nil {
			return err
		}
		if active >= maxActiveMetadataTokens {
			return &apiError{http.StatusConflict, "revoke an active metadata token before creating another"}
		}
		if err := tx.Model(&repometadata.Credential{}).Where("repository_id=?", repo.ID).Count(&total).Error; err != nil {
			return err
		}
		if total >= maxMetadataTokens {
			var drop []string
			if err := tx.Model(&repometadata.Credential{}).Where("repository_id=? AND (revoked_at>0 OR expires_at<=?)", repo.ID, now).
				Order("created_at, id").Limit(int(total)-maxMetadataTokens+1).Pluck("id", &drop).Error; err != nil {
				return err
			}
			if err := tx.Where("repository_id=? AND id IN ?", repo.ID, drop).Delete(&repometadata.Credential{}).Error; err != nil {
				return err
			}
		}
		return tx.Create(&record).Error
	})
	if err != nil {
		statusMutationError(w, r, err, "could not create repository metadata token")
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		metadataTokenView
		Token string `json:"token"`
	}{metadataToken(record), secret})
}

func (s *Server) revokeMetadataToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	repo, actor, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	id := r.PathValue("token_id")
	if !repometadata.IsID(id) {
		fail(w, r, http.StatusNotFound, "repository metadata token not found")
		return
	}
	err := s.auditMutation(r.Context(), actor, repo.ID, "revoke_metadata_token", func(tx *Server) error {
		res := tx.orm.Model(&repometadata.Credential{}).Where("repository_id=? AND id=? AND revoked_at=0", repo.ID, id).
			Update("revoked_at", time.Now().Unix())
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return &apiError{http.StatusNotFound, "active repository metadata token not found"}
		}
		return nil
	})
	if err != nil {
		statusMutationError(w, r, err, "could not revoke repository metadata token")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) readScopedRepositoryMetadata(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	deny := func() {
		w.Header().Set("WWW-Authenticate", "Bearer")
		fail(w, r, http.StatusUnauthorized, "valid repository metadata token required")
	}
	unavailable := func() { fail(w, r, http.StatusServiceUnavailable, "repository metadata temporarily unavailable") }
	repoID := r.PathValue("repo_id")
	h := r.Header.Values("Authorization")
	if len(h) != 1 || !repometadata.IsID(repoID) || s.orm == nil {
		deny()
		return
	}
	scheme, raw, found := strings.Cut(h[0], " ")
	id, ok := repometadata.Parse(raw)
	if !found || !strings.EqualFold(scheme, "Bearer") || !ok {
		deny()
		return
	}
	var t repometadata.Credential
	ctx := r.Context()
	db := statusDB(s.orm, ctx)
	err := db.Where("id=? AND repository_id=? AND revoked_at=0 AND expires_at>?", id, repoID, time.Now().Unix()).Take(&t).Error
	if errors.Is(err, gorm.ErrRecordNotFound) || err == nil && !repometadata.Matches(raw, t.Digest) {
		deny()
		return
	}
	if err != nil {
		unavailable()
		return
	}
	repo, err := s.findRepository(ctx, repoID)
	if err != nil {
		unavailable()
		return
	}
	if repo == nil || !repo.isUserVisible() || repo.Archived {
		deny()
		return
	}
	var active int64
	if err := db.Table("users").Where("id=? AND suspended=FALSE", t.ActorID).Count(&active).Error; err != nil {
		unavailable()
		return
	}
	allowed, err := s.canAdmin(ctx, repo, t.ActorID)
	if err != nil {
		unavailable()
		return
	}
	if active != 1 || !allowed {
		deny()
		return
	}
	owner, err := s.usernameByID(ctx, repo.OwnerID)
	if err != nil {
		unavailable()
		return
	}
	result := repometadata.Metadata{ID: repo.ID, Owner: owner, Slug: repo.Slug, Description: repo.Description, Visibility: repo.Visibility, CreatedAt: repo.CreatedAt}
	if repo.LoreRepositoryID != nil {
		result.LoreRepositoryID = *repo.LoreRepositoryID
	}
	if native := s.publicRemoteURL(repo); native != nil {
		parsed, err := url.Parse(*native)
		if err == nil && parsed.User == nil && parsed.RawQuery == "" && parsed.Fragment == "" && parsed.Hostname() != "" &&
			(parsed.Scheme == "lore" || parsed.Scheme == "lores") {
			result.LoreRemoteURL = *native
		}
	}
	writeJSON(w, http.StatusOK, result)
}
