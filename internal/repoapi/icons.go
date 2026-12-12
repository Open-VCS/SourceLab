package repoapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/Open-VCS/VersionLab/internal/instanceconfig"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

type repositoryIconRow struct {
	RepositoryID string `gorm:"primaryKey"`
	Version      string
	ContentType  string
	Data         []byte
}

func (repositoryIconRow) TableName() string { return "repository_icons" }

func (s *Server) iconRepository(w http.ResponseWriter, r *http.Request, write bool) (*repository, bool) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	caller, ok := s.caller(w, r, write)
	if !ok {
		return nil, false
	}
	id := r.PathValue("repo_id")
	if !isUUID(id) {
		fail(w, r, http.StatusNotFound, "repository not found")
		return nil, false
	}
	repo, err := s.repositoryForView(r.Context(), id, caller)
	if err != nil {
		api := normalizeError(err)
		fail(w, r, api.status, api.message)
		return nil, false
	}
	if write {
		allowed, err := s.canAdmin(r.Context(), repo, caller)
		if err != nil {
			fail(w, r, http.StatusInternalServerError, "unable to check repository permissions")
			return nil, false
		}
		if !allowed {
			fail(w, r, http.StatusForbidden, "insufficient permissions to administer repository")
			return nil, false
		}
	}
	return repo, true
}

func (s *Server) getRepositoryIcon(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.iconRepository(w, r, false)
	if !ok {
		return
	}
	query := r.URL.Query()
	if repo.IconVersion == "" || (query.Has("v") && query.Get("v") != repo.IconVersion) {
		fail(w, r, http.StatusNotFound, "repository icon not found")
		return
	}
	var icon repositoryIconRow
	err := s.orm.WithContext(r.Context()).Where("repository_id = ? AND version = ?", repo.ID, repo.IconVersion).Take(&icon).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "repository icon not found")
		return
	}
	if err != nil || (icon.ContentType != "image/png" && icon.ContentType != "image/jpeg") {
		fail(w, r, http.StatusInternalServerError, "unable to read repository icon")
		return
	}
	w.Header().Set("Content-Type", icon.ContentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(icon.Data)))
	_, _ = w.Write(icon.Data)
}

func (s *Server) putRepositoryIcon(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.iconRepository(w, r, true)
	if !ok {
		return
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 96<<10))
	d.DisallowUnknownFields()
	var body struct {
		Icon string `json:"icon"`
	}
	if d.Decode(&body) != nil || !errors.Is(d.Decode(new(any)), io.EOF) || body.Icon == "" {
		fail(w, r, http.StatusBadRequest, "expected a repository icon upload")
		return
	}
	data, media, _, err := instanceconfig.DecodeIcon(body.Icon)
	if err != nil {
		fail(w, r, http.StatusUnprocessableEntity, err.Error())
		return
	}
	sum := sha256.Sum256(data)
	icon := repositoryIconRow{RepositoryID: repo.ID, Version: hex.EncodeToString(sum[:]), ContentType: media, Data: data}
	s.changeRepositoryIcon(w, r, icon)
}

func (s *Server) deleteRepositoryIcon(w http.ResponseWriter, r *http.Request) {
	repo, ok := s.iconRepository(w, r, true)
	if !ok {
		return
	}
	s.changeRepositoryIcon(w, r, repositoryIconRow{RepositoryID: repo.ID})
}

func (s *Server) changeRepositoryIcon(w http.ResponseWriter, r *http.Request, icon repositoryIconRow) {
	// Keep user-controlled image bytes out of interpolated SQL error logs.
	err := s.orm.WithContext(r.Context()).Session(&gorm.Session{Logger: logger.Discard}).Transaction(func(tx *gorm.DB) error {
		// Serialize replacements and ensure deletion/lifecycle transitions
		// cannot leave behind an icon without a readable repository.
		var current repositoryRow
		check := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id", "icon_version").
			Where("id = ? AND provisioning_state = ?", icon.RepositoryID, "active").Take(&current)
		if check.Error != nil {
			return check.Error
		}
		if err := tx.Model(&repositoryRow{}).Where("id = ?", icon.RepositoryID).Update("icon_version", icon.Version).Error; err != nil {
			return err
		}
		if icon.Version == "" {
			return tx.Where("repository_id = ?", icon.RepositoryID).Delete(&repositoryIconRow{}).Error
		}
		return tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "repository_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"version", "content_type", "data"}),
		}).Create(&icon).Error
	})
	if errors.Is(err, gorm.ErrRecordNotFound) {
		fail(w, r, http.StatusNotFound, "repository not found")
		return
	}
	if err != nil {
		fail(w, r, http.StatusInternalServerError, "unable to save repository icon")
		return
	}
	writeJSON(w, http.StatusOK, struct {
		IconVersion string `json:"icon_version"`
	}{icon.Version})
}
