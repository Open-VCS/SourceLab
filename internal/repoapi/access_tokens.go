package repoapi

import (
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Open-VCS/SourceLab/internal/loreauth"
	"github.com/google/uuid"
)

// The SQL model uses only metadata. The signed bearer is issued once and
// never persisted, written to an audit log, or included in a projection.
type repositoryAccessTokenRecord struct {
	ID           string
	UserID       string
	RepositoryID string
	LoreID       string
	Name         string
	JTI          string
	CreatedAt    string
	ExpiresAt    string
	RevokedAt    *string
}

func (repositoryAccessTokenRecord) TableName() string { return "repository_lore_tokens" }

type repositoryAccessTokenSummary struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	CreatedAt string  `json:"created_at"`
	ExpiresAt string  `json:"expires_at"`
	RevokedAt *string `json:"revoked_at"`
	Mode      string  `json:"mode"`
}

func tokenSummary(t repositoryAccessTokenRecord) repositoryAccessTokenSummary {
	mode := "read"
	if loreauth.IsRepositoryMirrorTokenJTI(t.JTI) {
		mode = "mirror_write"
	}
	return repositoryAccessTokenSummary{Mode: mode, ID: t.ID, Name: t.Name, CreatedAt: t.CreatedAt, ExpiresAt: t.ExpiresAt, RevokedAt: t.RevokedAt}
}

func (s *Server) listRepositoryTokens(w http.ResponseWriter, r *http.Request) {
	repo, _, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	var records []repositoryAccessTokenRecord
	if err := s.orm.WithContext(r.Context()).Select("id", "name", "created_at", "expires_at", "revoked_at", "jti").
		Where("repository_id = ?", repo.ID).Order("created_at DESC, id DESC").Find(&records).Error; err != nil {
		fail(w, r, http.StatusInternalServerError, "could not load repository access tokens")
		return
	}
	tokens := make([]repositoryAccessTokenSummary, 0, len(records))
	for _, t := range records {
		tokens = append(tokens, tokenSummary(t))
	}
	writeJSON(w, http.StatusOK, struct {
		Tokens               []repositoryAccessTokenSummary `json:"tokens"`
		CanCreate            bool                           `json:"can_create"`
		CanCreateMirrorWrite bool                           `json:"can_create_mirror_write"`
	}{tokens, s.canCreateRepositoryToken(repo), s.canCreateRepositoryToken(repo) && !repo.Archived})
}

func (s *Server) canCreateRepositoryToken(repo *repository) bool {
	return s.issueRepositoryToken != nil && repo.ProvisioningState == "active" &&
		repo.LoreRepositoryID != nil && *repo.LoreRepositoryID != ""
}

func (s *Server) createRepositoryToken(w http.ResponseWriter, r *http.Request) {
	repo, caller, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if !s.canCreateRepositoryToken(repo) {
		fail(w, r, http.StatusConflict, "native repository access is not available")
		return
	}
	var request struct {
		Name          string `json:"name"`
		ExpiresInDays int    `json:"expires_in_days"`
		Mode          string `json:"mode"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	if err := decodeJSON(r, &request); err != nil {
		fail(w, r, http.StatusBadRequest, "invalid request body")
		return
	}
	if request.Mode != "" && request.Mode != "read" && request.Mode != "mirror_write" {
		fail(w, r, http.StatusUnprocessableEntity, "invalid access token mode")
		return
	}
	if request.Mode == "mirror_write" && repo.Archived {
		fail(w, r, http.StatusConflict, "cannot create a mirror write token for an archived repository")
		return
	}
	name := strings.TrimSpace(request.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 || strings.ContainsFunc(name, unicode.IsControl) ||
		request.ExpiresInDays < 1 || request.ExpiresInDays > 365 {
		fail(w, r, http.StatusUnprocessableEntity, "provide a name of up to 100 characters and an expiry of 1–365 days")
		return
	}
	username, err := s.usernameByID(r.Context(), caller)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not issue repository access token")
		return
	}
	now := time.Now().UTC().Truncate(time.Second)
	expiry := now.AddDate(0, 0, request.ExpiresInDays)
	id := uuid.NewString()
	record := repositoryAccessTokenRecord{
		ID: id, RepositoryID: repo.ID, LoreID: *repo.LoreRepositoryID, UserID: caller,
		Name: name, JTI: loreauth.RepositoryTokenJTI(id),
		CreatedAt: now.Format(time.RFC3339), ExpiresAt: expiry.Format(time.RFC3339),
	}
	if request.Mode == "mirror_write" {
		record.JTI = loreauth.RepositoryMirrorTokenJTI(id)
	}
	secret, err := s.issueRepositoryToken(caller, username, record.JTI, expiry)
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "could not issue repository access token")
		return
	}
	if err := s.auditMutation(r.Context(), caller, repo.ID, "create_access_token", func(tx *Server) error {
		return tx.orm.Create(&record).Error
	}); err != nil {
		fail(w, r, http.StatusInternalServerError, "could not issue repository access token")
		return
	}
	writeJSON(w, http.StatusCreated, struct {
		repositoryAccessTokenSummary
		Token string `json:"token"`
	}{tokenSummary(record), secret})
}

func (s *Server) revokeRepositoryToken(w http.ResponseWriter, r *http.Request) {
	repo, caller, ok := s.loadAdminRepository(w, r)
	if !ok {
		return
	}
	id := r.PathValue("token_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "repository access token not found")
		return
	}
	err := s.auditMutation(r.Context(), caller, repo.ID, "revoke_access_token", func(tx *Server) error {
		result := tx.orm.Model(&repositoryAccessTokenRecord{}).
			Where("repository_id = ? AND id = ? AND revoked_at IS NULL", repo.ID, id).
			Update("revoked_at", time.Now().UTC().Format(time.RFC3339))
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return &apiError{http.StatusNotFound, "active repository access token not found"}
		}
		return nil
	})
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
